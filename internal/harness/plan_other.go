//go:build !windows

package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

func planDesktop(o Options) ([]change.Change, error) {
	shown, err := desktopSet(o, nil)
	if err != nil {
		return nil, err
	}
	return []change.Change{&change.Edit{
		Path:   "/etc/claude-desktop/managed-settings.json",
		System: true,
		Set:    func(old []byte) ([]byte, error) { return desktopSet(o, old) },
		Unset:  desktopUnset,
		Shown:  string(shown),
	}}, nil
}

func codexSystemDir() string {
	switch runtime.GOOS {
	case "darwin", "linux":
		return "/etc/codex"
	}
	return ""
}

func antigravitySystemDir() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/Antigravity"
	case "linux":
		return "/etc/antigravity"
	}
	return ""
}

func antigravityUnsupported(system bool) error {
	if system && antigravitySystemDir() == "" {
		return errors.New("no machine-wide Antigravity settings on this system")
	}
	return nil
}

// planAntigravity edits the machine-wide file, or sets environment variables
// in the user's shell profile: the user's own config.json takes no helper.
func planAntigravity(o Options) ([]change.Change, error) {
	helper, err := command(o.withMarker(antigravityName), runtime.GOOS)
	if err != nil {
		return nil, err
	}
	if o.System {
		e := &change.Edit{
			Path:   filepath.Join(antigravitySystemDir(), "admin_settings.json"),
			System: true,
			Set:    func(old []byte) ([]byte, error) { return antigravityAdminSet(o, helper, old) },
			Unset:  antigravityAdminUnset,
		}
		shown, err := e.Set(nil)
		e.Shown = string(shown)
		return []change.Change{e}, err
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	zdir := os.Getenv("ZDOTDIR")
	if zdir == "" {
		zdir = home
	}
	block, err := profileBlock(o, helper)
	if err != nil {
		return nil, err
	}
	profile := func(path string) change.Change {
		return &change.Edit{
			Path:  path,
			Set:   func(old []byte) ([]byte, error) { return profileSet(old, block) },
			Unset: profileUnset,
			Shown: block,
			// zsh greets a user without .zshrc with a questionnaire.
			KeepEmpty: true,
		}
	}
	zsh, bash := profile(filepath.Join(zdir, ".zshrc")), profile(filepath.Join(home, ".bashrc"))
	if o.Remove {
		// The user may have changed shells since.
		return []change.Change{zsh, bash}, nil
	}
	switch shell := filepath.Base(os.Getenv("SHELL")); shell {
	case "zsh":
		return []change.Change{zsh}, nil
	case "bash":
		return []change.Change{bash}, nil
	default:
		return nil, Unsupported(fmt.Sprintf("only zsh and bash profiles can be edited, not that of %q; set these variables yourself:\n%s", shell, indentBlock(block)))
	}
}

func indentBlock(s string) string {
	var out []string
	for l := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		if !strings.HasPrefix(l, "#") {
			out = append(out, "  "+l)
		}
	}
	return strings.Join(out, "\n")
}
