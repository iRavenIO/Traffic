package daemon

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	maxLogSize    = 10 * 1024 * 1024 // 10MB
	maxLogBackups = 5
)

// LogLevel represents log severity.
type LogLevel int

const (
	LevelInfo LogLevel = iota
	LevelWarn
	LevelError
)

func (l LogLevel) String() string {
	switch l {
	case LevelInfo:
		return "INFO "
	case LevelWarn:
		return "WARN "
	case LevelError:
		return "ERROR"
	default:
		return "INFO "
	}
}

// Logger provides structured logging with file rotation.
type Logger struct {
	mu       sync.Mutex
	file     *os.File
	filePath string
	size     int64
}

// NewLogger creates a logger that writes to the given file path with rotation.
func NewLogger(filePath string) (*Logger, error) {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}

	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}

	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("stat log file: %w", err)
	}

	return &Logger{
		file:     f,
		filePath: filePath,
		size:     info.Size(),
	}, nil
}

// Info logs an informational message.
func (l *Logger) Info(format string, args ...interface{}) {
	l.log(LevelInfo, format, args...)
}

// Warn logs a warning message.
func (l *Logger) Warn(format string, args ...interface{}) {
	l.log(LevelWarn, format, args...)
}

// Error logs an error message.
func (l *Logger) Error(format string, args ...interface{}) {
	l.log(LevelError, format, args...)
}

func (l *Logger) log(level LogLevel, format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	line := fmt.Sprintf("%s %s %s\n", time.Now().UTC().Format(time.RFC3339), level, msg)

	l.mu.Lock()
	defer l.mu.Unlock()

	n, _ := l.file.WriteString(line)
	l.size += int64(n)

	if l.size >= maxLogSize {
		l.rotate()
	}
}

// Writer returns an io.Writer that writes at INFO level, for use with log.Logger.
func (l *Logger) Writer() io.Writer {
	return &logWriter{logger: l}
}

func (l *Logger) rotate() {
	l.file.Close()

	// Shift existing backups
	for i := maxLogBackups; i > 1; i-- {
		src := fmt.Sprintf("%s.%d", l.filePath, i-1)
		dst := fmt.Sprintf("%s.%d", l.filePath, i)
		os.Rename(src, dst)
	}

	// Current file becomes .1
	os.Rename(l.filePath, l.filePath+".1")

	// Open new file
	f, err := os.OpenFile(l.filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		// Fallback: write to stderr
		fmt.Fprintf(os.Stderr, "failed to rotate log file: %v\n", err)
		l.file = os.Stderr
		return
	}
	l.file = f
	l.size = 0
}

// Close closes the log file.
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.file.Close()
}

// logWriter wraps Logger to implement io.Writer for INFO-level messages.
type logWriter struct {
	logger *Logger
}

func (w *logWriter) Write(p []byte) (n int, err error) {
	msg := string(p)
	if len(msg) > 0 && msg[len(msg)-1] == '\n' {
		msg = msg[:len(msg)-1]
	}
	w.logger.Info("%s", msg)
	return len(p), nil
}
