package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"runtime"
	"slices"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

// desktopKeys are the Claude Desktop settings this program writes.
var desktopKeys = []string{
	"inferenceProvider",
	"inferenceGatewayBaseUrl",
	"inferenceCredentialKind",
	"inferenceCredentialHelper",
	"inferenceCredentialHelperWindows",
	"inferenceCredentialHelperArgs",
	"inferenceCredentialHelperTtlSec",
	"inferenceCredentialHelperTimeoutSec",
}

func desktopUnsupported(system bool) error {
	switch {
	case runtime.GOOS == "windows", runtime.GOOS == "linux" && system:
		return nil
	case runtime.GOOS == "darwin" && system:
		return errors.New("on macOS only an MDM can install Claude Desktop's managed settings; make the .mobileconfig at " + Site)
	case runtime.GOOS == "linux":
		return errors.New("there are no per-user managed settings for Claude Desktop on Linux; use --system")
	}
	return errors.New("there are no per-user Claude Desktop settings a command can write on this system; use its window Developer > Configure Third-Party Inference")
}

// desktopValues are the registry values for Windows.
func desktopValues(o Options) ([]change.Value, error) {
	str := func(name, v string) change.Value { return change.Value{Name: name, Str: v} }
	out := []change.Value{
		str("inferenceProvider", "gateway"),
		str("inferenceGatewayBaseUrl", o.Gateway),
		str("inferenceCredentialKind", "helper-script"),
		str("inferenceCredentialHelper", o.Helper),
		str("inferenceCredentialHelperWindows", o.Helper),
	}
	if len(o.Args) > 0 {
		args, err := marshal(o.Args, "")
		if err != nil {
			return nil, err
		}
		out = append(out, str("inferenceCredentialHelperArgs", strings.TrimSpace(string(args))))
	}
	return append(out,
		change.Value{Name: "inferenceCredentialHelperTtlSec", Int: uint32(o.TTL), IsInt: true},
		change.Value{Name: "inferenceCredentialHelperTimeoutSec", Int: uint32(o.Timeout), IsInt: true},
	), nil
}

// desktopLinux is managed-settings.json, which takes real numbers and arrays.
func desktopLinux(o Options) ([]byte, error) {
	return marshal(struct {
		Provider string   `json:"inferenceProvider"`
		BaseURL  string   `json:"inferenceGatewayBaseUrl"`
		Kind     string   `json:"inferenceCredentialKind"`
		Helper   string   `json:"inferenceCredentialHelper"`
		Args     []string `json:"inferenceCredentialHelperArgs,omitempty"`
		TTL      int      `json:"inferenceCredentialHelperTtlSec"`
		Timeout  int      `json:"inferenceCredentialHelperTimeoutSec"`
	}{"gateway", o.Gateway, "helper-script", o.Helper, o.Args, o.TTL, o.Timeout}, "  ")
}

// desktopGuard refuses a managed-settings.json that holds settings this
// program does not write, since writing the file would drop them.
func desktopGuard(existing []byte) error {
	var have map[string]json.RawMessage
	if err := json.Unmarshal(existing, &have); err != nil {
		return fmt.Errorf("not replacing a file that is not valid JSON: %w", err)
	}
	var other []string
	for _, k := range slices.Sorted(maps.Keys(have)) {
		if !slices.Contains(desktopKeys, k) {
			other = append(other, k)
		}
	}
	if len(other) > 0 {
		return fmt.Errorf("the file has settings agw-token does not manage (%s); edit it by hand", strings.Join(other, ", "))
	}
	return nil
}

func desktopFileOurs(existing []byte) bool {
	var have struct {
		Helper string `json:"inferenceCredentialHelper"`
	}
	return json.Unmarshal(existing, &have) == nil && isHelper(have.Helper)
}

// isHelper reports whether a configured credential helper is this program,
// under any of its names. Settings with another helper belong to someone else.
func isHelper(p string) bool {
	base := path.Base(strings.ReplaceAll(p, `\`, "/"))
	return strings.HasPrefix(strings.ToLower(base), "agw-token")
}

func marshal(v any, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	err := enc.Encode(v)
	return b.Bytes(), err
}
