package autostart

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

// desktopPath is the XDG autostart file. Autostart entries run inside the
// graphical session, so the proxy finds the session bus for its tray and a
// display for xdg-open.
func desktopPath(system bool) (string, error) {
	if system {
		return "/etc/xdg/autostart/" + Label + ".desktop", nil
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "autostart", Label+".desktop"), nil
}

// execQuote quotes an argument for a desktop file's Exec key, following the
// Desktop Entry Specification.
func execQuote(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	if s != "" && !strings.ContainsAny(s, " \t\n\"'\\><~|&;$*?#()`") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`)
	// The file format unescapes backslashes once more before Exec is split.
	return strings.ReplaceAll(`"`+r.Replace(s)+`"`, `\`, `\\`)
}

func desktopFile(e Entry) []byte {
	args := []string{execQuote(e.Exe)}
	for _, a := range e.Args {
		args = append(args, execQuote(a))
	}
	return []byte(`[Desktop Entry]
Type=Application
Name=Agent Gateway proxy
Comment=Adds the agent gateway ID token to requests from AI tools
Exec=` + strings.Join(args, " ") + `
Terminal=false
NoDisplay=true
X-GNOME-Autostart-enabled=true
`)
}

func entryChange(e Entry, system bool) (change.Change, error) {
	path, err := desktopPath(system)
	if err != nil {
		return nil, err
	}
	return &change.File{Path: path, Data: desktopFile(e), System: system}, nil
}

func install(e Entry) (string, error) {
	c, err := entryChange(e, false)
	if err != nil {
		return "", err
	}
	if err := c.Apply(); err != nil {
		return "", err
	}
	return c.Target(), startDetached(e)
}

func uninstall() (string, bool, error) {
	path, err := desktopPath(false)
	if err != nil {
		return "", false, err
	}
	err = os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, false, nil
	}
	return path, err == nil, err
}

func executable(running string) (string, error) {
	return running, nil
}

func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
