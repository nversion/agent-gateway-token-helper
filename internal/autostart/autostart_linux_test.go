package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopFile(t *testing.T) {
	got := string(desktopFile(Entry{Exe: "/opt/agw token/agw-token", Args: []string{"proxy", "--tray", "--profile=50%", `--x=a"b`}}))
	want := `Exec="/opt/agw token/agw-token" proxy --tray --profile=50%% "--x=a\\"b"`
	if !strings.Contains(got, want+"\n") {
		t.Fatalf("desktop file:\n%s\nwant line %s", got, want)
	}
}

func TestInstallUninstall(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	where, err := Install(Entry{Exe: "/bin/true", Args: []string{"proxy", "--tray"}})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(where) != Label+".desktop" {
		t.Fatalf("installed at %s", where)
	}
	if _, err := os.Stat(where); err != nil {
		t.Fatal(err)
	}
	if _, removed, err := Uninstall(); err != nil || !removed {
		t.Fatalf("Uninstall: %v, removed %v", err, removed)
	}
	if _, removed, err := Uninstall(); err != nil || removed {
		t.Fatalf("second Uninstall: %v, removed %v", err, removed)
	}
}
