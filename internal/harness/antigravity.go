package harness

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/jsonedit"
)

const (
	antigravityURL    = "AGY_LLM_GATEWAY_URL"
	antigravityHelper = "AGY_LLM_GATEWAY_API_KEY_HELPER"

	blockStart = "# >>> agw-token setup antigravity >>>"
	blockEnd   = "# <<< agw-token setup antigravity <<<"
)

func antigravityAdminSet(o Options, helper string, data []byte) ([]byte, error) {
	data, err := jsonedit.Set(data, true, "gateway", "enabled")
	if err == nil {
		data, err = jsonedit.Set(data, o.Gateway, "gateway", "url")
	}
	if err == nil {
		data, err = jsonedit.Set(data, helper, "gateway", "apiKeyHelper")
	}
	return data, err
}

func antigravityAdminUnset(data []byte) ([]byte, error) {
	helper, err := jsonedit.String(data, "gateway", "apiKeyHelper")
	if err != nil || !isHelperCommand(helper) {
		return data, err
	}
	return deleteKeys(data, "gateway.enabled", "gateway.url", "gateway.apiKeyHelper")
}

func profileBlock(o Options, helper string) (string, error) {
	lines := []string{blockStart}
	for _, v := range [][2]string{{antigravityURL, o.Gateway}, {antigravityHelper, helper}} {
		// A shell reads this file, whatever the system.
		q, err := shellWord(v[1], "unix")
		if err != nil {
			return "", err
		}
		lines = append(lines, "export "+v[0]+"="+q)
	}
	return strings.Join(append(lines, blockEnd), "\n") + "\n", nil
}

// findBlock returns where the block is in a shell profile, with its last line
// break, or -1.
func findBlock(text string) (start, end int, err error) {
	start = strings.Index("\n"+text, "\n"+blockStart+"\n")
	if start < 0 {
		if strings.Contains(text, blockEnd) {
			return 0, 0, errors.New("the agw-token block has lost its first line; delete the rest of it")
		}
		return -1, -1, nil
	}
	i := strings.Index(text[start:], "\n"+blockEnd)
	if i < 0 {
		return 0, 0, errors.New("the agw-token block has lost its last line; delete the rest of it")
	}
	end = start + i + 1 + len(blockEnd)
	if strings.HasPrefix(text[end:], "\n") {
		end++
	}
	return start, end, nil
}

func profileSet(old []byte, block string) ([]byte, error) {
	text := string(old)
	start, end, err := findBlock(text)
	if err != nil {
		return nil, err
	}
	if start >= 0 {
		return []byte(text[:start] + block + text[end:]), nil
	}
	if text != "" {
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += "\n"
	}
	return []byte(text + block), nil
}

func profileUnset(old []byte) ([]byte, error) {
	text := string(old)
	start, end, err := findBlock(text)
	if err != nil || start < 0 {
		return old, err
	}
	// With the blank line that Set put before it.
	if strings.HasSuffix(text[:start], "\n\n") {
		start--
	}
	return []byte(text[:start] + text[end:]), nil
}

func antigravityNotes(o Options) []string {
	var out []string
	switch {
	case runtime.GOOS == "windows":
		out = append(out, "programs that are already open need a restart to see the variables")
	case o.System:
		out = append(out, "the Antigravity desktop app does not run a key helper, so it stops working on this machine")
	default:
		out = append(out, "open a new terminal; an app started from the Dock or a launcher does not see these variables")
	}
	if o.System {
		return out
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return out
	}
	path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var s map[string]any
	if json.Unmarshal(data, &s) == nil && s["modelProvider"] != nil {
		out = append(out, "remove modelProvider from "+path+"; with it, Antigravity ignores the gateway")
	}
	return out
}
