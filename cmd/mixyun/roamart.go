package main

import (
	"bytes"
	"embed"
	"image"
	"image/draw"
	"image/jpeg"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/fzn0x/mixmusic/internal/netease"
)

//go:embed roamart/*.jpg
var roamArtFS embed.FS

// roamArtFiles maps each Roam tag (and RoamLiked) to its bundled
// representative image under roamart/.
var roamArtFiles = map[string]string{
	netease.RoamLiked: "liked.jpg",
	"70后":             "era-70s.jpg",
	"80后":             "era-80s.jpg",
	"90后":             "era-90s.jpg",
	"00后":             "era-00s.jpg",
	"华语":              "lang-mandarin.jpg",
	"欧美":              "lang-western.jpg",
	"日语":              "lang-japanese.jpg",
	"韩语":              "lang-korean.jpg",
	"粤语":              "lang-cantonese.jpg",
	"流行":              "genre-pop.jpg",
	"摇滚":              "genre-rock.jpg",
	"民谣":              "genre-folk.jpg",
	"电子":              "genre-electronic.jpg",
	"说唱":              "genre-rap.jpg",
	"R&B/Soul":        "genre-rnb.jpg",
	"爵士":              "genre-jazz.jpg",
	"古典":              "genre-classical.jpg",
	"轻音乐":             "genre-light.jpg",
	"古风":              "genre-gufeng.jpg",
	"金属":              "genre-metal.jpg",
	"后摇":              "genre-postrock.jpg",
}

// roamBlurSigma is the Gaussian blur sigma in source pixels (400x225) for
// Roam card backgrounds: soft enough that texture never competes with the
// title while keeping the scene and colours recognizable.
const roamBlurSigma = 5.5

type roamArtKey struct {
	tag      string
	phosphor bool
}

var (
	roamArtMu  sync.Mutex
	roamArtBmp = map[roamArtKey]*ui.Bitmap{}
)

// roamArtwork returns the cached, softly blurred background bitmap for tag
// (tinted green in the Terminal theme when phosphor is set), or nil if no
// bundled image exists for tag.
func roamArtwork(tag string, phosphor bool) *ui.Bitmap {
	k := roamArtKey{tag: tag, phosphor: phosphor}
	roamArtMu.Lock()
	if bmp, ok := roamArtBmp[k]; ok {
		roamArtMu.Unlock()
		return bmp
	}
	roamArtMu.Unlock()

	img := roamImage(tag, phosphor)
	if img == nil {
		return nil
	}
	bmp := ui.NewBitmap(img)

	roamArtMu.Lock()
	defer roamArtMu.Unlock()
	if existing, ok := roamArtBmp[k]; ok {
		return existing
	}
	roamArtBmp[k] = bmp
	return bmp
}

// roamImage decodes and blurs the bundled image for tag, applying
// phosphorize when phosphor is set.
func roamImage(tag string, phosphor bool) *image.RGBA {
	name, ok := roamArtFiles[tag]
	if !ok {
		return nil
	}
	raw, err := roamArtFS.ReadFile("roamart/" + name)
	if err != nil {
		return nil
	}
	src, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	img := blurRoamArt(src, roamBlurSigma)
	if phosphor {
		img = phosphorize(img)
	}
	return img
}

// blurRoamArt applies a separable Gaussian blur with edge-clamping so card
// edges remain fully opaque without dark or transparent halos.
func blurRoamArt(src image.Image, sigma float64) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if b.Empty() {
		return out
	}
	draw.Draw(out, out.Bounds(), src, b.Min, draw.Src)
	if sigma <= 0 {
		return out
	}

	radius := max(1, int(math.Ceil(3*sigma)))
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
