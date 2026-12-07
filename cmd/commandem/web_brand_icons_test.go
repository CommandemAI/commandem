package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Mission m-10ee9e67: the web app and PWA must show the Commandem robot, not a
// runtime-drawn star. Each icon route is compared with the brand master
// (ios/Sources/Assets.xcassets/AppIcon.appiconset/icon-1024.png) by size, by
// the green antenna dot (the robot's distinctive mark) and by overall closeness.

func decodeRGBA(t *testing.T, b []byte) *image.RGBA {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not a decodable image: %v", err)
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}

func brandMaster(t *testing.T) *image.RGBA {
	t.Helper()
	p := filepath.Join("..", "..", "ios", "Sources", "Assets.xcassets", "AppIcon.appiconset", "icon-1024.png")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("brand master: %v", err)
	}
	return decodeRGBA(t, b)
}

func rgbAt(img *image.RGBA, fx, fy float64) color.RGBA {
	b := img.Bounds()
	x := b.Min.X + int(fx*float64(b.Dx()))
	y := b.Min.Y + int(fy*float64(b.Dy()))
	return img.RGBAAt(x, y)
}

// brandMismatch returns "" when img is the brand image at its own size, else why not.
func brandMismatch(img, master *image.RGBA, size int) string {
	if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
		return "wrong size"
	}
	// The robot's antenna dot is green; a star on a dark plate has nothing there.
	dot := rgbAt(img, 0.5, 165.0/1024)
	if !(int(dot.G) > int(dot.R)+60 && int(dot.G) > int(dot.B)) {
		return "no green antenna dot"
	}
	// Overall closeness on a coarse grid (the master is downscaled, so allow blur).
	var sum, n float64
	for gy := 0; gy < 16; gy++ {
		for gx := 0; gx < 16; gx++ {
			fx, fy := (float64(gx)+0.5)/16, (float64(gy)+0.5)/16
			a, b := rgbAt(img, fx, fy), rgbAt(master, fx, fy)
			d := absInt(int(a.R)-int(b.R)) + absInt(int(a.G)-int(b.G)) + absInt(int(a.B)-int(b.B))
			sum += float64(d) / 3
			n++
		}
	}
	if mean := sum / n; mean > 20 {
		return "too far from the brand master"
	}
	return ""
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestWebIconsAreTheBrandRobot(t *testing.T) {
	master := brandMaster(t)
	s := newTestWebServer(t)
	for path, size := range map[string]int{"/icon-192.png": 192, "/icon-512.png": 512, "/apple-touch-icon.png": 180} {
		w := webReq(t, s, "GET", path, "", "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); ct != "image/png" {
			t.Errorf("%s: Content-Type %q, want image/png", path, ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=86400" {
			t.Errorf("%s: Cache-Control %q", path, cc)
		}
		if why := brandMismatch(decodeRGBA(t, w.Body.Bytes()), master, size); why != "" {
			t.Errorf("%s is not the Commandem robot: %s", path, why)
		}
	}
}

// The check must be able to fail: a flat dark plate, and the master itself at the wrong size, are rejected.
func TestBrandIconCheckRejectsNonBrandImages(t *testing.T) {
	master := brandMaster(t)
	flat := image.NewRGBA(image.Rect(0, 0, 192, 192))
	draw.Draw(flat, flat.Bounds(), &image.Uniform{color.RGBA{0x1a, 0x1a, 0x2e, 0xff}}, image.Point{}, draw.Src)
	if brandMismatch(flat, master, 192) == "" {
		t.Error("a flat dark plate passed as the brand icon")
	}
	if brandMismatch(master, master, 192) == "" {
		t.Error("a 1024px master passed as the 192px icon")
	}
}
