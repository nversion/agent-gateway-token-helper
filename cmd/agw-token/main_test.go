package main

import (
	"testing"

	"github.com/nversion/agent-gateway-token-helper/internal/config"
)

func TestCallerName(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	for _, tt := range []struct {
		harness, want string
		detected      bool
	}{
		{"codex", "Codex", false},
		{"Our bot", "Our bot", false},
		{"", "Claude Code", true},
		{" \x00", "Claude Code", true},
	} {
		name, detected := callerName(&config.Config{Harness: tt.harness})
		if name != tt.want || detected != tt.detected {
			t.Errorf("harness %q: got %q, %v, want %q, %v", tt.harness, name, detected, tt.want, tt.detected)
		}
	}
}

// setup decides each harness's marker itself.
func TestSetupHasNoHarnessFlag(t *testing.T) {
	if code, _, _ := runSetup(t, nil, "codex", "--dry-run", "--harness", "x"); code != 2 {
		t.Errorf("exit status %d, want 2", code)
	}
}
