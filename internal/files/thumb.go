package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // decoder
	"image/jpeg"
	_ "image/png" // decoder
	"io"
	"net/http"
	"os"
	"slices"
)

const (
	thumbWidth  = 480
	maxPixels   = 60_000_000
	maxRawImage = 2 << 20
)

var errNoThumb = errors.New("this picture can't be shown small")

// The formats Go can't decode go to the browser as they are, when they are small.
var rawImage = map[string]string{"webp": "image/webp", "avif": "image/avif"}

// Thumb answers with a small copy of a photo, made once and kept.
func (s *Store) Thumb(w http.ResponseWriter, r *http.Request, p string) error {
	f, info, err := s.Open(p, false)
	if err != nil {
		return err
	}
	defer f.Close()
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "private, max-age=86400")
	if kind, ok := rawImage[ext(p)]; ok && info.Size() <= maxRawImage {
		h.Set("Content-Type", kind)
		http.ServeContent(w, r, "", info.ModTime(), f)
		return nil
	}
	if !slices.Contains([]string{"jpg", "jpeg", "png", "gif"}, ext(p)) {
		return errNoThumb
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d", clean(p), info.Size(), info.ModTime().UnixNano()))
	kept := s.state("thumbs", hex.EncodeToString(sum[:16])+".jpg")
	raw, err := os.ReadFile(kept)
	if err != nil {
		if raw, err = s.shrink(f); err != nil {
			return err
		}
		_ = os.WriteFile(kept, raw, 0o600)
	}
	h.Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", info.ModTime(), bytes.NewReader(raw))
	return nil
}

func (s *Store) shrink(f io.ReadSeeker) ([]byte, error) {
	s.thumbs <- struct{}{}
	defer func() { <-s.thumbs }()
	cfg, format, err := image.DecodeConfig(f)
	// A tiny file can claim a picture that fills the memory.
	if err != nil || cfg.Width*cfg.Height > maxPixels || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errNoThumb
	}
	turn := 1
	if format == "jpeg" {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		head := make([]byte, 128<<10)
		n, _ := io.ReadFull(f, head)
		turn = orientation(head[:n])
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, errNoThumb
	}
	var out bytes.Buffer
	err = jpeg.Encode(&out, scaled(img, turn), &jpeg.Options{Quality: 80})
	return out.Bytes(), err
}

// scaled averages the pixels behind each small one, turned the way the camera was held.
func scaled(img image.Image, turn int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if turn >= 5 {
		w, h = h, w
	}
	tw, th := min(thumbWidth, w), h
	if w > thumbWidth {
		th = max(1, h*thumbWidth/w)
	}
	out := image.NewRGBA(image.Rect(0, 0, tw, th))
	for y := range th {
		y0, y1 := y*h/th, max(y*h/th+1, (y+1)*h/th)
		for x := range tw {
			x0, x1 := x*w/tw, max(x*w/tw+1, (x+1)*w/tw)
			// At most 4 by 4 samples: more cost time and show no difference at this size.
			sx, sy := max(1, (x1-x0)/4), max(1, (y1-y0)/4)
			var r, g, bl, n uint32
			for yy := y0; yy < y1; yy += sy {
				for xx := x0; xx < x1; xx += sx {
					ix, iy := turned(xx, yy, w, h, turn)
					cr, cg, cb, ca := img.At(b.Min.X+ix, b.Min.Y+iy).RGBA()
					// See-through parts become the grey of the tiles instead of black.
					back := (0xffff - ca) >> 8 * 0x2a
					r, g, bl, n = r+(cr+back)>>8, g+(cg+back)>>8, bl+(cb+back)>>8, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(min(255, r/n)), uint8(min(255, g/n)), uint8(min(255, bl/n)), 255})
		}
	}
	return out
}

// turned maps a pixel of the upright w by h picture to the stored one, per EXIF orientation.
func turned(x, y, w, h, turn int) (int, int) {
	switch turn {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, w - 1 - x
	case 7:
		return h - 1 - y, w - 1 - x
	case 8:
		return h - 1 - y, x
	}
	return x, y
}

// orientation reads the EXIF orientation of a JPEG, 1 when it has none.
func orientation(b []byte) int {
	for at := 2; at+4 <= len(b) && b[at] == 0xff; {
		size := int(binary.BigEndian.Uint16(b[at+2:]))
		end := at + 2 + size
		if b[at+1] == 0xda || size < 2 || end > len(b) {
			return 1
		}
		if part := b[at+4 : end]; b[at+1] == 0xe1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")) {
			return tiffOrientation(part[6:])
		}
		at = end
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if t[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int(order.Uint32(t[4:]))
	if at < 8 || at+2 > len(t) {
		return 1
	}
	for i := range int(order.Uint16(t[at:])) {
		tag := at + 2 + i*12
		if tag+12 > len(t) {
			return 1
		}
		if order.Uint16(t[tag:]) == 0x0112 {
			if v := int(order.Uint16(t[tag+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
