//go:build !darwin && !windows && !linux

package autostart

import "syscall"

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
