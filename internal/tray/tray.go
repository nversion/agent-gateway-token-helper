// Package tray shows the proxy's icon and menu in the system tray: the
// notification area on Windows, the menu bar on macOS and a
// StatusNotifierItem on Linux desktops.
//
// It is a thin layer: it shows the State it is given and reports menu
// clicks. All decisions stay with the caller. Nothing here runs until Run is
// called, so linking the package costs agw-token nothing when there is no
// tray.
package tray

import (
	"context"
	"errors"
)

// ErrUnavailable is returned by Run when this system or build has no tray.
// The caller carries on without one.
var ErrUnavailable = errors.New("no system tray available")

// Icon is one of the icon's states.
type Icon int

// The icon states.
const (
	IconSignedIn Icon = iota
	IconSignInRequired
	IconError
)

// Item is a menu entry the user can click.
type Item int

// The menu entries, in menu order after the status line.
const (
	ItemSignIn Item = iota + 1
	ItemSignOut
	ItemShowToken
	ItemOpenLog
	ItemQuit
)

// State is what the tray shows.
type State struct {
	Icon Icon
	// Status is the menu's first, disabled line.
	Status string
	// SignedIn enables "Sign out" and "Show decoded token".
	SignedIn bool
}

// Options configures Run.
type Options struct {
	// Title names the program in the tooltip and to the desktop.
	Title string
	// Updates delivers new states. Run shows the latest.
	Updates <-chan State
	// Initial is shown until the first update.
	Initial State
	// OnClick is called on its own goroutine for every menu click.
	OnClick func(Item)
	// Logf receives messages about the tray itself, such as no panel being
	// available.
	Logf func(format string, args ...any)
}

// Run shows the icon until ctx is done. On macOS it must be called from the
// main goroutine, which this package locks to the main thread. It returns
// ErrUnavailable at once when there is no tray.
func Run(ctx context.Context, o Options) error {
	if o.OnClick == nil {
		o.OnClick = func(Item) {}
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	return run(ctx, o)
}

// menuLabels are the clickable entries' labels.
var menuLabels = map[Item]string{
	ItemSignIn:    "Sign in",
	ItemSignOut:   "Sign out",
	ItemShowToken: "Show decoded token",
	ItemOpenLog:   "Open log",
	ItemQuit:      "Quit",
}

// ShowText shows text in a dialog with an OK button, for the user to read
// and copy: title is the dialog's heading, info a line under it and text
// the body, shown in a fixed-width font where the system allows. It returns
// without waiting for the dialog to close. It must be called while Run is
// running, and returns ErrUnavailable when this system has no way to show
// a dialog; the caller then shows the text some other way.
func ShowText(title, info, text string) error {
	return showText(title, info, text)
}
