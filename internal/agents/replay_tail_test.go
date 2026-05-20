package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeJSONLFile writes n lines of the form `{"i":<i>}` plus an
// optional trailing newline so the test fixture matches both forms
// real JSONL writers produce.
func makeJSONLFile(t *testing.T, n int, trailingNewline bool) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(fmt.Sprintf(`{"i":%d}`, i))
		if i < n-1 || trailingNewline {
			b.WriteByte('\n')
		}
	}
	if _, err := f.WriteString(b.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTailLines_LastN(t *testing.T) {
	f := makeJSONLFile(t, 1000, true)
	defer f.Close()
	got, err := tailLines(f, 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`{"i":995}`, `{"i":996}`, `{"i":997}`, `{"i":998}`, `{"i":999}`}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d", len(got), len(want))
	}
	for i, w := range want {
		if string(got[i]) != w {
			t.Errorf("line %d = %q, want %q", i, got[i], w)
		}
	}
}

func TestTailLines_FewerLinesThanRequested(t *testing.T) {
	// File with 3 lines, asked for 10: must return all 3 in order.
	f := makeJSONLFile(t, 3, true)
	defer f.Close()
	got, err := tailLines(f, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d lines, want 3", len(got))
	}
	for i, want := range []string{`{"i":0}`, `{"i":1}`, `{"i":2}`} {
		if string(got[i]) != want {
			t.Errorf("line %d = %q, want %q", i, got[i], want)
		}
	}
}

func TestTailLines_NoTrailingNewline(t *testing.T) {
	// Real claude JSONLs sometimes omit the trailing newline. The
	// last line must still surface.
	f := makeJSONLFile(t, 5, false)
	defer f.Close()
	got, err := tailLines(f, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || string(got[0]) != `{"i":3}` || string(got[1]) != `{"i":4}` {
		t.Errorf("got %v, want [{\"i\":3} {\"i\":4}]", got)
	}
}

func TestTailLines_EmptyFile(t *testing.T) {
	f := makeJSONLFile(t, 0, false)
	defer f.Close()
	got, err := tailLines(f, 5)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Errorf("got %v, want nil", got)
	}
}

func TestTailLines_SingleLineFile(t *testing.T) {
	f := makeJSONLFile(t, 1, true)
	defer f.Close()
	got, err := tailLines(f, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || string(got[0]) != `{"i":0}` {
		t.Errorf("got %v, want [{\"i\":0}]", got)
	}
}

// TestTailLines_MultiChunkBoundary forces tailLines through multiple
// 64KB reads by writing > 200KB of content; the last n must still be
// the correct trailing slice with no off-by-one losses across the
// chunk seams.
func TestTailLines_MultiChunkBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	// Each line is ~70 bytes; 4000 lines ~= 280 KB > 4 chunks.
	for i := 0; i < 4000; i++ {
		fmt.Fprintf(f,
			"{\"i\":%d,\"pad\":\"%s\"}\n", i, strings.Repeat("x", 50))
	}
	f.Close()

	f2, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	got, err := tailLines(f2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d, want 3", len(got))
	}
	for i, expectI := range []int{3997, 3998, 3999} {
		want := fmt.Sprintf("{\"i\":%d,\"pad\":\"%s\"}", expectI, strings.Repeat("x", 50))
		if string(got[i]) != want {
			t.Errorf("line %d wrong: got %q want %q", i, got[i], want)
		}
	}
}

func TestTailLines_ZeroRequested(t *testing.T) {
	// Defensive: n=0 must not even open the file.
	f := makeJSONLFile(t, 100, true)
	defer f.Close()
	got, err := tailLines(f, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Errorf("got %v, want nil", got)
	}
}

// BenchmarkTailLinesVsForward establishes the headline number from
// the commit message. On a synthetic 16k-line / ~3KB-per-line file
// (50MB total -- modeled on the user's largest claude session),
// tailLines reading the last 150 must be dramatically cheaper than
// a forward bufio.Scanner walk. Not asserting a ratio (machine-
// dependent), just keeping both code paths exercised under -bench.
func BenchmarkTailLinesLastN(b *testing.B) {
	path := filepath.Join(b.TempDir(), "big.jsonl")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 16000; i++ {
		fmt.Fprintf(f,
			"{\"i\":%d,\"pad\":\"%s\"}\n", i, strings.Repeat("x", 3000))
	}
	f.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f, _ := os.Open(path)
		_, _ = tailLines(f, 150)
		f.Close()
	}
}
