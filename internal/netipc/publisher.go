package netipc

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/iRavenIO/Traffic/internal/rules"
)

// Publisher writes compiled rules and GeoIP data to the App Group container.
type Publisher struct {
	containerPath string
}

// NewPublisher creates a new publisher targeting the App Group container.
func NewPublisher() (*Publisher, error) {
	path := AppGroupContainerPath()
	if path == "" {
		return nil, fmt.Errorf("could not determine App Group container path")
	}

	// Ensure container directory exists
	if err := os.MkdirAll(path, 0755); err != nil {
		return nil, fmt.Errorf("failed to create container directory: %w", err)
	}

	return &Publisher{containerPath: path}, nil
}

// PublishRules writes the compiled rule set to the App Group container.
func (p *Publisher) PublishRules(engine *rules.Engine) error {
	path := filepath.Join(p.containerPath, RulesFileName)
	return engine.ExportRuleSet(path)
}

// CopyGeoIPDB copies the GeoIP database to the App Group container if changed.
func (p *Publisher) CopyGeoIPDB(srcPath string) error {
	dstPath := filepath.Join(p.containerPath, GeoIPFileName)

	// Check if destination exists and has same checksum
	srcHash, err := fileHash(srcPath)
	if err != nil {
		return fmt.Errorf("failed to hash source: %w", err)
	}

	dstHash, err := fileHash(dstPath)
	if err == nil && srcHash == dstHash {
		return nil // already up to date
	}

	// Copy file
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("failed to open source: %w", err)
	}
	defer src.Close()

	tmpPath := dstPath + ".tmp"
	dst, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}

	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("failed to copy: %w", err)
	}
	dst.Close()

	return os.Rename(tmpPath, dstPath)
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
