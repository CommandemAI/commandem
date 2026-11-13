package localchat

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A failed FIRST turn leaves the chat holding a session id with no file; the
// next turn must still resume under it (battery scenarios T2 and L4-d). An
// arbitrary missing id is still refused.
func TestResumeAfterFailedFirstTurnAndRefusalOfUnknownID(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fine\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var sid string
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Project: "p", Prompt: "one", Model: "m", BaseURL: srv.URL},
		func(e Event) {
			if e.Event == "session" {
				sid = e.Session
			}
		})
	if err == nil || sid == "" {
		t.Fatalf("first turn: err=%v sid=%q", err, sid)
	}
	var reply string
	if err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Project: "p", Prompt: "two", Model: "m", BaseURL: srv.URL, ResumeID: sid},
		func(e Event) {
			if e.Event == "message" {
				reply = e.Text
			}
		}); err != nil || reply != "fine" {
		t.Fatalf("resume after a failed first turn: err=%v reply=%q", err, reply)
	}
	err = RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Project: "p", Prompt: "x", Model: "m", BaseURL: srv.URL, ResumeID: "not-a-session"}, func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "cannot resume local session") {
		t.Fatalf("unknown id: %v", err)
	}
}

// A generated-shape id whose history file was lost (a renamed project folder,
// a deleted file) must be refused with a named reason, never silently replaced
// by an empty chat. Only an id Commandem issued and never completed resumes.
func TestLostHistoryOfGeneratedIDIsRefusedNotSilentlyEmpty(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fine\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var sid string
	turn := func(resume string) error {
		return RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Project: "p", Prompt: "hi", Model: "m", BaseURL: srv.URL, ResumeID: resume},
			func(e Event) {
				if e.Event == "session" {
					sid = e.Session
				}
			})
	}
	if err := turn(""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(sessionPath(wd, sid)); err != nil {
		t.Fatal(err)
	}
	err := turn(sid)
	if err == nil || !strings.Contains(err.Error(), "history file for this session is missing at "+sessionsDir(wd)) ||
		!strings.Contains(err.Error(), "Start a new chat") {
		t.Fatalf("lost history resumed silently, or the refusal does not name the folder and the next step: %v", err)
	}
	// An id that never existed, in the generated shape, is refused too.
	if err := turn("20260101-000000-deadbeef"); err == nil {
		t.Fatal("a never-issued generated-shape id resumed")
	}
}

// The issue marker is written through the store helper and its failure is
// reported, not dropped: the turn still runs, and the notice says what a
// failed marker costs. A completed turn removes the marker, a resumed session
// that already has a file sheds a leftover one, and a marker whose first turn
// never came is removed by age when the next chat starts.
func TestIssuedMarkerIsReportedRemovedAndBounded(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fine\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var sid string
	var notices []string
	answered := false
	turn := func(resume string) error {
		answered = false
		return RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Project: "p", Prompt: "hi", Model: "m", BaseURL: srv.URL, ResumeID: resume},
			func(e Event) {
				switch e.Event {
				case "session":
					sid = e.Session
				case "notice":
					notices = append(notices, e.Text)
				case "message":
					answered = true
				}
			})
	}
	markers := func() []string {
		got, _ := filepath.Glob(filepath.Join(sessionsDir(wd), "*.issued"))
		return got
	}

	// A stale marker (its first turn never came) and a recent one.
	if err := os.MkdirAll(sessionsDir(wd), 0o755); err != nil {
		t.Fatal(err)
	}
	stale, recent := issuedPath(wd, "20260101-000000-aaaaaaaa"), issuedPath(wd, "20260101-000000-bbbbbbbb")
	for _, p := range []string{stale, recent} {
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-issuedMaxAge - time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	// A completed first turn: its own marker is gone, the stale one was pruned
	// at start, the recent one is kept.
	if err := turn(""); err != nil {
		t.Fatal(err)
	}
	if got := markers(); len(got) != 1 || got[0] != recent {
		t.Fatalf("markers after a completed turn = %v, want only %s", got, recent)
	}
	if len(notices) != 0 {
		t.Fatalf("unexpected notices: %v", notices)
	}

	// A session that has a file and a leftover marker (the user row landed, the
	// assistant row did not): resuming it sheds the marker.
	if err := os.WriteFile(issuedPath(wd, sid), []byte(sid+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer down.Close()
	if err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Project: "p", Prompt: "hi", Model: "m", BaseURL: down.URL, ResumeID: sid}, func(Event) {}); err == nil {
		t.Fatal("a turn against a failing server succeeded")
	}
	if wasIssued(wd, sid) {
		t.Fatal("a session with a history file kept its issue marker")
	}

	// A marker write that fails is reported and the turn still completes.
	prev := writeIssued
	writeIssued = func(string, []byte, os.FileMode) error { return errors.New("disk says no") }
	t.Cleanup(func() { writeIssued = prev })
	if err := turn(""); err != nil {
		t.Fatalf("a failed marker write failed the turn: %v", err)
	}
	if !answered || len(notices) != 1 || !strings.Contains(notices[0], "disk says no") || !strings.Contains(notices[0], "start a new chat") {
		t.Fatalf("failed marker write: answered=%v notices=%v", answered, notices)
	}
}

// The marker goes as soon as the session has a file, not only after the whole
// turn is saved: when the user row lands and the assistant row cannot be saved,
// a marker left behind would let a later loss of the file resume as an empty chat.
func TestIssuedMarkerIsRemovedOnceTheFirstRowIsSaved(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	chunk := strings.Repeat("a", 64*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < historyRecordBytes/len(chunk)+2; i++ {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", chunk)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	var sid string
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Project: "p", Prompt: "hi", Model: "m", BaseURL: srv.URL},
		func(e Event) {
			if e.Event == "session" {
				sid = e.Session
			}
		})
	var tooBig *SavedMessageSizeError
	if !errors.As(err, &tooBig) {
		t.Fatalf("want the assistant row refused as too large, got %v", err)
	}
	if _, serr := os.Stat(sessionPath(wd, sid)); serr != nil {
		t.Fatalf("the user row was not saved: %v", serr)
	}
	if wasIssued(wd, sid) {
		t.Fatal("the session has a history file and still carries its issue marker")
	}
}
