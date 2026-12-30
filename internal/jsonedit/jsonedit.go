// Package jsonedit changes single values in a JSON file and keeps every other
// byte: the order of keys, the indentation and the line endings. encoding/json
// would sort and reformat a file that people and other programs also edit.
//
// It takes strict JSON only. A file with comments is an error, not a file to
// guess about.
package jsonedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// node is a value's place in the text.
type node struct {
	start, end int
	kind       byte // the value's first character
	items      []item
}

// item is an object member or an array element.
type item struct {
	start int // of the key, or of the element
	key   string
	val   *node
}

// Get returns the value at path in an object.
func Get(data []byte, path ...string) (json.RawMessage, bool, error) {
	root, err := parse(data, '{')
	if err != nil || root == nil {
		return nil, false, err
	}
	n := root
	for _, key := range path {
		i := n.find(key)
		if i < 0 {
			return nil, false, nil
		}
		n = n.items[i].val
	}
	return json.RawMessage(data[n.start:n.end]), true, nil
}

// String returns the string at path in an object, or "" if there is none.
func String(data []byte, path ...string) (string, error) {
	raw, ok, err := Get(data, path...)
	if err != nil || !ok {
		return "", err
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", nil
	}
	return s, nil
}

// Set sets the value at path in an object, creating the objects on the way.
// Empty data is an empty object. Data that already holds an equal value is
// returned as it is.
func Set(data []byte, value any, path ...string) ([]byte, error) {
	root, err := parse(data, '{')
	if err != nil {
		return nil, err
	}
	if root == nil {
		data, root = []byte("{}\n"), &node{end: 2, kind: '{'}
	}
	n := root
	for depth, key := range path {
		if n.kind != '{' {
			return nil, fmt.Errorf("%s is not an object", strings.Join(path[:depth], "."))
		}
		i := n.find(key)
		if i < 0 {
			for _, k := range slices.Backward(path[depth+1:]) {
				value = map[string]any{k: value}
			}
			return insert(data, root, n, &key, value)
		}
		n = n.items[i].val
	}
	return replace(data, root, n, value)
}

// Delete deletes the member at path in an object, and the objects on the way
// that it leaves empty.
func Delete(data []byte, path ...string) ([]byte, error) {
	for {
		root, err := parse(data, '{')
		if err != nil || root == nil {
			return data, err
		}
		n, cutFrom, cutAt := root, root, 0
		for depth, key := range path {
			i := n.find(key)
			if i < 0 {
				return data, nil
			}
			// Cut at the outermost object that would only hold this.
			if len(n.items) > 1 || depth == 0 {
				cutFrom, cutAt = n, i
			}
			n = n.items[i].val
		}
		// Again, in case the key was there twice.
		data = cut(data, cutFrom, cutAt)
	}
}

// SetElement replaces the first element of an array that match accepts, or
// appends value. Empty data is an empty array.
func SetElement(data []byte, value any, match func(json.RawMessage) bool) ([]byte, error) {
	root, err := parse(data, '[')
	if err != nil {
		return nil, err
	}
	if root == nil {
		data, root = []byte("[]\n"), &node{end: 2, kind: '['}
	}
	for _, it := range root.items {
		if match(data[it.val.start:it.val.end]) {
			return replace(data, root, it.val, value)
		}
	}
	return insert(data, root, root, nil, value)
}

// DeleteElements deletes the elements of an array that match accepts.
func DeleteElements(data []byte, match func(json.RawMessage) bool) ([]byte, error) {
	root, err := parse(data, '[')
	if err != nil || root == nil {
		return data, err
	}
	// Cutting from the end leaves the positions of the others as they are.
	for i, item := range slices.Backward(root.items) {
		if match(data[item.val.start:item.val.end]) {
			data = cut(data, root, i)
			if root, err = parse(data, '['); err != nil {
				return nil, err
			}
		}
	}
	return data, nil
}

// find returns the index of the last member called key, which is the one JSON
// parsers use, or -1.
func (n *node) find(key string) int {
	if n.kind == '{' {
		for i, item := range slices.Backward(n.items) {
			if item.key == key {
				return i
			}
		}
	}
	return -1
}

// cut removes item i of n.
func cut(data []byte, n *node, i int) []byte {
	from, to := n.items[i].start, n.items[i].val.end
	switch {
	case len(n.items) == 1:
		from, to = n.start+1, n.end-1
	case i > 0:
		from = n.items[i-1].val.end
	default:
		to = n.items[1].start
	}
	return splice(data, from, to, nil)
}

func splice(data []byte, from, to int, with []byte) []byte {
	out := make([]byte, 0, len(data)-(to-from)+len(with))
	out = append(out, data[:from]...)
	out = append(out, with...)
	return append(out, data[to:]...)
}

