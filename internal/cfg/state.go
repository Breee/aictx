package cfg

import (
	"os"
	"path/filepath"
	"strings"
)

// statePath is where the active context name is remembered.
func statePath() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "aictx", "active")
}

// ReadActive returns the last applied context, or "" if none.
func ReadActive() string {
	b, err := os.ReadFile(statePath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// WriteActive records the applied context.
func WriteActive(name string) error {
	p := statePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(name+"\n"), 0o644)
}
