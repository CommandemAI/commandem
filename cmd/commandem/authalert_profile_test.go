package main

import (
	"github.com/CommandemAI/commandem/internal/agents"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAuthAlertProfileScopedDedupe(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	now := time.Now()
	calls := 0
	send := func(title, body string) error {
		calls++
		if strings.Contains(title+body, "sk-") {
			t.Fatal("secret")
		}
		return nil
	}
	a := agents.AuthFailureNotice{Agent: "claude", Profile: "work", Source: "flag", Binding: "registry_home", Reason: "authentication_failed"}
	alertAuthFailureNoticeAt(a, dir, now, send)
	alertAuthFailureNoticeAt(a, dir, now.Add(time.Minute), send)
	a.Source = "unknown"
	alertAuthFailureNoticeAt(a, dir, now.Add(time.Minute), send)
	a.Source = "role"
	alertAuthFailureNoticeAt(a, dir, now.Add(time.Minute), send)
	a.Profile = "other"
	alertAuthFailureNoticeAt(a, dir, now, send)
	a.Profile = ""
	a.Source = "unknown"
	a.Binding = "unknown"
	alertAuthFailureNoticeAt(a, dir, now, send)
	a.Agent = "codex"
	alertAuthFailureNoticeAt(a, dir, now, send)
	if calls != 4 {
		t.Fatalf("calls %d want 4", calls)
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if strings.Contains(f.Name(), "work") || len(strings.TrimSuffix(f.Name(), ".lck")) != len("auth_alert_")+32 {
			t.Fatal(f.Name())
		}
	}
	a = agents.AuthFailureNotice{Agent: "claude", Profile: "work", Source: "flag", Binding: "registry_home"}
	alertAuthFailureNoticeAt(a, dir, now.Add(31*time.Minute), send)
	if calls != 5 {
		t.Fatal(calls)
	}
}

func TestAuthAlertUnknownSelectorRetainsProvenProfile(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, tc := range []struct {
		binding, profile string
		known            bool
	}{{"registry_home", "work.B", true}, {"unknown", "work.B", false}} {
		t.Run(tc.binding, func(t *testing.T) {
			calls := 0
			notice := agents.AuthFailureNotice{Agent: "claude", Source: "unknown", Binding: tc.binding, Profile: tc.profile}
			alertAuthFailureNoticeAt(notice, t.TempDir(), time.Now(), func(title, body string) error {
				calls++
				if tc.known {
					if !strings.Contains(title, "profile work.B") || !strings.Contains(body, "--account work.B") {
						t.Fatalf("proved profile lost: %s %s", title, body)
					}
				} else if !strings.Contains(title, "account unknown") || strings.Contains(body, "--account") {
					t.Fatalf("unbound profile admitted: %s %s", title, body)
				}
				return nil
			})
			if calls != 1 {
				t.Fatalf("calls %d", calls)
			}
		})
	}
}
