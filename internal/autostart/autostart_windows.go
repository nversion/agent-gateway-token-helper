package autostart

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// GUIName is the console-less build that the entry runs. A console program
// started at login always gets a console window.
const GUIName = "agw-tokenw.exe"

// commandLine renders e for the Run value, quoted as CreateProcess parses it.
func commandLine(e Entry) string {
	parts := []string{syscall.EscapeArg(e.Exe)}
	for _, a := range e.Args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	return strings.Join(parts, " ")
}

func entryChange(e Entry, system bool) (change.Change, error) {
	return &change.Registry{
		Machine: system,
		Key:     runKey,
		Values:  []change.Value{{Name: Label, Str: commandLine(e)}},
		Owned:   []string{Label},
	}, nil
}

func install(e Entry) (string, error) {
	c, err := entryChange(e, false)
	if err != nil {
		return "", err
	}
	where := c.Target()
	if err := c.Apply(); err != nil {
		return where, err
	}
	return where, startDetached(e)
}

func uninstall() (string, bool, error) {
	c, err := entryChange(Entry{}, false)
	if err != nil {
		return "", false, err
	}
	where := c.Target()
	found, err := c.Installed()
	if err == nil && found {
		err = c.Remove()
	}
	return where, found && err == nil, err
}

func executable(running string) (string, error) {
	gui := filepath.Join(filepath.Dir(running), GUIName)
	if _, err := os.Stat(gui); err != nil {
		return "", fmt.Errorf("%s is missing next to %s; it comes with the installer and the release archive", GUIName, running)
	}
	return gui, nil
}

func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
}
