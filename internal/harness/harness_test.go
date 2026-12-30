package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

// generated are the configurations in scripts/check-generator.mjs that
// testdata/generator holds files for.
var generated = map[string]struct {
	binary string
	args   []string
	ttl    int
}{
	"entra":  {"agw-token-entra", nil, 240},
	"google": {"agw-token-google", nil, 1800},
	"custom": {"agw-token", []string{"--profile", "work"}, 240},
}

func golden(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"testdata", "generator"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func regFile(values []change.Value) string {
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	var b strings.Builder
	b.WriteString("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_LOCAL_MACHINE\\SOFTWARE\\Policies\\Claude]\r\n")
	for _, v := range values {
		if v.IsInt {
			fmt.Fprintf(&b, "\"%s\"=dword:%08x\r\n", v.Name, v.Int)
		} else {
			fmt.Fprintf(&b, "\"%s\"=\"%s\"\r\n", v.Name, esc.Replace(v.Str))
		}
	}
	return b.String()
}

// The setup generator and this package must write the same settings.
func TestMatchesGenerator(t *testing.T) {
	for name, c := range generated {
		t.Run(name, func(t *testing.T) {
			o := Options{Gateway: "https://agw.example.com", Args: c.args, TTL: c.ttl, Timeout: 300}

			o.Helper = `C:\Program Files\Agent Gateway helper\` + c.binary + ".exe"
			values, err := desktopValues(o)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := regFile(values), golden(t, name, "desktop", "windows", "claude-gateway.reg"); got != want {
				t.Errorf("registry values:\n%s\nwant:\n%s", got, want)
			}

			o.Helper = "/opt/agw/bin/" + c.binary
			got, err := desktopSet(o, nil)
			if err != nil {
				t.Fatal(err)
			}
			if want := golden(t, name, "desktop", "linux", "managed-settings.json"); string(got) != want {
				t.Errorf("managed-settings.json:\n%s\nwant:\n%s", got, want)
			}

			tables, err := codexTables(o)
			if err != nil {
				t.Fatal(err)
			}
			if got, err = codexSet(nil, tables); err != nil {
				t.Fatal(err)
			}
			if want := golden(t, name, "codex", "linux", "config.toml"); string(got) != want {
				t.Errorf("config.toml:\n%s\nwant:\n%s", got, want)
			}

			// The generator relies on PATH; setup writes the full path.
			o.Helper = c.binary
			for _, goos := range []string{"linux", "windows"} {
				got, err := codeSettings(o, goos, false)
				if err != nil {
					t.Fatal(err)
				}
				if want := golden(t, name, "code", goos, "settings.json"); string(got) != want {
					t.Errorf("%s settings.json:\n%s\nwant:\n%s", goos, got, want)
				}
			}
		})
	}
}

func TestParse(t *testing.T) {
	hs, all, err := Parse("proxy,claude-code,proxy")
	if err != nil || all || len(hs) != 2 || hs[0].Name != "claude-code" || hs[1].Name != "proxy" {
		t.Errorf("got %v, %v, %v", hs, all, err)
	}
	if hs, all, err := Parse("all"); err != nil || !all || len(hs) != len(All) {
		t.Errorf("all: %v, %v, %v", hs, all, err)
	}
	// An installer passes the list on, so nothing else may get through.
	for _, bad := range []string{"", "claude-code,", "claude-code --user", "all,proxy", "--remove", "Claude-Code"} {
		if _, _, err := Parse(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestShellWord(t *testing.T) {
	for _, c := range []struct{ in, unix, windows string }{
		{"/usr/local/bin/agw-token", "/usr/local/bin/agw-token", "/usr/local/bin/agw-token"},
		{`C:\Program Files\a.exe`, `'C:\Program Files\a.exe'`, `"C:\Program Files\a.exe"`},
		{"", "''", `""`},
		{"it's", `'it'\''s'`, `"it's"`},
		{"a%b", "'a%b'", "error"},
		{`a"b`, `'a"b'`, "error"},
	} {
		for goos, want := range map[string]string{"linux": c.unix, "windows": c.windows} {
			got, err := shellWord(c.in, goos)
			if err != nil {
				got = "error"
			}
			if got != want {
				t.Errorf("%s: shellWord(%q) = %s, want %s", goos, c.in, got, want)
			}
		}
	}
}

func TestIsHelper(t *testing.T) {
	for in, want := range map[string]bool{
		"/usr/local/bin/agw-token":                                             true,
		"/usr/local/bin/agw-token-entra --no-login":                            true,
		"'/opt/my tools/agw-token' --profile work":                             true,
		`"C:\Program Files\Agent Gateway helper\AGW-Token.exe" --profile work`: true,
		"":                       false,
		"/opt/other-helper":      false,
		"cat /etc/agw-token":     false,
		"'/opt/agw-token/other'": false,
	} {
		if got := isHelperCommand(in); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
}

func TestCodeParentSettings(t *testing.T) {
	for i, c := range []struct {
		files []string
		merge bool
	}{
		{nil, true},
		{[]string{"managed-settings.d/" + codeDropIn}, true},
		{[]string{"managed-settings.d/.hidden.json", "managed-settings.d/readme.txt"}, true},
		{[]string{"managed-settings.d/10-telemetry.json"}, false},
		{[]string{"managed-settings.json"}, false},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range c.files {
				p := filepath.Join(dir, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ch, err := planCodeSystem(Options{System: true, Gateway: "https://gw.example", Helper: "/usr/local/bin/agw-token", TTL: 240}, dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(ch[0].Preview(), `"parentSettingsBehavior": "merge"`); got != c.merge {
				t.Errorf("merge = %v, want %v:\n%s", got, c.merge, ch[0].Preview())
			}
		})
	}
}
