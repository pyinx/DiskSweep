package brand

import (
	"bytes"
	"image/png"
	"testing"
)

func TestIconPNGHasTransparentCorners(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(IconPNG))
	if err != nil {
		t.Fatalf("decode embedded IconPNG: %v", err)
	}
	b := img.Bounds()
	for _, pt := range [][2]int{
		{b.Min.X, b.Min.Y},
		{b.Max.X - 1, b.Min.Y},
		{b.Min.X, b.Max.Y - 1},
		{b.Max.X - 1, b.Max.Y - 1},
	} {
		_, _, _, a := img.At(pt[0], pt[1]).RGBA()
		if a != 0 {
			t.Fatalf("corner (%d,%d) must be fully transparent (alpha=0), got alpha=%d", pt[0], pt[1], a>>8)
		}
	}
}
