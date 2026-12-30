package harness

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
	"github.com/nversion/agent-gateway-token-helper/internal/jsonedit"
	"github.com/nversion/agent-gateway-token-helper/internal/proxy"
)

const geminiComment = "# Gemini CLI through the local agw-token proxy"

// envLine matches the two lines of .env this program writes.
var envLine = regexp.MustCompile(`^\s*(?:export\s+)?(GOOGLE_GEMINI_BASE_URL|GEMINI_API_KEY)\s*=\s*(.*?)\s*$`)

func planGemini(o Options) ([]change.Change, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".gemini")
	env := &change.Edit{Path: filepath.Join(dir, ".env"), Private: true, Unset: geminiEnvUnset}
	settings := &change.Edit{Path: filepath.Join(dir, "settings.json"), Unset: geminiUnset}
	if o.Remove {
		// API-key authentication is only ours to remove with our key, so
		// look at that first and delete it last.
		data, err := os.ReadFile(env.Path)
		if err != nil || !hasLocalKey(string(data)) {
			return []change.Change{env}, nil
		}
		return []change.Change{settings, env}, nil
	}

	settings.Set = func(old []byte) ([]byte, error) { return geminiSet(o, old) }
	env.Set = func(old []byte) ([]byte, error) {
		key, err := o.key()
		if err != nil {
			return nil, err
		}
		return geminiEnvSet(o.markedProxyURL(geminiName), key, old)
	}
	shown, err := settings.Set(nil)
	if err != nil {
		return nil, err
	}
	settings.Shown = string(shown)
	if shown, err = geminiEnvSet(o.markedProxyURL(geminiName), hiddenKey, nil); err != nil {
		return nil, err
	}
	env.Shown = string(shown)
	return []change.Change{settings, env}, nil
}

func geminiSet(o Options, data []byte) ([]byte, error) {
	data, err := jsonedit.Set(data, "gemini-api-key", "security", "auth", "selectedType")
	if err == nil && o.GeminiModel != "" {
		data, err = jsonedit.Set(data, o.GeminiModel, "model", "name")
	}
	if err == nil {
		// These go straight to Google, not through the gateway.
		data, err = jsonedit.Set(data, false, "privacy", "usageStatisticsEnabled")
	}
	return data, err
}

// geminiUnset leaves the model and the usage statistics as they are: the
// user may have chosen both.
func geminiUnset(data []byte) ([]byte, error) {
	t, err := jsonedit.String(data, "security", "auth", "selectedType")
	if err != nil || t != "gemini-api-key" {
		return data, err
	}
	return jsonedit.Delete(data, "security", "auth", "selectedType")
}

// envValue strips the quotes a .env value may have.
func envValue(v string) string { return strings.Trim(v, `"'`) }

func hasLocalKey(text string) bool {
	found := false
	for l := range strings.SplitSeq(text, "\n") {
		if m := envLine.FindStringSubmatch(l); m != nil && m[1] == "GEMINI_API_KEY" {
			// The last one counts.
			found = strings.HasPrefix(envValue(m[2]), proxy.KeyPrefix)
		}
	}
	return found
}

func geminiEnvSet(url, key string, old []byte) ([]byte, error) {
	text, crlf := unixLines(old)
	want := map[string]string{"GOOGLE_GEMINI_BASE_URL": url, "GEMINI_API_KEY": key}
	done := map[string]bool{}
	var out []string
	for l := range strings.SplitSeq(text, "\n") {
		m := envLine.FindStringSubmatch(l)
		if m == nil {
			out = append(out, l)
			continue
		}
		name, value := m[1], envValue(m[2])
		if name == "GEMINI_API_KEY" && value != "" && !strings.HasPrefix(value, proxy.KeyPrefix) {
			return nil, errors.New("there is another GEMINI_API_KEY in the file; keep it somewhere else and remove the line first")
		}
		if !done[name] {
			done[name] = true
			out = append(out, name+"="+want[name])
		}
	}
	text = strings.Join(out, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if len(done) == 0 {
		text += geminiComment + "\n"
	}
	for _, name := range []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"} {
		if !done[name] {
			text += name + "=" + want[name] + "\n"
		}
	}
	return fromUnix(text, crlf), nil
}

func geminiEnvUnset(old []byte) ([]byte, error) {
	text, crlf := unixLines(old)
	if !hasLocalKey(text) {
		return old, nil
	}
	var out []string
	for l := range strings.SplitSeq(text, "\n") {
		if !envLine.MatchString(l) && l != geminiComment {
			out = append(out, l)
		}
	}
	return fromUnix(strings.Join(out, "\n"), crlf), nil
}

func geminiNotes(o Options) []string {
	return append(proxyNotes(o), "Gemini CLI reads its .env only in folders you trust; run gemini there once and accept")
}
