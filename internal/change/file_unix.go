//go:build !windows

package change

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// systemUID owns machine-wide files. Tests, which do not run as root,
// replace it.
var systemUID uint32

// checkDir refuses a directory that would let someone other than the
// administrator replace a machine-wide file in it.
func checkDir(dir string) error {
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory (symbolic links are not followed here)", dir)
	}
	if why := wrongAccess(fi); why != "" {
		return fmt.Errorf("%s %s; fix that first", dir, why)
	}
	return nil
}

// wrongAccess says what is wrong with the owner or mode of a machine-wide
// file or directory, or returns "".
func wrongAccess(fi fs.FileInfo) string {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid != systemUID {
		return fmt.Sprintf("is owned by user %d, not %d", st.Uid, systemUID)
	}
	mode := fi.Mode().Perm()
	switch {
	case mode&0o022 != 0:
		return fmt.Sprintf("is writable by other users (mode %04o)", mode)
	case mode&0o044 != 0o044:
		return fmt.Sprintf("is not readable by every user (mode %04o)", mode)
	}
	return ""
}
