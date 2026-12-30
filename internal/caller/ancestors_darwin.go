package caller

import (
	"bytes"
	"encoding/binary"
	"os"

	"golang.org/x/sys/unix"
)

// Ancestors returns up to limit ancestors of this process, parent first. It
// returns what it could read and never fails.
func Ancestors(limit int) []Process {
	return walk(os.Getppid(), limit, readProcess)
}

func readProcess(pid int) (Process, int, bool) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return Process{}, 0, false
	}
	p := Process{Path: unix.ByteSliceToString(info.Proc.P_comm[:])}
	// The system may refuse this one, for example for another user's
	// process; the short name has to do then.
	if raw, err := unix.SysctlRaw("kern.procargs2", pid); err == nil {
		if path, args := parseProcArgs(raw); path != "" {
			p.Path, p.Args = path, args
		}
	}
	return p, int(info.Eproc.Ppid), true
}

// parseProcArgs reads kern.procargs2: a 4-byte argc, the executable's path,
// NUL padding, then argc NUL-terminated arguments. The environment follows
// and is not looked at.
func parseProcArgs(raw []byte) (path string, args []string) {
	if len(raw) < 4 {
		return "", nil
	}
	argc := int(binary.NativeEndian.Uint32(raw))
	exe, rest, ok := bytes.Cut(raw[4:], []byte{0})
	if !ok {
		return "", nil
	}
	rest = bytes.TrimLeft(rest, "\x00")
	for len(args) < argc {
		arg, next, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			break
		}
		args = append(args, string(arg))
		rest = next
	}
	return string(exe), args
}
