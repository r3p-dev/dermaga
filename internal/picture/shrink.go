package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

const (
	maxPixels = 9_000_000 // 4K; a share picture is about 1200 by 630
	wide      = 960       // twice the width of the largest place in the panel
)

var (
	errKind  = errors.New("not a JPEG, PNG or WebP picture")
	errLarge = errors.New("the picture has too many pixels")
)

// Kind says what data is by its content: image/jpeg, image/png, image/webp, or "".
func Kind(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(data) > 16 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// shrink checks the size of a picture before it decodes it, and makes it at most wide pixels wide.
func shrink(data []byte) ([]byte, error) {
	var decode func() (image.Image, error)
	var size image.Config
	var err error
	switch Kind(data) {
	case "image/jpeg":
		size, err = jpeg.DecodeConfig(bytes.NewReader(data))
		decode = func() (image.Image, error) { return jpeg.Decode(bytes.NewReader(data)) }
	case "image/png":
		size, err = png.DecodeConfig(bytes.NewReader(data))
		decode = func() (image.Image, error) { return png.Decode(bytes.NewReader(data)) }
	case "image/webp":
		size.Width, size.Height = webpSize(data)
	default:
		return nil, errKind
	}
	if err != nil || size.Width <= 0 || size.Height <= 0 {
		return nil, errKind
	}
	if int64(size.Width)*int64(size.Height) > maxPixels {
		return nil, errLarge
	}
	if decode == nil {
		return data, nil // the standard library has no WebP: the original stays, within the limits
	}
	img, err := decode()
	if err != nil {
		return nil, errKind
	}
	small := scale(img)
	var out bytes.Buffer
	if small.Opaque() {
		err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 82})
	} else {
		err = png.Encode(&out, small)
	}
	return out.Bytes(), err
}

// scale gives each new pixel the average of the old ones under it; a small picture keeps its size.
func scale(img image.Image) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw := min(w, wide)
	nh := max(1, h*nw/w)
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := range nw {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var r, g, bl, a uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb, pa := img.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r, g, bl, a = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa)
				}
			}
			n := uint64((y1 - y0) * (x1 - x0))
			out.Set(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: uint16(a / n)})
		}
	}
	return out
}

// webpSize reads the size from the first chunk of a WebP file; 0, 0 when it is not there.
func webpSize(data []byte) (int, int) {
	if len(data) < 30 {
		return 0, 0
	}
	le16 := binary.LittleEndian.Uint16
	switch body := data[20:]; string(data[12:16]) {
	case "VP8X":
		return int(uint32(body[4])|uint32(body[5])<<8|uint32(body[6])<<16) + 1, int(uint32(body[7])|uint32(body[8])<<8|uint32(body[9])<<16) + 1
	case "VP8L":
		bits := binary.LittleEndian.Uint32(body[1:])
		return int(bits&0x3fff) + 1, int(bits>>14&0x3fff) + 1
	case "VP8 ":
		return int(le16(body[6:]) & 0x3fff), int(le16(body[8:]) & 0x3fff)
	}
	return 0, 0
}
