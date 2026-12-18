//go:build darwin && cgo

package tray

// The exported callback lives in its own file: a file with //export may
// only declare things in its preamble, and tray_darwin.go defines the
// Objective-C class.

import "C"

import "sync"

var (
	clickMu sync.Mutex
	onClick func(Item)
)

//export agwTrayClicked
func agwTrayClicked(item C.int) {
	clickMu.Lock()
	f := onClick
	clickMu.Unlock()
	if f != nil {
		go f(Item(item))
	}
}
