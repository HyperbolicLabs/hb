// Package config stores the API key hb uses between runs.
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// EnvAPIKey names the environment variable that overrides the saved key.
const EnvAPIKey = "HYPERBOLIC_API_KEY"

// Source says where an API key came from.
type Source int

const (
	SourceNone Source = iota
	SourceEnv
	SourceFile
)

type file struct {
	APIKey string `json:"apiKey"`
}

// Path returns the config file: $XDG_CONFIG_HOME/hyperbolic/config.json, or
// under ~/.config when that is unset. It deliberately does not use
// os.UserConfigDir, so the file stays where the TypeScript CLI wrote it.
func Path() (string, error) {
	dir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "hyperbolic", "config.json"), nil
}

// APIKey returns the key hb should send and where it came from. The
// environment wins over the saved key.
func APIKey() (string, Source, error) {
	if key := strings.TrimSpace(os.Getenv(EnvAPIKey)); key != "" {
		return key, SourceEnv, nil
	}
	key, err := LoadKey()
	if err != nil || key == "" {
		return "", SourceNone, err
	}
	return key, SourceFile, nil
}

// LoadKey returns the saved key, or "" when none is saved. A file that
// cannot be parsed counts as no key.
func LoadKey() (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var f file
	if json.Unmarshal(data, &f) != nil {
		return "", nil
	}
	return strings.TrimSpace(f.APIKey), nil
}

// SaveKey writes the key to a file only its owner can read.
func SaveKey(key string) error {
	path, err := Path()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(file{APIKey: key}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return err
	}
	// WriteFile only applies the mode when it creates the file, so tighten one that already existed.
	return os.Chmod(path, 0o600)
}

// RemoveKey deletes the saved key and reports whether there was one.
func RemoveKey() (bool, error) {
	path, err := Path()
	if err != nil {
		return false, err
	}
	err = os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
