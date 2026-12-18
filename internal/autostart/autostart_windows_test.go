package autostart

import "testing"

func TestCommandLine(t *testing.T) {
	got := commandLine(Entry{Exe: `C:\Program Files\Agent Gateway helper\agw-tokenw.exe`, Args: []string{"proxy", "--tray", `--profile=a b`}})
	want := `"C:\Program Files\Agent Gateway helper\agw-tokenw.exe" proxy --tray "--profile=a b"`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
