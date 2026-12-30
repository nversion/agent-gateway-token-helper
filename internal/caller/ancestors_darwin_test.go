package caller

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestParseProcArgs(t *testing.T) {
	raw := binary.NativeEndian.AppendUint32(nil, 3)
	raw = append(raw, "/bin/node\x00\x00\x00\x00node\x00\x00gemini\x00SECRET=1\x00"...)
	path, args := parseProcArgs(raw)
	if path != "/bin/node" || !slices.Equal(args, []string{"node", "", "gemini"}) {
		t.Fatalf("got %q, %q", path, args)
	}
	for _, bad := range []string{"", "\x01\x00", "\x01\x00\x00\x00/bin/x"} {
		if path, args := parseProcArgs([]byte(bad)); path != "" || args != nil {
			t.Errorf("parseProcArgs(%q) = %q, %q", bad, path, args)
		}
	}
}
