package harness

import (
	"golang.org/x/sys/windows"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

const desktopPolicy = `SOFTWARE\Policies\Claude`

func planDesktop(o Options) ([]change.Change, error) {
	if !o.System && !o.Remove {
		if has, err := change.HasValues(true, desktopPolicy); err != nil {
			return nil, err
		} else if has {
			return nil, Unsupported(`per-user settings have no effect while HKLM\` + desktopPolicy + ` has values; use --system`)
		}
	}
	values, err := desktopValues(o)
	if err != nil {
		return nil, err
	}
	return []change.Change{&change.Registry{
		Machine: o.System,
		Key:     desktopPolicy,
		Values:  values,
		Owned:   desktopKeys,
		Ours: func(cur map[string]string) bool {
			return isHelper(cur["inferenceCredentialHelper"])
		},
		// An empty key under HKLM may still count as machine policy.
		DropKey: true,
	}}, nil
}

func codexSystemDir() string {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		dir = `C:\ProgramData`
	}
	return dir + `\OpenAI\Codex`
}

func antigravityUnsupported(bool) error { return nil }

// planAntigravity sets environment variables: on Windows the CLI ignores the
// key helper in its machine-wide file, and every program sees the variables.
func planAntigravity(o Options) ([]change.Change, error) {
	c := &change.Registry{
		Machine: o.System,
		Key:     "Environment",
		Owned:   []string{antigravityURL, antigravityHelper},
		Ours: func(cur map[string]string) bool {
			return isHelperCommand(cur[antigravityHelper])
		},
		Notify: true,
	}
	if o.System {
		c.Key = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
	}
	if !o.Remove {
		helper, err := command(o.withMarker(antigravityName), "windows")
		if err != nil {
			return nil, err
		}
		c.Values = []change.Value{{Name: antigravityURL, Str: o.Gateway}, {Name: antigravityHelper, Str: helper}}
	}
	return []change.Change{c}, nil
}
