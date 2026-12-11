package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func readPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// TestIcons keeps the generated icons in sync with brand/mark.svg.
func TestIcons(t *testing.T) {
	brand := filepath.Join("..", "..", "brand")
	mark, err := readMark(brand)
	if err != nil {
		t.Fatal(err)
	}
	for _, ic := range icons {
		got, err := readPNG(filepath.Join(brand, ic.file))
		if err != nil {
			t.Fatalf("%s: %v; run go run ./tools/phoneicons", ic.file, err)
		}
		if b := got.Bounds(); b.Dx() != ic.size || b.Dy() != ic.size {
			t.Errorf("%s is %v, not %d pixels square", ic.file, b, ic.size)
		}
		want := place(mark, ic.size, ic.width)
		for y := range ic.size {
			for x := range ic.size {
				if got.At(x, y) != want.At(x, y) {
					t.Fatalf("%s differs at (%d, %d); run go run ./tools/phoneicons", ic.file, x, y)
				}
				// Android launchers can mask the foreground to a circle.
				dx, dy := float64(x)+0.5-float64(ic.size)/2, float64(y)+0.5-float64(ic.size)/2
				radius := float64(ic.size) / 3
				if ic.file == "android-foreground.png" && dx*dx+dy*dy > radius*radius {
					if _, _, _, a := got.At(x, y).RGBA(); a != 0 {
						t.Fatalf("%s extends past the launcher mask at (%d, %d)", ic.file, x, y)
					}
				}
			}
		}
	}
}
