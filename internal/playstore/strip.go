package playstore

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"

	"github.com/CommandemAI/commandem/internal/store"
)

// StripAlpha rewrites a PNG as 24-bit RGB when it carries an alpha channel
// (adb screencap emits RGBA). It reports whether the file changed. A frame
// with a truly transparent pixel is refused: flattening it would invent
// pixels, so the capture must be redone instead.
func StripAlpha(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if !pngHasAlpha(data) {
		return false, nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	b := src.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, src, b.Min, draw.Src)
	for i := 3; i < len(dst.Pix); i += 4 {
		if dst.Pix[i] != 0xff {
			return false, fmt.Errorf("%s: has transparent pixels; redo the capture instead of flattening it", path)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil { // opaque RGBA encodes as RGB (color type 2)
		return false, err
	}
	return true, store.WriteAtomic(path, out.Bytes(), 0o644)
}
