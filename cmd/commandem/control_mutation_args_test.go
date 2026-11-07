package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditControlReadOnlyRefusesMutatingSubactionsBeforeSpawn(t *testing.T) {
	for _, test := range []struct {
		verb string
		args []string
	}{
		{"queue", []string{"--prune"}}, {"queue", []string{"--repair-caps"}},
		{"queue", []string{"--prune=true"}}, {"usage", []string{"--refresh"}},
		{"sessions", []string{"fixture", "--export-links", "/tmp/unused-audit-target"}},
		{"sessions", []string{"fixture", "--analyze"}},
		{"sessions", []string{"--train-links"}}, {"sessions", []string{"--rollback-learning"}},
		{"sessions", []string{"--label-batch", "[]"}}, {"sessions", []string{"fixture", "--workbench"}},
	} {
		t.Run(test.verb+"/"+test.args[len(test.args)-1], func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "spawned")
			bin := filepath.Join(t.TempDir(), "fixture")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf called > '"+marker+"'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			server, _ := newTestServer(t, func(c *controlConfig) { c.BinPath = bin })
			body, _ := json.Marshal(map[string]any{"args": test.args})
			req := httptest.NewRequest("POST", "/v1/verbs/"+test.verb, bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer secret-token")
			w := httptest.NewRecorder()
			server.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Errorf("read-only request accepted: status=%d body=%s", w.Code, w.Body.String())
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("read-only request spawned subaction: %v", err)
			}
		})
	}
}

func TestAuditControlReadOnlyPreservesReadArgsAndRejectsUnknownFlags(t *testing.T) {
	for _, c := range []struct {
		verb    string
		args    []string
		allowed bool
	}{
		{"queue", []string{"--json", "--run", "fixture"}, true},
		{"queue", []string{"--receipts", "--group-by=agent,model", "--period", "7d"}, true},
		{"usage", []string{"--fleet", "--json"}, true},
		{"usage", []string{"--agent", "codex", "--account", "default", "--json=false"}, true},
		{"sessions", []string{"fixture", "--agent=codex", "--all-accounts", "-n20", "--json"}, true},
		{"sessions", []string{"--graph", "--all", "--cached", "--json"}, true},
		{"version", []string{"--check", "--json"}, true},
		{"queue", []string{"--future-write"}, false},
		{"sessions", []string{"fixture", "--future-write=value"}, false},
		{"usage", []string{"--refresh=false"}, false},
	} {
		if got := controlArgsAllowed(c.verb, c.args); got != c.allowed {
			t.Errorf("%s %v allowed=%v want %v", c.verb, c.args, got, c.allowed)
		}
	}
}
