// Package config resolves CLI settings with ophio and persists saved credentials.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	jsonparser "github.com/naja-go/ophio/parsers/json"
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
	environ, err := loadEnv()
	if err != nil {
		return "", SourceNone, err
	}
	if key, ok := environ.Get("apiKey").(string); ok {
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
	k, err := loadFile()
	if err != nil {
		return "", err
	}
	key, _ := k.Get("apiKey").(string)
	return strings.TrimSpace(key), nil
}

// SaveKey writes the key to a file only its owner can read.
func SaveKey(key string) error {
	path, err := Path()
	if err != nil {
		return err
	}
	k, err := loadFile()
	if err != nil {
		return err
	}
	if err := k.Set("apiKey", strings.TrimSpace(key)); err != nil {
		return err
	}
	data, err := k.Marshal(jsonparser.Parser())
	if err != nil {
		return err
	}
	return writeConfig(path, data)
}

func writeConfig(path string, data []byte) error {
	// Format only the persisted view, never merged environment or flag values.
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, data, "", "  "); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(formatted.String()+"\n"), 0o600); err != nil {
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
	k, err := loadFile()
	if err != nil || !k.Exists("apiKey") {
		return false, err
	}
	k.Delete("apiKey")
	if len(k.Keys()) == 0 {
		err = os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return err == nil, err
	}
	data, err := k.Marshal(jsonparser.Parser())
	if err != nil {
		return false, err
	}
	err = writeConfig(path, data)
	return err == nil, err
}
