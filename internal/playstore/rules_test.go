package playstore

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePNG(t *testing.T, path string, w, h int, alpha bool) {
	t.Helper()
	var buf bytes.Buffer
	if alpha {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		img.Set(0, 0, color.NRGBA{1, 2, 3, 100})
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
	} else {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := range img.Pix {
			img.Pix[i] = 255
		}
		// png.Encode writes color type 2 (RGB) for fully opaque RGBA.
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func imgs(n, w, h int) []Image {
	out := make([]Image, n)
	for i := range out {
		out[i] = Image{File: "f.png", Width: w, Height: h, Bytes: 1000, Format: "png"}
	}
	return out
}

func TestCheckPhone(t *testing.T) {
	if v := Check("phone", imgs(8, 1080, 1920)); len(v) != 0 {
		t.Fatalf("exact 9:16 x8 must pass: %v", v)
	}
	cases := []struct {
		name string
		in   []Image
		want string
	}{
		{"too few", imgs(1, 1080, 1920), "2 to 8"},
		{"too many", imgs(9, 1080, 1920), "2 to 8"},
		{"2:2.22 not 9:16", imgs(2, 1080, 2400), "9:16"},
		{"side too small", imgs(2, 180, 320), "320"},
		{"side too large", imgs(2, 2160, 3840+16), "3840"},
	}
	for _, c := range cases {
		v := Check("phone", c.in)
		if len(v) == 0 || !strings.Contains(strings.Join(v, "\n"), c.want) {
			t.Errorf("%s: want violation containing %q, got %v", c.name, c.want, v)
		}
	}
	big := imgs(2, 1080, 1920)
	big[0].Bytes = 9 << 20
	big[1].HasAlpha = true
	v := strings.Join(Check("phone", big), "\n")
	if !strings.Contains(v, "8 MB") || !strings.Contains(v, "alpha") {
		t.Errorf("size and alpha violations missing: %s", v)
	}
	jp := imgs(2, 1080, 1920)
	jp[0].Format = "gif"
	if v := Check("phone", jp); len(v) == 0 {
		t.Error("gif must be refused")
	}
}

func TestCheckLargeScreenAndFoldable(t *testing.T) {
	if v := Check("tablet-7", imgs(4, 1080, 1920)); len(v) != 0 {
		t.Fatalf("tablet-7 4x 9:16: %v", v)
	}
	if v := Check("tablet-7", imgs(3, 1080, 1920)); len(v) == 0 {
		t.Error("tablet needs at least 4")
	}
	if v := Check("tablet-10", imgs(8, 2560, 1440)); len(v) != 0 {
		t.Fatalf("tablet-10 16:9: %v", v)
	}
	if v := Check("tablet-10", imgs(4, 720, 1280)); len(v) == 0 {
		t.Error("tablet sides must be at least 1080")
	}
	if v := Check("foldable-unfolded-1x1", imgs(3, 2208, 2208)); len(v) != 0 {
		t.Fatalf("1:1: %v", v)
	}
	if v := Check("foldable-unfolded-1x1", imgs(3, 2208, 1656)); len(v) == 0 {
		t.Error("4:3 must not pass the 1:1 set")
	}
	if v := Check("foldable-unfolded-4x3", imgs(3, 2208, 1656)); len(v) != 0 {
		t.Fatalf("4:3: %v", v)
	}
	if v := Check("foldable-folded-10x16", imgs(3, 1080, 1728)); len(v) != 0 {
		t.Fatalf("10:16: %v", v)
	}
	if v := Check("foldable-folded-10x16", imgs(2, 1080, 1728)); len(v) == 0 {
		t.Error("foldable needs at least 3")
	}
	if v := Check("nonsense", imgs(4, 1, 1)); len(v) == 0 {
		t.Error("unknown set must be a violation")
	}
}

func TestInspectPNGAlpha(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a.png"), filepath.Join(d, "b.png")
	writePNG(t, a, 10, 20, true)
	writePNG(t, b, 10, 20, false)
	ia, err := InspectPNG(a)
	if err != nil || !ia.HasAlpha || ia.Width != 10 || ia.Height != 20 || len(ia.SHA256) != 64 {
		t.Fatalf("alpha png: %+v %v", ia, err)
	}
	ib, err := InspectPNG(b)
	if err != nil || ib.HasAlpha {
		t.Fatalf("opaque png flagged alpha: %+v %v", ib, err)
	}
	if err := os.WriteFile(filepath.Join(d, "c.png"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectPNG(filepath.Join(d, "c.png")); err == nil {
		t.Fatal("garbage must error")
	}
}

// writeOpaqueRGBA writes a color-type-6 PNG whose pixels are all opaque, the
// shape adb screencap produces.
func writeOpaqueRGBA(t *testing.T, path string, w, h int) {
	t.Helper()
	var raw bytes.Buffer
	for y := 0; y < h; y++ {
		raw.WriteByte(0)
		for x := 0; x < w; x++ {
			raw.Write([]byte{10, 20, 30, 255})
		}
	}
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(raw.Bytes())
	zw.Close()
	chunk := func(typ string, data []byte) []byte {
		var c bytes.Buffer
		binary.Write(&c, binary.BigEndian, uint32(len(data)))
		c.WriteString(typ)
		c.Write(data)
		binary.Write(&c, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(typ), data...)))
		return c.Bytes()
	}
	ihdr := new(bytes.Buffer)
	binary.Write(ihdr, binary.BigEndian, uint32(w))
	binary.Write(ihdr, binary.BigEndian, uint32(h))
	ihdr.Write([]byte{8, 6, 0, 0, 0})
	var f bytes.Buffer
	f.WriteString("\x89PNG\r\n\x1a\n")
	f.Write(chunk("IHDR", ihdr.Bytes()))
	f.Write(chunk("IDAT", z.Bytes()))
	f.Write(chunk("IEND", nil))
	if err := os.WriteFile(path, f.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStripAlpha(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.png")
	writeOpaqueRGBA(t, p, 4, 4)
	if im, _ := InspectPNG(p); !im.HasAlpha {
		t.Fatal("fixture must start with an alpha channel")
	}
	changed, err := StripAlpha(p)
	if err != nil || !changed {
		t.Fatalf("strip: changed=%v err=%v", changed, err)
	}
	if im, _ := InspectPNG(p); im.HasAlpha || im.Width != 4 {
		t.Fatalf("alpha survived: %+v", im)
	}
	if changed, _ := StripAlpha(p); changed {
		t.Fatal("second strip must be a no-op")
	}
	// Translucent pixels are refused, never silently flattened.
	q := filepath.Join(d, "b.png")
	writePNG(t, q, 4, 4, true)
	if _, err := StripAlpha(q); err == nil || !strings.Contains(err.Error(), "transparent") {
		t.Fatalf("translucent frame must be refused: %v", err)
	}
}
