package harness

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// statement is a table header or a key with its value in a TOML file. This is
// enough to find and replace whole statements; values are not interpreted.
type statement struct {
	// start and end are the lines it takes up, with the last line break.
	start, end int
	header     bool
	// table is the table it is in, or for a header the table it starts, and
	// key the key as written there.
	table, key []string
	value      string
}

// path is the full key.
func (s statement) path() []string { return slices.Concat(s.table, s.key) }

type tomlScanner struct {
	s   string
	pos int
}

// scanTOML splits a TOML file into statements. Comments and blank lines are
// left out.
func scanTOML(text string) ([]statement, error) {
	t := &tomlScanner{s: text}
	var out []statement
	var table []string
	for {
		start := t.pos
		t.blanks()
		if t.pos == len(t.s) {
			return out, nil
		}
		var err error
		switch t.s[t.pos] {
		case '\n', '\r', '#':
			t.line()
			continue
		case '[':
			t.pos++
			if t.at("[") {
				t.pos++
			}
			if table, err = t.key(); err == nil && !t.at("]") {
				err = errors.New("missing ]")
			}
			t.line()
			out = append(out, statement{start: start, end: t.pos, header: true, table: table})
		default:
			st := statement{start: start, table: table}
			if st.key, err = t.key(); err == nil && !t.at("=") {
				err = errors.New("missing =")
			}
			if err == nil {
				t.pos++
				st.value, err = t.value()
			}
			st.end = t.pos
			out = append(out, st)
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", 1+strings.Count(t.s[:start], "\n"), err)
		}
	}
}

func (t *tomlScanner) at(s string) bool { return strings.HasPrefix(t.s[t.pos:], s) }

func (t *tomlScanner) blanks() {
	for t.at(" ") || t.at("\t") {
		t.pos++
	}
}

// line skips the rest of the line and its line break.
func (t *tomlScanner) line() {
	if i := strings.IndexByte(t.s[t.pos:], '\n'); i >= 0 {
		t.pos += i + 1
	} else {
		t.pos = len(t.s)
	}
}

// key reads a dotted key and the blanks after it.
func (t *tomlScanner) key() ([]string, error) {
	var out []string
	for {
		t.blanks()
		start := t.pos
		if t.at(`"`) || t.at("'") {
			if err := t.str(); err != nil {
				return nil, err
			}
			out = append(out, tomlText(t.s[start:t.pos]))
		} else {
			for t.pos < len(t.s) && (t.s[t.pos] == '_' || t.s[t.pos] == '-' || t.s[t.pos] >= '0' && t.s[t.pos] <= '9' || t.s[t.pos]|0x20 >= 'a' && t.s[t.pos]|0x20 <= 'z') {
				t.pos++
			}
			if t.pos == start {
				return nil, errors.New("not a TOML key")
			}
			out = append(out, t.s[start:t.pos])
		}
		t.blanks()
		if !t.at(".") {
			return out, nil
		}
		t.pos++
	}
}

// str skips a string of any of the four kinds.
func (t *tomlScanner) str() error {
	quote := t.s[t.pos : t.pos+1]
	if long := strings.Repeat(quote, 3); t.at(long) {
		quote = long
	}
	t.pos += len(quote)
	for t.pos < len(t.s) {
		switch {
		case t.at(quote):
			t.pos += len(quote)
			// A long string may end in up to two quotes of its own.
			for i := 0; i < 2 && len(quote) == 3 && t.at(quote[:1]); i++ {
				t.pos++
			}
			return nil
		case quote[0] == '"' && t.at(`\`):
			t.pos += 2
		case len(quote) == 1 && t.at("\n"):
			return errors.New("unfinished string")
		default:
			t.pos++
		}
	}
	t.pos = len(t.s)
	return errors.New("unfinished string")
}

// value reads up to the end of the statement, which for arrays may be several
// lines on, and returns the text without a comment behind it.
func (t *tomlScanner) value() (string, error) {
	start, end, depth := t.pos, -1, 0
	for t.pos < len(t.s) {
		switch c := t.s[t.pos]; c {
		case '"', '\'':
			if err := t.str(); err != nil {
				return "", err
			}
			continue
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case '#', '\n':
			if depth <= 0 && end < 0 {
				end = t.pos
			}
			t.line()
			if depth <= 0 {
				return strings.TrimSpace(t.s[start:end]), nil
			}
			continue
		}
		t.pos++
	}
	if depth > 0 {
		return "", errors.New("unfinished array or table")
	}
	return strings.TrimSpace(t.s[start:]), nil
}

// tomlText decodes a string without line breaks. Other values come back as
// they are.
func tomlText(v string) string {
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return v[1 : len(v)-1]
	}
	if s, err := strconv.Unquote(v); err == nil {
		return s
	}
	return v
}

func tomlString(s string) (string, error) {
	if strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", errors.New("control characters are not supported in Codex settings")
	}
	if strings.Contains(s, `\`) && !strings.Contains(s, "'") {
		return "'" + s + "'", nil
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`, nil
}
