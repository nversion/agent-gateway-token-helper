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
	"github.com/nversion/agent-gateway-token-helper/internal/jsonedit"
)

// codeDropIn is the file in managed-settings.d that this program owns.
const codeDropIn = "50-agw-token.json"

func codeUnsupported(system bool) error {
	if system && codeSystemDir() == "" {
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
	helper, err := command(o.withMarker(codeName), goos)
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

func planCode(o Options) ([]change.Change, error) {
	if o.System {
		return planCodeSystem(o, codeSystemDir())
	}
	return planCodeUser(o)
}

func planCodeSystem(o Options, dir string) ([]change.Change, error) {
	others, err := otherManagedSettings(dir)
	if err != nil {
		return nil, err
	}
	data, err := codeSettings(o, runtime.GOOS, !others)
	if err != nil {
		return nil, err
	}
	return []change.Change{&change.File{Path: filepath.Join(dir, "managed-settings.d", codeDropIn), Data: data, System: true}}, nil
}

// planCodeUser edits the user's settings.json and, for an MCP server,
// .claude.json.
func planCodeUser(o Options) ([]change.Change, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".claude")
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		dir, home = d, d
	}
	settings := &change.Edit{Path: filepath.Join(dir, "settings.json"), Unset: codeUnset}
	servers := &change.Edit{Path: filepath.Join(home, ".claude.json"), Private: true, Unset: mcpUnset}
	if o.Remove {
		return []change.Change{settings, servers}, nil
	}

	helper, err := command(o.withMarker(codeName), runtime.GOOS)
	if err != nil {
		return nil, err
	}
	settings.Set = func(old []byte) ([]byte, error) { return codeSet(o, helper, old) }
	shown, err := settings.Set(nil)
	if err != nil {
		return nil, err
	}
	settings.Shown = string(shown)
	if o.MCPURL == "" {
		return []change.Change{settings}, nil
	}
	servers.Set = func(old []byte) ([]byte, error) { return mcpSet(o, helper, old) }
	if shown, err = servers.Set(nil); err != nil {
		return nil, err
	}
	servers.Shown = string(shown)
	return []change.Change{settings, servers}, nil
}

func codeSet(o Options, helper string, data []byte) ([]byte, error) {
	data, err := jsonedit.Set(data, helper, "apiKeyHelper")
	if err == nil {
		data, err = jsonedit.Set(data, o.Gateway, "env", "ANTHROPIC_BASE_URL")
	}
	if err == nil {
		data, err = jsonedit.Set(data, strconv.Itoa(o.TTL*1000), "env", "CLAUDE_CODE_API_KEY_HELPER_TTL_MS")
	}
	return data, err
}

func codeUnset(data []byte) ([]byte, error) {
	helper, err := jsonedit.String(data, "apiKeyHelper")
	if err != nil || !isHelperCommand(helper) {
		return data, err
	}
	return deleteKeys(data, "apiKeyHelper", "env.ANTHROPIC_BASE_URL", "env.CLAUDE_CODE_API_KEY_HELPER_TTL_MS")
}

func mcpSet(o Options, helper string, data []byte) ([]byte, error) {
	_, exists, err := jsonedit.Get(data, "mcpServers", "gateway")
	if err != nil {
		return nil, err
	}
	if old, _ := jsonedit.String(data, "mcpServers", "gateway", "headersHelper"); exists && !isHelperCommand(old) {
		return nil, errors.New("there is an MCP server named gateway that does not use agw-token; rename or remove it first")
	}
	return jsonedit.Set(data, struct {
		Type    string `json:"type"`
		URL     string `json:"url"`
		Headers string `json:"headersHelper"`
	}{"http", o.MCPURL, helper + " --output headers"}, "mcpServers", "gateway")
}

func mcpUnset(data []byte) ([]byte, error) {
	helper, err := jsonedit.String(data, "mcpServers", "gateway", "headersHelper")
	if err != nil || !isHelperCommand(helper) {
		return data, err
	}
	return jsonedit.Delete(data, "mcpServers", "gateway")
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
