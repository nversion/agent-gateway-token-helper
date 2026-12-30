//go:build !darwin && !windows && !linux

package autostart

import (
	"syscall"

	"github.com/nversion/agent-gateway-token-helper/internal/change"
)

func entryChange(Entry, bool) (change.Change, error) {
	return nil, ErrUnsupported
}

func install(Entry) (string, error) {
	return "", ErrUnsupported
}

func uninstall() (string, bool, error) {
	return "", false, ErrUnsupported
}

func executable(running string) (string, error) {
	return running, nil
}

func detached() *syscall.SysProcAttr {
	return nil
}
