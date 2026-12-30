package autostart

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlist(t *testing.T) {
	data := plist(Entry{Exe: "/usr/local/bin/agw-token", Args: []string{"proxy", "--tray", "--gateway=https://gw.example/?a&b<c"}})
	path := filepath.Join(t.TempDir(), "p.plist")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("plutil"); err != nil {
		t.Skip("plutil not available")
	}
	out, err := exec.Command("plutil", "-convert", "json", "-o", "-", path).CombinedOutput()
	if err != nil {
		t.Fatalf("plutil: %v: %s", err, out)
	}
	for _, want := range []string{`"Label":"` + Label + `"`, `"RunAtLoad":true`, `"SuccessfulExit":false`, `"LimitLoadToSessionType":"Aqua"`, `"--gateway=https:\/\/gw.example\/?a&b<c"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("plist lacks %s:\n%s", want, out)
		}
	}
}
