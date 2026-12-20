package images

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

var opts = Options{Resize: true, MaxPx: 100, JPEGQuality: 85, StripMetadata: true, MaxSourcePixels: 50_000_000}

func testImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 100, 255})
		}
	}
	return img
}

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func pngBytes(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withTextChunk inserts a tEXt chunk after IHDR.
func withTextChunk(data []byte) []byte {
	body := []byte("Comment\x00secret location")
	var chunk bytes.Buffer
	binary.Write(&chunk, binary.BigEndian, uint32(len(body)))
	chunk.WriteString("tEXt")
	chunk.Write(body)
	crc := crc32.ChecksumIEEE(append([]byte("tEXt"), body...))
	binary.Write(&chunk, binary.BigEndian, crc)
	ihdrEnd := 8 + 8 + 13 + 4
	out := append([]byte{}, data[:ihdrEnd]...)
	out = append(out, chunk.Bytes()...)
	return append(out, data[ihdrEnd:]...)
}

func TestSmallPNGUnchanged(t *testing.T) {
	src := write(t, "a.png", pngBytes(t, testImage(50, 40)))
	res, err := Process(src, src+".out", opts)
	if err != nil || res.Changed || res.Width != 50 || res.MIME != "image/png" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestPNGMetadataStripped(t *testing.T) {
	src := write(t, "a.png", withTextChunk(pngBytes(t, testImage(50, 40))))
	dst := src + ".out"
	res, err := Process(src, dst, opts)
	if err != nil || !res.Changed {
		t.Fatalf("%+v %v", res, err)
	}
	out, _ := os.ReadFile(dst)
	if bytes.Contains(out, []byte("secret location")) {
		t.Fatal("text chunk kept")
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Fatal("stripped PNG doesn't decode:", err)
	}
}

func TestLargeJPEGResized(t *testing.T) {
	var b bytes.Buffer
	jpeg.Encode(&b, testImage(400, 200), nil)
	src := write(t, "a.jpg", b.Bytes())
	dst := src + ".out"
	res, err := Process(src, dst, opts)
	if err != nil || !res.Changed || res.Width != 100 || res.Height != 50 || res.MIME != "image/jpeg" {
		t.Fatalf("%+v %v", res, err)
	}
	cfg, err := jpeg.DecodeConfig(mustOpen(t, dst))
	if err != nil || cfg.Width != 100 || cfg.Height != 50 {
		t.Fatalf("written image %dx%d %v", cfg.Width, cfg.Height, err)
	}
}

func TestResizeOff(t *testing.T) {
	var b bytes.Buffer
	jpeg.Encode(&b, testImage(400, 200), nil)
	src := write(t, "a.jpg", b.Bytes())
	o := opts
	o.Resize = false
	res, err := Process(src, src+".out", o)
	if err != nil || res.Changed || res.Width != 400 {
		t.Fatalf("%+v %v", res, err)
	}
}

// exifJPEG adds an APP1 EXIF segment with the given orientation to a JPEG.
func exifJPEG(t *testing.T, img image.Image, orientation uint16) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	data := b.Bytes()
	var tiff bytes.Buffer
	tiff.WriteString("MM\x00\x2a")
	binary.Write(&tiff, binary.BigEndian, uint32(8))
	binary.Write(&tiff, binary.BigEndian, uint16(1))      // one entry
	binary.Write(&tiff, binary.BigEndian, uint16(0x0112)) // orientation
	binary.Write(&tiff, binary.BigEndian, uint16(3))      // SHORT
	binary.Write(&tiff, binary.BigEndian, uint32(1))
	binary.Write(&tiff, binary.BigEndian, orientation)
	binary.Write(&tiff, binary.BigEndian, uint16(0))
	binary.Write(&tiff, binary.BigEndian, uint32(0))
	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xFF, 0xE1, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}
	seg = append(seg, payload...)
	out := append([]byte{}, data[:2]...)
	out = append(out, seg...)
	return append(out, data[2:]...)
}

func TestJPEGOrientationAppliedAndExifDropped(t *testing.T) {
	src := write(t, "a.jpg", exifJPEG(t, testImage(80, 40), 6)) // 6 = rotate 90° clockwise
	dst := src + ".out"
	res, err := Process(src, dst, opts)
	if err != nil || !res.Changed || res.Width != 40 || res.Height != 80 {
		t.Fatalf("%+v %v", res, err)
	}
	out, _ := os.ReadFile(dst)
	if bytes.Contains(out, []byte("Exif\x00\x00")) {
		t.Fatal("EXIF kept")
	}
}

func TestGIFKept(t *testing.T) {
	var b bytes.Buffer
	pal := image.NewPaletted(image.Rect(0, 0, 300, 300), color.Palette{color.Black, color.White})
	gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{pal, pal}, Delay: []int{10, 10}})
	src := write(t, "a.gif", b.Bytes())
	res, err := Process(src, src+".out", opts)
	if err != nil || res.Changed || res.MIME != "image/gif" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestNotImage(t *testing.T) {
	src := write(t, "a.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if _, err := Process(src, src+".out", opts); err != ErrNotImage {
		t.Fatalf("got %v", err)
	}
	src = write(t, "fake.png", []byte("\x89PNG\r\n\x1a\nthis is not really a png"))
	if _, err := Process(src, src+".out", opts); err != ErrNotImage {
		t.Fatalf("got %v", err)
	}
}

func TestTooManyPixels(t *testing.T) {
	src := write(t, "a.png", pngBytes(t, testImage(300, 300)))
	o := opts
	o.MaxSourcePixels = 1000
	if _, err := Process(src, src+".out", o); err != ErrTooLarge {
		t.Fatalf("got %v", err)
	}
}

func mustOpen(t *testing.T, p string) *os.File {
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}
