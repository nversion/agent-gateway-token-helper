package caller

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestDisplay(t *testing.T) {
	for _, tt := range []struct{ marker, want string }{
		{"claude-code", "Claude Code"},
		{" Claude-CODE ", "Claude Code"},
		{"claude-desktop", "Claude Desktop"},
		{"codex", "Codex"},
		{"copilot", "GitHub Copilot"},
		{"gemini-cli", "Gemini CLI"},
		{"antigravity", "Antigravity"},
		{"Our build bot", "Our build bot"},
		{"  a \t\n b  ", "a b"},
		{"a\x00\x1b[31mb \x07 c", "a[31mb c"},
		{"a\u202eb", "ab"},
		{"a\xffb", "ab"},
		{"<b>x</b>", "<b>x</b>"}, // escaping is the page's job
		{strings.Repeat("æ", 70), strings.Repeat("æ", 60)},
		{strings.Repeat("a", 59) + " b", strings.Repeat("a", 59)},
		{"", ""},
		{" \x00 ", ""},
	} {
		if got := Display(tt.marker); got != tt.want {
			t.Errorf("Display(%q) = %q, want %q", tt.marker, got, tt.want)
		}
	}
}

func TestFromUserAgent(t *testing.T) {
	for _, tt := range []struct{ ua, want string }{
		{"claude-cli/2.1.358 (external, cli)", "Claude Code"},
		{"codex_cli_rs/1.0", "Codex"},
		{"CloudCodeVSCode/0.73.0 (aidev_client; os_type=macOS; host_path=VSCode/unknown; proxy_client=geminicli)", "Gemini CLI"},
		{"GitHubCopilotChat/1.0", "GitHub Copilot"},
		{"Antigravity/1.6.5", "Antigravity"},
		{"curl/8.7.1", ""},
		{"", ""},
	} {
		if got := FromUserAgent(tt.ua); got != tt.want {
			t.Errorf("FromUserAgent(%q) = %q, want %q", tt.ua, got, tt.want)
		}
	}
}

func TestFromEnv(t *testing.T) {
	for _, tt := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"CLAUDECODE": "1"}, "Claude Code"},
		{map[string]string{"CLAUDECODE": "0"}, ""},
		{map[string]string{"AI_AGENT": "claude-code_2.1.358_agent"}, "Claude Code"},
		{map[string]string{"AI_AGENT": "other"}, ""},
		{map[string]string{"GEMINI_CLI": "1"}, "Gemini CLI"},
		{nil, ""},
	} {
		if got := FromEnv(func(k string) string { return tt.env[k] }); got != tt.want {
			t.Errorf("FromEnv(%v) = %q, want %q", tt.env, got, tt.want)
		}
	}
}

func TestFromProcesses(t *testing.T) {
	path := func(paths ...string) (procs []Process) {
		for _, p := range paths {
			procs = append(procs, Process{Path: p})
		}
		return procs
	}
	const vsCode = "/Applications/Visual Studio Code.app/Contents/MacOS/Code"
	for _, tt := range []struct {
		name  string
		procs []Process
		want  string
	}{
		{"none", nil, ""},
		{"unmatched", path("/bin/zsh", vsCode), ""},
		{"Claude Code in VS Code", path("/bin/zsh",
			"/Users/a/.vscode/extensions/anthropic.claude-code-2.1.358-darwin-arm64/resources/native-binary/claude",
			"/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper (Plugin).app/Contents/MacOS/Code Helper (Plugin)",
			vsCode), "Claude Code"},
		{"nearest wins", path("/usr/local/bin/codex", "/usr/local/bin/claude"), "Codex"},
		{"claude", path("/usr/local/bin/claude"), "Claude Code"},
		{"installed version", path("/Users/a/.local/share/claude/versions/2.1.358"), "Claude Code"},
		{"Claude.app", path("/Applications/Claude.app/Contents/MacOS/Claude"), "Claude Desktop"},
		{"Claude Code bundled with Claude.app", path(
			"/Users/a/Library/Application Support/Claude/claude-code/2.1.358/2e91/claude.app/Contents/MacOS/claude",
			"/Applications/Claude.app/Contents/MacOS/Claude"), "Claude Code"},
		{"Windows name", path("cmd.exe", "Claude.exe"), "Claude Code"},
		{"Windows path", path(`C:\Tools\codex.exe`), "Codex"},
		{"agy", path("/usr/local/bin/agy"), "Antigravity"},
		{"Antigravity.app", path("/Applications/Antigravity.app/Contents/MacOS/Electron"), "Antigravity"},
		{"node script", []Process{{Path: "/usr/bin/node", Args: []string{"node", "--no-warnings", "/usr/local/bin/gemini", "codex"}}}, "Gemini CLI"},
		{"node without a script", []Process{{Path: "node.exe", Args: []string{"claude", "-v"}}}, ""},
		{"node without arguments", path("node"), ""},
		{"other script", []Process{{Path: "/usr/bin/node", Args: []string{"node", "/srv/codex/server.js"}}}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := FromProcesses(tt.procs); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWalk(t *testing.T) {
	parents := map[int]int{10: 9, 9: 8, 8: 9, 5: 4, 7: 1}
	read := func(pid int) (Process, int, bool) {
		ppid, ok := parents[pid]
		return Process{}, ppid, ok
	}
	for _, tt := range []struct{ pid, limit, want int }{
		{10, 8, 3}, // 8 points back at 9
		{10, 2, 2},
		{5, 8, 1}, // 4 cannot be read
		{7, 8, 1}, // stops at 1
		{0, 8, 0},
	} {
		if got := len(walk(tt.pid, tt.limit, read)); got != tt.want {
			t.Errorf("walk(%d, %d) returned %d processes, want %d", tt.pid, tt.limit, got, tt.want)
		}
	}
}

func TestAncestors(t *testing.T) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("no reader for " + runtime.GOOS)
	}
	if os.Getppid() <= 1 {
		t.Skip("started by process 1, as in a container, which is not looked at")
	}
	procs := Ancestors(8)
	if len(procs) == 0 || len(procs) > 8 {
		t.Fatalf("got %d ancestors", len(procs))
	}
	if procs[0].Path == "" {
		t.Error("the parent has no path")
	}
}