func replace(data []byte, root, n *node, value any) ([]byte, error) {
	raw, err := marshal(value)
	if err != nil {
		return nil, err
	}
	if equal(data[n.start:n.end], raw) {
		return data, nil
	}
	s := styleOf(data, root)
	if !s.compact {
		// A container written on one line stays on one line.
		s.compact = len(n.items) > 0 && !bytes.Contains(data[n.start:n.end], []byte("\n"))
	}
	return splice(data, n.start, n.end, s.render(raw, lineIndent(data, n.start))), nil
}

// insert adds value at the end of the container n, under key if it is an
// object.
func insert(data []byte, root, n *node, key *string, value any) ([]byte, error) {
	raw, err := marshal(value)
	if err != nil {
		return nil, err
	}
	s := styleOf(data, root)
	outer := lineIndent(data, n.start)
	inner := outer + s.unit
	at, before, after := n.start+1, "", s.newline+outer
	if len(n.items) > 0 {
		first := n.items[0].start
		at, before, after = n.items[len(n.items)-1].val.end, ",", ""
		if bytes.Contains(data[n.start:first], []byte("\n")) {
			inner = lineIndent(data, first)
		} else if !s.compact {
			s.compact = true
			before = ", "
		}
	} else if n.end-n.start > 2 {
		// Nothing but white space between the brackets.
		data = splice(data, n.start+1, n.end-1, nil)
	}
	var b bytes.Buffer
	b.WriteString(before)
	if !s.compact {
		b.WriteString(s.newline + inner)
	}
	if key != nil {
		k, err := marshal(*key)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		if !s.compact || before == ", " {
			b.WriteByte(' ')
		}
	}
	b.Write(s.render(raw, inner))
	if !s.compact {
		b.WriteString(after)
	}
	return splice(data, at, at, b.Bytes()), nil
}

// style is how a file is laid out.
type style struct {
	unit, newline string
	compact       bool // everything on one line
}

func styleOf(data []byte, root *node) style {
	s := style{unit: "  ", newline: "\n"}
	if bytes.Contains(data, []byte("\r\n")) {
		s.newline = "\r\n"
	}
	if len(root.items) == 0 {
		return s
	}
	if !bytes.Contains(data[root.start:root.end], []byte("\n")) {
		s.compact = true
	} else if in := lineIndent(data, root.items[0].start); in != "" {
		s.unit = in
	}
	return s
}

func (s style) render(raw []byte, prefix string) []byte {
	if s.compact {
		return raw
	}
	var b bytes.Buffer
	// raw is valid: it comes from marshal.
	_ = json.Indent(&b, raw, prefix, s.unit)
	return bytes.ReplaceAll(b.Bytes(), []byte("\n"), []byte(s.newline))
}

// lineIndent returns the white space that starts the line pos is on.
func lineIndent(data []byte, pos int) string {
	line := data[bytes.LastIndexByte(data[:pos], '\n')+1:]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

func equal(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// parse returns the value in data, or nil if there is only white space.
func parse(data []byte, want byte) (*node, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var v json.RawMessage
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("not plain JSON (comments are not supported): %w", err)
	}
	p := parser{data: data}
	n := p.value()
	if n.kind != want {
		return nil, errors.New(map[byte]string{'{': "not a JSON object", '[': "not a JSON array"}[want])
	}
	return n, nil
}

// parser finds the places of values in text known to be valid JSON.
type parser struct {
	data []byte
	pos  int
}

// next skips white space and returns the character there.
func (p *parser) next() byte {
	for strings.IndexByte(" \t\r\n", p.data[p.pos]) >= 0 {
		p.pos++
	}
	return p.data[p.pos]
}

func (p *parser) value() *node {
	n := &node{kind: p.next(), start: p.pos}
	switch n.kind {
	case '{', '[':
		p.pos++
		for c := p.next(); c != '}' && c != ']'; c = p.next() {
			if c == ',' {
				p.pos++
				continue
			}
			it := item{start: p.pos}
			if n.kind == '{' {
				p.str()
				_ = json.Unmarshal(p.data[it.start:p.pos], &it.key)
				p.next()
				p.pos++ // the colon
			}
			it.val = p.value()
			n.items = append(n.items, it)
		}
		p.pos++
	case '"':
		p.str()
	default:
		for p.pos < len(p.data) && strings.IndexByte(" \t\r\n,]}", p.data[p.pos]) < 0 {
			p.pos++
		}
	}
	n.end = p.pos
	return n
}

func (p *parser) str() {
	for p.pos++; p.data[p.pos] != '"'; p.pos++ {
		if p.data[p.pos] == '\\' {
			p.pos++
		}
	}
	p.pos++
}
