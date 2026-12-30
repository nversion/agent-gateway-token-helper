package main

import (
	"errors"

	"golang.org/x/sys/windows"
)

// checkRights refuses to write machine-wide settings without the rights to,
// and one user's settings as SYSTEM, whose profile is not that user's.
func checkRights(system bool) error {
	token := windows.GetCurrentProcessToken()
	if system {
		if !token.IsElevated() {
			return errors.New("--system needs administrator rights; run it from an elevated prompt")
		}
		return nil
	}
	u, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	if u.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		return errors.New("--user configures the user who runs it, and this is SYSTEM; run it as that user, or use --system")
	}
	return nil
}
