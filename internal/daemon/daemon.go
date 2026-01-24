package daemon

import (
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/iRavenIO/Traffic/internal/capture"
	"github.com/iRavenIO/Traffic/internal/geoip"
	"github.com/iRavenIO/Traffic/internal/netipc"
	"github.com/iRavenIO/Traffic/internal/procattr"
	"github.com/iRavenIO/Traffic/internal/rules"
	"github.com/iRavenIO/Traffic/internal/store"
	"github.com/iRavenIO/Traffic/internal/web"
)

const (
	DefaultPort = 8945
	BindHost    = "127.0.0.1"
)

// Config holds daemon configuration.
type Config struct {
	Port      int
	Iface     string
	GeoIPPath string
	DBPath    string
	TTL       time.Duration
	DedupWin  time.Duration
	Anonymize bool
}

// ResolvePort determines the port from flag, env var, or default.
func ResolvePort(flagPort int) int {
	if flagPort != 0 {
		return flagPort
	}
	if envPort := os.Getenv("NETMAP_PORT"); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil && p > 0 && p < 65536 {
			return p
		}
	}
	return DefaultPort
}

// BindAddr returns the full bind address for the given port.
func BindAddr(port int) string {
	return fmt.Sprintf("%s:%d", BindHost, port)
}

// DataDir returns the path to ~/.netmap and ensures it exists.
func DataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home directory: %w", err)
	}
	dir := filepath.Join(home, ".netmap")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create data directory: %w", err)
	}
	return dir, nil
}

// LogDir returns the path to ~/.netmap/logs and ensures it exists.
func LogDir() (string, error) {
	dataDir, err := DataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create log directory: %w", err)
	}
	return dir, nil
}

// LogPath returns the path to the daemon log file.
func LogPath() (string, error) {
	logDir, err := LogDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(logDir, "daemon.log"), nil
}

// PIDPath returns the path to the PID file.
func PIDPath() (string, error) {
	dataDir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, "netmap.pid"), nil
}

func writePID(path string) error {
	return os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0600)
}

func removePID(path string) {
	os.Remove(path)
}

// Run starts the daemon and blocks until a termination signal is received.
func Run(cfg Config) error {
	// 1. Create data directory structure
	if _, err := DataDir(); err != nil {
		return err
	}

	// 2. Initialize logger
	logPath, err := LogPath()
	if err != nil {
		return err
	}
	dlog, err := NewLogger(logPath)
	if err != nil {
		return fmt.Errorf("init logger: %w", err)
	}
	defer dlog.Close()

	port := ResolvePort(cfg.Port)
	addr := BindAddr(port)
	dlog.Info("daemon starting on %s", addr)

	// 3. Create TCP listener and safety check
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("port %d is already in use", port)
	}

	// Verify listener is on loopback
	tcpAddr := ln.Addr().(*net.TCPAddr)
	if !tcpAddr.IP.IsLoopback() {
		ln.Close()
		return fmt.Errorf("FATAL: listener is not bound to localhost (got %s)", tcpAddr.IP)
	}
	dlog.Info("listener bound to %s (verified loopback)", tcpAddr.String())

	// 4. Resolve interface
	iface := cfg.Iface
	if iface == "" {
		iface = capture.DefaultInterface()
	}

	// 5. Open GeoIP database
	geoDB, err := geoip.Open(cfg.GeoIPPath)
	if err != nil {
		ln.Close()
		return fmt.Errorf("GeoIP database error: %w", err)
	}
	defer geoDB.Close()
	dlog.Info("geoip database loaded")

	// 6. Create store
	eventStore := store.New(cfg.TTL, cfg.DedupWin)
	defer eventStore.Stop()

	// 7. Open rules database
	ruleStore, err := rules.OpenStore(cfg.DBPath)
	if err != nil {
		ln.Close()
		return fmt.Errorf("rules database error: %w", err)
	}
	defer ruleStore.Close()

	rulesEngine, err := rules.NewEngine(ruleStore)
	if err != nil {
		ln.Close()
		return fmt.Errorf("rules engine error: %w", err)
	}

	// 8. Start process attributor
	attributor := procattr.NewAttributor()
	attributor.Start()
	defer attributor.Stop()

	// 9. Set up IPC for enforcement (optional)
	publisher, err := netipc.NewPublisher()
	if err != nil {
		dlog.Warn("IPC publisher init failed: %v", err)
	} else {
		if err := publisher.PublishRules(rulesEngine); err != nil {
			dlog.Warn("failed to publish rules: %v", err)
		}
		if err := publisher.CopyGeoIPDB(cfg.GeoIPPath); err != nil {
			dlog.Warn("failed to copy GeoIP DB: %v", err)
		}
	}

	// Start IPC listener
	stdLogger := log.New(dlog.Writer(), "", 0)
	listener, err := netipc.NewListener(func(event netipc.ExtensionEvent) {
		storeEvent := extensionEventToStore(event)
		eventStore.Add(storeEvent)
	}, stdLogger)
	if err != nil {
		dlog.Warn("IPC listener init failed: %v", err)
	} else {
		if err := listener.Start(); err != nil {
			dlog.Warn("IPC listener start failed: %v", err)
		} else {
			defer listener.Stop()
		}
	}

	eventStore.SetEnforcement(rulesEngine.GetEnforcement())

	// 10. Create web server with listener
	startedAt := time.Now()
	webServer := web.NewServer(eventStore, addr, stdLogger, rulesEngine)
	webServer.SetStartedAt(startedAt)
	webServer.SetCaptureInterface(iface)

	go func() {
		if err := webServer.StartWithListener(ln); err != nil {
			dlog.Error("web server error: %v", err)
		}
	}()

	// 11. Start capture
	attrAdapter := &procattrAdapter{a: attributor}
	rulesAdapt := &rulesAdapter{e: rulesEngine}

	capturer, err := capture.New(capture.Config{
		Interface:    iface,
		GeoIPDB:      geoDB,
		Store:        eventStore,
		Attributor:   attrAdapter,
		Rules:        rulesAdapt,
		AnonymizeSrc: cfg.Anonymize,
		Logger:       stdLogger,
	})
	if err != nil {
		dlog.Error("capture init error: %v", err)
		// Continue running without capture (dashboard still works)
	} else {
		go func() {
			if err := capturer.Start(); err != nil {
				dlog.Error("capture error: %v", err)
			}
		}()
		defer capturer.Stop()
	}
	dlog.Info("capture started on interface %s", iface)

	// 12. Write PID file
	pidPath, err := PIDPath()
	if err == nil {
		if err := writePID(pidPath); err != nil {
			dlog.Warn("failed to write PID file: %v", err)
		} else {
			defer removePID(pidPath)
		}
	}

	dlog.Info("daemon ready on %s (pid %d)", addr, os.Getpid())

	// 13. Block on signals
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	for {
		sig := <-sigCh
		switch sig {
		case syscall.SIGHUP:
			dlog.Info("received SIGHUP, reloading rules")
			if err := rulesEngine.Reload(); err != nil {
				dlog.Error("failed to reload rules: %v", err)
			} else {
				dlog.Info("rules reloaded")
			}
		case syscall.SIGINT, syscall.SIGTERM:
			dlog.Info("received %s, shutting down", sig)
			webServer.Stop()
			dlog.Info("daemon stopped")
			return nil
		}
	}
}

// extensionEventToStore converts an extension event to a store event.
func extensionEventToStore(e netipc.ExtensionEvent) *store.Event {
	return &store.Event{
		ID:          fmt.Sprintf("%d", time.Now().UnixNano()),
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
