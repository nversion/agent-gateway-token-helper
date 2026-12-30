package proxy

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/lock"
)

// KeyFile is the local key's file name in the state directory.
const KeyFile = "proxy-key"

// KeyPrefix starts every local key. It makes the key recognisable in a harness config.
const KeyPrefix = "agw-local-"

// LoadKey returns the local key from stateDir, or "" if there is none yet.
func LoadKey(stateDir string) (string, error) {
	k, err := readKey(filepath.Join(stateDir, KeyFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return k, err
}

// LoadOrCreateKey returns the per-user local key from stateDir, creating it
// on first use. The file is readable only by the user, like the file token
// store.
func LoadOrCreateKey(ctx context.Context, stateDir string) (string, error) {
	path := filepath.Join(stateDir, KeyFile)
	if k, err := readKey(path); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return k, err
	}
	// Two programs starting at once must agree on one key.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	l, err := lock.Acquire(ctx, filepath.Join(stateDir, "locks", KeyFile+".lock"))
	if err != nil {
		return "", err
	}
	defer func() { _ = l.Unlock() }()
	if k, err := readKey(path); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return k, err
	}

	key := KeyPrefix + rand.Text()
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return "", err
	}
	// CreateTemp uses mode 0600; rename so a reader never sees half a key.
	tmp, err := os.CreateTemp(stateDir, ".tmp-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(key + "\n"); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return key, nil
}

func readKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	k := strings.TrimSpace(string(data))
	if k == "" {
		return "", fmt.Errorf("%s is empty; delete it to create a new key", path)
	}
	return k, nil
}
