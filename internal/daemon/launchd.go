package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"text/template"
)

const (
	launchdLabel = "com.netmap.daemon"
	plistName    = "com.netmap.daemon.plist"
)

var plistTemplate = template.Must(template.New("plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>{{.Label}}</string>
    <key>ProgramArguments</key>
    <array>
        <string>{{.BinaryPath}}</string>
        <string>daemon</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>WorkingDirectory</key>
    <string>{{.WorkDir}}</string>
    <key>StandardOutPath</key>
    <string>{{.LogPath}}</string>
    <key>StandardErrorPath</key>
    <string>{{.ErrPath}}</string>
</dict>
</plist>
`))

type plistData struct {
	Label      string
	BinaryPath string
	WorkDir    string
	LogPath    string
	ErrPath    string
}

// PlistPath returns the path to the LaunchAgent plist file.
func PlistPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", plistName)
}

// Install generates the LaunchAgent plist and loads it via launchctl.
func Install() error {
	binaryPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	// Resolve symlinks to get the real path
	binaryPath, err = filepath.EvalSymlinks(binaryPath)
	if err != nil {
		return fmt.Errorf("resolve symlink: %w", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("get home directory: %w", err)
	}

	logDir := filepath.Join(home, ".netmap", "logs")
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return fmt.Errorf("create log directory: %w", err)
	}

	launchAgentsDir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(launchAgentsDir, 0755); err != nil {
		return fmt.Errorf("create LaunchAgents directory: %w", err)
	}

	// WorkingDirectory is two levels up from the binary (build/netmap -> project root)
	// so that relative paths to GeoLite2-City.mmdb and netmap.db resolve correctly.
	workDir := filepath.Dir(filepath.Dir(binaryPath))

	data := plistData{
		Label:      launchdLabel,
		BinaryPath: binaryPath,
		WorkDir:    workDir,
		LogPath:    filepath.Join(logDir, "daemon.log"),
		ErrPath:    filepath.Join(logDir, "daemon.err"),
	}

	plistPath := PlistPath()
	f, err := os.Create(plistPath)
	if err != nil {
		return fmt.Errorf("create plist file: %w", err)
	}
	defer f.Close()

	if err := plistTemplate.Execute(f, data); err != nil {
		os.Remove(plistPath)
		return fmt.Errorf("write plist: %w", err)
	}

	// Load the agent
	cmd := exec.Command("launchctl", "load", "-w", plistPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl load: %s (%w)", string(out), err)
	}

	fmt.Printf("Installed LaunchAgent: %s\n", plistPath)
	fmt.Printf("Binary: %s\n", binaryPath)
	fmt.Printf("Logs: %s\n", filepath.Join(logDir, "daemon.log"))
	fmt.Println("Daemon will start automatically on login.")
	return nil
}

// Uninstall unloads and removes the LaunchAgent plist.
func Uninstall() error {
	plistPath := PlistPath()

	// Unload first (ignore errors if not loaded)
	cmd := exec.Command("launchctl", "unload", plistPath)
	cmd.Run() // ignore error

	if err := os.Remove(plistPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove plist: %w", err)
	}

	fmt.Printf("Removed LaunchAgent: %s\n", plistPath)
	fmt.Println("Daemon will no longer start automatically.")
	return nil
}

// Start starts the daemon via launchctl.
func Start() error {
	cmd := exec.Command("launchctl", "start", launchdLabel)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl start: %s (%w)", string(out), err)
	}
	fmt.Println("Daemon started.")
	return nil
}

// Stop stops the daemon via launchctl.
func Stop() error {
	cmd := exec.Command("launchctl", "stop", launchdLabel)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl stop: %s (%w)", string(out), err)
	}
	fmt.Println("Daemon stopped.")
	return nil
}

// Restart stops then starts the daemon.
func Restart() error {
	// Stop (ignore errors, daemon may not be running)
	exec.Command("launchctl", "stop", launchdLabel).Run()

	cmd := exec.Command("launchctl", "start", launchdLabel)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl start: %s (%w)", string(out), err)
	}
	fmt.Println("Daemon restarted.")
	return nil
}
