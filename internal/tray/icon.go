package tray

import (
	"image"
	"image/color"
	"math"
)

// The icons are drawn here at the size each system asks for, instead of
// being shipped as image files: no resource compiler, no files to install
// into an icon theme, and sharp at every scale. They differ in shape as
// well as colour, because the macOS menu bar shows template images, which
// are a shape only.
//
// The shape is a gateway hub: six nodes on a hexagon around a central node,
// a nod to the node lattice in agentgateway's logo. Signed in fills the hub
// and connects it to every node; sign-in required leaves the hub hollow and
// unconnected; an error puts a cross where the hub is.

const (
	ringRadius = 0.36  // distance of the outer nodes from the centre
	nodeRadius = 0.105 // outer nodes
	hubRadius  = 0.175 // the hub's outer edge
	hubHole    = 0.095 // the hollow hub's inner edge
	spokeHalf  = 0.04  // half the width of a spoke
	crossArm   = 0.19  // the error cross: length of each arm from the centre
	crossHalf  = 0.055 // and half its width
)

var iconColors = map[Icon]color.NRGBA{
	IconSignedIn:       {0x2e, 0x9d, 0x4f, 0xff},
	IconSignInRequired: {0xd9, 0x8b, 0x00, 0xff},
	IconError:          {0xd0, 0x30, 0x2c, 0xff},
}

// nodes are the centres of the outer nodes, pointed side up, in units of
// the icon's size.
var nodes = func() (n [6][2]float64) {
	for i := range n {
		a := math.Pi/2 + math.Pi/3*float64(i)
		n[i] = [2]float64{0.5 + ringRadius*math.Cos(a), 0.5 + ringRadius*math.Sin(a)}
	}
	return n
}()

// covered reports whether the point (x, y), in units of the icon's size,
// belongs to the icon.
func covered(icon Icon, x, y float64) bool {
	dx, dy := x-0.5, y-0.5
	r := math.Hypot(dx, dy)
	for _, n := range nodes {
		if math.Hypot(x-n[0], y-n[1]) <= nodeRadius {
			return true
		}
	}
	switch icon {
	case IconSignedIn:
		if r <= hubRadius {
			return true
		}
		// Spokes from the hub to each node: within spokeHalf of the segment.
		for _, n := range nodes {
			ux, uy := (n[0]-0.5)/ringRadius, (n[1]-0.5)/ringRadius
			along := dx*ux + dy*uy
			if along > 0 && along < ringRadius && math.Abs(dx*uy-dy*ux) <= spokeHalf {
				return true
			}
		}
	case IconSignInRequired:
		return r <= hubRadius && r >= hubHole
	case IconError:
		// Two diagonal bars, each within crossHalf of its line, cut off at
		// crossArm from the centre along it.
		a, b := (dx+dy)/math.Sqrt2, (dx-dy)/math.Sqrt2
		return (math.Abs(a) <= crossHalf && math.Abs(b) <= crossArm) ||
			(math.Abs(b) <= crossHalf && math.Abs(a) <= crossArm)
	}
	return false
}

// drawIcon renders icon at size×size pixels. A template image is black,
// with the shape in its alpha channel only.
func drawIcon(icon Icon, size int, template bool) *image.NRGBA {
	const samples = 4
	c := iconColors[icon]
	if template {
		c = color.NRGBA{A: 0xff}
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := range size {
		for px := range size {
			hits := 0
			for sy := range samples {
				for sx := range samples {
					x := (float64(px) + (float64(sx)+0.5)/samples) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/samples) / float64(size)
					if covered(icon, x, y) {
						hits++
					}
				}
			}
			if hits > 0 {
				a := c
				a.A = uint8(int(c.A) * hits / (samples * samples))
				img.SetNRGBA(px, py, a)
			}
		}
	}
	return img
}
