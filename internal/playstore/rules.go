// Package playstore holds the Google Play store-listing pipeline: per-set
// screenshot rules, the capture manifest, the staleness check, and the
// androidpublisher v3 diff/upload client behind `commandem store`.
package playstore

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image/png"
	"os"
	"strings"
)

// RulesSource is the Play Console page the per-set rules below were read from
// (2026-11-30). Update the rules and this date together when the page changes.
const RulesSource = "https://support.google.com/googleplay/android-developer/answer/9866151"

// MaxImageBytes is Play's 8 MB per-screenshot limit.
const MaxImageBytes = 8 << 20

// Image is the measured facts about one screenshot file.
type Image struct {
	File     string
	Width    int
	Height   int
	Bytes    int64
	Format   string // "png" (the only format this pipeline produces)
	HasAlpha bool
	SHA256   string
}

type ratio struct{ w, h int }

// SetRule is Play's rule for one screenshot set.
type SetRule struct {
	Set       string
	ImageType string // androidpublisher AppImageType; "" when the API has none
	Min, Max  int
	MinSide   int
	MaxSide   int
	Ratios    []ratio
	// MaxLongShort caps long side over short side; 0 means not specified.
	MaxLongShort float64
	Summary      string
}

var setRules = []SetRule{
	{Set: "phone", ImageType: "phoneScreenshots", Min: 2, Max: 8, MinSide: 320, MaxSide: 3840,
		Ratios: []ratio{{9, 16}, {16, 9}}, MaxLongShort: 2.3,
		Summary: "phone: 2 to 8 screenshots, 9:16 or 16:9, each side 320 to 3840 px, long side at most 2.3x short side"},
	{Set: "tablet-7", ImageType: "sevenInchScreenshots", Min: 4, Max: 8, MinSide: 1080, MaxSide: 7680,
		Ratios: []ratio{{9, 16}, {16, 9}}, MaxLongShort: 2.3,
		Summary: "7-inch tablet: 4 to 8 screenshots, 9:16 or 16:9, each side 1080 to 7680 px"},
	{Set: "tablet-10", ImageType: "tenInchScreenshots", Min: 4, Max: 8, MinSide: 1080, MaxSide: 7680,
		Ratios: []ratio{{9, 16}, {16, 9}}, MaxLongShort: 2.3,
		Summary: "10-inch tablet: 4 to 8 screenshots, 9:16 or 16:9, each side 1080 to 7680 px"},
	{Set: "foldable-unfolded-1x1", Min: 3, Max: 8, MinSide: 960, MaxSide: 3840, Ratios: []ratio{{1, 1}},
		Summary: "foldable inner screen: 3 to 8 screenshots, 1:1, each side 960 to 3840 px"},
	{Set: "foldable-unfolded-4x3", Min: 3, Max: 8, MinSide: 960, MaxSide: 3840, Ratios: []ratio{{4, 3}},
		Summary: "foldable inner screen (apps): 3 to 8 screenshots, 4:3 landscape, each side 960 to 3840 px"},
	{Set: "foldable-folded-10x16", Min: 3, Max: 8, MinSide: 960, MaxSide: 3840, Ratios: []ratio{{10, 16}},
		Summary: "foldable outer screen (apps): 3 to 8 screenshots, 10:16 portrait, each side 960 to 3840 px"},
}

// SetNames lists the known sets in capture order.
func SetNames() []string {
	out := make([]string, len(setRules))
	for i, r := range setRules {
		out[i] = r.Set
	}
	return out
}

// RuleFor returns the rule for a set name.
func RuleFor(set string) (SetRule, bool) {
	for _, r := range setRules {
		if r.Set == set {
			return r, true
		}
	}
	return SetRule{}, false
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// RatioString reduces w:h ("1080x1920" -> "9:16").
func RatioString(w, h int) string {
	if w <= 0 || h <= 0 {
		return "0:0"
	}
	g := gcd(w, h)
	return fmt.Sprintf("%d:%d", w/g, h/g)
}

// Check returns every way imgs breaks Play's rule for set; empty means the
// set passes. It is pure so the rule table can be tested without files.
func Check(set string, imgs []Image) []string {
	r, ok := RuleFor(set)
	if !ok {
		return []string{fmt.Sprintf("unknown set %q (known: %s)", set, strings.Join(SetNames(), ", "))}
	}
	var v []string
	if len(imgs) < r.Min || len(imgs) > r.Max {
		v = append(v, fmt.Sprintf("%s needs %d to %d screenshots, has %d", set, r.Min, r.Max, len(imgs)))
	}
	for _, im := range imgs {
		name := im.File
		if im.Format != "png" {
			v = append(v, fmt.Sprintf("%s: format %q is not PNG", name, im.Format))
		}
		if im.HasAlpha {
			v = append(v, fmt.Sprintf("%s: has an alpha channel (Play requires 24-bit PNG, no alpha)", name))
		}
		if im.Bytes > MaxImageBytes {
			v = append(v, fmt.Sprintf("%s: %d bytes exceeds the 8 MB limit", name, im.Bytes))
		}
		for _, side := range []int{im.Width, im.Height} {
			if side < r.MinSide || side > r.MaxSide {
				v = append(v, fmt.Sprintf("%s: %dx%d has a side outside %d to %d px", name, im.Width, im.Height, r.MinSide, r.MaxSide))
				break
			}
		}
		match := false
		for _, rt := range r.Ratios {
			if im.Width*rt.h == im.Height*rt.w {
				match = true
			}
		}
		if !match {
			want := make([]string, len(r.Ratios))
			for i, rt := range r.Ratios {
				want[i] = fmt.Sprintf("%d:%d", rt.w, rt.h)
			}
			v = append(v, fmt.Sprintf("%s: %dx%d is %s, want exactly %s", name, im.Width, im.Height, RatioString(im.Width, im.Height), strings.Join(want, " or ")))
		}
		if r.MaxLongShort > 0 && im.Width > 0 && im.Height > 0 {
			long, short := im.Width, im.Height
			if short > long {
				long, short = short, long
			}
			if float64(long) > r.MaxLongShort*float64(short) {
				v = append(v, fmt.Sprintf("%s: long side exceeds %.1fx the short side", name, r.MaxLongShort))
			}
		}
	}
	return v
}

// InspectPNG measures a PNG file: size, hash and whether it carries alpha
// (an alpha color type, or a tRNS transparency chunk).
func InspectPNG(path string) (Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Image{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Image{}, err
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		return Image{}, fmt.Errorf("%s: not a readable PNG: %w", path, err)
	}
	sum := sha256.Sum256(data)
	return Image{File: path, Width: cfg.Width, Height: cfg.Height, Bytes: int64(len(data)),
		Format: "png", HasAlpha: pngHasAlpha(data), SHA256: hex.EncodeToString(sum[:])}, nil
}

// pngHasAlpha walks the chunks: IHDR color type 4 or 6 is alpha, and a tRNS
// chunk makes the other types transparent too.
func pngHasAlpha(data []byte) bool {
	if len(data) < 33 {
		return false
	}
	if ct := data[25]; ct == 4 || ct == 6 {
		return true
	}
	for p := 8; p+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[p : p+4]))
		typ := string(data[p+4 : p+8])
		if typ == "tRNS" {
			return true
		}
		if typ == "IDAT" || typ == "IEND" {
			return false
		}
		p += 12 + n
	}
	return false
}
