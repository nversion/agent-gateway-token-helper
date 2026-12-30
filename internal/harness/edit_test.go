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
		if got, err = geminiEnvSet(o.ProxyURL, "REPLACE-WITH-agw-token-proxy-key", nil); err != nil {
			t.Fatal(err)
		}
		compare(t, string(got), golden(t, name, "gemini", "linux", ".env"))

		helper, err := command(o, "linux")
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
