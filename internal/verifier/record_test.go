package verifier

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const recordGolden = "testdata/record.golden.json"

var shaRe = regexp.MustCompile(`\b[0-9a-f]{40}\b`)

// normalized marshals a record with the volatile values replaced, so the
// golden pins the field names and structure of design 17 section 4.1.
func normalized(t *testing.T, rec Record) string {
	t.Helper()
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var walk func(k string, v any) any
	walk = func(k string, v any) any {
		switch x := v.(type) {
		case map[string]any:
			for kk, vv := range x {
				x[kk] = walk(kk, vv)
			}
			return x
		case []any:
			for i := range x {
				x[i] = walk(k, x[i])
			}
			return x
		case string:
			switch k {
			case "id":
				return "<id>"
			case "go", "os", "arch":
				return "<" + k + ">"
			}
			return shaRe.ReplaceAllString(x, "<sha>")
		case float64:
			if strings.HasSuffix(k, "_ms") {
				return 0
			}
		}
		return v
	}
	walk("", m)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestRecordGolden(t *testing.T) {
	b := commandCase(withFeature(t), hasFeature, true)
	clock := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	b.Deps.Now = func() time.Time { return clock }
	b.Req.Origin, b.Req.Project, b.Req.RunID = "operation", "corpus", "run-1"
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != Verified {
		t.Fatalf("outcome = %s (%s)", rec.Outcome, rec.Reason)
	}
	for _, a := range rec.Arms {
		if !a.Ran || a.Commit == "" {
			t.Fatalf("arm %s of a run that executed must say ran=true with its commit: %+v", a.Label, a)
		}
	}
	got := normalized(t, rec)
	if os.Getenv("COMMANDEM_UPDATE_VERIFIER_GOLDEN") == "1" {
		if err := os.WriteFile(recordGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want := mustRead(t, recordGolden); got != want {
		t.Fatalf("record shape drifted from %s (regenerate with COMMANDEM_UPDATE_VERIFIER_GOLDEN=1):\n%s", recordGolden, got)
	}
	for _, key := range []string{`"id"`, `"schema"`, `"verifier_version"`, `"rule_version"`, `"origin"`, `"outcome"`, `"reason"`,
		`"check"`, `"subject"`, `"arms"`, `"guard"`, `"environment"`, `"bounds"`, `"evidence"`, `"duration_ms"`, `"started_at"`} {
		if !strings.Contains(got, key) {
			t.Fatalf("design 17 section 4.1 field %s is missing", key)
		}
	}
}

// A could_not_run record still carries both arms.
func TestRecordCouldNotRunKeepsBothArms(t *testing.T) {
	b := commandCase(withFeature(t), "definitely-not-a-tool --x", false)
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != CouldNotRun || len(rec.Arms) != 2 {
		t.Fatalf("outcome %s with %d arms", rec.Outcome, len(rec.Arms))
	}
	for _, a := range rec.Arms {
		if a.Infra == "" || a.Observed != "infrastructure_error" {
			t.Fatalf("arm %s: %+v", a.Label, a)
		}
	}
}

func TestJournalPayloadDropsExcerptsAndIsBounded(t *testing.T) {
	rec := Record{Outcome: Failed, Arms: []ArmRecord{{Label: "base", Excerpt: "secret output"}}}
	b, err := rec.JournalPayload()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret output") {
		t.Fatal("journal payload carries an excerpt")
	}
	rec.Limitations = []string{strings.Repeat("x", 49<<10)}
	if _, err := rec.JournalPayload(); err == nil {
		t.Fatal("an oversized record must be refused, not truncated")
	}
}
