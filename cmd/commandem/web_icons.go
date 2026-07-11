package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

// The PWA needs real home-screen icons for "Add to Home Screen" to produce a
// proper app tile. Rather than commit binary PNG assets (churn + iCloud
// conflicted-copy risk, per the hygiene doctrine), we RENDER them at runtime
// with the stdlib image/png -- a north-star mark (Commandem) on the app's dark
// theme background. No dependency, no committed bytes. Generated once on first
// request and cached (the web server is long-lived, so the ~one-time draw cost
// never touches the hot-path CLI).

// icon colors, matched to the web theme (--bg #1a1a2e).
var (
	iconBG   = color.RGBA{0x1a, 0x1a, 0x2e, 0xff} // theme background (full-bleed for maskable)
	iconStar = color.RGBA{0xe9, 0xf0, 0xff, 0xff} // near-white, faint cool cast
)

var (
	iconOnce                    sync.Once
	icon192, icon512, iconApple []byte
)

// webIcons returns the three cached PNGs (192, 512, and the 180px
// apple-touch-icon), generating them on the first call.
func webIcons() (i192, i512, iApple []byte) {
	iconOnce.Do(func() {
		icon192 = starIconPNG(192)
		icon512 = starIconPNG(512)
		iconApple = starIconPNG(180)
	})
	return icon192, icon512, iconApple
}

// starIconPNG renders a size×size PNG: a 4-point north star centered on the
// theme background, 3× supersampled for anti-aliased edges. The star radius is
// kept inside the ~80% maskable safe zone so a circular/squircle crop never
// clips the points.
func starIconPNG(size int) []byte {
	const ss = 3 // supersample factor for edge anti-aliasing
	W := float64(size * ss)
	cx, cy := W/2, W/2
	outer := W * 0.38 // within the 80% maskable safe zone (radius <= 0.40)
	inner := outer * 0.36

	// 8 vertices: tips at up/right/down/left (multiples of 90deg), valleys at
	// the 45deg offsets. Screen coords (y grows downward).
	pts := make([][2]float64, 8)
	for i := 0; i < 8; i++ {
		ang := -math.Pi/2 + float64(i)*math.Pi/4 // start pointing up
		r := outer
		if i%2 == 1 {
			r = inner
		}
		pts[i] = [2]float64{cx + r*math.Cos(ang), cy + r*math.Sin(ang)}
	}

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	inv := 1.0 / float64(ss*ss)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			hits := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(px*ss+sx) + 0.5
					y := float64(py*ss+sy) + 0.5
					if pointInPoly(pts, x, y) {
						hits++
					}
				}
			}
			a := float64(hits) * inv
			img.SetRGBA(px, py, blendOver(iconBG, iconStar, a))
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// pointInPoly is a standard ray-casting even-odd test.
func pointInPoly(pts [][2]float64, x, y float64) bool {
	in := false
	n := len(pts)
	j := n - 1
	for i := 0; i < n; i++ {
		xi, yi := pts[i][0], pts[i][1]
		xj, yj := pts[j][0], pts[j][1]
		if (yi > y) != (yj > y) {
			xint := (xj-xi)*(y-yi)/(yj-yi) + xi
			if x < xint {
				in = !in
			}
		}
		j = i
	}
	return in
}

// blendOver composites fg over bg at alpha a (0..1), returning an opaque pixel.
func blendOver(bg, fg color.RGBA, a float64) color.RGBA {
	if a <= 0 {
		return bg
	}
	if a >= 1 {
		return fg
	}
	mix := func(b, f uint8) uint8 {
		return uint8(float64(b)*(1-a) + float64(f)*a + 0.5)
	}
	return color.RGBA{mix(bg.R, fg.R), mix(bg.G, fg.G), mix(bg.B, fg.B), 0xff}
}
