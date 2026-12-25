package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // decoder
	"image/jpeg"
	_ "image/png" // decoder
	"net/http"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

const (
	maxPixels = 40_000_000
	maxSide   = 1600
)

type picture struct {
	data []byte
	w, h int
}

// decoding takes memory, so only two pictures are read at a time
var darkroom = make(chan struct{}, 2)

const badPicture = platform.UserError("This file is not a picture that can be read. Use JPEG, PNG or GIF.")

// readPicture checks a file by its content and draws it again as a new JPEG. Nothing
// from the original file is kept, so its place, camera and date are gone.
func readPicture(b []byte) (*picture, error) {
	switch http.DetectContentType(b) {
	case "image/jpeg", "image/png", "image/gif":
	default:
		return nil, badPicture
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, badPicture
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, platform.UserError("This picture has more than 40 million points. Make it smaller first.")
	}
	darkroom <- struct{}{}
	defer func() { <-darkroom }()
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, badPicture
	}
	turn := 1
	if format == "jpeg" {
		turn = orientation(b)
	}
	out := upright(smaller(src, maxSide), turn)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return &picture{buf.Bytes(), out.Bounds().Dx(), out.Bounds().Dy()}, nil
}

// smaller fits a picture into side by averaging, on a white ground.
func smaller(src image.Image, side int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if w >= h && w > side {
		nw, nh = side, max(1, h*side/w)
	} else if h > w && h > side {
		nw, nh = max(1, w*side/h), side
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	if nw == w && nh == h {
		draw.Draw(out, out.Bounds(), src, b.Min, draw.Over)
		return out
	}
	for y := range nh {
		y0, y1 := y*h/nh, max(y*h/nh+1, (y+1)*h/nh)
		for x := range nw {
			x0, x1 := x*w/nw, max(x*w/nw+1, (x+1)*w/nw)
			var r, g, bl, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, ca := src.At(b.Min.X+xx, b.Min.Y+yy).RGBA()
					white := uint64(0xffff - ca)
					r, g, bl, n = r+uint64(cr)+white, g+uint64(cg)+white, bl+uint64(cb)+white, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), 255})
		}
	}
	return out
}

// upright applies the orientation value of the camera.
func upright(p *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return p
	}
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	nw, nh := w, h
	if turn >= 5 {
		nw, nh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch turn {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			out.SetRGBA(dx, dy, p.RGBAAt(x, y))
		}
	}
	return out
}

// orientation reads one number from the camera data of a JPEG file. 1 means upright.
func orientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		n := int(b[i+1])
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if n == 0xda || size < 2 || i+2+size > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+size]
		i += 2 + size
		if n != 0xe1 || len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
			continue
		}
		t := seg[6:]
		var o binary.ByteOrder = binary.BigEndian
		if t[0] == 'I' {
			o = binary.LittleEndian
		}
		at := int64(o.Uint32(t[4:]))
		if at < 8 || at+2 > int64(len(t)) {
			return 1
		}
		for k := range int64(o.Uint16(t[at:])) {
			e := at + 2 + k*12
			if e+12 > int64(len(t)) {
				return 1
			}
			if o.Uint16(t[e:]) == 0x0112 {
				return int(o.Uint16(t[e+8:]))
			}
		}
		return 1
	}
	return 1
}
