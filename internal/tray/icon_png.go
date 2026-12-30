//go:build (darwin && cgo) || windows

package tray

import (
	"bytes"
	"image/png"
)

// iconPNG is the icon as a PNG file.
func iconPNG(icon Icon, size int, template bool) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, drawIcon(icon, size, template)); err != nil {
		panic(err) // encoding to memory does not fail
	}
	return b.Bytes()
}
