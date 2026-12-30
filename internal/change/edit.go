package change

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Edit changes part of a file that others write to as well.
type Edit struct {
	Path string
	// System is as in File.
	System bool
	// Private keeps the file readable by its owner only.
	Private bool
	// Set returns the file's contents with this program's settings in them,
	// and Unset without. A file that does not exist is nil. Both return
	// their argument if there is nothing to do, and an error to refuse.
	Set   func(old []byte) ([]byte, error)
	Unset func(old []byte) ([]byte, error)
	// Shown is what Preview returns.
	Shown string
	// KeepEmpty keeps the file when Unset leaves nothing in it.
	KeepEmpty bool
}

// Target implements Change.
func (e *Edit) Target() string { return e.Path }

// Preview implements Change.
func (e *Edit) Preview() string { return e.Shown }

// Diff implements Change.
func (e *Edit) Diff() (string, error) {
	why, _, _, err := e.plan()
	return why, err
}

// plan returns why the file has to change, or "", and its old and new
// contents.
func (e *Edit) plan() (why string, old, data []byte, err error) {
	old, fi, err := read(e.Path, e.System)
	if err != nil {
		return "", nil, nil, err
	}
	if data, err = e.Set(old); err != nil {
		return "", nil, nil, fmt.Errorf("%s: %w", e.Path, err)
	}
	switch {
	case fi == nil:
		why = "is missing"
	case !bytes.Equal(old, data):
		why = "lacks the settings"
	case e.System:
		why = wrongAccess(fi)
	case e.Private && runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0:
		why = fmt.Sprintf("holds a key and is open to other users (mode %04o)", fi.Mode().Perm())
	}
	if why != "" {
		why = e.Path + " " + why
	}
	return why, old, data, nil
}

// errChanged means that another program wrote the file in the meantime.
var errChanged = errors.New("another program keeps changing the file; close it and try again")

// Apply implements Change.
func (e *Edit) Apply() error {
	return e.retry(func() error {
		why, old, data, err := e.plan()
		if err != nil || why == "" {
			return err
		}
		if err := mkdirAll(filepath.Dir(e.Path)); err != nil {
			return err
		}
		return e.write(old, data)
	})
}

// retry repeats an edit that another program's write got in the way of.
func (e *Edit) retry(f func() error) error {
	for range 5 {
		if err := f(); !errors.Is(err, errChanged) {
			return err
		}
	}
	return fmt.Errorf("%s: %w", e.Path, errChanged)
}

// unchanged returns errChanged if the file no longer holds old.
func (e *Edit) unchanged(old []byte) error {
	now, _, err := read(e.Path, e.System)
	if err == nil && !bytes.Equal(now, old) {
		err = errChanged
	}
	return err
}

func (e *Edit) write(old, data []byte) error {
	path, mode := e.Path, fs.FileMode(0o644)
	if !e.System {
		var err error
		if path, err = resolve(path); err != nil {
			return err
		}
		if fi, err := os.Stat(path); err == nil {
			mode = fi.Mode().Perm()
		}
		if e.Private {
			mode &= 0o600
		}
	}
	return replace(path, data, mode, func() error { return e.unchanged(old) })
}

// Installed implements Change.
func (e *Edit) Installed() (bool, error) {
	old, _, err := read(e.Path, e.System)
	if err != nil || old == nil {
		return false, err
	}
	data, err := e.Unset(old)
	if err != nil {
		return false, fmt.Errorf("%s: %w", e.Path, err)
	}
	return !bytes.Equal(old, data), nil
}

// Remove implements Change.
func (e *Edit) Remove() error {
	return e.retry(func() error {
		if ok, err := e.Installed(); err != nil || !ok {
			return err
		}
		old, _, err := read(e.Path, e.System)
		if err != nil {
			return err
		}
		data, err := e.Unset(old)
		if err != nil {
			return err
		}
		if e.KeepEmpty || !blank(data) || isLink(e.Path) {
			return e.write(old, data)
		}
		if err := e.unchanged(old); err != nil {
			return err
		}
		return os.Remove(e.Path)
	})
}

func isLink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

// blank reports whether a file has nothing left in it worth keeping.
func blank(data []byte) bool {
	s := string(bytes.TrimSpace(data))
	return s == "" || s == "{}" || s == "[]"
}
