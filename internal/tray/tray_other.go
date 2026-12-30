//go:build !darwin && !windows && !linux

package tray

import "context"

func run(context.Context, Options) error {
	return ErrUnavailable
}

func showText(string, string, string) error {
	return ErrUnavailable
}
