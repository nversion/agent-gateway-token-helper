package caller

import (
	"os"
	"strconv"
	"strings"
)

// Ancestors returns up to limit ancestors of this process, parent first. It
// returns what it could read and never fails.
func Ancestors(limit int) []Process {
	return walk(os.Getppid(), limit, readProcess)
}

func readProcess(pid int) (Process, int, bool) {
	dir := "/proc/" + strconv.Itoa(pid)
	stat, err := os.ReadFile(dir + "/stat")
	if err != nil {
		return Process{}, 0, false
	}
	name, ppid, ok := parseStat(string(stat))
	if !ok {
		return Process{}, 0, false
	}
	p := Process{Path: name}
	if exe, err := os.Readlink(dir + "/exe"); err == nil {
		p.Path = exe
	}
	if cmdline, err := os.ReadFile(dir + "/cmdline"); err == nil && len(cmdline) > 0 {
		p.Args = strings.Split(strings.TrimSuffix(string(cmdline), "\x00"), "\x00")
	}
	return p, ppid, true
}

// parseStat reads the name and the parent's pid from /proc/<pid>/stat:
// "pid (name) state ppid ...". The name may contain spaces and parentheses.
func parseStat(stat string) (name string, ppid int, ok bool) {
	start, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if start < 0 || end < start {
		return "", 0, false
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 2 {
		return "", 0, false
	}
	ppid, err := strconv.Atoi(fields[1])
	return stat[start+1 : end], ppid, err == nil
}
