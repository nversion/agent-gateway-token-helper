package caller

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Ancestors returns up to limit ancestors of this process, parent first. It
// returns what it could read and never fails. Paths are bare file names and
// there are no arguments: reading more means opening each process.
func Ancestors(limit int) []Process {
	type entry struct {
		name string
		ppid int
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()

	all := map[int]entry{}
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snapshot, &pe); err == nil; err = windows.Process32Next(snapshot, &pe) {
		all[int(pe.ProcessID)] = entry{windows.UTF16ToString(pe.ExeFile[:]), int(pe.ParentProcessID)}
	}
	return walk(os.Getppid(), limit, func(pid int) (Process, int, bool) {
		e, ok := all[pid]
		return Process{Path: e.name}, e.ppid, ok
	})
}
