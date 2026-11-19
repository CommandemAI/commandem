//go:build darwin || linux

package chatarchive

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

// Baseline uses the existing public Reader with its documented caller-authority
// contract. It demonstrates a missing strict capability, not an exposed API.
func identityFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, 0)
	f.reader.requireClaudeIdentity = true // deliver the additive strict policy
	return f
}

func identityHeader(f *fixture, cwd string) string {
	raw, _ := json.Marshal(map[string]any{"type": "user", "cwd": cwd, "sessionId": f.scope.SessionID, "message": map[string]any{"role": "user", "content": "header"}})
	return string(raw) + "\n"
}
func identityTail() string {
	return "{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"tail\"}}\n"
}
func writeIdentityFixture(t *testing.T, f *fixture, raw string) {
	t.Helper()
	if err := os.WriteFile(f.path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}
func requireIdentityRefused(t *testing.T, f *fixture) {
	t.Helper()
	p, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1})
	if err == nil || len(p.Messages) != 0 || p.OlderCursor != "" || p.OldestReached {
		t.Fatalf("identity policy admitted unqualified source: err=%v rows=%d cursor=%v oldest=%v", err, len(p.Messages), p.OlderCursor != "", p.OldestReached)
	}
	if _, err := os.Stat(f.state); !os.IsNotExist(err) {
		t.Fatal("identity refusal created cursor state")
	}
}
func TestArchiveIdentitySample(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		f := identityFixture(t)
		writeIdentityFixture(t, f, identityHeader(f, f.scope.WorkingDir)+identityTail()+identityTail())
		p, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1})
		if err != nil || len(p.Messages) != 1 || p.Messages[0].Text != "tail" || p.OlderCursor == "" {
			t.Fatal("healthy delivery", err, len(p.Messages))
		}
	})
	t.Run("encoded_collision", func(t *testing.T) {
		f := identityFixture(t)
		foreign := f.scope.WorkingDir + ".peer"
		f.scope.WorkingDir += "_peer"
		if err := os.Mkdir(f.scope.WorkingDir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(foreign, 0700); err != nil {
			t.Fatal(err)
		}
		if claudesrc.EncodePath(f.scope.WorkingDir) != claudesrc.EncodePath(foreign) {
			t.Fatal("collision not delivered")
		}
		dir := filepath.Join(f.scope.ProfileHome, "projects", claudesrc.EncodePath(f.scope.WorkingDir))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		f.path = filepath.Join(dir, f.scope.SessionID+".jsonl")
		writeIdentityFixture(t, f, identityHeader(f, foreign)+identityTail()+identityTail())
		requireIdentityRefused(t, f)
	})
	t.Run("missing_metadata", func(t *testing.T) {
		f := identityFixture(t)
		writeIdentityFixture(t, f, identityTail()+identityTail())
		requireIdentityRefused(t, f)
	})
	t.Run("separate_open_replacement", func(t *testing.T) {
		f := identityFixture(t)
		writeIdentityFixture(t, f, identityHeader(f, f.scope.WorkingDir)+identityTail()+identityTail())
		f.reader.authorize = func(_ context.Context, _ Scope) error {
			raw, e := os.ReadFile(f.path)
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(string(raw), f.scope.SessionID) {
				t.Fatal("proof not delivered")
			}
			temp := f.path + ".replacement"
			if e = os.WriteFile(temp, []byte(identityTail()+identityTail()), 0600); e != nil {
				t.Fatal(e)
			}
			if e = os.Rename(temp, f.path); e != nil {
				t.Fatal(e)
			}
			return nil
		}
		requireIdentityRefused(t, f)
	})
}

func TestStrictIdentityLaterFailureReturnsZeroRows(t *testing.T) {
	f := identityFixture(t)
	foreign := identityHeader(f, f.scope.WorkingDir+"-foreign")
	writeIdentityFixture(t, f, identityHeader(f, f.scope.WorkingDir)+foreign+identityTail())
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 10})
	if e == nil || len(p.Messages) != 0 || p.OlderCursor != "" || p.OldestReached {
		t.Fatalf("strict source failure retained rows: err=%v rows=%d", e, len(p.Messages))
	}
}

