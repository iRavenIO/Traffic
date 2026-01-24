//go:build !darwin

package procattr

// listAllSockets is a no-op on non-darwin platforms.
func listAllSockets() []SocketInfo {
	return nil
}

// processName returns "unknown" on non-darwin platforms.
func processName(pid int32) string {
	return "unknown"
}

// processPath returns empty on non-darwin platforms.
func processPath(pid int32) string {
	return ""
}

// bundleIDFromPath returns empty on non-darwin platforms.
func bundleIDFromPath(exePath string) string {
	return ""
}
