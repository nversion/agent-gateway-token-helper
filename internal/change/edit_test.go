package change

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// lineEdit adds and removes the line "ours".
func lineEdit(path string) *Edit {
	return &Edit{
		Path: path,
		Set: func(old []byte) ([]byte, error) {
			if strings.Contains(string(old), "ours\n") {
				return old, nil
			}
			return append(slices.Clip(old), "ours\n"...), nil
		},
		Unset: func(old []byte) ([]byte, error) {
			return []byte(strings.Replace(string(old), "ours\n", "", 1)), nil
		},
	}
}

func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "f")
	e := lineEdit(path)
	if ok, err := e.Installed(); ok || err != nil {
		t.Errorf("installed: %v, %v", ok, err)
	}
	if err := e.Remove(); err != nil {
		t.Error(err)
	}
	if err := e.Apply(); err != nil {
		t.Fatal(err)
	}
	if why, err := e.Diff(); why != "" || err != nil {
		t.Errorf("%q, %v", why, err)
	}
	// Nothing left, so the file goes, unless it must stay.
	e.KeepEmpty = true
	if err := e.Remove(); err != nil || content(t, path) != "" {
		t.Errorf("%v", err)
	}
	e.KeepEmpty = false
	if err := e.Apply(); err != nil {
		t.Fatal(err)
	}
	if err := e.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the empty file stayed: %v", err)
	}
}

// A program that writes between reading and renaming must not lose its edit.
func TestEditConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e, calls := lineEdit(path), 0
	set := e.Set
	e.Set = func(old []byte) ([]byte, error) {
		if calls++; calls == 1 {
			if err := os.WriteFile(path, []byte("a\ntheirs\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return set(old)
	}
	if err := e.Apply(); err != nil {
		t.Fatal(err)
	}
	if got := content(t, path); got != "a\ntheirs\nours\n" {
		t.Errorf("got %q", got)
	}

	// One that never stops is reported.
	e = lineEdit(path + "2")
	set = e.Set
	n := ""
	e.Set = func(old []byte) ([]byte, error) {
		n += "x"
		if err := os.WriteFile(path+"2", []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
		return set(old)
	}
	if err := e.Apply(); !errors.Is(err, errChanged) {
		t.Errorf("got %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*tmp*")); len(left) > 0 {
		t.Errorf("temporary files left: %q", left)
	}
}

func TestEditModeAndLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no modes, and links need rights")
	}
	dir := t.TempDir()
	path, link := filepath.Join(dir, "target"), filepath.Join(dir, "link")
	if err := os.WriteFile(path, []byte("a\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	mode := func() os.FileMode {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode().Perm()
	}
	e := lineEdit(link)
	if err := e.Apply(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 || content(t, path) != "a\nours\n" || mode() != 0o640 {
		t.Errorf("link %v, mode %o, %v", fi.Mode(), mode(), err)
	}
	// A file that gets a key loses access for others.
	e.Private = true
	if why, err := e.Diff(); !strings.Contains(why, "open to other users") || err != nil {
		t.Errorf("%q, %v", why, err)
	}
	if err := e.Apply(); err != nil || mode() != 0o600 {
		t.Errorf("mode %o, %v", mode(), err)
	}
}
