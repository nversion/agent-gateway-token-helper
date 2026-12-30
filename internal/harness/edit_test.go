package harness

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

const testHelper = "/opt/agw/bin/agw-token"

func testOptions() Options {
	return Options{
		Gateway: "https://agw.example.com", Helper: testHelper, TTL: 240, Timeout: 300,
		ProxyURL: "http://127.0.0.1:18484", ProxyKey: func() (string, error) { return "agw-local-TEST", nil },
		CopilotModel: "claude-sonnet",
	}
}

type edit = func([]byte) ([]byte, error)

// roundTrip checks that set is stable and keeps the rest of the file, and
// that unset gives the original back.
func roundTrip(t *testing.T, name, old string, set, unset edit) string {
	t.Helper()
	call := func(f edit, in []byte) []byte {
		t.Helper()
		out, err := f(in)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, in)
		}
		return out
	}
	done := call(set, []byte(old))
	if again := call(set, done); string(again) != string(done) {
		t.Errorf("%s: a second run changes\n%s\nto\n%s", name, done, again)
	}
	if back := call(unset, done); strings.TrimSpace(string(back)) != strings.TrimSpace(old) && (old != "" || strings.TrimSpace(string(back)) != "{}") {
		t.Errorf("%s: removal leaves\n%q\nof\n%q", name, back, old)
	}
	return string(done)
}

func TestJSONHarnesses(t *testing.T) {
	o := testOptions()
	code := func(old []byte) ([]byte, error) { return codeSet(o, testHelper, old) }
	mcp := func(old []byte) ([]byte, error) {
		o := o
		o.MCPURL = "https://agw.example.com/mcp"
		return mcpSet(o, testHelper, old)
	}
	desktop := func(old []byte) ([]byte, error) { return desktopSet(o, old) }
	admin := func(old []byte) ([]byte, error) { return antigravityAdminSet(o, testHelper, old) }

	for _, c := range []struct {
		name       string
		old        string
		set, unset edit
		want       []string
	}{
		{"code new", "", code, codeUnset, []string{`"apiKeyHelper": "/opt/agw/bin/agw-token"`, `"ANTHROPIC_BASE_URL": "https://agw.example.com"`}},
		{"code merge", "{\n  \"env\": {\n    \"FOO\": \"1\"\n  },\n  \"model\": \"opus\"\n}\n", code, codeUnset, []string{`"FOO": "1"`, `"model": "opus"`, `"240000"`}},
		{"mcp", "{\n  \"mcpServers\": {\n    \"mine\": {}\n  }\n}\n", mcp, mcpUnset, []string{`"mine": {}`, testHelper + ` --output headers"`}},
		{"desktop", "{\n  \"disableAutoUpdates\": true\n}\n", desktop, desktopUnset, []string{`"disableAutoUpdates": true`, `"inferenceCredentialHelper": "/opt/agw/bin/agw-token"`}},
		{"admin", "{\n  \"gateway\": {\n    \"models\": []\n  }\n}\n", admin, antigravityAdminUnset, []string{`"models": []`, `"enabled": true`}},
	} {
		got := roundTrip(t, c.name, c.old, c.set, c.unset)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: lacks %s:\n%s", c.name, w, got)
			}
		}
	}

	// Someone else's settings stay.
	for name, c := range map[string]struct {
		data  string
		unset edit
	}{
		"code":    {`{"apiKeyHelper": "/opt/other", "env": {"ANTHROPIC_BASE_URL": "https://x"}}`, codeUnset},
		"mcp":     {`{"mcpServers": {"gateway": {"url": "https://x"}}}`, mcpUnset},
		"desktop": {`{"inferenceProvider": "bedrock"}`, desktopUnset},
		"admin":   {`{"gateway": {"enabled": true, "apiKey": "x"}}`, antigravityAdminUnset},
	} {
		if got, err := c.unset([]byte(c.data)); err != nil || string(got) != c.data {
			t.Errorf("%s: %s, %v", name, got, err)
		}
	}
	if _, err := mcp([]byte(`{"mcpServers": {"gateway": {"url": "https://x"}}}`)); err == nil {
		t.Error("another MCP server named gateway was replaced")
	}
	if _, err := code([]byte("{\n// comment\n}")); err == nil {
		t.Error("a file with comments was accepted")
	}
}

