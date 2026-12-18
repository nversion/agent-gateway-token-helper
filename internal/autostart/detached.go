//go:build !darwin

package autostart

import (
	"os"
	"os/exec"
)

// macOS has no counterpart: launchctl bootstrap starts the agent.

// startDetached starts the command so that it outlives this process.
func startDetached(e Entry) error {
	cmd := exec.Command(e.Exe, e.Args...)
	cmd.SysProcAttr = detached()
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer func() { _ = devnull.Close() }()
	cmd.Stdin = devnull
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
