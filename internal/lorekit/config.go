package lorekit

import (
	"os"
	"path/filepath"
)

// ConfigDir follows the same XDG default as the Rust core without reading or
// changing the user's configuration.
func ConfigDir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "lorebird"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "lorebird"), nil
}

const StateDirName = ".lorekit"

func StateDir(maildir string) string {
	return filepath.Join(maildir, StateDirName)
}

func IndexPath(maildir string) string {
	return filepath.Join(StateDir(maildir), "index.db")
}

func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.lua"), nil
}
