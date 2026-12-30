package harness

import (
	"testing"

	"github.com/nversion/agent-gateway-token-helper/internal/caller"
)

// The sign-in page shows a harness by its display name, which package caller
// keeps because the proxy needs it too.
func TestDisplayNames(t *testing.T) {
	for _, h := range All {
		if h.Name == "proxy" {
			continue // the start-at-login entry, not a caller
		}
		if name := caller.Display(h.Name); name == h.Name {
			t.Errorf("%s has no display name in internal/caller", h.Name)
		}
	}
}
