package main

// Image or text -> 1-bit dots, Width wide. Go port of src/lib/image.js.

import (
	"image"
	"image/color"
	stddraw "image/draw"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func whiteCanvas(h int) *image.RGBA {
	c := image.NewRGBA(image.Rect(0, 0, Width, max(1, h)))
	stddraw.Draw(c, c.Bounds(), image.White, image.Point{}, stddraw.Src)
	return c
}

func rotate(src image.Image, deg int) image.Image {
	if deg%360 == 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	if deg%180 == 0 {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			switch deg % 360 {
			case 90: // clockwise
				dst.Set(h-1-y, x, c)
			case 180:
				dst.Set(w-1-x, h-1-y, c)
			case 270:
				dst.Set(y, w-1-x, c)
			}
		}
	}
	return dst
}

// scale: % of the printable width. align: left/center/right.
func placeImage(src image.Image, deg, scale int, align string) *image.RGBA {
	src = rotate(src, deg)
	b := src.Bounds()
	w := max(1, Width*scale/100)
	h := max(1, b.Dy()*w/b.Dx())
	x := (Width - w) / 2
	switch align {
	case "left":
		x = 0
	case "right":
		x = Width - w
	}
	c := whiteCanvas(h)
	// Over on white: transparent pixels end up as paper.
	draw.CatmullRom.Scale(c, image.Rect(x, 0, x+w, h), src, b, draw.Over, nil)
	return c
}

func renderText(text string, size float64, bold bool, align string) (*image.RGBA, error) {
	ttf := goregular.TTF
	if bold {
		ttf = gobold.TTF
	}
	f, err := opentype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, err
	}
	defer face.Close()

	measure := func(s string) int { return font.MeasureString(face, s).Ceil() }
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			// Break tokens wider than the paper (long URLs) instead of clipping them.
			for measure(word) > Width {
				r := []rune(word)
				n := 1
				for n < len(r) && measure(string(r[:n+1])) <= Width {
					n++
				}
				if line != "" {
					lines = append(lines, line)
					line = ""
				}
				lines = append(lines, string(r[:n]))
				word = string(r[n:])
			}
			test := word
			if line != "" {
				test = line + " " + word
			}
			if line != "" && measure(test) > Width {
				lines = append(lines, line)
				line = word
			} else {
				line = test
			}
		}
		lines = append(lines, line)
	}

	lineH := int(size * 1.25)
	c := whiteCanvas(len(lines)*lineH + 8)
	d := &font.Drawer{Dst: c, Src: image.Black, Face: face}
	ascent := face.Metrics().Ascent.Ceil()
	for i, l := range lines {
		x := 0
		switch align {
		case "center":
			x = (Width - measure(l)) / 2
		case "right":
			x = Width - measure(l)
		}
		d.Dot = fixed.P(x, 4+i*lineH+ascent)
		d.DrawString(l)
	}
	return c, nil
}

// brightness -100..100. dither: Floyd-Steinberg, otherwise threshold at 128.
func toBits(img *image.RGBA, dither bool, brightness int) ([]byte, int) {
	h := img.Bounds().Dy()
	gray := make([]float64, Width*h)
	for y := range h {
		for x := range Width {
			g := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
			gray[y*Width+x] = float64(g.Y) + float64(brightness)*1.28
		}
	}
	bits := make([]byte, Width*h)
	for y := range h {
		for x := range Width {
			i := y*Width + x
			black := gray[i] < 128
			if black {
				bits[i] = 1
			}
			if !dither {
				continue
			}
			err := gray[i]
			if !black {
				err -= 255
			}
			if x+1 < Width {
				gray[i+1] += err * 7 / 16
			}
			if y+1 < h {
				if x > 0 {
					gray[i+Width-1] += err * 3 / 16
				}
				gray[i+Width] += err * 5 / 16
				if x+1 < Width {
					gray[i+Width+1] += err / 16
				}
			}
		}
	}
	return bits, h
}

func bitsImage(bits []byte, h int) *image.Gray {
	g := image.NewGray(image.Rect(0, 0, Width, h))
	for i, b := range bits {
		if b == 0 {
			g.Pix[i] = 255
		}
	}
	return g
}
