package localchat

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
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
