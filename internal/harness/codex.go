package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

var (
	codexTable = []string{"model_providers", "gateway"}
	codexAuth  = []string{"model_providers", "gateway", "auth"}
)

func codexUnsupported(system bool) error {
	if system && codexSystemDir() == "" {
		return errors.New("no machine-wide Codex settings on this system")
	}
	return nil
}

// planCodex edits config.toml in place. Codex writes to this file too and
// adds tables at its end, so there are no marker comments: the provider key
// and the two tables are recognized by name.
func planCodex(o Options) ([]change.Change, error) {
	dir := codexSystemDir()
	if !o.System {
		if dir = os.Getenv("CODEX_HOME"); dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			dir = filepath.Join(home, ".codex")
		}
	}
	e := &change.Edit{Path: filepath.Join(dir, "config.toml"), System: o.System, Unset: codexUnset}
	if !o.Remove {
		tables, err := codexTables(o)
		if err != nil {
			return nil, err
		}
		e.Set = func(old []byte) ([]byte, error) { return codexSet(old, tables) }
		shown, err := e.Set(nil)
		if err != nil {
			return nil, err
		}
		e.Shown = string(shown)
	}
	return []change.Change{e}, nil
}

// codexTables renders the two tables.
func codexTables(o Options) ([2]string, error) {
	var bad error
	str := func(s string) string {
		q, err := tomlString(s)
		if err != nil {
			bad = err
		}
		return q
	}
	provider := "[model_providers.gateway]\n" +
		"name = \"Agent Gateway\"\n" +
		"base_url = " + str(o.Gateway+"/v1") + "\n" +
		"wire_api = \"responses\"\n"
	auth := "[model_providers.gateway.auth]\ncommand = " + str(o.Helper) + "\n"
	if len(o.Args) > 0 {
		var args []string
		for _, a := range o.Args {
			args = append(args, str(a))
		}
		auth += "args = [" + strings.Join(args, ", ") + "]\n"
	}
	auth += fmt.Sprintf("timeout_ms = %d\nrefresh_interval_ms = %d\n", o.Timeout*1000, o.TTL*1000)
	return [2]string{provider, auth}, bad
}

// codexFile is what is in a config.toml that concerns the gateway provider.
type codexFile struct {
	// selected is the model_provider statement, or nil.
	selected *statement
	// tables are where the two tables are: from the header to the last key.
	// An end of 0 means there is no such table.
	tables [2]struct{ start, end int }
	helper string
}

func scanCodex(text string) (codexFile, error) {
	var f codexFile
	statements, err := scanTOML(text)
	if err != nil {
		return f, err
	}
	for _, s := range statements {
		for i, t := range [][]string{codexTable, codexAuth} {
			if slices.Equal(s.table, t) {
				if s.header {
					if f.tables[i].end > 0 {
						return f, fmt.Errorf("[%s] is there twice", strings.Join(t, "."))
					}
					f.tables[i].start = s.start
				}
				f.tables[i].end = s.end
			}
		}
		if s.header {
			continue
		}
		p := s.path()
		switch {
		case slices.Equal(p, []string{"model_provider"}):
			f.selected = &s
		case slices.Equal(p, append(slices.Clone(codexAuth), "command")):
			f.helper = tomlText(s.value)
		}
		// The same settings, written without a table of their own.
		if len(s.table) < 2 && len(p) > 0 && p[0] == codexTable[0] && (len(p) == 1 || p[1] == codexTable[1]) {
			return f, errors.New("model_providers.gateway is set outside a [model_providers.gateway] table; remove it first")
		}
	}
	return f, nil
}

func codexSet(old []byte, tables [2]string) ([]byte, error) {
	text, crlf := unixLines(old)
	before := text
	f, err := scanCodex(text)
	if err != nil {
		return nil, err
	}
	if f.selected != nil && tomlText(f.selected.value) != "gateway" {
		return nil, fmt.Errorf("model_provider is already %s; remove that line first to use the gateway", f.selected.value)
	}
	if f.tables[0].end+f.tables[1].end > 0 && !isHelper(f.helper) {
		return nil, errors.New("there is a [model_providers.gateway] that does not use agw-token; rename or remove it first")
	}
	// From the end, so that earlier positions stay right.
	order := []int{0, 1}
	if f.tables[1].start > f.tables[0].start {
		order = []int{1, 0}
	}
	for _, i := range order {
		if t := f.tables[i]; t.end > 0 {
			text = text[:t.start] + tables[i] + text[t.end:]
		}
	}
	for i, t := range f.tables {
		if t.end == 0 {
			if text != "" && !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			if text != "" {
				text += "\n"
			}
			text += tables[i]
		}
	}
	if f.selected == nil {
		// The top is the one place where a key is never in a table.
		text = "model_provider = \"gateway\"\n\n" + text
	}
	if text == before {
		return old, nil
	}
	return fromUnix(text, crlf), nil
}

func codexUnset(old []byte) ([]byte, error) {
	text, crlf := unixLines(old)
	f, err := scanCodex(text)
	if err != nil {
		return nil, err
	}
	if !isHelper(f.helper) {
		return old, nil
	}
	type span struct{ start, end int }
	var cuts []span
	for _, t := range f.tables {
		if t.end > 0 {
			// With the blank line that Set put before it.
			if strings.HasSuffix(text[:t.start], "\n\n") {
				t.start--
			}
			cuts = append(cuts, span{t.start, t.end})
		}
	}
	if s := f.selected; s != nil && tomlText(s.value) == "gateway" {
		end := s.end
		if strings.HasPrefix(text[end:], "\n") {
			end++
		}
		cuts = append(cuts, span{s.start, end})
	}
	slices.SortFunc(cuts, func(a, b span) int { return b.start - a.start })
	limit := len(text)
	for _, c := range cuts {
		// The blank line between two cuts belongs to only one of them.
		end := min(c.end, limit)
		text, limit = text[:c.start]+text[end:], c.start
	}
	return fromUnix(text, crlf), nil
}

// unixLines returns text with \n line endings, and whether it had \r\n.
func unixLines(data []byte) (string, bool) {
	s := string(data)
	if !strings.Contains(s, "\r\n") {
		return s, false
	}
	return strings.ReplaceAll(s, "\r\n", "\n"), true
}

func fromUnix(s string, crlf bool) []byte {
	if crlf {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	return []byte(s)
}