func TestIdentityProbeBoundariesAndSchema(t *testing.T) {
	for _, arm := range []string{"bytes_exact", "bytes_plus_one", "records_exact", "records_plus_one", "case_alias", "unicode_alias", "duplicate", "split", "unknown", "metadata_conflict", "metadata_healthy"} {
		t.Run(arm, func(t *testing.T) {
			f := identityFixture(t)
			proof := identityHeader(f, f.scope.WorkingDir)
			raw := proof
			healthy := false
			switch arm {
			case "bytes_exact", "bytes_plus_one":
				var m map[string]any
				if e := json.Unmarshal([]byte(proof), &m); e != nil {
					t.Fatal(e)
				}
				m["future"] = ""
				short, _ := json.Marshal(m)
				size := identityProbeBytes
				if arm == "bytes_plus_one" {
					size++
				}
				m["future"] = strings.Repeat("x", size-len(short)-1)
				p, _ := json.Marshal(m)
				raw = string(p) + "\n"
				if len(raw) != size {
					t.Fatal("byte boundary not delivered")
				}
				healthy = arm == "bytes_exact"
			case "records_exact":
				raw = strings.Repeat("\n", identityProbeRecords-1) + proof
				healthy = true
			case "records_plus_one":
				raw = strings.Repeat("\n", identityProbeRecords) + proof
			case "case_alias":
				raw = strings.Replace(proof, `"cwd"`, `"CWD"`, 1)
			case "unicode_alias":
				raw = strings.Replace(proof, `"sessionId"`, `"ſessionId"`, 1)
			case "duplicate":
				raw = strings.Replace(proof, `"type":"user"`, `"type":"user","type":"user"`, 1)
			case "split":
				var m map[string]any
				if e := json.Unmarshal([]byte(proof), &m); e != nil {
					t.Fatal(e)
				}
				delete(m, "sessionId")
				p, _ := json.Marshal(m)
				raw = string(p) + "\n" + proof
			case "unknown":
				raw = strings.Replace(proof, `"type":"user"`, `"type":"unknown"`, 1)
			case "metadata_conflict":
				line, _ := json.Marshal(map[string]any{"type": "system", "cwd": f.scope.WorkingDir + "foreign", "sessionId": f.scope.SessionID})
				raw = string(line) + "\n" + proof
			case "metadata_healthy":
				raw = "{\"type\":\"system\"}\n" + proof
				healthy = true
			}
			writeIdentityFixture(t, f, raw+identityTail()+identityTail())
			if !healthy {
				requireIdentityRefused(t, f)
				return
			}
			p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1})
			if e != nil || len(p.Messages) != 1 || p.OlderCursor == "" {
				t.Fatal("healthy boundary", e, p.State)
			}
			if p.Work.BytesRead <= int64(len(raw)) {
				t.Fatal("probe/witness physical reads not charged")
			}
			p, e = f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1, Cursor: p.OlderCursor})
			if e != nil || len(p.Messages) != 1 {
				t.Fatal("enlarged witness continuation", e, p.State)
			}
		})
	}
}
func TestGenericReaderRetainsPartialCompatibility(t *testing.T) {
	f := newFixture(t, 0)
	writeIdentityFixture(t, f, identityHeader(f, f.scope.WorkingDir)+identityHeader(f, f.scope.WorkingDir+"-foreign")+identityTail())
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 10})
	if e == nil || len(p.Messages) != 1 {
		t.Fatal("generic partial-row contract changed", e, len(p.Messages))
	}
}

// This is a compatibility counter over the supported schema, not a claim that
// a particular vendor transcript was observed. Non-proof metadata may precede
// a complete same-envelope user proof, but split metadata alone proves nothing.
func TestIdentitySupportedPartialMetadataPrelude(t *testing.T) {
	for _, arm := range []string{"healthy_session_prelude", "split_metadata_alone", "conflicting_metadata", "session_null", "session_empty", "cwd_null", "cwd_empty"} {
		t.Run(arm, func(t *testing.T) {
			f := identityFixture(t)
			session := f.scope.SessionID
			if arm == "conflicting_metadata" {
				session += "-foreign"
			}
			metadata := map[string]any{"type": "queue-operation", "sessionId": session}
			switch arm {
			case "session_null":
				metadata["sessionId"] = nil
			case "session_empty":
				metadata["sessionId"] = ""
			case "cwd_null":
				delete(metadata, "sessionId")
				metadata["cwd"] = nil
			case "cwd_empty":
				delete(metadata, "sessionId")
				metadata["cwd"] = ""
			}
			first, _ := json.Marshal(metadata)
			raw := string(first) + "\n"
			if arm == "split_metadata_alone" {
				second, _ := json.Marshal(map[string]any{"type": "session_meta", "cwd": f.scope.WorkingDir})
				raw += string(second) + "\n"
			} else {
				raw += identityHeader(f, f.scope.WorkingDir)
			}
			writeIdentityFixture(t, f, raw+identityTail()+identityTail())
			if arm != "healthy_session_prelude" {
				requireIdentityRefused(t, f)
				return
			}
			p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1})
			if e != nil || len(p.Messages) != 1 || p.Messages[0].Text != "tail" || p.OlderCursor == "" {
				t.Fatal("matching non-proof metadata incorrectly aborts later identity", e, p.State)
			}
		})
	}
}
