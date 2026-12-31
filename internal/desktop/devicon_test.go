//go:build !server

package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

// encodePNG returns a PNG one pixel high with the given pixels.
func encodePNG(t *testing.T, pixels ...color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, len(pixels), 1))
	for x, c := range pixels {
		img.SetNRGBA(x, 0, c)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func decodePNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func nrgbaAt(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

func tint(t *testing.T, src []byte) image.Image {
	t.Helper()
	out, err := tintDevIconPNG(src)
	if err != nil {
		t.Fatalf("tintDevIconPNG failed: %v", err)
	}
	return decodePNG(t, out)
}

func TestTintDevIconPNGColours(t *testing.T) {
	cases := []struct {
		name     string
		in, want color.NRGBA
	}{
		{"brand blue", color.NRGBA{110, 181, 255, 255}, color.NRGBA{251, 141, 52, 255}},
		{"translucent brand blue", color.NRGBA{110, 181, 255, 40}, color.NRGBA{251, 141, 52, 40}},
		{"background top", color.NRGBA{59, 63, 84, 255}, color.NRGBA{59, 63, 84, 255}},
		{"background middle", color.NRGBA{28, 31, 43, 255}, color.NRGBA{28, 31, 43, 255}},
		{"background bottom", color.NRGBA{25, 27, 36, 255}, color.NRGBA{25, 27, 36, 255}},
		{"border", color.NRGBA{87, 92, 120, 255}, color.NRGBA{87, 92, 120, 255}},
		{"slider track", color.NRGBA{70, 77, 104, 255}, color.NRGBA{70, 77, 104, 255}},
		{"transparent", color.NRGBA{}, color.NRGBA{}},
		{"transparent blue", color.NRGBA{110, 181, 255, 0}, color.NRGBA{110, 181, 255, 0}},
	}
	pixels := make([]color.NRGBA, len(cases))
	for i, c := range cases {
		pixels[i] = c.in
	}
	img := tint(t, encodePNG(t, pixels...))
	for i, c := range cases {
		if got := nrgbaAt(img, i, 0); got != c.want {
			t.Errorf("%s: %v became %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestTintDevIconPNGBlendsEdges(t *testing.T) {
	// Halfway between the darkest background and the brand blue.
	got := nrgbaAt(tint(t, encodePNG(t, color.NRGBA{68, 104, 146, 255})), 0, 0)
	if got.R <= got.B {
		t.Errorf("edge pixel %v is still blue", got)
	}
	// Halfway between that background and the orange is (138, 84, 44).
	for _, channel := range []struct{ got, want uint8 }{{got.R, 138}, {got.G, 84}, {got.B, 44}} {
		if diff := int(channel.got) - int(channel.want); diff < -4 || diff > 4 {
			t.Errorf("edge pixel = %v, want about {138 84 44 255}", got)
			break
		}
	}
}

func TestTintDevIconPNGRejectsInvalidInput(t *testing.T) {
	for _, src := range [][]byte{nil, {}, []byte("not a png")} {
		if _, err := tintDevIconPNG(src); err == nil {
			t.Errorf("tintDevIconPNG(%q) returned no error", src)
		}
		if got := devIconPNG(src); !bytes.Equal(got, src) {
			t.Errorf("devIconPNG(%q) = %q, want the input back", src, got)
		}
	}
}

func TestTintDevIconPNGAppIcon(t *testing.T) {
	src, err := os.ReadFile("../../build/appicon.png")
	if err != nil {
		t.Fatal(err)
	}
	before, after := decodePNG(t, src), tint(t, src)
	bounds := before.Bounds()
	if after.Bounds() != bounds {
		t.Fatalf("bounds = %v, want %v", after.Bounds(), bounds)
	}

	var recoloured, slate, wrong int
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			was, is := nrgbaAt(before, x, y), nrgbaAt(after, x, y)
			ok := was.A == is.A
			switch {
			case was == brandBlue:
				recoloured++
				ok = is == devOrange
			case 10*int(was.G) <= 11*int(was.R)+5:
				// No greener than slate, give or take rounding: background, border and slider track.
				slate++
				ok = is == was
			case is.B > is.G && is.G > is.R && int(is.B)-int(is.R) > 40:
				// The bluest slate, the border, has 33 more blue than red.
				ok = false
			}
			if !ok {
				if wrong == 0 {
					t.Errorf("pixel (%d, %d): %v became %v", x, y, was, is)
				}
				wrong++
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d pixels were recoloured wrongly", wrong)
	}
	if recoloured == 0 || slate == 0 {
		t.Errorf("found %d blue and %d slate pixels, want some of each", recoloured, slate)
	}
}
