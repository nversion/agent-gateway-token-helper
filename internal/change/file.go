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
}

// Target implements Change.
func (f *File) Target() string { return f.Path }

// Preview implements Change.
func (f *File) Preview() string { return string(f.Data) }

// read returns a file's contents, or nil and no info if it does not exist.
func read(path string, system bool) ([]byte, fs.FileInfo, error) {
	stat := os.Stat
	if system {
		stat = os.Lstat
		if err := checkDir(filepath.Dir(path)); err != nil {
			return nil, nil, err
		}
	}
	fi, err := stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("%s is a symbolic link; remove it first", path)
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return data, fi, nil
}

// Diff implements Change.
func (f *File) Diff() (string, error) {
	data, fi, err := read(f.Path, f.System)
	if err != nil {
		return "", err
	}
	if fi == nil {
		return f.Path + " is missing", nil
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
		return replace(f.Path, f.Data, 0o644, nil)
	}
	path, err := resolve(f.Path)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	return replace(path, f.Data, mode, nil)
}

// resolve follows a symbolic link: renaming over the link itself would
// replace it with a plain file.
func resolve(path string) (string, error) {
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		return path, nil
	}
	return filepath.EvalSymlinks(path)
}

// Installed implements Change.
func (f *File) Installed() (bool, error) {
	_, fi, err := read(f.Path, f.System)
	return fi != nil, err
}

// Remove implements Change.
func (f *File) Remove() error {
	if ok, err := f.Installed(); err != nil || !ok {
		return err
	}
	return os.Remove(f.Path)
}

// replace writes data to a temporary file next to path and renames it over
// path, so that a reader never sees half a file. just, if set, is called
// right before the rename and stops it with an error.
func replace(path string, data []byte, mode fs.FileMode, just func() error) error {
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
	if just != nil {
		if err := just(); err != nil {
			return err
		}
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
