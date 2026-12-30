//go:build integration

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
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
	if code != 0 || !strings.Contains(out, "50-agw-token.json") || !strings.Contains(out, "agw-token-entra") {
		t.Errorf("--dry-run: exit %d\n%s", code, out)
	}
	// This gateway is not configured on any real machine.
	if code, out := setup("--check"); code != 1 || !strings.Contains(out, "claude-code: differs: ") {
		t.Errorf("--check: exit %d\n%s", code, out)
	}
}
