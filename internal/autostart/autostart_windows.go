package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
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

func install(e Entry) (string, error) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return "", err
	}
	defer func() { _ = k.Close() }()
	where := `HKCU\` + runKey + `\` + Label
	if err := k.SetStringValue(Label, commandLine(e)); err != nil {
		return where, err
	}
	return where, startDetached(e)
}

func uninstall() (string, bool, error) {
	where := `HKCU\` + runKey + `\` + Label
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return where, false, nil
	}
	if err != nil {
		return where, false, err
	}
	defer func() { _ = k.Close() }()
	err = k.DeleteValue(Label)
	if errors.Is(err, registry.ErrNotExist) {
		return where, false, nil
	}
	return where, err == nil, err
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
