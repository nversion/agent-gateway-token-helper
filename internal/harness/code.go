package harness

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

// codeDropIn is the file in managed-settings.d that this program owns.
const codeDropIn = "50-agw-token.json"

func codeUnsupported(system bool) error {
	if !system {
		return errors.New("agw-token setup cannot configure claude-code for one user yet; use --system, or see " + Site)
	}
	if codeSystemDir() == "" {
		return errors.New("no machine-wide Claude Code settings on this system")
	}
	return nil
}

// codeSystemDir is where Claude Code reads machine-wide settings.
func codeSystemDir() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/ClaudeCode"
	case "linux":
		return "/etc/claude-code"
	case "windows":
		// The documented path, not %ProgramFiles%, which a 32-bit or
		// relocated process may see differently from Claude Code.
		return `C:\Program Files\ClaudeCode`
	}
	return ""
}

// codeSettings renders Claude Code settings. merge asks Claude Code to keep
// applying the policy Claude Desktop passes to the copy it runs.
func codeSettings(o Options, goos string, merge bool) ([]byte, error) {
	helper, err := command(o, goos)
	if err != nil {
		return nil, err
	}
	type env struct {
		BaseURL string `json:"ANTHROPIC_BASE_URL"`
		TTL     string `json:"CLAUDE_CODE_API_KEY_HELPER_TTL_MS"`
	}
	s := struct {
		Helper string `json:"apiKeyHelper"`
		Env    env    `json:"env"`
		Parent string `json:"parentSettingsBehavior,omitempty"`
	}{Helper: helper, Env: env{o.Gateway, strconv.Itoa(o.TTL * 1000)}}
	if merge {
		s.Parent = "merge"
	}
	return marshal(s, "  ")
}

func planCode(o Options) (change.Change, error) {
	return planCodeIn(o, codeSystemDir())
}

func planCodeIn(o Options, dir string) (change.Change, error) {
	others, err := otherManagedSettings(dir)
	if err != nil {
		return nil, err
	}
	data, err := codeSettings(o, runtime.GOOS, !others)
	if err != nil {
		return nil, err
	}
	return &change.File{Path: filepath.Join(dir, "managed-settings.d", codeDropIn), Data: data, System: true}, nil
}

// otherManagedSettings reports whether an administrator has managed settings
// files of their own. Then parentSettingsBehavior is theirs to decide: before
// the first such file, Claude Code applied the policy from Claude Desktop, and
// ours must not end that.
func otherManagedSettings(dir string) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir, "managed-settings.json")); err == nil {
		return true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "managed-settings.d"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	for _, e := range entries {
		n := e.Name()
		if n != codeDropIn && strings.HasSuffix(n, ".json") && !strings.HasPrefix(n, ".") {
			return true, nil
		}
	}
	return false, nil
}
