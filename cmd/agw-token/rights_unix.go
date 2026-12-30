//go:build !windows

package main

import (
	"errors"
	"os"
)

// checkRights refuses to write machine-wide files without the rights to, and
// one user's files as root, whose home directory is not that user's.
func checkRights(system bool) error {
	root := os.Geteuid() == 0
	if system && !root {
		return errors.New("--system needs root; run it with sudo")
	}
	if !system && root {
		return errors.New("--user configures the user who runs it, and this is root; run it as that user, or use --system")
	}
	return nil
}
