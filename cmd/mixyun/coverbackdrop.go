package main

import (
	"image"
	"image/draw"
	"math"

	"github.com/egoist/mygo/ui"

	"github.com/fzn0x/mixmusic/internal/media"
)

const (
	backdropPixels = 96
	backdropSigma  = 60
	backdropBleed  = 3 * backdropSigma
)

func (a *artworks) backdrop(c *ui.Context, images []media.Image) *ui.Bitmap {
	return a.bitmap(c, artKey{
		url:      artworkURL(images, backdropPixels),
		px:       backdropPixels,
		phosphor: a.phosphor,
		backdrop: true,
	})
}

// backdropImage keeps the same crop as the padded cover used for the
// window-space blur. Both views can draw the softened bitmap at any size.
func backdropImage(c *ui.Context, b *ui.Bitmap) ui.Element {
	return ui.Image(c, b).Absolute().Top(-backdropBleed).Right(-backdropBleed).
		Bottom(-backdropBleed).Left(-backdropBleed).Fit(ui.Cover).PassThrough()
}

// blurBackdrop runs on the artwork worker. Use the stretch at a reference
// window size to express the old 60 DIP Gaussian in source pixels. A fixed
// reference lets both pages reuse one bitmap across resizes and DPI changes.
func blurBackdrop(src image.Image) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if b.Empty() {
		return src
	}
	const refW, refH = 1280 + 2*backdropBleed, 720 + 2*backdropBleed
	scale := max(float64(refW)/float64(w), float64(refH)/float64(h))
	sigma := backdropSigma / scale
	radius := int(math.Ceil(3 * sigma))
	weights := make([]float32, 2*radius+1)
	var sum float32
	for i := range weights {
		x := float64(i-radius) / sigma
		weights[i] = float32(math.Exp(-0.5 * x * x))
		sum += weights[i]
	}
	for i := range weights {
		weights[i] /= sum
	}

	// Filter in premultiplied RGBA to keep transparent artwork from bleeding
	// colour into its neighbours. Repeat the edge so the background stays
	// filled all the way to the edges of the window.
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), src, b.Min, draw.Src)
	rows := make([][4]float32, w*h)
	for y := range h {
		for x := range w {
			p := &rows[y*w+x]
			for i, weight := range weights {
				off := out.PixOffset(min(max(x+i-radius, 0), w-1), y)
				for c := range p {
					p[c] += weight * float32(out.Pix[off+c])
				}
			}
		}
	}
	for y := range h {
		for x := range w {
			var p [4]float32
			for i, weight := range weights {
				row := min(max(y+i-radius, 0), h-1)
				for c, v := range rows[row*w+x] {
					p[c] += weight * v
				}
			}
			off := out.PixOffset(x, y)
			for c, v := range p {
				out.Pix[off+c] = uint8(min(v+0.5, 255))
			}
		}
	}
	return out
}
