package identity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMonogram(t *testing.T) {
	cases := map[string]string{
		"Polaris":            "P",
		"Stellar Research": "SR",
		"course-b":           "M2",
		"stellar-research": "SR",
		"beacon":             "B",
		"My Oasys":           "MO",
		"a_b_c":              "AB", // caps at two initials
		"":                   "",
		"étude one":          "ÉO", // rune-safe, uppercased
	}
	for name, want := range cases {
		if got := Monogram(name); got != want {
			t.Errorf("Monogram(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestColorDeterministicAndFromPalette(t *testing.T) {
	a, b := Color("Polaris"), Color("Polaris")
	if a != b {
		t.Fatalf("Color not deterministic: %q vs %q", a, b)
	}
	found := false
	for _, p := range palette {
		if a == p {
			found = true
		}
	}
	if !found {
		t.Fatalf("Color(%q) = %q not in palette", "Polaris", a)
	}
	// Different names should (for this fixed set) land on different slots;
	// pin two known-distinct assignments so a palette/hash change is loud.
	if Color("Polaris") == Color("beacon") {
		t.Errorf("Polaris and beacon hash to the same color; palette spread regressed")
	}
}

func TestFindImage(t *testing.T) {
	dir := t.TempDir()
	if got := FindImage(dir, "Polaris"); got != "" {
		t.Fatalf("expected no image, got %q", got)
	}
	png := filepath.Join(dir, "Polaris.png")
	if err := os.WriteFile(png, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FindImage(dir, "Polaris"); got != png {
		t.Fatalf("FindImage = %q, want %q", got, png)
	}
	// jpg fallback when no png
	if err := os.WriteFile(filepath.Join(dir, "beacon.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FindImage(dir, "beacon"); !strings.HasSuffix(got, "beacon.jpg") {
		t.Fatalf("FindImage jpg fallback = %q", got)
	}
	// a name with a path separator must not escape dir
	if got := FindImage(dir, "../evil"); got != "" && !strings.HasPrefix(got, dir) {
		t.Fatalf("FindImage escaped dir: %q", got)
	}
	// empty inputs
	if FindImage("", "Polaris") != "" || FindImage(dir, "") != "" {
		t.Fatal("empty dir/name should resolve to no image")
	}
}
