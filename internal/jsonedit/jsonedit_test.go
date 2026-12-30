package jsonedit

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestSet(t *testing.T) {
	for _, c := range []struct {
		name, in string
		value    any
		path     string
		want     string
	}{
		{"new file", "", "v", "a.b", "{\n  \"a\": {\n    \"b\": \"v\"\n  }\n}\n"},
		{"empty object", "{ \n}\n", 1, "a", "{\n  \"a\": 1\n}\n"},
		{"order and layout kept", "{\n\t\"z\": [1,2],\n\t\"a\":  {\"q\": 1}\n}", true, "m", "{\n\t\"z\": [1,2],\n\t\"a\":  {\"q\": 1},\n\t\"m\": true\n}"},
		{"nested, unit from the file", "{\n    \"env\": {\n        \"X\": \"1\"\n    }\n}\n", "v", "env.Y", "{\n    \"env\": {\n        \"X\": \"1\",\n        \"Y\": \"v\"\n    }\n}\n"},
		{"object on one line", "{\n  \"env\": {\"X\": \"1\"}\n}\n", "v", "env.Y", "{\n  \"env\": {\"X\": \"1\", \"Y\": \"v\"}\n}\n"},
		{"minified", `{"a":1}`, map[string]any{"c": 2}, "b", `{"a":1,"b":{"c":2}}`},
		{"replace", "{\n  \"a\": \"old\",\n  \"b\": 2\n}\n", "new", "a", "{\n  \"a\": \"new\",\n  \"b\": 2\n}\n"},
		{"equal value untouched", "{\"a\": [ 1,\n2 ]}", []int{1, 2}, "a", "{\"a\": [ 1,\n2 ]}"},
		{"CRLF", "{\r\n  \"a\": 1\r\n}\r\n", map[string]int{"c": 2}, "b", "{\r\n  \"a\": 1,\r\n  \"b\": {\r\n    \"c\": 2\r\n  }\r\n}\r\n"},
		{"tricky strings", "{\n  \"a\\\"}\": \"\\\\\",\n  \"\\u0062\": \"]\"\n}", "x&<", "b", "{\n  \"a\\\"}\": \"\\\\\",\n  \"\\u0062\": \"x&<\"\n}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Set([]byte(c.in), c.value, strings.Split(c.path, ".")...)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestRefuses(t *testing.T) {
	for _, in := range []string{"// c\n{}", "{\"a\": 1,}", "[]", "{} {}", "\"x\""} {
		if got, err := Set([]byte(in), 1, "a"); err == nil {
			t.Errorf("%q became %q", in, got)
		}
	}
	if _, err := Set([]byte(`{"a": "text"}`), 1, "a", "b"); err == nil {
		t.Error("set a member of a string")
	}
}

func TestDelete(t *testing.T) {
	for _, c := range []struct{ in, path, want string }{
		{"{\n  \"a\": 1,\n  \"b\": 2,\n  \"c\": 3\n}\n", "a", "{\n  \"b\": 2,\n  \"c\": 3\n}\n"},
		{"{\n  \"a\": 1,\n  \"b\": 2,\n  \"c\": 3\n}\n", "b", "{\n  \"a\": 1,\n  \"c\": 3\n}\n"},
		{"{\n  \"a\": 1,\n  \"c\": 3\n}\n", "c", "{\n  \"a\": 1\n}\n"},
		{"{\n  \"a\": 1\n}\n", "a", "{}\n"},
		{`{"x":1,"a":{"b":{"c":1}}}`, "a.b.c", `{"x":1}`},
		{`{"a":{"b":{"c":1},"d":2}}`, "a.b.c", `{"a":{"d":2}}`},
		{`{"a":1,"b":2,"a":3}`, "a", `{"b":2}`},
		{`{"a":1}`, "b.c", `{"a":1}`},
		{"", "a", ""},
	} {
		got, err := Delete([]byte(c.in), strings.Split(c.path, ".")...)
		if err != nil || string(got) != c.want {
			t.Errorf("%q without %s: %q, %v; want %q", c.in, c.path, got, err, c.want)
		}
	}
}

func TestElements(t *testing.T) {
	named := func(name string) func(json.RawMessage) bool {
		return func(raw json.RawMessage) bool {
			s, _ := String(raw, "name")
			return s == name
		}
	}
	v := map[string]any{"name": "ours"}
	data, err := SetElement(nil, v, named("ours"))
	if want := "[\n  {\n    \"name\": \"ours\"\n  }\n]\n"; err != nil || string(data) != want {
		t.Fatalf("%q, %v", data, err)
	}
	const theirs = "[\n  {\"name\": \"theirs\", \"n\": 1}\n]\n"
	data, err = SetElement([]byte(theirs), v, named("ours"))
	if want := "[\n  {\"name\": \"theirs\", \"n\": 1},\n  {\n    \"name\": \"ours\"\n  }\n]\n"; err != nil || string(data) != want {
		t.Fatalf("%q, %v", data, err)
	}
	if again, err := SetElement(data, v, named("ours")); err != nil || string(again) != string(data) {
		t.Errorf("second time: %q, %v", again, err)
	}
	if back, err := DeleteElements(data, named("ours")); err != nil || string(back) != theirs {
		t.Errorf("deleted: %q, %v", back, err)
	}
}

// Whatever the layout, an edit must mean the same as it does on decoded data.
func TestRandomDocuments(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	keys := []string{"a", "b", "c\"", "é"}
	var gen func(depth int) any
	gen = func(depth int) any {
		switch k := r.IntN(6); {
		case k < 3 && depth > 0:
			m := map[string]any{}
			for range r.IntN(4) {
				m[keys[r.IntN(len(keys))]] = gen(depth - 1)
			}
			return m
		case k == 3 && depth > 0:
			return []any{gen(depth - 1), "x,]}"}
		case k == 4:
			return "s\\\"" + strconv.Itoa(r.IntN(9))
		}
		return float64(r.IntN(100))
	}
	decode := func(b []byte) map[string]any {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%v in %s", err, b)
		}
		return m
	}
	for range 5000 {
		doc := map[string]any{"top": gen(3), "o": map[string]any{"k": gen(2)}}
		data, _ := json.Marshal(doc)
		if r.IntN(2) == 0 {
			data, _ = json.MarshalIndent(doc, "", []string{"  ", "\t", " "}[r.IntN(3)])
		}
		value := gen(2)
		set, err := Set(data, value, "o", "new")
		if err != nil {
			t.Fatal(err)
		}
		want := decode(data)
		want["o"].(map[string]any)["new"] = value
		if got := decode(set); !reflect.DeepEqual(got, want) {
			t.Fatalf("Set in %s\ngot  %s", data, set)
		}
		back, err := Delete(set, "o", "new")
		if err != nil || string(back) != string(data) {
			t.Fatalf("Delete did not undo Set, %v:\n%s\n%s", err, data, back)
		}
	}
}
