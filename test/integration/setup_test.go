//go:build integration

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSetupReadOnly runs the setup modes that change nothing. Applying needs
// administrator rights and would change the machine the test runs on.
func TestSetupReadOnly(t *testing.T) {
	exe := installAs(t, "agw-token")
	named := filepath.Join(filepath.Dir(exe), "agw-token-entra"+exeSuffix())
	if err := os.WriteFile(named, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	setup := func(args ...string) (int, string) {
		t.Helper()
		cmd := exec.Command(exe, append([]string{"setup", "claude-code", "--system", "--provider", "entra", "--gateway", "https://gw.example"}, args...)...)
		cmd.Env = append(os.Environ(), "AGW_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil && cmd.ProcessState == nil {
			t.Fatal(err)
		}
		return cmd.ProcessState.ExitCode(), string(out)
	}
	code, out := setup("--dry-run")
	if code != 0 || !strings.Contains(out, "50-agw-token.json") || !strings.Contains(out, "agw-token-entra") || !strings.Contains(out, "--harness claude-code") {
		t.Errorf("--dry-run: exit %d\n%s", code, out)
	}
	// This gateway is not configured on any real machine.
	if code, out := setup("--check"); code != 1 || !strings.Contains(out, "claude-code: differs: ") {
		t.Errorf("--check: exit %d\n%s", code, out)
	}
}

// TestSetupUser configures harnesses in an empty home folder, checks them, and
// removes them again. Claude Desktop and proxy would change the machine, and so
// would antigravity on Windows.
func TestSetupUser(t *testing.T) {
	if runtime.GOOS != "windows" && os.Geteuid() == 0 {
		t.Skip("setup --user refuses to run as root")
	}
	exe := installAs(t, "agw-token")
	home, state := t.TempDir(), t.TempDir()
	list := "claude-code,codex,copilot,gemini-cli"
	if runtime.GOOS != "windows" {
		list += ",antigravity"
	}
	settings := []string{"--copilot-model", "claude-sonnet", "--provider", "entra", "--gateway", "https://gw.example", "--mcp-url", "https://gw.example/mcp"}
	setup := func(args ...string) (int, string) {
		t.Helper()
		cmd := exec.Command(exe, append([]string{"setup", list}, args...)...)
		cmd.Env = append(os.Environ(), "AGW_HOME="+state, "HOME="+home, "USERPROFILE="+home,
			"APPDATA="+filepath.Join(home, "AppData", "Roaming"), "SHELL=/bin/bash",
			"XDG_CONFIG_HOME=", "CODEX_HOME=", "CLAUDE_CONFIG_DIR=", "ZDOTDIR=")
		out, err := cmd.CombinedOutput()
		if err != nil && cmd.ProcessState == nil {
			t.Fatal(err)
		}
		return cmd.ProcessState.ExitCode(), string(out)
	}
	// What the user had must survive all of it.
	mine := map[string]string{
		".claude/settings.json": "{\n  \"model\": \"opus\"\n}\n",
		".codex/config.toml":    "model = \"gpt-5\" # mine\n\n[mcp_servers.x]\ncommand = \"y\"\n",
	}
	for name, data := range mine {
		p := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if code, out := setup(append(settings, "--check")...); code != 1 {
		t.Fatalf("--check before: exit %d\n%s", code, out)
	}
	if code, out := setup(settings...); code != 0 || strings.Count(out, "updated ") != strings.Count(list, ",")+3 {
		t.Fatalf("setup: exit %d\n%s", code, out)
	}
	for name, marker := range map[string]string{
		".claude/settings.json": "--harness claude-code\"",
		".claude.json":          "--harness claude-code --output headers\"",
		".codex/config.toml":    `"--harness", "codex"]`,
		".gemini/.env":          "http://127.0.0.1:18484/.agw/harness/gemini-cli\n",
	} {
		got, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(name)))
		if err != nil || !strings.Contains(string(got), marker) {
			t.Errorf("%s lacks %s: %v\n%s", name, marker, err, got)
		}
	}
	if code, out := setup(append(settings, "--check")...); code != 0 {
		t.Errorf("--check after: exit %d\n%s", code, out)
	}
	if code, out := setup(settings...); code != 0 || strings.Contains(out, "updated") {
		t.Errorf("second run: exit %d\n%s", code, out)
	}
	if code, out := setup("--remove"); code != 0 || strings.Count(out, "removed settings from") < 5 {
		t.Errorf("--remove: exit %d\n%s", code, out)
	}
	if code, out := setup("--remove"); code != 0 || strings.Contains(out, "removed") {
		t.Errorf("second --remove: exit %d\n%s", code, out)
	}
	for name, want := range mine {
		got, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, got, want)
		}
	}
}
