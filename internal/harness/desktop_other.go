//go:build !windows

package harness

import "github.com/nversion/agent-gateway-token-helper/internal/change"

func desktopConflict(bool) error { return nil }

func planDesktop(o Options) (change.Change, error) {
	data, err := desktopLinux(o)
	if err != nil {
		return nil, err
	}
	return &change.File{
		Path:   "/etc/claude-desktop/managed-settings.json",
		Data:   data,
		System: true,
		Guard:  desktopGuard,
		Ours:   desktopFileOurs,
	}, nil
}
