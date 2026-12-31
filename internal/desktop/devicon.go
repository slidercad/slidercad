//go:build !server

package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
)

var (
	brandBlue = color.NRGBA{R: 110, G: 181, B: 255, A: 255}
	devOrange = color.NRGBA{R: 251, G: 141, B: 52, A: 255}
)

// slateGreenRatio is the most green, relative to red, in the icon's slate background, border and slider
// track. Anything greener has some of the brand blue in it.
const slateGreenRatio = 1.10

// slateTolerance is the green excess that rounding to whole colour values leaves in the slate gradient.
const slateTolerance = 0.5

// devIconPNG returns the app icon in the dev colour, or the icon as it is if it cannot be recoloured.
func devIconPNG(src []byte) []byte {
	tinted, err := tintDevIconPNG(src)
	if err != nil {
		log.Printf("slidercad: failed to tint dev icon: %v", err)
		return src
	}
	return tinted
}

// tintDevIconPNG recolours the brand blue in a PNG to the dev orange and leaves its slate colours alone.
func tintDevIconPNG(src []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("decode icon: %w", err)
	}
	bounds := img.Bounds()
	tinted := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			tinted.SetNRGBA(x, y, tintDevPixel(color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)))
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, tinted); err != nil {
		return nil, fmt.Errorf("encode icon: %w", err)
	}
	return out.Bytes(), nil
}

// tintDevPixel moves a pixel from blue towards orange by as much blue as it holds. An anti-aliased edge
// pixel is a blend of slate and blue, so it becomes the same blend of slate and orange, with no blue halo.
func tintDevPixel(c color.NRGBA) color.NRGBA {
	excess := greenExcess(c)
	if c.A == 0 || c.B <= c.G || excess <= slateTolerance {
		return c
	}
	coverage := min(excess/greenExcess(brandBlue), 1)
	shift := func(value, from, to uint8) uint8 {
		shifted := math.Round(float64(value) + coverage*(float64(to)-float64(from)))
		return uint8(min(max(shifted, 0), 255))
	}
	return color.NRGBA{
		R: shift(c.R, brandBlue.R, devOrange.R),
		G: shift(c.G, brandBlue.G, devOrange.G),
		B: shift(c.B, brandBlue.B, devOrange.B),
		A: c.A,
	}
}

// greenExcess is how much more green a colour has than slate with the same red.
func greenExcess(c color.NRGBA) float64 {
	return float64(c.G) - slateGreenRatio*float64(c.R)
}
