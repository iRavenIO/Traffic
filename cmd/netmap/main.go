package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/iRavenIO/Traffic/internal/capture"
	"github.com/iRavenIO/Traffic/internal/geoip"
	"github.com/iRavenIO/Traffic/internal/store"
	"github.com/iRavenIO/Traffic/internal/web"
)

var (
	flagIface     string
	flagHTTP      string
	flagTTL       string
	flagGeoIP     string
	flagDedupWin  string
	flagAnonymize bool
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "netmap",
		Short: "NetMap - Live network traffic world map",
		Long:  "Monitor outgoing network traffic and visualize destinations on a live world map.",
	}

	// monitor command
	monitorCmd := &cobra.Command{
		Use:   "monitor",
		Short: "Start capture and dashboard",
		RunE:  runMonitor,
	}
	monitorCmd.Flags().StringVar(&flagIface, "iface", "", "Network interface (default: auto-detect)")
	monitorCmd.Flags().StringVar(&flagHTTP, "http", "127.0.0.1:8080", "Dashboard listen address")
	monitorCmd.Flags().StringVar(&flagTTL, "ttl", "5m", "Event TTL duration")
	monitorCmd.Flags().StringVar(&flagGeoIP, "geoip", "./GeoLite2-City.mmdb", "Path to MaxMind GeoIP database")
	monitorCmd.Flags().StringVar(&flagDedupWin, "dedup", "3s", "Deduplication window")
	monitorCmd.Flags().BoolVar(&flagAnonymize, "anonymize", false, "Anonymize local IP in logs/UI")

	// list-ifaces command
	listIfacesCmd := &cobra.Command{
		Use:   "list-ifaces",
		Short: "List available network interfaces",
		RunE:  runListIfaces,
	}

	// export command
	exportCmd := &cobra.Command{
		Use:   "export",
		Short: "Export recent events from running instance",
		RunE:  runExport,
	}
	exportCmd.Flags().StringVar(&flagHTTP, "http", "127.0.0.1:8080", "Dashboard address to query")
	exportCmd.Flags().String("format", "json", "Export format (json)")
	exportCmd.Flags().String("since", "10m", "Export events from this duration ago")

	rootCmd.AddCommand(monitorCmd, listIfacesCmd, exportCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runMonitor(cmd *cobra.Command, args []string) error {
	logger := log.New(os.Stdout, "", 0)

	// Parse TTL
	ttl, err := time.ParseDuration(flagTTL)
	if err != nil {
		return fmt.Errorf("invalid TTL: %w", err)
	}

	// Parse dedup window
	dedupWin, err := time.ParseDuration(flagDedupWin)
	if err != nil {
		return fmt.Errorf("invalid dedup window: %w", err)
	}

	// Auto-detect interface
	iface := flagIface
	if iface == "" {
		iface = capture.DefaultInterface()
	}

	// Open GeoIP database
	geoDB, err := geoip.Open(flagGeoIP)
	if err != nil {
		return fmt.Errorf("GeoIP database error: %w\nDownload from: https://dev.maxmind.com/geoip/geolite2-free-geolocation-data", err)
	}
	defer geoDB.Close()

	// Create store
	eventStore := store.New(ttl, dedupWin)
	defer eventStore.Stop()

	// Print startup banner
	printBanner(logger, iface, flagHTTP, ttl, dedupWin)

	// Check privileges
	if os.Geteuid() != 0 {
		logger.Println("WARNING: Not running as root. Packet capture may fail.")
		logger.Println("         Run with: sudo ./netmap monitor")
		logger.Println()
	}

	// Start web server
	webServer := web.NewServer(eventStore, flagHTTP, logger)
	go func() {
		if err := webServer.Start(); err != nil && err != http.ErrServerClosed {
			logger.Printf("Web server error: %v", err)
		}
	}()

	// Start capture
	capturer, err := capture.New(capture.Config{
		Interface:    iface,
		GeoIPDB:      geoDB,
		Store:        eventStore,
		AnonymizeSrc: flagAnonymize,
		Logger:       logger,
	})
	if err != nil {
		return fmt.Errorf("capture init error: %w", err)
	}

	// Graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		logger.Println("\nShutting down...")
		capturer.Stop()
		webServer.Stop()
	}()

	// Start capture (blocks)
	if err := capturer.Start(); err != nil {
		return fmt.Errorf("capture error: %w", err)
	}

	return nil
}

func runListIfaces(cmd *cobra.Command, args []string) error {
	ifaces, err := capture.ListInterfaces()
	if err != nil {
		return err
	}

	defaultIface := capture.DefaultInterface()

	fmt.Println("Available network interfaces:")
	fmt.Println()
	for _, iface := range ifaces {
		marker := "  "
		if iface.Name == defaultIface {
			marker = "* "
		}
		fmt.Printf("%s%-10s %s\n", marker, iface.Name, iface.Flags)
		for _, addr := range iface.Addrs {
			fmt.Printf("             %s\n", addr)
		}
	}
	fmt.Println()
	fmt.Println("* = default interface")
	return nil
}

func runExport(cmd *cobra.Command, args []string) error {
	sinceStr, _ := cmd.Flags().GetString("since")
	since, err := time.ParseDuration(sinceStr)
	if err != nil {
		return fmt.Errorf("invalid --since: %w", err)
	}

	addr := flagHTTP
	url := fmt.Sprintf("http://%s/api/events", addr)

	fmt.Fprintf(os.Stderr, "Fetching events from %s (last %s)...\n", url, since)

	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("failed to connect: %w (is netmap monitor running?)", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	var events []*store.Event
	if err := json.Unmarshal(body, &events); err != nil {
		return fmt.Errorf("failed to parse events: %w", err)
	}

	// Filter by time
	cutoff := time.Now().Add(-since)
	var filtered []*store.Event
	for _, e := range events {
		if e.Timestamp.After(cutoff) {
			filtered = append(filtered, e)
		}
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(filtered)
}

func printBanner(logger *log.Logger, iface, httpAddr string, ttl, dedupWin time.Duration) {
	logger.Println("┌─────────────────────────────────────────────┐")
	logger.Println("│           NetMap - Traffic Monitor           │")
	logger.Println("├─────────────────────────────────────────────┤")
	logger.Printf("│  Interface:    %-28s │\n", iface)
	logger.Printf("│  Dashboard:    %-28s │\n", "http://"+httpAddr)
	logger.Printf("│  TTL:          %-28s │\n", ttl.String())
	logger.Printf("│  Dedup Window: %-28s │\n", dedupWin.String())
	logger.Printf("│  Privileges:   %-28s │\n", privilegeStatus())
	logger.Println("├─────────────────────────────────────────────┤")
	logger.Println("│  Press Ctrl+C to stop                       │")
	logger.Println("└─────────────────────────────────────────────┘")
	logger.Println()
}

func privilegeStatus() string {
	if os.Geteuid() == 0 {
		return "root (OK)"
	}
	return "unprivileged (may fail)"
}
