package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/naja-go/ophio"
	jsonparser "github.com/naja-go/ophio/parsers/json"
)

const configLockName = ".config.lock"

// updateFile serializes read-modify-write transactions across hb processes.
// Leave the lock file in place so all writers lock the same inode.
func updateFile(ctx context.Context, mutate func(*ophio.Ophio) (bool, error)) error {
	path, err := Path()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(dir, configLockName))
	defer func() { _ = lock.Close() }()
	locked, err := lock.TryLockContext(ctx, 50*time.Millisecond)
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("could not lock the config")
	}
	k, err := loadFile()
	if err != nil {
		return err
	}
	changed, err := mutate(k)
	if err != nil || !changed {
		return err
	}
	if len(k.Keys()) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := k.Marshal(jsonparser.Parser())
	if err != nil {
		return err
	}
	return writeConfig(path, data)
}
