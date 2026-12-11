//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

func makeReviewLookupFixture(t testing.TB, script string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "gh"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	return root
}

func TestReviewPRSearchesOverlap(t *testing.T) {
	root := makeReviewLookupFixture(t, `
printf '%s\n' "$4" > "$REVIEW_START"
IFS= read -r release < "$REVIEW_RELEASE" || exit 91
case "$4" in
  review-requested:@me) printf '[{"number":7,"title":"requested"}]\n' ;;
  assignee:@me) printf '[{"number":7,"title":"assigned"},{"number":8,"title":"other"}]\n' ;;
  *) exit 92 ;;
esac
`)
	openFIFO := func(name string) *os.File {
		t.Helper()
		path := filepath.Join(root, name)
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	start, release := openFIFO("entered"), openFIFO("release")
	t.Setenv("REVIEW_START", start.Name())
	t.Setenv("REVIEW_RELEASE", release.Name())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := make(chan []string, 1)
	go func() {
		scanner := bufio.NewScanner(start)
		var searches []string
		for len(searches) < 2 && scanner.Scan() {
			searches = append(searches, scanner.Text())
		}
		started <- searches
	}()
	type result struct {
		rows  []reviewPR
		state prFetchState
	}
	done := make(chan result, 1)
	go func() {
		rows, state := fetchReviewPRsChecked(ctx, "fixture", root)
		done <- result{rows, state}
	}()
	var joined bool
	defer func() {
		if !joined {
			// Release the mock process and the marker reader on failure.
			_, _ = release.WriteString("release\nrelease\n")
			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("PR lookup did not stop after cancellation")
			}
			_, _ = start.WriteString("\n\n")
			select {
			case <-started:
			default:
			}
		}
	}()
	select {
	case searches := <-started:
		slices.Sort(searches)
		if !slices.Equal(searches, []string{"assignee:@me", "review-requested:@me"}) {
			t.Fatalf("lookups entered = %v", searches)
		}
	case <-ctx.Done():
		t.Fatal("both PR searches did not enter before either was released")
	}
	if _, err := release.WriteString("release\nrelease\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		joined = true
		if got.state != prFetchOK || len(got.rows) != 2 || got.rows[0].Number != 8 || got.rows[1].Title != "requested" {
			t.Fatalf("sorted PR results or deduplication changed: %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("PR searches did not finish after release")
	}
}

func BenchmarkReviewPRLookup(b *testing.B) {
	root := makeReviewLookupFixture(b, `
/bin/sleep 0.25
printf '[]\n'
`)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, state := fetchReviewPRsChecked(context.Background(), "fixture", root); state != prFetchOK {
			b.Fatalf("PR lookup failed with state %d", state)
		}
	}
}
