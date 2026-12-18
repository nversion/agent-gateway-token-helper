package autostart

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// desktopPath is the XDG autostart file. Autostart entries run inside the
// graphical session, so the proxy finds the session bus for its tray and a
// display for xdg-open.
func desktopPath() (string, error) {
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

func install(e Entry) (string, error) {
	path, err := desktopPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, desktopFile(e), 0o644); err != nil {
		return "", err
	}
	return path, startDetached(e)
}

func uninstall() (string, bool, error) {
	path, err := desktopPath()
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
