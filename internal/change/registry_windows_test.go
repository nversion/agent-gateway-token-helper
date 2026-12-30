package change

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRegistry(t *testing.T) {
	const key = `Software\agw-token-test`
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, key) })
	diff := func(r *Registry, want string) {
		t.Helper()
		got, err := r.Diff()
		if err != nil {
			t.Fatal(err)
		}
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Fatalf("Diff = %q, want %q", got, want)
		}
	}
	apply := func(r *Registry) {
		t.Helper()
		if err := r.Apply(); err != nil {
			t.Fatal(err)
		}
		diff(r, "")
	}
	owned := []string{"s", "n", "extra"}
	r := &Registry{Key: key, Owned: owned, DropKey: true, Values: []Value{
		{Name: "s", Str: `C:\Program Files\x`}, {Name: "n", Int: 240, IsInt: true}, {Name: "extra", Str: "old"},
	}}
	if ok, err := r.Installed(); ok || err != nil {
		t.Fatalf("Installed = %v, %v", ok, err)
	}
	if err := r.Remove(); err != nil {
		t.Fatal(err)
	}
	diff(r, "is missing")
	apply(r)

	// A value that is no longer wanted goes.
	r.Values = r.Values[:2]
	diff(r, "is left over")
	apply(r)

	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = k.Close() }()
	// Same text, but a type that is never written.
	if err := k.SetExpandStringValue("s", `C:\Program Files\x`); err != nil {
		t.Fatal(err)
	}
	diff(r, "has another value")
	apply(r)

	r.Ours = func(cur map[string]string) bool { return cur["s"] == "mine" }
	if err := r.Remove(); err != nil {
		t.Fatal(err)
	}
	diff(r, "")
	r.Ours = nil

	// Someone else's value keeps the key alive.
	if err := k.SetStringValue("theirs", "x"); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(); err != nil {
		t.Fatal(err)
	}
	if has, err := HasValues(false, key); !has || err != nil {
		t.Fatalf("HasValues = %v, %v", has, err)
	}
	if err := k.DeleteValue("theirs"); err != nil {
		t.Fatal(err)
	}
	apply(r)
	if err := r.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE); err == nil {
		t.Error("the empty key was left")
	}
}