func TestSharedFilesMatchGenerator(t *testing.T) {
	for name, args := range map[string][]string{"entra": nil, "custom": {"--profile", "work"}} {
		o := testOptions()
		o.Args = args
		if name == "entra" {
			o.Helper += "-entra"
			got, err := copilotSet(o, "REPLACE-WITH-agw-token-proxy-key", nil)
			if err != nil {
				t.Fatal(err)
			}
			compare(t, string(got), golden(t, name, "copilot", "linux", "chatLanguageModels.json"))
		} else {
			o.ProxyURL, o.GeminiModel = "http://127.0.0.1:19000", "gemini-4-hydrogen"
		}
		got, err := geminiSet(o, nil)
		if err != nil {
			t.Fatal(err)
		}
		compare(t, string(got), golden(t, name, "gemini", "linux", "settings.json"))
		if got, err = geminiEnvSet(o.markedProxyURL(geminiName), "REPLACE-WITH-agw-token-proxy-key", nil); err != nil {
			t.Fatal(err)
		}
		compare(t, string(got), golden(t, name, "gemini", "linux", ".env"))

		helper, err := command(o.withMarker(antigravityName), "linux")
		if err != nil {
			t.Fatal(err)
		}
		if got, err = antigravityAdminSet(o, helper, nil); err != nil {
			t.Fatal(err)
		}
		compare(t, string(got), golden(t, name, "antigravity", "linux", "admin_settings.json"))
		block, err := profileBlock(o, helper)
		if err != nil {
			t.Fatal(err)
		}
		compare(t, exports(block), exports(golden(t, name, "antigravity", "linux", "antigravity.sh")))

		// The Windows path is quoted differently in TOML.
		o.Helper = `C:\Program Files\Agent Gateway helper\` + filepath.Base(o.Helper) + ".exe"
		tables, err := codexTables(o)
		if err != nil {
			t.Fatal(err)
		}
		if got, err = codexSet(nil, tables); err != nil {
			t.Fatal(err)
		}
		compare(t, string(got), golden(t, name, "codex", "windows", "config.toml"))
	}
}

func compare(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func exports(s string) string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		if strings.HasPrefix(l, "export ") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func codexEdit(t *testing.T) edit {
	t.Helper()
	tables, err := codexTables(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	return func(old []byte) ([]byte, error) { return codexSet(old, tables) }
}

func TestCodex(t *testing.T) {
	set := codexEdit(t)
	for name, old := range map[string]string{
		"empty":      "",
		"keys":       "model = \"gpt\" # mine\n\n[mcp_servers.x]\ncommand = \"y\"\n",
		"no newline": "[a]\nb = 1",
		"crlf":       "model = \"gpt\"\r\n\r\n[a]\r\nb = 1\r\n",
		"decoys":     "notes = \"\"\"\n[model_providers.gateway]\nmodel_provider = \"x\"\n\"\"\"\nlist = [\n  \"]\", # ]\n  '[model_providers.gateway]',\n]\n",
		"other":      "[model_providers.mine]\nbase_url = \"https://x\"\n[model_providers.mine.auth]\ncommand = \"z\"\n",
		"profile":    "[profiles.p]\nmodel_provider = \"mine\"\n",
		"quoted":     "[\"a.b\".'c d']\n\"x y\".z = { a = \"}\", b = [1, 2] }\n[[arr]]\nk = 1979-05-27 07:32:00\n",
	} {
		got := roundTrip(t, name, old, set, codexUnset)
		if name == "crlf" && strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
			t.Errorf("mixed line endings: %q", got)
		}
	}

	// Replaced where it stands, also when Codex wrote after it.
	first, err := set(nil)
	if err != nil {
		t.Fatal(err)
	}
	moved := strings.Replace(string(first), testHelper, "/old/agw-token", 1) + "\n# mine\n[mcp_servers.x]\ncommand = \"y\"\n"
	got, err := set([]byte(moved))
	if err != nil || string(got) != string(first)+"\n# mine\n[mcp_servers.x]\ncommand = \"y\"\n" {
		t.Errorf("%v\n%s", err, got)
	}

	for name, bad := range map[string]string{
		"another provider": "model_provider = \"openai\"\n",
		"another gateway":  "[model_providers.gateway]\nbase_url = \"https://x\"\n",
		"inline":           "[model_providers]\ngateway = { base_url = \"https://x\" }\n",
		"dotted":           "model_providers.gateway.base_url = \"https://x\"\n",
		"whole":            "model_providers = {}\n",
		"broken string":    "a = \"b\n",
		"broken array":     "a = [1,\n",
		"no value":         "a\n",
	} {
		if got, err := set([]byte(bad)); err == nil {
			t.Errorf("%s was accepted:\n%s", name, got)
		}
	}
	mine := "model_provider = \"gateway\"\n[model_providers.gateway]\nbase_url = \"https://x\"\n"
	if got, err := codexUnset([]byte(mine)); err != nil || string(got) != mine {
		t.Errorf("removed someone else's gateway: %v\n%s", err, got)
	}
}

// Any mix of statements comes back unchanged after a removal.
func TestCodexRandom(t *testing.T) {
	set := codexEdit(t)
	top := []string{"a = 1\n", "b.c = 'x' # y\n", "# note\n", "\n", "s = '''\n[x]\n'''\n", "l = [\n 1, # ]\n]\n"}
	tables := []string{"[t%d]\nk = 1\n", "[t%d.sub]\n# in\nk = \"#\"\n\n", "\n[[t%d]]\n", "# head\n[model_providers.p%d]\nname = \"n\"\n"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		var b strings.Builder
		for _, i := range r.Perm(len(top))[:r.IntN(len(top))] {
			b.WriteString(top[i])
		}
		for i := range r.IntN(5) {
			fmt.Fprintf(&b, tables[r.IntN(len(tables))], i)
		}
		if roundTrip(t, "random", b.String(), set, codexUnset); t.Failed() {
			return
		}
	}
}

func TestProfile(t *testing.T) {
	block, err := profileBlock(testOptions(), "'/opt/my tools/agw-token' --x")
	if err != nil {
		t.Fatal(err)
	}
	set := func(old []byte) ([]byte, error) { return profileSet(old, block) }
	for _, old := range []string{"", "alias a=b\n", "alias a=b", "a\n\n\n"} {
		roundTrip(t, "profile", old, set, profileUnset)
	}
	old := "a\n" + strings.Replace(block, "agw.example.com", "old.example.com", 1) + "b\n"
	if got, err := set([]byte(old)); err != nil || string(got) != "a\n"+block+"b\n" {
		t.Errorf("%v\n%s", err, got)
	}
	for _, bad := range []string{blockStart + "\nexport X=1\nalias a=b\n", "a\n" + blockEnd + "\n"} {
		if _, err := set([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
		if _, err := profileUnset([]byte(bad)); err == nil {
			t.Errorf("removal accepted %q", bad)
		}
	}
}

func TestGeminiEnv(t *testing.T) {
	set := func(old []byte) ([]byte, error) { return geminiEnvSet("http://127.0.0.1:1", "agw-local-NEW", old) }
	for _, old := range []string{"", "FOO=1\n", "FOO=1", "# x\r\nFOO=1\r\n"} {
		roundTrip(t, "env", old, set, geminiEnvUnset)
	}
	got, err := set([]byte("export GEMINI_API_KEY=\"agw-local-OLD\"\nFOO=1\nGOOGLE_GEMINI_BASE_URL=http://old\nGEMINI_API_KEY=agw-local-2\n"))
	if want := "GEMINI_API_KEY=agw-local-NEW\nFOO=1\nGOOGLE_GEMINI_BASE_URL=http://127.0.0.1:1\n"; err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	theirs := "GEMINI_API_KEY=AIzaSomething\nGOOGLE_GEMINI_BASE_URL=https://x\n"
	if _, err := set([]byte(theirs)); err == nil {
		t.Error("the user's own key was replaced")
	}
	if got, err := geminiEnvUnset([]byte(theirs)); err != nil || string(got) != theirs {
		t.Errorf("%v\n%s", err, got)
	}
}

func TestCopilotGroups(t *testing.T) {
	set := func(old []byte) ([]byte, error) { return copilotSet(testOptions(), "agw-local-TEST", old) }
	unset := planEdit(t, planCopilot, true)[0].Unset
	old := "[\n  {\n    \"name\": \"Mine\",\n    \"vendor\": \"ollama\"\n  }\n]\n"
	if got := roundTrip(t, "copilot", old, set, unset); !strings.Contains(got, `"Mine"`) || !strings.Contains(got, `"Agent Gateway"`) {
		t.Error(got)
	}
	if copilotAPI("gpt-5") != "chat-completions" || copilotAPI("claude-sonnet") != "messages" {
		t.Error("wrong API type")
	}
}

func planEdit(t *testing.T, plan func(Options) ([]change.Change, error), remove bool) []*change.Edit {
	t.Helper()
	o := testOptions()
	o.Remove = remove
	cs, err := plan(o)
	if err != nil {
		t.Fatal(err)
	}
	var out []*change.Edit
	for _, c := range cs {
		out = append(out, c.(*change.Edit))
	}
	return out
}

// testHome points everything a per-user harness writes at a new folder.
func testHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, home)
	}
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	for _, k := range []string{"XDG_CONFIG_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "ZDOTDIR"} {
		t.Setenv(k, "")
	}
	t.Setenv("SHELL", "/bin/zsh")
	return home
}

// Applies and removes the harnesses for one user, in an empty home folder.
func TestUserFiles(t *testing.T) {
	home := testHome(t)
	o := testOptions()
	o.MCPURL = "https://agw.example.com/mcp"
	private := []string{".claude.json", ".env", "chatLanguageModels.json"}
	for _, h := range All {
		if h.Name == "proxy" || h.Name == "claude-desktop" || (h.Name == "antigravity" && runtime.GOOS == "windows") {
			continue
		}
		t.Run(h.Name, func(t *testing.T) {
			changes, err := h.Plan(o)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range changes {
				if !strings.HasPrefix(c.Target(), home) {
					t.Fatalf("%s is outside the home folder", c.Target())
				}
				if strings.Contains(c.Preview(), "agw-local-") {
					t.Error("the preview shows the key")
				}
				if why, err := c.Diff(); err != nil || !strings.Contains(why, "missing") {
					t.Errorf("before: %q, %v", why, err)
				}
				if err := c.Apply(); err != nil {
					t.Fatal(err)
				}
				if why, err := c.Diff(); err != nil || why != "" {
					t.Errorf("after: %q, %v", why, err)
				}
				fi, err := os.Stat(c.Target())
				if err != nil {
					t.Fatal(err)
				}
				if runtime.GOOS != "windows" && slices.Contains(private, filepath.Base(c.Target())) && fi.Mode().Perm() != 0o600 {
					t.Errorf("%s has mode %o", c.Target(), fi.Mode().Perm())
				}
			}
			removals, err := h.Plan(Options{Remove: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range removals {
				if err := c.Remove(); err != nil {
					t.Fatal(err)
				}
				if ok, err := c.Installed(); ok || err != nil {
					t.Errorf("%s: still installed, %v", c.Target(), err)
				}
			}
		})
	}
	var left []string
	_ = filepath.WalkDir(home, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			left = append(left, filepath.Base(p))
		}
		return nil
	})
	// The usage statistics setting is the user's to turn on again.
	want := []string{"settings.json"}
	if runtime.GOOS != "windows" {
		want = []string{"settings.json", ".zshrc"}
	}
	slices.Sort(left)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left behind: %q, want %q", left, want)
	}
}

// oldFiles are what setup wrote before it added the marker, by harness.
var oldFiles = map[string]map[string]string{
	codeName: {
		".claude/settings.json": `{"apiKeyHelper": "/opt/agw/bin/agw-token --profile work", "env": {"ANTHROPIC_BASE_URL": "https://agw.example.com", "CLAUDE_CODE_API_KEY_HELPER_TTL_MS": "240000"}}`,
		".claude.json":          `{"mcpServers": {"gateway": {"type": "http", "url": "https://agw.example.com/mcp", "headersHelper": "/opt/agw/bin/agw-token --profile work --output headers"}}}`,
	},
	codexName: {
		".codex/config.toml": "model_provider = \"gateway\"\n\n[model_providers.gateway]\nname = \"Agent Gateway\"\nbase_url = \"https://agw.example.com/v1\"\nwire_api = \"responses\"\n\n" +
			"[model_providers.gateway.auth]\ncommand = \"/opt/agw/bin/agw-token\"\ntimeout_ms = 300000\nrefresh_interval_ms = 240000\n",
	},
	antigravityName: {
		".zshrc": blockStart + "\nexport " + antigravityURL + "=https://agw.example.com\nexport " + antigravityHelper + "=/opt/agw/bin/agw-token\n" + blockEnd + "\n",
	},
	geminiName: {
		".gemini/settings.json": `{"security": {"auth": {"selectedType": "gemini-api-key"}}, "privacy": {"usageStatisticsEnabled": false}}`,
		".gemini/.env":          geminiComment + "\nGOOGLE_GEMINI_BASE_URL=http://127.0.0.1:18484\nGEMINI_API_KEY=agw-local-TEST\n",
	},
}

// A file from before the marker is updated in place, and is still ours to
// remove without having been updated.
func TestUpgradeAddsMarker(t *testing.T) {
	o := testOptions()
	o.Args = []string{"--profile", "work"}
	o.MCPURL = "https://agw.example.com/mcp"
	for _, h := range All {
		files := oldFiles[h.Name]
		if files == nil || (h.Name == antigravityName && runtime.GOOS == "windows") {
			continue
		}
		plan := func(t *testing.T, remove bool) []change.Change {
			t.Helper()
			home := testHome(t)
			for name, data := range files {
				p := filepath.Join(home, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			po := o
			if remove {
				po = Options{Remove: true}
			}
			changes, err := h.Plan(po)
			if err != nil {
				t.Fatal(err)
			}
			return changes
		}
		t.Run(h.Name+" update", func(t *testing.T) {
			marker := "harness " + h.Name
			switch h.Name {
			case codexName:
				marker = `args = ["--profile", "work", "--harness", "codex"]`
			case geminiName:
				marker = "/.agw/harness/gemini-cli"
			}
			for _, c := range plan(t, false) {
				if err := c.Apply(); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(c.Target())
				if err != nil {
					t.Fatal(err)
				}
				got := string(data)
				if h.Name == geminiName && strings.HasSuffix(c.Target(), "settings.json") {
					continue
				}
				if strings.Count(got, marker) != 1 || strings.Count(got, "https://agw.example.com")+strings.Count(got, "GOOGLE_GEMINI_BASE_URL") != 1 {
					t.Errorf("%s: want one entry with %q:\n%s", c.Target(), marker, got)
				}
			}
		})
		t.Run(h.Name+" remove", func(t *testing.T) {
			for _, c := range plan(t, true) {
				if err := c.Remove(); err != nil {
					t.Fatal(err)
				}
				if ok, err := c.Installed(); ok || err != nil {
					t.Errorf("%s: still installed, %v", c.Target(), err)
				}
				data, err := os.ReadFile(c.Target())
				if err == nil && (strings.Contains(string(data), "agw-token") || strings.Contains(string(data), "agw-local-")) {
					t.Errorf("%s: left behind:\n%s", c.Target(), data)
				}
			}
		})
	}

	// Claude Desktop's file and the machine-wide Antigravity file.
	old, err := desktopSet(o, []byte(`{"inferenceCredentialHelper": "/opt/agw/bin/agw-token", "inferenceProvider": "gateway"}`))
	if err != nil || strings.Count(string(old), "claude-desktop") != 1 {
		t.Errorf("desktop: %v\n%s", err, old)
	}
	for name, c := range map[string]struct {
		data  string
		unset edit
	}{
		"desktop": {`{"inferenceProvider": "gateway", "inferenceCredentialHelper": "/opt/agw/bin/agw-token"}`, desktopUnset},
		"admin":   {`{"gateway": {"enabled": true, "url": "https://x", "apiKeyHelper": "/opt/agw/bin/agw-token"}}`, antigravityAdminUnset},
	} {
		if got, err := c.unset([]byte(c.data)); err != nil || strings.Contains(string(got), "agw-token") {
			t.Errorf("%s: %s, %v", name, got, err)
		}
	}
}

func TestWithMarkerCopies(t *testing.T) {
	o := Options{Args: append(make([]string, 0, 8), "--profile", "work")}
	a, b := o.withMarker("a"), o.withMarker("b")
	if len(o.Args) != 2 || a.Args[3] != "a" || b.Args[3] != "b" {
		t.Errorf("shared arguments: %q %q %q", o.Args, a.Args, b.Args)
	}
}
