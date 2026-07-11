package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseGaps(t *testing.T) {
	out := `DIVERGES

- [high] hero headline is centered but the design left-aligns it -> left-align the h1
- [medium] CTA button uses blue; design is teal -> switch to the teal token
* [low] footer spacing is tight -> add 16px top padding
FAITHFUL: the nav matches well.
this is not a gap line`
	gaps := parseGaps(out)
	if len(gaps) != 3 {
		t.Fatalf("expected 3 gaps, got %d: %v", len(gaps), gaps)
	}
	if !strings.HasPrefix(gaps[0], "[high] hero headline") {
		t.Errorf("gap[0] = %q", gaps[0])
	}
	if !strings.HasPrefix(gaps[2], "[low] footer") {
		t.Errorf("gap[2] = %q (the '* ' bullet should parse too)", gaps[2])
	}
}

func TestVerifyVerdict(t *testing.T) {
	cases := map[string]string{
		"DIVERGES\n- [high] ...":    "DIVERGES",
		"MATCHES\nlooks great":      "MATCHES",
		"CLOSE, a few small things": "CLOSE",
		"no recognizable verdict":   "",
		"it DIVERGES from the mock": "DIVERGES", // DIVERGES wins if both present
	}
	for in, want := range cases {
		if got := verifyVerdict(in); got != want {
			t.Errorf("verifyVerdict(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLastLines(t *testing.T) {
	s := "a\nb\nc\nd\ne\n"
	if got := lastLines(s, 2); got != "d\ne" {
		t.Errorf("lastLines = %q, want d\\ne", got)
	}
	if got := lastLines("only", 5); got != "only" {
		t.Errorf("lastLines fewer-than-n = %q", got)
	}
}

// waitForURL returns true once a server answers, false when nothing is there
// within the timeout -- the dev-server readiness gate, tested without spawning
// a real project server.
func TestWaitForURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	if !waitForURL(context.Background(), srv.URL, 3*time.Second) {
		t.Error("expected waitForURL to see the live test server")
	}

	// A port with nothing listening: should give up at the timeout, not hang.
	start := time.Now()
	if waitForURL(context.Background(), "http://127.0.0.1:1", 800*time.Millisecond) {
		t.Error("expected waitForURL to fail on a dead address")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("waitForURL should honor the timeout, took %s", elapsed)
	}
}
