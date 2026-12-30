//go:build darwin && !cgo

package tray

import "context"

// Without cgo there is no Cocoa, so a binary cross-compiled with
// CGO_ENABLED=0 runs the proxy without a menu bar icon.
func run(context.Context, Options) error {
	return ErrUnavailable
}

func showText(string, string, string) error {
	return ErrUnavailable
}
