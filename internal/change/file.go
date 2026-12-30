package change

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// File is a file that this program writes as a whole.
type File struct {
	Path string
	Data []byte
	// System marks a machine-wide file: mode 0644, owned by the
	// administrator, and never written or read through a symbolic link.
	// Without it an existing file keeps its mode and a link is followed.
	System bool
	// Guard, if set, refuses to replace or remove an existing file whose
	// contents it returns an error for.
	Guard func(existing []byte) error
	// Ours, if set, reports whether an existing file was written by this
	// program; Remove leaves others alone.
	Ours func(existing []byte) bool
}

// Target implements Change.
func (f *File) Target() string { return f.Path }

// Preview implements Change.
func (f *File) Preview() string { return string(f.Data) }

// read returns the file's contents, or nil and no info if it does not exist.
func (f *File) read() ([]byte, fs.FileInfo, error) {
	stat := os.Stat
	if f.System {
		stat = os.Lstat
		if err := checkDir(filepath.Dir(f.Path)); err != nil {
			return nil, nil, err
		}
	}
	fi, err := stat(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("%s is a symbolic link; remove it first", f.Path)
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", f.Path)
	}
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, nil, err
	}
	return data, fi, nil
}

// Diff implements Change.
func (f *File) Diff() (string, error) {
	data, fi, err := f.read()
	if err != nil {
		return "", err
	}
	if fi == nil {
		return f.Path + " is missing", nil
	}
	if f.Guard != nil {
		if err := f.Guard(data); err != nil {
			return "", fmt.Errorf("%s: %w", f.Path, err)
		}
	}
	if !bytes.Equal(data, f.Data) {
		return f.Path + " has other contents", nil
	}
	if f.System {
		if why := wrongAccess(fi); why != "" {
			return f.Path + " " + why, nil
		}
	}
	return "", nil
}

// Apply implements Change.
func (f *File) Apply() error {
	// Diff applies the checks on what is there now.
	if _, err := f.Diff(); err != nil {
		return err
	}
	if err := mkdirAll(filepath.Dir(f.Path)); err != nil {
		return err
	}
	if f.System {
		return replace(f.Path, f.Data, 0o644)
	}
	path, mode := f.Path, fs.FileMode(0o644)
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		// Renaming over the link would replace it with a plain file.
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return err
		}
	}
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	return replace(path, f.Data, mode)
}

// Installed implements Change.
func (f *File) Installed() (bool, error) {
	data, fi, err := f.read()
	if err != nil || fi == nil {
		return false, err
	}
	return f.Ours == nil || f.Ours(data), nil
}

// Remove implements Change.
func (f *File) Remove() error {
	ok, err := f.Installed()
	if err != nil || !ok {
		return err
	}
	if f.Guard != nil {
		data, _, err := f.read()
		if err != nil {
			return err
		}
		if err := f.Guard(data); err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
	}
	return os.Remove(f.Path)
}

// replace writes data to a temporary file next to path and renames it over
// path, so that a reader never sees half a file.
func replace(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agw-token-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err == nil {
		// Explicit, because the umask of whoever runs this must not decide.
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		err = os.Rename(tmp.Name(), path)
		// Windows refuses while another program has the file open.
		if err == nil || runtime.GOOS != "windows" || i == 10 {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// mkdirAll is os.MkdirAll with mode 0755 whatever the umask is, for the
// directories it creates.
func mkdirAll(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := mkdirAll(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			// Another process was faster, or it is a dangling link, which
			// writing into it reports.
			return nil
		}
		return err
	}
	return os.Chmod(dir, 0o755)
}
