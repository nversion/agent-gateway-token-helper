// Package autostart adds and removes the entry that starts
// "agw-token proxy --tray" at login: a LaunchAgent on macOS, a Run value in
// the registry on Windows and an XDG autostart file on Linux. The per-user
// entry needs no administrator rights; the machine-wide one does.
package autostart

import (
	"errors"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

// Label names the entry: the LaunchAgent label, the Run value and the
// desktop file.
const Label = "dk.nversion.agw-token.proxy"

// ErrUnsupported is returned on systems without a start-at-login mechanism.
var ErrUnsupported = errors.New("start at login is not supported on this system")

// Entry is the command the entry runs.
type Entry struct {
	// Exe is the absolute path of the program.
	Exe  string
	Args []string
}

// String shows the command line for people.
func (e Entry) String() string {
	parts := []string{quote(e.Exe)}
	for _, a := range e.Args {
		parts = append(parts, quote(a))
	}
	return strings.Join(parts, " ")
}

func quote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'\\$`") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s) + `"`
}

// Change describes writing the entry, for the current user or, with system,
// for every user of the machine. It only writes the entry: it does not start
// or stop the command.
func Change(e Entry, system bool) (change.Change, error) {
	return entryChange(e, system)
}

// Install writes the current user's entry, replacing an earlier one, and
// starts the command now. It returns where the entry was written.
func Install(e Entry) (string, error) {
	return install(e)
}

// Uninstall removes the current user's entry, and on macOS stops what it started. It
// returns where the entry was, and false if there was none.
func Uninstall() (string, bool, error) {
	return uninstall()
}

// Executable returns the program the entry should run, given the running
// one. On Windows that is agw-tokenw.exe next to it, which has no console.
func Executable(running string) (string, error) {
	return executable(running)
}
