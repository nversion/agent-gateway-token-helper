package autostart

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

func plistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", Label+".plist"), nil
}

func domain() string {
	return "gui/" + strconv.Itoa(os.Getuid())
}

// plist renders the LaunchAgent: run at load, restart only after a failed
// exit (so Quit in the menu, which exits 0, stays quit), and only in the
// graphical (Aqua) session, where the menu bar and browser are.
func plist(e Entry) []byte {
	var b bytes.Buffer
	esc := func(s string) string {
		var x bytes.Buffer
		_ = xml.EscapeText(&x, []byte(s))
		return x.String()
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + Label + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, a := range append([]string{e.Exe}, e.Args...) {
		b.WriteString("\t\t<string>" + esc(a) + "</string>\n")
	}
	b.WriteString(`	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`)
	return b.Bytes()
}

func install(e Entry) (string, error) {
	path, err := plistPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	// Unload an earlier version first; bootstrap refuses a loaded label.
	_ = exec.Command("launchctl", "bootout", domain()+"/"+Label).Run()
	if err := os.WriteFile(path, plist(e), 0o644); err != nil {
		return "", err
	}
	// Loading it starts the proxy now, since it runs at load.
	if out, err := exec.Command("launchctl", "bootstrap", domain(), path).CombinedOutput(); err != nil {
		return path, fmt.Errorf("launchctl bootstrap %s %s: %v: %s", domain(), path, err, bytes.TrimSpace(out))
	}
	return path, nil
}

func uninstall() (string, bool, error) {
	path, err := plistPath()
	if err != nil {
		return "", false, err
	}
	// Stops the proxy if launchd started it.
	_ = exec.Command("launchctl", "bootout", domain()+"/"+Label).Run()
	err = os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, false, nil
	}
	return path, err == nil, err
}

func executable(running string) (string, error) {
	return running, nil
}
