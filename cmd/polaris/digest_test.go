package main

import (
	"testing"
)

func TestParseDiffstatLine(t *testing.T) {
	tests := []struct {
		line                string
		wantF, wantI, wantD int
	}{
		{
			" 3 files changed, 45 insertions(+), 12 deletions(-)",
			3, 45, 12,
		},
		{
			" 1 file changed, 10 insertions(+)",
			1, 10, 0,
		},
		{
			" 2 files changed, 5 deletions(-)",
			2, 0, 5,
		},
		{
			" 1 file changed, 1 insertion(+), 1 deletion(-)",
			1, 1, 1,
		},
		{"", 0, 0, 0},
	}
	for _, tt := range tests {
		f, i, d := parseDiffstatLine(tt.line)
		if f != tt.wantF || i != tt.wantI || d != tt.wantD {
			t.Errorf("parseDiffstatLine(%q) = (%d, %d, %d), want (%d, %d, %d)",
				tt.line, f, i, d, tt.wantF, tt.wantI, tt.wantD)
		}
	}
}

func TestParseDiffstatMultiLine(t *testing.T) {
	raw := ` 3 files changed, 45 insertions(+), 12 deletions(-)

 1 file changed, 10 insertions(+)
`
	f, i, d := parseDiffstat(raw)
	if f != 4 || i != 55 || d != 12 {
		t.Errorf("parseDiffstat multi-line = (%d, %d, %d), want (4, 55, 12)", f, i, d)
	}
}

func TestParseDiffstatEmpty(t *testing.T) {
	f, i, d := parseDiffstat("")
	if f != 0 || i != 0 || d != 0 {
		t.Errorf("parseDiffstat empty = (%d, %d, %d), want (0, 0, 0)", f, i, d)
	}
}

// TestParsePeriodReuseFromTime verifies that parsePeriod (defined in
// time.go) works for digest's default period. This is a cross-file
// sanity check (both commands share the same function).
func TestParsePeriodReuseFromTime(t *testing.T) {
	_, err := parsePeriod("7d")
	if err != nil {
		t.Fatalf("parsePeriod(7d) failed: %v", err)
	}
	_, err = parsePeriod("30d")
	if err != nil {
		t.Fatalf("parsePeriod(30d) failed: %v", err)
	}
}
