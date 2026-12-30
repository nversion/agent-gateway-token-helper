package caller

import "testing"

func TestParseStat(t *testing.T) {
	name, ppid, ok := parseStat("42 (a (b) c) S 7 42 42 0 -1")
	if !ok || name != "a (b) c" || ppid != 7 {
		t.Fatalf("got %q, %d, %v", name, ppid, ok)
	}
	for _, bad := range []string{"", "42", "42 (a", "42 (a) S", "42 (a) S x"} {
		if _, _, ok := parseStat(bad); ok {
			t.Errorf("parseStat(%q) succeeded", bad)
		}
	}
}
