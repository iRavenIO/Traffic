package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/iRavenIO/Traffic/internal/capture"
	"github.com/iRavenIO/Traffic/internal/daemon"
	"github.com/iRavenIO/Traffic/internal/geoip"
	"github.com/iRavenIO/Traffic/internal/netipc"
	"github.com/iRavenIO/Traffic/internal/procattr"
	"github.com/iRavenIO/Traffic/internal/rules"
	"github.com/iRavenIO/Traffic/internal/store"
	"github.com/iRavenIO/Traffic/internal/web"
)

var (
	flagIface      string
	flagHTTP       string
	flagTTL        string
	flagGeoIP      string
	flagDedupWin   string
	flagAnonymize  bool
	flagDBPath     string
	flagDaemonPort int
	flagLogTail    int
	flagLogFollow  bool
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
		Short: "Start capture and dashboard (observe-only)",
		RunE:  runMonitor,
	}
	monitorCmd.Flags().StringVar(&flagIface, "iface", "", "Network interface (default: auto-detect)")
	monitorCmd.Flags().StringVar(&flagHTTP, "http", "127.0.0.1:8080", "Dashboard listen address")
	monitorCmd.Flags().StringVar(&flagTTL, "ttl", "5m", "Event TTL duration")
	monitorCmd.Flags().StringVar(&flagGeoIP, "geoip", "./GeoLite2-City.mmdb", "Path to MaxMind GeoIP database")
	monitorCmd.Flags().StringVar(&flagDedupWin, "dedup", "3s", "Deduplication window")
	monitorCmd.Flags().BoolVar(&flagAnonymize, "anonymize", false, "Anonymize local IP in logs/UI")
	monitorCmd.Flags().StringVar(&flagDBPath, "db", "./netmap.db", "Path to rules database")

	// enforce command
	enforceCmd := &cobra.Command{
		Use:   "enforce",
		Short: "Start capture with enforcement (requires Network Extension)",
		RunE:  runEnforce,
	}
	enforceCmd.Flags().StringVar(&flagIface, "iface", "", "Network interface (default: auto-detect)")
	enforceCmd.Flags().StringVar(&flagHTTP, "http", "127.0.0.1:8080", "Dashboard listen address")
	enforceCmd.Flags().StringVar(&flagTTL, "ttl", "5m", "Event TTL duration")
	enforceCmd.Flags().StringVar(&flagGeoIP, "geoip", "./GeoLite2-City.mmdb", "Path to MaxMind GeoIP database")
	enforceCmd.Flags().StringVar(&flagDedupWin, "dedup", "3s", "Deduplication window")
	enforceCmd.Flags().BoolVar(&flagAnonymize, "anonymize", false, "Anonymize local IP in logs/UI")
	enforceCmd.Flags().StringVar(&flagDBPath, "db", "./netmap.db", "Path to rules database")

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
	exportCmd.Flags().StringVar(&flagHTTP, "http", "127.0.0.1:8945", "Daemon address to query")
	exportCmd.Flags().String("format", "json", "Export format (json)")
	exportCmd.Flags().String("since", "10m", "Export events from this duration ago")

	// rules command group
	rulesCmd := &cobra.Command{
		Use:   "rules",
		Short: "Manage traffic rules",
	}
	rulesCmd.PersistentFlags().StringVar(&flagDBPath, "db", "./netmap.db", "Path to rules database")

	rulesListCmd := &cobra.Command{
		Use:   "list",
		Short: "List all rules",
		RunE:  runRulesList,
	}

	rulesAddCmd := &cobra.Command{
		Use:   "add",
		Short: "Add a new rule",
		RunE:  runRulesAdd,
	}
	rulesAddCmd.Flags().String("app", "*", "App bundle ID or '*' for all")
	rulesAddCmd.Flags().String("name", "", "App display name")
	rulesAddCmd.Flags().String("mode", "deny-list", "Mode: allow-only or deny-list")
	rulesAddCmd.Flags().String("countries", "", "Comma-separated country codes (e.g. IR,CN)")
	rulesAddCmd.Flags().Int("priority", 100, "Priority (lower = higher priority)")

	rulesRemoveCmd := &cobra.Command{
		Use:   "remove [id]",
		Short: "Remove a rule by ID",
		Args:  cobra.ExactArgs(1),
		RunE:  runRulesRemove,
	}

	rulesCmd.AddCommand(rulesListCmd, rulesAddCmd, rulesRemoveCmd)

	// enforcement command
	enforcementCmd := &cobra.Command{
		Use:   "enforcement [on|off]",
		Short: "Enable or disable enforcement",
		Args:  cobra.ExactArgs(1),
		RunE:  runEnforcementToggle,
	}
	enforcementCmd.Flags().StringVar(&flagDBPath, "db", "./netmap.db", "Path to rules database")

	// apps command
	appsCmd := &cobra.Command{
		Use:   "apps",
		Short: "List observed applications from running instance",
		RunE:  runApps,
	}
	appsCmd.Flags().StringVar(&flagHTTP, "http", "127.0.0.1:8945", "Daemon address to query")

	// status command
	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show current status from running instance",
		RunE:  runStatus,
	}
	statusCmd.Flags().StringVar(&flagHTTP, "http", "127.0.0.1:8945", "Daemon address to query")

	// daemon command group
	daemonCmd := &cobra.Command{
		Use:   "daemon",
		Short: "Run as a background daemon (foreground, for launchd)",
		RunE:  runDaemon,
	}
	daemonCmd.Flags().IntVar(&flagDaemonPort, "port", 0, "Port to listen on (default 8945)")
	daemonCmd.Flags().StringVar(&flagIface, "iface", "", "Network interface (default: auto-detect)")
	daemonCmd.Flags().StringVar(&flagGeoIP, "geoip", "./GeoLite2-City.mmdb", "Path to MaxMind GeoIP database")
	daemonCmd.Flags().StringVar(&flagTTL, "ttl", "5m", "Event TTL duration")
	daemonCmd.Flags().StringVar(&flagDedupWin, "dedup", "3s", "Deduplication window")
	daemonCmd.Flags().BoolVar(&flagAnonymize, "anonymize", false, "Anonymize local IP in logs/UI")
	daemonCmd.Flags().StringVar(&flagDBPath, "db", "./netmap.db", "Path to rules database")

	daemonInstallCmd := &cobra.Command{
		Use:   "install",
		Short: "Install LaunchAgent and start daemon",
		RunE:  runDaemonInstall,
	}

	daemonUninstallCmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Unload and remove LaunchAgent",
		RunE:  runDaemonUninstall,
	}

	daemonStartCmd := &cobra.Command{
		Use:   "start",
		Short: "Start the daemon via launchctl",
		RunE:  runDaemonStart,
	}

	daemonStopCmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the daemon via launchctl",
		RunE:  runDaemonStop,
	}

	daemonRestartCmd := &cobra.Command{
		Use:   "restart",
		Short: "Restart the daemon via launchctl",
		RunE:  runDaemonRestart,
	}

	daemonLogsCmd := &cobra.Command{
		Use:   "logs",
		Short: "Tail daemon log file",
		RunE:  runDaemonLogs,
	}
	daemonLogsCmd.Flags().IntVar(&flagLogTail, "tail", 50, "Number of lines to show")
	daemonLogsCmd.Flags().BoolVarP(&flagLogFollow, "follow", "f", false, "Follow log output")

	daemonCmd.AddCommand(daemonInstallCmd, daemonUninstallCmd, daemonStartCmd, daemonStopCmd, daemonRestartCmd, daemonLogsCmd)

	rootCmd.AddCommand(monitorCmd, enforceCmd, listIfacesCmd, exportCmd, rulesCmd, enforcementCmd, appsCmd, statusCmd, daemonCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runMonitor(cmd *cobra.Command, args []string) error {
	logger := log.New(os.Stdout, "", 0)

	ttl, err := time.ParseDuration(flagTTL)
	if err != nil {
		return fmt.Errorf("invalid TTL: %w", err)
	}
	dedupWin, err := time.ParseDuration(flagDedupWin)
	if err != nil {
		return fmt.Errorf("invalid dedup window: %w", err)
	}

	iface := flagIface
	if iface == "" {
		iface = capture.DefaultInterface()
	}

	geoDB, err := geoip.Open(flagGeoIP)
	if err != nil {
		return fmt.Errorf("GeoIP database error: %w\nDownload from: https://dev.maxmind.com/geoip/geolite2-free-geolocation-data", err)
	}
	defer geoDB.Close()

	eventStore := store.New(ttl, dedupWin)
	defer eventStore.Stop()

	// Open rules database
	ruleStore, err := rules.OpenStore(flagDBPath)
	if err != nil {
		return fmt.Errorf("rules database error: %w", err)
	}
	defer ruleStore.Close()

	rulesEngine, err := rules.NewEngine(ruleStore)
	if err != nil {
		return fmt.Errorf("rules engine error: %w", err)
	}

	// Start process attributor
	attributor := procattr.NewAttributor()
	attributor.Start()
	defer attributor.Stop()

	printBanner(logger, iface, flagHTTP, ttl, dedupWin, false)

	if os.Geteuid() != 0 {
		logger.Println("WARNING: Not running as root. Packet capture may fail.")
		logger.Println("         Run with: sudo ./netmap monitor")
		logger.Println()
	}

	// Start web server
	webServer := web.NewServer(eventStore, flagHTTP, logger, rulesEngine)
	go func() {
		if err := webServer.Start(); err != nil && err != http.ErrServerClosed {
			logger.Printf("Web server error: %v", err)
		}
	}()

	// Create capture adapter for attributor
	attrAdapter := &procattrAdapter{a: attributor}
	rulesAdapter := &rulesAdapter{e: rulesEngine}

	capturer, err := capture.New(capture.Config{
		Interface:    iface,
		GeoIPDB:      geoDB,
		Store:        eventStore,
		Attributor:   attrAdapter,
		Rules:        rulesAdapter,
		AnonymizeSrc: flagAnonymize,
		Logger:       logger,
	})
	if err != nil {
		return fmt.Errorf("capture init error: %w", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		logger.Println("\nShutting down...")
		capturer.Stop()
		webServer.Stop()
	}()

	if err := capturer.Start(); err != nil {
		return fmt.Errorf("capture error: %w", err)
	}

	return nil
}

func runEnforce(cmd *cobra.Command, args []string) error {
	logger := log.New(os.Stdout, "", 0)

	ttl, err := time.ParseDuration(flagTTL)
	if err != nil {
		return fmt.Errorf("invalid TTL: %w", err)
	}
	dedupWin, err := time.ParseDuration(flagDedupWin)
	if err != nil {
		return fmt.Errorf("invalid dedup window: %w", err)
	}

	iface := flagIface
	if iface == "" {
		iface = capture.DefaultInterface()
	}

	geoDB, err := geoip.Open(flagGeoIP)
	if err != nil {
		return fmt.Errorf("GeoIP database error: %w", err)
	}
	defer geoDB.Close()

	eventStore := store.New(ttl, dedupWin)
	defer eventStore.Stop()

	// Open rules database
	ruleStore, err := rules.OpenStore(flagDBPath)
	if err != nil {
		return fmt.Errorf("rules database error: %w", err)
	}
	defer ruleStore.Close()

	rulesEngine, err := rules.NewEngine(ruleStore)
	if err != nil {
		return fmt.Errorf("rules engine error: %w", err)
	}

	// Start process attributor
	attributor := procattr.NewAttributor()
	attributor.Start()
	defer attributor.Stop()

	// Start IPC publisher
	publisher, err := netipc.NewPublisher()
	if err != nil {
		logger.Printf("WARNING: IPC publisher init failed: %v", err)
		logger.Println("         Network Extension may not receive rules updates")
	} else {
		// Publish initial rules
		if err := publisher.PublishRules(rulesEngine); err != nil {
			logger.Printf("WARNING: Failed to publish rules: %v", err)
		}
		// Copy GeoIP DB to shared container
		if err := publisher.CopyGeoIPDB(flagGeoIP); err != nil {
			logger.Printf("WARNING: Failed to copy GeoIP DB: %v", err)
		}
	}

	// Start IPC listener for extension events
	listener, err := netipc.NewListener(func(event netipc.ExtensionEvent) {
		storeEvent := extensionEventToStore(event)
		eventStore.Add(storeEvent)
	}, logger)
	if err != nil {
		logger.Printf("WARNING: IPC listener init failed: %v", err)
	} else {
		if err := listener.Start(); err != nil {
			logger.Printf("WARNING: IPC listener start failed: %v", err)
		} else {
			defer listener.Stop()
		}
	}

	eventStore.SetEnforcement(rulesEngine.GetEnforcement())

	printBanner(logger, iface, flagHTTP, ttl, dedupWin, true)

	if os.Geteuid() != 0 {
		logger.Println("WARNING: Not running as root. Packet capture may fail.")
		logger.Println("         Run with: sudo ./netmap enforce")
		logger.Println()
	}

	// Start web server
	webServer := web.NewServer(eventStore, flagHTTP, logger, rulesEngine)
	go func() {
		if err := webServer.Start(); err != nil && err != http.ErrServerClosed {
			logger.Printf("Web server error: %v", err)
		}
	}()

	attrAdapter := &procattrAdapter{a: attributor}
	rulesAdapt := &rulesAdapter{e: rulesEngine}

	capturer, err := capture.New(capture.Config{
		Interface:    iface,
		GeoIPDB:      geoDB,
		Store:        eventStore,
		Attributor:   attrAdapter,
		Rules:        rulesAdapt,
		AnonymizeSrc: flagAnonymize,
		Logger:       logger,
	})
	if err != nil {
		return fmt.Errorf("capture init error: %w", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		logger.Println("\nShutting down...")
		capturer.Stop()
		webServer.Stop()
	}()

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

func runRulesList(cmd *cobra.Command, args []string) error {
	dbPath := flagDBPath

	ruleStore, err := rules.OpenStore(dbPath)
	if err != nil {
		return fmt.Errorf("failed to open rules database: %w", err)
	}
	defer ruleStore.Close()

	engine, err := rules.NewEngine(ruleStore)
	if err != nil {
		return err
	}

	rulesList := engine.Rules()
	if len(rulesList) == 0 {
		fmt.Println("No rules configured.")
		return nil
	}

	fmt.Printf("%-36s  %-20s  %-10s  %-20s  %-4s  %-7s\n", "ID", "App", "Mode", "Countries", "Pri", "Enabled")
	fmt.Println(strings.Repeat("-", 100))
	for _, r := range rulesList {
		app := r.AppName
		if app == "" {
			app = r.AppIdentifier
		}
		if len(app) > 20 {
			app = app[:17] + "..."
		}
		countries := strings.Join(r.Countries, ",")
		if len(countries) > 20 {
			countries = countries[:17] + "..."
		}
		enabled := "yes"
		if !r.Enabled {
			enabled = "no"
		}
		fmt.Printf("%-36s  %-20s  %-10s  %-20s  %-4d  %-7s\n",
			r.ID, app, r.Mode, countries, r.Priority, enabled)
	}

	enf := engine.GetEnforcement()
	fmt.Printf("\nEnforcement: %v\n", enf)
	return nil
}

func runRulesAdd(cmd *cobra.Command, args []string) error {
	dbPath := flagDBPath

	ruleStore, err := rules.OpenStore(dbPath)
	if err != nil {
		return fmt.Errorf("failed to open rules database: %w", err)
	}
	defer ruleStore.Close()

	appID, _ := cmd.Flags().GetString("app")
	appName, _ := cmd.Flags().GetString("name")
	modeStr, _ := cmd.Flags().GetString("mode")
	countriesStr, _ := cmd.Flags().GetString("countries")
	priority, _ := cmd.Flags().GetInt("priority")

	var mode rules.RuleMode
	switch strings.ToLower(modeStr) {
	case "allow-only", "allowonly", "allow_only":
		mode = rules.ModeAllowOnly
	case "deny-list", "denylist", "deny_list":
		mode = rules.ModeDenyList
	default:
		return fmt.Errorf("invalid mode: %s (use allow-only or deny-list)", modeStr)
	}

	countries := strings.Split(countriesStr, ",")
	for i, c := range countries {
		countries[i] = strings.TrimSpace(strings.ToUpper(c))
	}

	rule := &rules.Rule{
		AppIdentifier: appID,
		AppName:       appName,
		Mode:          mode,
		Countries:     countries,
		Priority:      priority,
		Enabled:       true,
	}

	if err := ruleStore.CreateRule(rule); err != nil {
		return fmt.Errorf("failed to create rule: %w", err)
	}

	fmt.Printf("Rule created: %s\n", rule.ID)
	return nil
}

func runRulesRemove(cmd *cobra.Command, args []string) error {
	dbPath := flagDBPath

	ruleStore, err := rules.OpenStore(dbPath)
	if err != nil {
		return fmt.Errorf("failed to open rules database: %w", err)
	}
	defer ruleStore.Close()

	if err := ruleStore.DeleteRule(args[0]); err != nil {
		return fmt.Errorf("failed to delete rule: %w", err)
	}

	fmt.Printf("Rule deleted: %s\n", args[0])
	return nil
}

func runEnforcementToggle(cmd *cobra.Command, args []string) error {
	dbPath := flagDBPath

	ruleStore, err := rules.OpenStore(dbPath)
	if err != nil {
		return fmt.Errorf("failed to open rules database: %w", err)
	}
	defer ruleStore.Close()

	engine, err := rules.NewEngine(ruleStore)
	if err != nil {
		return err
	}

	switch strings.ToLower(args[0]) {
	case "on", "enable", "true":
		engine.SetEnforcement(true)
		fmt.Println("Enforcement enabled")
	case "off", "disable", "false":
		engine.SetEnforcement(false)
		fmt.Println("Enforcement disabled")
	default:
		return fmt.Errorf("invalid argument: %s (use on/off)", args[0])
	}
	return nil
}

func runApps(cmd *cobra.Command, args []string) error {
	addr := flagHTTP
	url := fmt.Sprintf("http://%s/api/apps", addr)

	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("failed to connect: %w (is netmap running?)", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	var apps []store.AppStat
	if err := json.Unmarshal(body, &apps); err != nil {
		return fmt.Errorf("failed to parse apps: %w", err)
	}

	if len(apps) == 0 {
		fmt.Println("No applications observed yet.")
		return nil
	}

	fmt.Printf("%-25s  %-40s  %-6s  %-7s  %-20s\n", "Name", "Bundle ID", "Count", "Blocked", "Countries")
	fmt.Println(strings.Repeat("-", 105))
	for _, app := range apps {
		name := app.AppName
		if len(name) > 25 {
			name = name[:22] + "..."
		}
		bid := app.BundleID
		if len(bid) > 40 {
			bid = bid[:37] + "..."
		}
		countries := strings.Join(app.TopCountries, ", ")
		fmt.Printf("%-25s  %-40s  %-6d  %-7d  %-20s\n", name, bid, app.Count, app.Blocked, countries)
	}
	return nil
}

func runStatus(cmd *cobra.Command, args []string) error {
	addr := flagHTTP
	statusURL := fmt.Sprintf("http://%s/status", addr)

	resp, err := http.Get(statusURL)
	if err != nil {
		fmt.Println("Daemon is not running.")
		return nil
	}
	defer resp.Body.Close()

	var status struct {
		Status             string  `json:"status"`
		UptimeSeconds      float64 `json:"uptime_seconds"`
		StartedAt          string  `json:"started_at"`
		Port               int     `json:"port"`
		BindAddress        string  `json:"bind_address"`
		EnforcementEnabled bool    `json:"enforcement_enabled"`
		CaptureInterface   string  `json:"capture_interface"`
		ActiveEvents       int     `json:"active_events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return fmt.Errorf("failed to parse status: %w", err)
	}

	fmt.Printf("Status:        %s\n", status.Status)
	fmt.Printf("Bind Address:  %s\n", status.BindAddress)
	if status.StartedAt != "" {
		fmt.Printf("Started At:    %s\n", status.StartedAt)
		uptime := time.Duration(status.UptimeSeconds) * time.Second
		fmt.Printf("Uptime:        %s\n", uptime.Truncate(time.Second))
	}
	fmt.Printf("Interface:     %s\n", status.CaptureInterface)
	fmt.Printf("Enforcement:   %v\n", status.EnforcementEnabled)
	fmt.Printf("Active Events: %d\n", status.ActiveEvents)

	return nil
}

func runDaemon(cmd *cobra.Command, args []string) error {
	ttl, err := time.ParseDuration(flagTTL)
	if err != nil {
		return fmt.Errorf("invalid TTL: %w", err)
	}
	dedupWin, err := time.ParseDuration(flagDedupWin)
	if err != nil {
		return fmt.Errorf("invalid dedup window: %w", err)
	}

	cfg := daemon.Config{
		Port:      flagDaemonPort,
		Iface:     flagIface,
		GeoIPPath: flagGeoIP,
		DBPath:    flagDBPath,
		TTL:       ttl,
		DedupWin:  dedupWin,
		Anonymize: flagAnonymize,
	}

	return daemon.Run(cfg)
}

func runDaemonInstall(cmd *cobra.Command, args []string) error {
	return daemon.Install()
}

func runDaemonUninstall(cmd *cobra.Command, args []string) error {
	return daemon.Uninstall()
}

func runDaemonStart(cmd *cobra.Command, args []string) error {
	return daemon.Start()
}

func runDaemonStop(cmd *cobra.Command, args []string) error {
	return daemon.Stop()
}

func runDaemonRestart(cmd *cobra.Command, args []string) error {
	return daemon.Restart()
}

func runDaemonLogs(cmd *cobra.Command, args []string) error {
	logPath, err := daemon.LogPath()
	if err != nil {
		return err
	}

	f, err := os.Open(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Println("No log file found. Is the daemon running?")
			return nil
		}
		return fmt.Errorf("open log file: %w", err)
	}
	defer f.Close()

	// Read all lines
	var lines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read log file: %w", err)
	}

	// Print last N lines
	start := 0
	if len(lines) > flagLogTail {
		start = len(lines) - flagLogTail
	}
	for _, line := range lines[start:] {
		fmt.Println(line)
	}

	if !flagLogFollow {
		return nil
	}

	// Follow mode: watch for new lines
	fmt.Println("--- following ---")
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	offset, _ := f.Seek(0, io.SeekEnd)

	for {
		select {
		case <-sigCh:
			return nil
		case <-ticker.C:
			info, err := f.Stat()
			if err != nil {
				continue
			}
			if info.Size() > offset {
				f.Seek(offset, io.SeekStart)
				scanner := bufio.NewScanner(f)
				for scanner.Scan() {
					fmt.Println(scanner.Text())
				}
				offset, _ = f.Seek(0, io.SeekCurrent)
			}
		}
	}
}

func printBanner(logger *log.Logger, iface, httpAddr string, ttl, dedupWin time.Duration, enforce bool) {
	mode := "Observe"
	if enforce {
		mode = "Enforce"
	}
	logger.Println("+-------------------------------------------------+")
	logger.Println("|           NetMap - Traffic Monitor               |")
	logger.Println("+-------------------------------------------------+")
	logger.Printf("|  Interface:    %-32s |\n", iface)
	logger.Printf("|  Dashboard:    %-32s |\n", "http://"+httpAddr)
	logger.Printf("|  Mode:         %-32s |\n", mode)
	logger.Printf("|  TTL:          %-32s |\n", ttl.String())
	logger.Printf("|  Dedup Window: %-32s |\n", dedupWin.String())
	logger.Printf("|  Privileges:   %-32s |\n", privilegeStatus())
	logger.Println("+-------------------------------------------------+")
	logger.Println("|  Press Ctrl+C to stop                           |")
	logger.Println("+-------------------------------------------------+")
	logger.Println()
}

func privilegeStatus() string {
	if os.Geteuid() == 0 {
		return "root (OK)"
	}
	return "unprivileged (may fail)"
}

// extensionEventToStore converts an extension event to a store event.
func extensionEventToStore(e netipc.ExtensionEvent) *store.Event {
	return &store.Event{
		ID:          uuid.New().String(),
		Timestamp:   e.Timestamp,
		Protocol:    e.Protocol,
		SrcIP:       "local",
		SrcPort:     e.LocalPort,
		DstIP:       e.RemoteIP,
		DstPort:     e.RemotePort,
		Country:     e.Country,
		ProcessName: e.AppName,
		BundleID:    e.AppIdentifier,
		Action:      e.Action,
		RuleID:      e.RuleID,
		Source:      "extension",
		Key:         fmt.Sprintf("%s:%s:%d", e.Protocol, e.RemoteIP, e.RemotePort),
	}
}

// procattrAdapter wraps procattr.Attributor to implement capture.ProcessAttributor.
type procattrAdapter struct {
	a *procattr.Attributor
}

func (p *procattrAdapter) Attribute(protocol string, localIP string, localPort uint16, remoteIP string, remotePort uint16) capture.Attribution {
	attr := p.a.Attribute(protocol, localIP, localPort, remoteIP, remotePort)
	return capture.Attribution{
		PID:         attr.PID,
		ProcessName: attr.ProcessName,
		BundleID:    attr.BundleID,
		ExePath:     attr.ExePath,
		Confidence:  string(attr.Confidence),
	}
}

// rulesAdapter wraps rules.Engine to implement capture.RuleEvaluator.
type rulesAdapter struct {
	e *rules.Engine
}

func (r *rulesAdapter) Evaluate(appIdentifier, countryCode string) capture.Verdict {
	v := r.e.Evaluate(appIdentifier, countryCode)
	return capture.Verdict{
		Action: string(v.Action),
		RuleID: v.RuleID,
		Reason: v.Reason,
	}
}

func (r *rulesAdapter) GetEnforcement() bool {
	return r.e.GetEnforcement()
}

// getExeDir returns the directory containing the running executable.
func getExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}
