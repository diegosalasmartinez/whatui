// Package paths resolves the whatui data directory: where the daemon keeps its
// databases, config, and log. It sits outside the source tree, and outside
// TCC-protected folders like ~/Documents, so the launchd agent can read it
// without a Full Disk Access grant.
package paths

import (
	"os"
	"path/filepath"
)

// DataDir returns the whatui data directory, creating it if needed. Override it
// with WHATUI_DATA_DIR; the default is ~/.whatui (kept space-free so it slots
// into SQLite DSNs without escaping).
func DataDir() string {
	dir := os.Getenv("WHATUI_DATA_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, ".whatui")
	}
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

// Data returns the absolute path to a file inside the data directory.
func Data(name string) string {
	return filepath.Join(DataDir(), name)
}
