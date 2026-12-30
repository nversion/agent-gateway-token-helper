package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"runtime"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
	"github.com/nversion/agent-gateway-token-helper/internal/jsonedit"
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

// desktopSet puts the settings into managed-settings.json, which takes real
// numbers and arrays, and keeps the administrator's other settings.
func desktopSet(o Options, data []byte) ([]byte, error) {
	set := map[string]any{
		"inferenceProvider":                   "gateway",
		"inferenceGatewayBaseUrl":             o.Gateway,
		"inferenceCredentialKind":             "helper-script",
		"inferenceCredentialHelper":           o.Helper,
		"inferenceCredentialHelperTtlSec":     o.TTL,
		"inferenceCredentialHelperTimeoutSec": o.Timeout,
	}
	if len(o.Args) > 0 {
		set["inferenceCredentialHelperArgs"] = o.Args
	}
	var err error
	for _, k := range desktopKeys {
		if v, ok := set[k]; ok {
			data, err = jsonedit.Set(data, v, k)
		} else {
			data, err = jsonedit.Delete(data, k)
		}
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

func desktopUnset(data []byte) ([]byte, error) {
	helper, err := jsonedit.String(data, "inferenceCredentialHelper")
	if err != nil || !isHelper(helper) {
		return data, err
	}
	return deleteKeys(data, desktopKeys...)
}

// deleteKeys deletes members, given as paths with dots.
func deleteKeys(data []byte, paths ...string) ([]byte, error) {
	var err error
	for _, p := range paths {
		if data, err = jsonedit.Delete(data, strings.Split(p, ".")...); err != nil {
			return nil, err
		}
	}
	return data, nil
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
