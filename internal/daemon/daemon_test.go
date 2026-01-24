package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePort(t *testing.T) {
	tests := []struct {
		name     string
		flagPort int
		envPort  string
		want     int
	}{
		{"default", 0, "", DefaultPort},
		{"flag override", 9000, "", 9000},
		{"env override", 0, "9001", 9001},
		{"flag takes precedence over env", 9000, "9001", 9000},
		{"invalid env falls back to default", 0, "abc", DefaultPort},
		{"zero env falls back to default", 0, "0", DefaultPort},
		{"negative env falls back to default", 0, "-1", DefaultPort},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envPort != "" {
				os.Setenv("NETMAP_PORT", tt.envPort)
				defer os.Unsetenv("NETMAP_PORT")
			} else {
				os.Unsetenv("NETMAP_PORT")
			}

			got := ResolvePort(tt.flagPort)
			if got != tt.want {
				t.Errorf("ResolvePort(%d) = %d, want %d", tt.flagPort, got, tt.want)
			}
		})
	}
}

func TestBindAddr(t *testing.T) {
	tests := []struct {
		port int
		want string
	}{
		{8945, "127.0.0.1:8945"},
		{9000, "127.0.0.1:9000"},
	}

	for _, tt := range tests {
		got := BindAddr(tt.port)
		if got != tt.want {
			t.Errorf("BindAddr(%d) = %q, want %q", tt.port, got, tt.want)
		}
	}
}

func TestLoggerRotation(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "test.log")

	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}
	defer logger.Close()

	// Write some messages
	for i := 0; i < 10; i++ {
		logger.Info("test message %d", i)
	}

	// Verify file exists and has content
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("Stat log file: %v", err)
	}
	if info.Size() == 0 {
		t.Error("log file is empty")
	}
}

func TestLoggerLevels(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "test.log")

	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	logger.Info("info message")
	logger.Warn("warn message")
	logger.Error("error message")
	logger.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	content := string(data)

	if !contains(content, "INFO") {
		t.Error("missing INFO level")
	}
	if !contains(content, "WARN") {
		t.Error("missing WARN level")
	}
	if !contains(content, "ERROR") {
		t.Error("missing ERROR level")
	}
}

func TestLoggerWriter(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "test.log")

	logger, err := NewLogger(logPath)
	if err != nil {
		t.Fatalf("NewLogger: %v", err)
	}

	w := logger.Writer()
	w.Write([]byte("hello from writer\n"))
	logger.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !contains(string(data), "hello from writer") {
		t.Error("writer message not found in log")
	}
}

func TestDataDir(t *testing.T) {
	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}
	if dir == "" {
		t.Error("DataDir returned empty string")
	}

	// Verify it ends with .netmap
	if filepath.Base(dir) != ".netmap" {
		t.Errorf("DataDir = %q, want suffix .netmap", dir)
	}
}

func TestLogDir(t *testing.T) {
	dir, err := LogDir()
	if err != nil {
		t.Fatalf("LogDir: %v", err)
	}
	if filepath.Base(dir) != "logs" {
		t.Errorf("LogDir = %q, want suffix logs", dir)
	}
}

func TestPlistPath(t *testing.T) {
	path := PlistPath()
	if path == "" {
		t.Error("PlistPath returned empty string")
	}
	if filepath.Base(path) != "com.netmap.daemon.plist" {
		t.Errorf("PlistPath = %q, want com.netmap.daemon.plist", filepath.Base(path))
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsSubstr(s, substr))
}

func containsSubstr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
