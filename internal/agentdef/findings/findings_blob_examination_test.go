package findings

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func commitLocationBlob(t *testing.T, f *locationFixture, name, body string) int64 {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	f.git("add", "--", name)
	f.git("commit", "-q", "-m", "private blob examination fixture")
	n, err := strconv.ParseInt(f.git("cat-file", "-s", "HEAD:"+name), 10, 64)
	if err != nil || n != int64(len(body)) {
		t.Fatal("invalid actual blob size", n, err)
	}
	return n
}
func TestValidateAtHEADBlobExaminationCeilings(t *testing.T) {
	const mib = 1024 * 1024
	t.Run("small_healthy", func(t *testing.T) {
		f := newLocationFixture(t)
		got, err := checkLocation(t, f.dir, "regular.go")
		if err != nil || !AllValid(got) {
			t.Fatalf("small healthy: %+v %v", got, err)
		}
	})
	t.Run("late_line_exceeds_single_blob", func(t *testing.T) {
		f := newLocationFixture(t)
		n := commitLocationBlob(t, f, "large.go", strings.Repeat("x", 16*mib)+"\nlast\n")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		got, err := ValidateAtHEAD(ctx, f.dir, []Finding{{File: "large.go", Line: 2, Grade: GradeConfirmed, Detail: "late line"}})
		t.Logf("actual_git_blob_bytes=%d cited_line=2 first_newline_after_bytes=%d all_valid=%t infrastructure_error=%v", n, 16*mib, AllValid(got), err)
		if err == nil || got != nil {
			t.Errorf("inspection beyond16MiB must not produce a location verdict: %+v %v", got, err)
		}
	})
	t.Run("distinct_file_reads_exceed_report", func(t *testing.T) {
		f := newLocationFixture(t)
		body := strings.Repeat("x", 12*mib-3) + "\nx\n"
		var fs []Finding
		var total int64
		for _, name := range []string{"one.go", "two.go", "three.go"} {
			total += commitLocationBlob(t, f, name, body)
			fs = append(fs, Finding{File: name, Line: 2, Grade: GradeConfirmed, Detail: "late line"})
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		got, err := ValidateAtHEAD(ctx, f.dir, fs)
		t.Logf("actual_total_git_blob_bytes=%d perfile=%d all_valid=%t infrastructure_error=%v", total, len(body), AllValid(got), err)
		if err == nil || got != nil {
			t.Errorf("report examination beyond32MiB must not produce location verdicts: %+v %v", got, err)
		}
	})
}

func TestBlobLineCounterBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		chunks                     []string
		limit                      int64
		wantLines                  int
		wantExamined, wantReceived int64
		overflow                   bool
	}{
		{"empty", nil, 0, 0, 0, 0, false},
		{"final_non_newline", []string{"one\n", "two"}, 7, 2, 7, 7, false},
		{"lf_chunk_edges", []string{"one", "\n", "two", "\n"}, 8, 2, 8, 8, false},
		{"exact_bound", []string{"a\nb\n"}, 4, 2, 4, 4, false},
		{"spill_received_not_examined", []string{"a\nb\nextra"}, 4, 2, 4, 9, true},
		{"zero_nonempty", []string{"x"}, 0, 0, 0, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remaining := tc.limit
			cancelled := false
			c := &blobLineCounter{left: tc.limit, reportLeft: &remaining, cancel: func() { cancelled = true }}
			for _, chunk := range tc.chunks {
				_, err := c.Write([]byte(chunk))
				if err != nil {
					break
				}
			}
			if c.lines() != tc.wantLines || c.examined != tc.wantExamined || c.received != tc.wantReceived || c.exceeded != tc.overflow || cancelled != tc.overflow || remaining != tc.limit-tc.wantExamined {
				t.Fatalf("counter=%+v remaining=%d cancelled=%t", c, remaining, cancelled)
			}
		})
	}
}

func TestValidateAtHEADExaminationCacheAndExactBudget(t *testing.T) {
	const mib = 1024 * 1024
	f := newLocationFixture(t)
	body := strings.Repeat("x", 16*mib)
	commitLocationBlob(t, f, "first.go", body)
	commitLocationBlob(t, f, "second.go", body)
	commitLocationBlob(t, f, "empty.go", "")
	finding := func(file string) Finding {
		return Finding{File: file, Line: 1, Grade: GradeConfirmed, Detail: "boundary"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	got, err := ValidateAtHEAD(ctx, f.dir, []Finding{finding("first.go"), finding("first.go"), finding("first.go")})
	if err != nil || len(got) != 3 || !AllValid(got) {
		t.Fatalf("exact-path cache must not re-charge repeated citations: %+v %v", got, err)
	}
	got, err = ValidateAtHEAD(ctx, f.dir, []Finding{finding("first.go"), finding("second.go"), finding("empty.go")})
	if err != nil || len(got) != 3 || !got[0].Valid || !got[1].Valid || got[2].Valid || !strings.Contains(got[2].Reason, "0 lines") {
		t.Fatalf("exact total then empty must yield ordinary empty-file verdict: %+v %v", got, err)
	}
	got, err = ValidateAtHEAD(ctx, f.dir, []Finding{finding("first.go"), finding("second.go"), finding("regular.go")})
	if err == nil || got != nil {
		t.Fatalf("nonempty after exhausted report must refuse: %+v %v", got, err)
	}
}

func TestBlobLineReadNeverAdmitsIncompleteCount(t *testing.T) {
	t.Run("start_failure", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		remaining := int64(100)
		n, err := lineCountAtHEAD(context.Background(), t.TempDir(), strings.Repeat("a", 40), "file.go", &remaining)
		if err == nil || n != 0 || remaining != 100 {
			t.Fatalf("start failure count=%d allowance=%d err=%v", n, remaining, err)
		}
	})
	t.Run("pre_cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		remaining := int64(100)
		n, err := lineCountAtHEAD(ctx, t.TempDir(), strings.Repeat("a", 40), "file.go", &remaining)
		if err == nil || n != 0 {
			t.Fatalf("cancelled count=%d err=%v", n, err)
		}
	})
	t.Run("partial_then_failure", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX finite injected command; Windows runtime unqualified")
		}
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nprintf 'partial\\n'\nexit 7\n"), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		remaining := int64(100)
		n, err := lineCountAtHEAD(context.Background(), t.TempDir(), strings.Repeat("a", 40), "file.go", &remaining)
		if err == nil || n != 0 || remaining != 92 {
			t.Fatalf("partial failure must debit examined8 but admit no count: count=%d remaining=%d err=%v", n, remaining, err)
		}
	})
}
