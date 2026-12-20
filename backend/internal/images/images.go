// Package images checks uploaded pictures and, when settings ask for it, scales them down and strips
// their metadata (EXIF: GPS position, camera, ...).
//
// Rules: PNG, JPEG, GIF and WebP only. GIFs are kept exactly as uploaded (resizing would break
// animations). JPEG orientation from EXIF is applied before the EXIF is dropped. WebP that has to be
// changed is saved as PNG (if it has transparency) or JPEG, since Go can't write WebP.
package images

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"

	_ "image/gif" // registers GIF for DecodeConfig

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers WebP
)

// Options are the IMAGE_* settings.
type Options struct {
	Resize          bool
	MaxPx           int
	JPEGQuality     int
	StripMetadata   bool
	MaxSourcePixels int
}

// Result describes the final image.
type Result struct {
	MIME    string
	Ext     string // file name extension matching MIME, e.g. ".jpg"
	Width   int
	Height  int
	Changed bool // true: the final image was written to dst; false: src is kept as it is
}

var (
	ErrNotImage = errors.New("not a PNG, JPEG, GIF or WebP image")
	ErrTooLarge = errors.New("image has too many pixels")
)

// one image at a time: decoding a large photo takes a lot of memory
var slot = make(chan struct{}, 1)

// Sniff returns the image MIME type of the first bytes, or "" if it isn't a supported image.
func Sniff(head []byte) string {
	switch t := http.DetectContentType(head); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return t
	}
	return ""
}

var extOf = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// Process checks src and, if it has to change, writes the new image to dst.
func Process(src, dst string, o Options) (Result, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return Result{}, err
	}
	mime := Sniff(data)
	if mime == "" {
		return Result{}, ErrNotImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Result{}, ErrNotImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > o.MaxSourcePixels {
		return Result{}, ErrTooLarge
	}
	res := Result{MIME: mime, Ext: extOf[mime], Width: cfg.Width, Height: cfg.Height}
	needResize := o.Resize && max(cfg.Width, cfg.Height) > o.MaxPx

	switch mime {
	case "image/gif":
		return res, nil

	case "image/png":
		if needResize {
			return encodeAs(data, dst, "image/png", o, 1)
		}
		if o.StripMetadata {
			clean, dropped, err := stripPNG(data)
			if err != nil {
				return Result{}, ErrNotImage
			}
			if dropped {
				if err := os.WriteFile(dst, clean, 0o640); err != nil {
					return Result{}, err
				}
				res.Changed = true
			}
		}
		return res, nil

	case "image/jpeg":
		orient, hasMeta := scanJPEG(data)
		if !needResize && !(o.StripMetadata && hasMeta) {
			return res, nil
		}
		return encodeAs(data, dst, "image/jpeg", o, orient)

	default: // image/webp
		if !needResize && !(o.StripMetadata && webpHasMetadata(data)) {
			return res, nil
		}
		return encodeAs(data, dst, "", o, 1)
	}
}

// encodeAs decodes data, scales it down if needed, applies the EXIF orientation and writes it as
// mime ("" = PNG when there is transparency, else JPEG).
func encodeAs(data []byte, dst, mime string, o Options, orient int) (Result, error) {
	slot <- struct{}{}
	defer func() { <-slot }()

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Result{}, ErrNotImage
	}
	img := toNRGBA(src)
	if o.Resize && max(img.Rect.Dx(), img.Rect.Dy()) > o.MaxPx {
		img = scale(img, o.MaxPx)
	}
	img = orientate(img, orient)
	if mime == "" {
		mime = "image/jpeg"
		if !img.Opaque() {
			mime = "image/png"
		}
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return Result{}, err
	}
	if mime == "image/png" {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img)
	} else {
		err = jpeg.Encode(f, img, &jpeg.Options{Quality: o.JPEGQuality})
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return Result{}, fmt.Errorf("write image: %w", err)
	}
	return Result{MIME: mime, Ext: extOf[mime], Width: img.Rect.Dx(), Height: img.Rect.Dy(), Changed: true}, nil
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Rect, src, b.Min, draw.Src)
	return dst
}

// scale shrinks img so its longer side is maxPx, keeping the ratio.
func scale(img *image.NRGBA, maxPx int) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	nw, nh := maxPx, maxPx
	if w >= h {
		nh = max(1, h*maxPx/w)
	} else {
		nw = max(1, w*maxPx/h)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Rect, img, img.Rect, xdraw.Src, nil)
	return dst
}

