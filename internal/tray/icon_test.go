package tray

import "testing"

func TestIconsDiffer(t *testing.T) {
	const size = 32
	pixels := map[Icon]string{}
	for _, icon := range []Icon{IconSignedIn, IconSignInRequired, IconError} {
		// Template images differ in shape alone, as the macOS menu bar shows them.
		img := drawIcon(icon, size, true)
		if img.Bounds().Dx() != size {
			t.Fatalf("icon %d: size %v", icon, img.Bounds())
		}
		opaque := 0
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 0 {
				opaque++
			}
		}
		if opaque < size || opaque > size*size*3/4 {
			t.Fatalf("icon %d: %d of %d pixels drawn", icon, opaque, size*size)
		}
		pixels[icon] = string(img.Pix)
	}
	if pixels[IconSignedIn] == pixels[IconSignInRequired] || pixels[IconSignInRequired] == pixels[IconError] || pixels[IconSignedIn] == pixels[IconError] {
		t.Fatal("two icon states have the same shape")
	}
}
