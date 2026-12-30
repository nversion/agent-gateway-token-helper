//go:build !windows

package change

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func asSystem(t *testing.T) {
	t.Helper()
	old := systemUID
	systemUID = uint32(os.Getuid())
	t.Cleanup(func() { systemUID = old })
}

func mustDiff(t *testing.T, f *File, want string) {
	t.Helper()
	got, err := f.Diff()
	if err != nil {
		t.Fatal(err)
	}
	if (want == "") != (got == "") || !strings.Contains(got, want) {
		t.Fatalf("Diff = %q, want %q", got, want)
	}
}

func TestSystemFile(t *testing.T) {
	asSystem(t)
	// A strict umask must not make the file unreadable for users.
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dir := filepath.Join(t.TempDir(), "a", "b")
	f := &File{Path: filepath.Join(dir, "f.json"), Data: []byte("new\n"), System: true}

	mustDiff(t, f, "is missing")
	if ok, err := f.Installed(); ok || err != nil {
		t.Fatalf("Installed = %v, %v", ok, err)
	}
	if err := f.Remove(); err != nil {
		t.Fatalf("removing nothing: %v", err)
	}
	if err := f.Apply(); err != nil {
		t.Fatal(err)
	}
	mustDiff(t, f, "")
	for path, want := range map[string]os.FileMode{f.Path: 0o644, dir: 0o755} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: mode %v, %v; want %v", path, fi.Mode(), err, want)
		}
	}

	if err := os.Chmod(f.Path, 0o666); err != nil {
		t.Fatal(err)
	}
	mustDiff(t, f, "writable by other users")
	if err := os.WriteFile(f.Path, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustDiff(t, f, "other contents")
	if err := f.Apply(); err != nil {
		t.Fatal(err)
	}
	mustDiff(t, f, "")
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("temporary files left: %v", entries)
	}
	if err := f.Remove(); err != nil {
		t.Fatal(err)
	}
	mustDiff(t, f, "is missing")
}

func TestSystemFileRefuses(t *testing.T) {
	asSystem(t)
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := &File{Path: filepath.Join(dir, "link"), Data: []byte("x"), System: true}
	if err := os.Symlink(victim, link.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "open"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "open"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "dirlink")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []*File{
		link,
		{Path: filepath.Join(dir, "open", "f"), Data: []byte("x"), System: true},
		{Path: filepath.Join(dir, "dirlink", "f"), Data: []byte("x"), System: true},
	} {
		if err := f.Apply(); err == nil {
			t.Errorf("%s: applied", f.Path)
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("wrote through the link: %q", b)
	}

	systemUID++
	f := &File{Path: filepath.Join(dir, "f"), System: true}
	if err := f.Apply(); err == nil || !strings.Contains(err.Error(), "owned by user") {
		t.Errorf("directory of another user: %v", err)
	}
}

func TestUserFileKeepsLinkAndMode(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &File{Path: filepath.Join(dir, "link"), Data: []byte("new")}
	if err := os.Symlink(target, f.Path); err != nil {
		t.Fatal(err)
	}
	if err := f.Apply(); err != nil {
		t.Fatal(err)
	}
	mustDiff(t, f, "")
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target holds %q", b)
	}
	if fi, _ := os.Lstat(f.Path); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestGuardAndOurs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	guard := errors.New("not ours to change")
	f := &File{Path: path, Data: []byte("x"), Guard: func([]byte) error { return guard }}
	if err := f.Apply(); !errors.Is(err, guard) {
		t.Errorf("Apply: %v", err)
	}
	if err := f.Remove(); !errors.Is(err, guard) {
		t.Errorf("Remove: %v", err)
	}
	f = &File{Path: path, Ours: func(b []byte) bool { return string(b) != "theirs" }}
	if err := f.Remove(); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "theirs" {
		t.Errorf("file now holds %q", b)
	}
}