// orientate applies an EXIF orientation (1–8) so the picture shows the right way up.
func orientate(img *image.NRGBA, o int) *image.NRGBA {
	if o < 2 || o > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dw, dh := w, h
	if o >= 5 { // 5–8 swap width and height
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			si := img.PixOffset(x, y)
			di := dst.PixOffset(nx, ny)
			copy(dst.Pix[di:di+4], img.Pix[si:si+4])
		}
	}
	return dst
}

// scanJPEG reads the JPEG segments before the image data: the EXIF orientation (1 if none) and
// whether there is any metadata (EXIF/XMP in APP1, Photoshop/IPTC in APP13, comments).
func scanJPEG(data []byte) (orient int, hasMeta bool) {
	orient = 1
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return
		}
		marker := data[i+1]
		if marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			i += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // image data starts / end
			return
		}
		size := int(data[i+2])<<8 | int(data[i+3])
		if size < 2 || i+2+size > len(data) {
			return
		}
		seg := data[i+4 : i+2+size]
		switch {
		case marker == 0xE1:
			hasMeta = true
			if bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				if o := exifOrientation(seg[6:]); o != 0 {
					orient = o
				}
			}
		case marker == 0xFE || (marker >= 0xE3 && marker <= 0xEF && marker != 0xEE):
			// COM and APP3–APP15 (APP13 = Photoshop/IPTC). Not metadata: APP0 (JFIF), APP2 (ICC colour
			// profile) and APP14 (Adobe colour transform, needed to decode some files).
			hasMeta = true
		}
		i += 2 + size
	}
	return
}

// exifOrientation reads tag 0x0112 from a TIFF block (0 if missing).
func exifOrientation(t []byte) int {
	if len(t) < 8 {
		return 0
	}
	var u16 func([]byte) int
	var u32 func([]byte) int
	switch string(t[:2]) {
	case "II":
		u16 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 }
		u32 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 | int(b[3])<<24 }
	case "MM":
		u16 = func(b []byte) int { return int(b[1]) | int(b[0])<<8 }
		u32 = func(b []byte) int { return int(b[3]) | int(b[2])<<8 | int(b[1])<<16 | int(b[0])<<24 }
	default:
		return 0
	}
	off := u32(t[4:8])
	if off < 8 || off+2 > len(t) {
		return 0
	}
	n := u16(t[off : off+2])
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 0
		}
		if u16(t[e:e+2]) == 0x0112 {
			v := u16(t[e+8 : e+10])
			if v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}

// stripPNG removes the ancillary chunks that can carry metadata (text, EXIF, time), keeping
// everything needed to show the image the same (palette, transparency, colour, gamma, pixel size).
func stripPNG(data []byte) ([]byte, bool, error) {
	sig := []byte("\x89PNG\r\n\x1a\n")
	if !bytes.HasPrefix(data, sig) {
		return nil, false, ErrNotImage
	}
	keep := map[string]bool{"IHDR": true, "PLTE": true, "IDAT": true, "IEND": true, "tRNS": true, "cHRM": true,
		"gAMA": true, "iCCP": true, "sBIT": true, "sRGB": true, "bKGD": true, "pHYs": true, "acTL": true,
		"fcTL": true, "fdAT": true, "cICP": true, "mDCv": true, "cLLi": true}
	var out bytes.Buffer
	out.Write(sig)
	dropped := false
	r := bytes.NewReader(data[len(sig):])
	for {
		var head [8]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			if err == io.EOF {
				break
			}
			return nil, false, err
		}
		n := int(head[0])<<24 | int(head[1])<<16 | int(head[2])<<8 | int(head[3])
		if n < 0 || n > r.Len()-4 {
			return nil, false, ErrNotImage
		}
		body := make([]byte, n+4) // data + CRC
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, false, err
		}
		typ := string(head[4:8])
		if keep[typ] {
			out.Write(head[:])
			out.Write(body)
		} else {
			dropped = true
		}
		if typ == "IEND" {
			break
		}
	}
	return out.Bytes(), dropped, nil
}

// webpHasMetadata looks for EXIF or XMP chunks in a WebP (RIFF) file.
func webpHasMetadata(data []byte) bool {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return false
	}
	for i := 12; i+8 <= len(data); {
		id := string(data[i : i+4])
		size := int(data[i+4]) | int(data[i+5])<<8 | int(data[i+6])<<16 | int(data[i+7])<<24
		if id == "EXIF" || id == "XMP " {
			return true
		}
		if size < 0 {
			return false
		}
		i += 8 + size + size%2
	}
	return false
}
