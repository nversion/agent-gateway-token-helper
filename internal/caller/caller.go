// Package caller works out a display name for the program that needs a token,
// so the sign-in page can say which one asked. The name is a hint for the
// user: any local process can fake it, so nothing may depend on it except the
// text of pages and log lines.
//
// Reading the environment and the process tree costs time that a cached token
// does not need, so call this package only when a sign-in is about to start.
package caller

import (
	"strings"
	"unicode"
)

// maxName is the longest name shown, in runes.
const maxName = 60

// Harness ids, the same as the names "agw-token setup" uses.
const (
	claudeCode    = "claude-code"
	claudeDesktop = "claude-desktop"
	codex         = "codex"
	copilot       = "copilot"
	geminiCLI     = "gemini-cli"
	antigravity   = "antigravity"
)

var displayNames = map[string]string{
	claudeCode:    "Claude Code",
	claudeDesktop: "Claude Desktop",
	codex:         "Codex",
	copilot:       "GitHub Copilot",
	geminiCLI:     "Gemini CLI",
	antigravity:   "Antigravity",
}

// Display returns the name to show for a marker: the display name of a known
// id, otherwise the cleaned marker, or "" if nothing usable is left.
func Display(marker string) string {
	name := clean(marker)
	if known := displayNames[strings.ToLower(name)]; known != "" {
		return known
	}
	return name
}

// clean makes free text safe to show on one line.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		// Bidi controls could reorder the text around the name.
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxName {
		s = strings.TrimSpace(string(r[:maxName]))
	}
	return s
}

// userAgents maps a lower-case part of a User-Agent header to an id; the
// first match wins. Only Gemini CLI's is verified (0.73.0 on macOS, which
// sends "CloudCodeVSCode/0.73.0 (...; proxy_client=geminicli)" from a VS Code
// terminal, so the start of the header is no guide); the others are guesses.
var userAgents = []struct{ part, id string }{
	{"claude-cli", claudeCode},
	{"codex", codex},
	{"geminicli", geminiCLI},
	{"copilot", copilot},
	{"antigravity", antigravity},
}

// FromUserAgent returns the display name for a User-Agent header, or "".
func FromUserAgent(ua string) string {
	ua = strings.ToLower(ua)
	for _, u := range userAgents {
		if strings.Contains(ua, u.part) {
			return displayNames[u.id]
		}
	}
	return ""
}

// FromEnv returns the display name for the harness whose environment this
// process inherited, or "".
//
// Claude Code 2.1.358 on macOS sets both of its variables for its shell tool;
// whether its credential helpers get them, and Gemini CLI's variable, are
// unverified.
func FromEnv(getenv func(string) string) string {
	switch {
	case getenv("CLAUDECODE") == "1", strings.HasPrefix(getenv("AI_AGENT"), claudeCode):
		return displayNames[claudeCode]
	case getenv("GEMINI_CLI") == "1":
		return displayNames[geminiCLI]
	}
	return ""
}

// Process is one ancestor of this process.
type Process struct {
	// Path is the executable's full path where the OS gives it, otherwise
	// its name.
	Path string
	// Args is the command line, when the OS gives it cheaply; may be nil.
	Args []string
}

// FromProcesses returns the display name of the nearest ancestor that is a
// known harness, or "". procs is ordered parent first.
func FromProcesses(procs []Process) string {
	for _, p := range procs {
		if id := processID(p); id != "" {
			return displayNames[id]
		}
	}
	return ""
}

func processID(p Process) string {
	path := normalize(p.Path)
	switch base(path) {
	case "node", "node.exe", "bun", "deno":
		// The harness is the script, the first argument that is no option.
		for i, arg := range p.Args {
			if i > 0 && !strings.HasPrefix(arg, "-") {
				return pathID(base(normalize(arg)))
			}
		}
		return ""
	}
	return pathID(path)
}

// pathID matches a normalized executable path. Only Claude Code's paths on
// macOS were observed; the other rules are unverified.
func pathID(path string) string {
	name := base(path)
	isCode := strings.Contains(path, claudeCode)
	switch {
	// Claude Desktop keeps its own copy of Claude Code in
	// "Claude/claude-code/<version>/<id>/claude.app/", which is not the
	// desktop app itself.
	case strings.Contains(path, "claude.app/") && !isCode:
		return claudeDesktop
	case isCode, name == "claude", name == "claude.exe", strings.Contains(path, "/claude/versions/"):
		return claudeCode
	case name == "codex", name == "codex.exe":
		return codex
	case name == "agy", name == "agy.exe", strings.Contains(path, "antigravity"):
		return antigravity
	case name == "gemini":
		return geminiCLI
	}
	return ""
}

// normalize lower-cases a path and makes Windows separators slashes.
func normalize(path string) string {
	return strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
}

func base(path string) string {
	return path[strings.LastIndexByte(path, '/')+1:]
}

// walk returns up to limit ancestors starting at pid. read returns a process
// and its parent's pid, and false when it cannot be read.
func walk(pid, limit int, read func(pid int) (p Process, ppid int, ok bool)) []Process {
	var procs []Process
	seen := map[int]bool{}
	for len(procs) < limit && pid > 1 && !seen[pid] {
		seen[pid] = true
		p, ppid, ok := read(pid)
		if !ok {
			break
		}
		procs = append(procs, p)
		pid = ppid
	}
	return procs
}
