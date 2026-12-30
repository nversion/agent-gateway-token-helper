package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nversion/agent-gateway-token-helper/internal/config"
)

func runSetup(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	if env["AGW_HOME"] == "" {
		env = map[string]string{"AGW_HOME": t.TempDir()}
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), append([]string{"setup"}, args...), &stdout, &stderr, config.Sources{
		ExeName: "agw-token", Getenv: func(k string) string { return env[k] },
	})
	return code, stdout.String(), stderr.String()
}

// addGUIBinary puts agw-tokenw.exe, which the proxy entry runs on Windows,
// next to the test binary.
func addGUIBinary(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	gui := filepath.Join(filepath.Dir(exe), "agw-tokenw.exe")
	if _, err := os.Stat(gui); err == nil {
		return
	}
	if err := os.WriteFile(gui, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(gui) })
}

// Nothing here gets as far as writing: each is refused, or a dry run.
func TestSetupUsageErrors(t *testing.T) {
	ok := []string{"--provider", "entra", "--gateway", "https://gw.example"}
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "name the harnesses"},
		{[]string{"nope"}, "unknown harness"},
		{[]string{"claude-code", "proxy"}, "separate harnesses with commas"},
		{[]string{"claude-code", "--system", "--user"}, "exclude each other"},
		{[]string{"claude-code", "--system", "--check", "--remove"}, "cannot be combined"},
		{[]string{"claude-code,gemini-cli", "--system", "--dry-run"}, "gemini-cli: "},
		{append([]string{"codex,copilot", "--dry-run"}, ok...), "--copilot-model"},
		{append([]string{"codex", "--dry-run", "--gemini-model", "x"}, ok...), "only for gemini-cli"},
		{append([]string{"claude-code", "--dry-run", "--mcp-url", "http://gw.example/mcp"}, ok...), "invalid mcp-url"},
		{[]string{"claude-code", "--system", "--dry-run", "--provider", "entra"}, "set the gateway"},
		{append([]string{"claude-code", "--system", "--dry-run", "--ttl", "300"}, ok...), "min-valid"},
		{append([]string{"claude-code", "--system", "--timeout", "601"}, ok...), "--timeout"},
		{[]string{"claude-code", "--system", "--mcp-url", "https://x"}, "mcp-url"},
	} {
		code, stdout, stderr := runSetup(t, nil, c.args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, c.want) {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want %q", c.args, code, stdout, stderr, c.want)
		}
	}
}

func TestSetupIgnoresUserSettings(t *testing.T) {
	addGUIBinary(t)
	home := t.TempDir()
	cfg := `{"profiles": {"default": {"provider": "entra", "gateway": "https://personal.example"}}}`
	if err := os.WriteFile(filepath.Join(home, config.FileName), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"AGW_HOME": home, "AGW_GATEWAY": "https://env.example"}

	// The user's own file must not end up in machine-wide settings.
	code, _, stderr := runSetup(t, env, "claude-code", "--system", "--dry-run", "--provider", "entra")
	if code != 2 || !strings.Contains(stderr, "set the gateway") {
		t.Errorf("exit %d, %s", code, stderr)
	}
	code, stdout, stderr := runSetup(t, env, "--dry-run", "proxy", "--user")
	if code != 0 || strings.Contains(stdout, "env.example") || !strings.Contains(stderr, "ignoring AGW_GATEWAY") {
		t.Errorf("exit %d, %s%s", code, stdout, stderr)
	}
}

func TestSetupAllSkips(t *testing.T) {
	addGUIBinary(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SHELL", "/bin/zsh")
	code, stdout, stderr := runSetup(t, nil, "all", "--system", "--dry-run", "--provider", "entra", "--gateway", "https://gw.example")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"claude-code: would write ", `"ANTHROPIC_BASE_URL": "https://gw.example"`, "codex: would write ", "copilot: skipped: ", "gemini-cli: skipped: ", "proxy: would write "} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output lacks %q:\n%s", want, stdout)
		}
	}
}

// A dry run and a check must not make the proxy key, and never show it.
func TestSetupLeavesKeyAlone(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "APPDATA"} {
		t.Setenv(k, home)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	env := map[string]string{"AGW_HOME": state}
	args := []string{"gemini-cli,copilot", "--copilot-model", "claude-sonnet", "--provider", "entra", "--gateway", "https://gw.example"}
	if code, stdout, stderr := runSetup(t, env, append(args, "--dry-run")...); code != 0 || strings.Count(stdout, "would write ") != 3 || !strings.Contains(stdout, "agw-token proxy key") {
		t.Errorf("--dry-run: exit %d\n%s%s", code, stdout, stderr)
	}
	if code, stdout, stderr := runSetup(t, env, append(args, "--check")...); code != 1 {
		t.Errorf("--check: exit %d\n%s%s", code, stdout, stderr)
	}
	for _, dir := range []string{home, state} {
		if left, _ := os.ReadDir(dir); len(left) > 0 {
			t.Errorf("%s now holds %v", dir, left)
		}
	}
}

func TestHelperCommand(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	exe, named := filepath.Join(dir, "agw-token"), filepath.Join(dir, "agw-token-entra")
	if err := os.WriteFile(named, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	check := func(flags map[string]string, wantExe string, wantArgs ...string) {
		t.Helper()
		src := config.Sources{Flags: flags, ExeName: "agw-token", ExeDir: dir, Getenv: func(k string) string {
			return map[string]string{"AGW_HOME": home}[k]
		}}
		cfg, err := config.Load(src)
		if err != nil {
			t.Fatal(err)
		}
		gotExe, gotArgs := helperCommand(src, cfg, exe)
		if gotExe != wantExe || !slices.Equal(gotArgs, wantArgs) {
			t.Errorf("%v: %s %q, want %s %q", flags, gotExe, gotArgs, wantExe, wantArgs)
		}
	}
	check(map[string]string{"provider": "entra", "gateway": "https://gw.example"}, named)
	check(map[string]string{"provider": "entra", "tenant": "t.example", "no-browser": "true"}, named, "--no-browser=true", "--tenant", "t.example")
	// Each harness gets its own marker instead.
	check(map[string]string{"provider": "entra", "harness": "x"}, named)
	// There is no agw-token-google here.
	check(map[string]string{"provider": "google"}, exe, "--provider", "google")

	// The name loses to a provider in the default profile, so it would not
	// mean the same as the flag.
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(`{"profiles": {"default": {"provider": "google"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	check(map[string]string{"provider": "entra"}, exe, "--provider", "entra")
}
