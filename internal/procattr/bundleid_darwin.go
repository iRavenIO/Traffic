// go:build darwin

package procattr

import (
	"os"
	"path/filepath"
	"strings"

	"howett.net/plist"
)

// bundleIDFromPath resolves a CFBundleIdentifier from an executable path
// by walking up to find the .app bundle and parsing Info.plist.
func bundleIDFromPath(exePath string) string {
	if exePath == "" {
		return ""
	}

	// Walk up the path to find .app bundle
	dir := exePath
	for {
		dir = filepath.Dir(dir)
		if dir == "/" || dir == "." || dir == "" {
			break
		}
		if strings.HasSuffix(dir, ".app") {
			return readBundleID(dir)
		}
	}
	return ""
}

func readBundleID(appPath string) string {
	plistPath := filepath.Join(appPath, "Contents", "Info.plist")
	data, err := os.ReadFile(plistPath)
	if err != nil {
		// Try iOS-style layout
		plistPath = filepath.Join(appPath, "Info.plist")
		data, err = os.ReadFile(plistPath)
		if err != nil {
			return ""
		}
	}

	var info map[string]interface{}
	if _, err := plist.Unmarshal(data, &info); err != nil {
		return ""
	}

	if bid, ok := info["CFBundleIdentifier"].(string); ok {
		return bid
	}
	return ""
}
