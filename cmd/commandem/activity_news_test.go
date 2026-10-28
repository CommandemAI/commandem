package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildtimeout"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

var (
	activityNewsBinaryOnce sync.Once
	activityNewsBinaryPath string
	activityNewsBinaryErr  error
)

// activityNewsFixtureBuildFloor is the deadline on an otherwise-idle
// machine; buildtimeout.Timeout stretches it under load (see that
// package's doc comment for the incident this fixed: the fixed 90s
// version of this constant killed a healthy, still-progressing build
// under heavy sibling load -- "INVALID fixture build: signal: killed" --
// well before the compiler was done).
const activityNewsFixtureBuildFloor = 90 * time.Second

// activityNewsRealBinary builds the real commandem binary ONCE for the whole
// package-test process and reuses the result on every call (including a
// repeat -count=N invocation of the same test).
//
// Trigger: `go build -o binary .` here recompiles this exact "." (package
// main) a SECOND time -- go test's own build cache already compiled this
// package once to link commandem.test -- and that second compile is a plain
// subprocess the test shells itself, so it is never covered by go test's
// build cache. Evidence: measured ~12s paid on every single run, never a
// cache hit, even when every other package/test was otherwise a cache hit.
// Mechanism: a per-call rebuild rather than a per-process one. Change:
// collapse it to one build per test-binary process via sync.Once; every
// caller after the first gets the already-built path for free.
func activityNewsRealBinary(t *testing.T) string {
	t.Helper()
	activityNewsBinaryOnce.Do(func() {
		dir, err := os.MkdirTemp("", "commandem-activity-news-bin-*")
		if err != nil {
			activityNewsBinaryErr = err
			return
		}
		binary := filepath.Join(dir, "commandem")
		deadline := buildtimeout.Timeout(activityNewsFixtureBuildFloor)
		// Self-describing: a future flake investigation should never have to
		// guess what deadline was in effect or whether load stretched it.
		t.Logf("activity news fixture build deadline: %s (floor %s)", deadline, activityNewsFixtureBuildFloor)
		ctx, cancel := context.WithTimeout(context.Background(), deadline)
		defer cancel()
		start := time.Now()
		build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
		if out, err := build.CombinedOutput(); err != nil {
			activityNewsBinaryErr = fmt.Errorf("%w: %s", err, out)
			return
		}
		t.Logf("activity news fixture build took %s", time.Since(start))
		activityNewsBinaryPath = binary
	})
	if activityNewsBinaryErr != nil {
		t.Fatalf("INVALID fixture build: %v", activityNewsBinaryErr)
	}
	return activityNewsBinaryPath
}

// This real-binary baseline deliberately used only existing legacy flags
// before the additive news mode was implemented. It contrasts that transport
// absence with the same source fixture's healthy authenticated API and legacy
// envelope, not with an unknown-flag startup failure.
func TestActivityNewsEnvelopeRealCLI(t *testing.T) {
	s := newsFixture(t, "news-target", "news-target-extra", "empty-target")
	raw := []byte("{\"project\":\"news-target\",\"finished_at\":\"2026-10-18T01:00:00Z\",\"kind\":\"build\",\"reason\":\"done\"}\n" +
		"{\"project\":\"news-target-extra\",\"finished_at\":\"2026-10-18T02:00:00Z\",\"kind\":\"build\",\"reason\":\"done\"}\n")
	path := support.Path("receipts.jsonl")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, after) {
			t.Errorf("read mutated fixture: %v", err)
		}
	})
	binary := activityNewsRealBinary(t)
	home := os.Getenv("COMMANDEM_HOME")
	runCode := func(t *testing.T, args ...string) ([]byte, int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home, "USERPROFILE=" + home, "COMMANDEM_HOME=" + home, "POLARIS_HOME=" + home, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "COMMANDEM_NO_STASH_GUARD=1", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
		cmd.WaitDelay = time.Second
		var out, stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		err := cmd.Run()
		if ctx.Err() != nil {
			t.Fatalf("INVALID real CLI process bound: %v", ctx.Err())
		}
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("INVALID real CLI did not start: %v", err)
		}
		return out.Bytes(), code
	}
	run := func(t *testing.T, args ...string) []byte {
		t.Helper()
		out, code := runCode(t, args...)
		if code != 0 {
			t.Fatalf("INVALID healthy CLI exit=%d body=%s", code, out)
		}
		return out
	}
	var cliResponse contract.ProjectNewsResponse
	t.Run("new_envelope_metadata", func(t *testing.T) {
		data := run(t, "activity", "news-target", "--news-json", "--limit", "5")
		var got map[string]json.RawMessage
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		var events []struct {
			Project string `json:"project"`
		}
		if err := json.Unmarshal(got["events"], &events); err != nil || len(events) != 1 || events[0].Project != "news-target" {
			t.Fatalf("INVALID delivery target1/foreign0 missing: %s", data)
		}
		t.Log("actual real CLI news mode delivered target=1 foreign=0")
		if err := json.Unmarshal(data, &cliResponse); err != nil || cliResponse.Project != "news-target" || cliResponse.SnapshotID == "" || cliResponse.Limit != 5 {
			t.Fatalf("actual CLI contract missing: %v %s", err, data)
		}
		if bytes.Contains(data, []byte("\"detail\"")) || bytes.Contains(data, []byte("\"comments\"")) {
			t.Fatal("non-news fields escaped projection")
		}

		for _, key := range []string{"project", "snapshot_id", "coverage", "older", "observed_at"} {
			if len(got[key]) == 0 {
				t.Errorf("additive news transport metadata absent: %s", key)
			}
		}
	})
	t.Run("api_healthy_opposite", func(t *testing.T) {
		w := webReq(t, s, http.MethodGet, "/api/project/news?name=news-target&limit=5", "test-web-token", "")
		got := decodeNews(t, w)
		if got.Project != "news-target" || got.SnapshotID == "" || got.Coverage != "recent_retained_snapshot" || got.Older != "not_supported" || len(got.Events) != 1 {
			t.Fatalf("API opposite missing delivered metadata: %s", w.Body.String())
		}

		got.ObservedAt = time.Time{}
		got.ObservedFrom = time.Time{}
		other := cliResponse
		other.ObservedAt = time.Time{}
		other.ObservedFrom = time.Time{}
		if !reflect.DeepEqual(got, other) {
			t.Fatalf("API/CLI frozen projection diverged: API=%+v CLI=%+v", got, other)
		}
	})
	t.Run("legacy_healthy_opposite", func(t *testing.T) {
		data := run(t, "activity", "news-target", "--json", "--limit", "5")
		var got map[string]json.RawMessage
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got["events"] == nil || got["count"] == nil || got["snapshot_id"] != nil {
			t.Fatalf("legacy shape changed: %s", data)
		}
	})
	for index, args := range [][]string{
		{"activity", "--news-json"}, {"activity", "news-target", "extra", "--news-json"},
		{"activity", "news-target", "--news-json", "--json"}, {"activity", "news-target", "--news-json", "--json=false"},
		{"activity", "news-target", "--news-json", "--limit", "0"}, {"activity", "news-target", "--news-json", "--limit", "-1"}, {"activity", "news-target", "--news-json", "--limit", "51"},
		{"activity", "news", "--news-json"}, {"activity", home, "--news-json"},
	} {
		t.Run("actual_refusal_"+[]string{"missing_name", "extra_name", "mixed_json", "mixed_json_false", "zero_limit", "negative_limit", "over_limit", "partial_name", "directory_input"}[index], func(t *testing.T) {
			data, code := runCode(t, args...)
			var unavailable contract.ProjectNewsUnavailable
			if err := json.Unmarshal(data, &unavailable); err != nil || code != 1 || unavailable.ReasonCode == "" || bytes.Contains(data, []byte("events")) {
				t.Fatalf("actual CLI unsafe refusal: %d %v %s", code, err, data)
			}
		})
	}
	t.Run("actual_empty_success", func(t *testing.T) {
		data := run(t, "activity", "empty-target", "--news-json")
		var got contract.ProjectNewsResponse
		if err := json.Unmarshal(data, &got); err != nil || got.Count != 0 || got.Events == nil || got.Limit != 5 {
			t.Fatalf("actual empty not successful array: %v %s", err, data)
		}
	})
	t.Run("actual_explicit30", func(t *testing.T) {
		data := run(t, "activity", "news-target", "--news-json", "-n", "30")
		var got contract.ProjectNewsResponse
		if err := json.Unmarshal(data, &got); err != nil || got.Limit != 30 {
			t.Fatalf("explicit30 confused with default5: %v %s", err, data)
		}
	})
	t.Run("actual_source_error_not_empty", func(t *testing.T) {
		bad := support.Path("history.jsonl")
		if err := os.WriteFile(bad, []byte("{INVALID-SOURCE-CANARY"), 0600); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(bad)
		data, code := runCode(t, "activity", "news-target", "--news-json")
		var got contract.ProjectNewsUnavailable
		if err := json.Unmarshal(data, &got); err != nil || code != 1 || got.ReasonCode != "source_unavailable" || bytes.Contains(data, []byte("CANARY")) || bytes.Contains(data, []byte("events")) {
			t.Fatalf("actual source failure not safe: %d %v %s", code, err, data)
		}
	})
	t.Run("actual_duplicate_registration_refuses", func(t *testing.T) {
		duplicate := support.Path("projects", "duplicate.toml")
		raw := fmt.Sprintf("name = %q\nworking_dir = %q\n", "news-target", filepath.Join(home, "news-target"))
		if err := os.WriteFile(duplicate, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(duplicate)
		data, code := runCode(t, "activity", "news-target", "--news-json")
		var got contract.ProjectNewsUnavailable
		if err := json.Unmarshal(data, &got); err != nil || code != 1 || got.ReasonCode != "registry_unavailable" {
			t.Fatalf("duplicate canonical accepted: %d %v %s", code, err, data)
		}
	})

}

func activityNewsCommand(t *testing.T, args ...string) (*cobra.Command, *bytes.Buffer, int) {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	cmd.Flags().IntP("limit", "n", 30, "")
	cmd.Flags().Bool("json", false, "")
	cmd.Flags().Bool("news-json", false, "")
	var output bytes.Buffer
	cmd.SetOut(&output)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal("INVALID parser fixture:", err)
	}
	code := cmdActivity(cmd, cmd.Flags().Args())
	return cmd, &output, code
}

func TestActivityNewsStrictArgsAndDefaults(t *testing.T) {
	newsFixture(t, "news-target", "empty-target")
	raw := []byte("{\"project\":\"news-target\",\"finished_at\":\"2026-10-18T01:00:00Z\",\"kind\":\"build\",\"reason\":\"done\"}\n")
	if err := os.WriteFile(support.Path("receipts.jsonl"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		args         []string
		limit, count int
	}{
		{"news_default5", []string{"news-target", "--news-json"}, 5, 1},
		{"explicit30", []string{"news-target", "--news-json", "--limit", "30"}, 30, 1},
		{"maximum50", []string{"news-target", "--news-json", "--limit", "50"}, 50, 1},
		{"empty_distinct_success", []string{"empty-target", "--news-json"}, 5, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, out, code := activityNewsCommand(t, tc.args...)
			var got contract.ProjectNewsResponse
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || code != 0 || got.Limit != tc.limit || got.Count != tc.count || got.Events == nil {
				t.Fatalf("wrong mode/default: code=%d err=%v body=%s", code, err, out.String())
			}
		})
	}
	for index, args := range [][]string{
		{"--news-json"}, {"news-target", "extra", "--news-json"}, {"", "--news-json"},
		{"news-target", "--news-json", "--json"}, {"news-target", "--news-json", "--json=false"},
		{"news-target", "--news-json", "--limit", "0"}, {"news-target", "--news-json", "--limit", "-1"}, {"news-target", "--news-json", "--limit", "51"},
		{"news", "--news-json"}, {"NEWS-TARGET", "--news-json"}, {filepath.Dir(support.Path("receipts.jsonl")), "--news-json"},
	} {
		t.Run([]string{"missing_name", "extra_name", "empty_name", "mixed_json", "mixed_json_false", "zero_limit", "negative_limit", "over_limit", "partial_name", "case_alias", "directory_input"}[index], func(t *testing.T) {
			_, out, code := activityNewsCommand(t, args...)
			var got contract.ProjectNewsUnavailable
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || code != 1 || got.ReasonCode == "" || bytes.Contains(out.Bytes(), []byte("events")) {
				t.Fatalf("not safe refusal: %d %v %s", code, err, out.String())
			}
		})
	}
	if err := os.WriteFile(support.Path("history.jsonl"), []byte("{INVALID-SOURCE-CANARY"), 0600); err != nil {
		t.Fatal(err)
	}
	_, out, code := activityNewsCommand(t, "news-target", "--news-json")
	var unavailable contract.ProjectNewsUnavailable
	if err := json.Unmarshal(out.Bytes(), &unavailable); err != nil || code != 1 || unavailable.ReasonCode != "source_unavailable" || strings.Contains(out.String(), "CANARY") || strings.Contains(out.String(), "events") {
		t.Fatalf("source failure not separated from empty: %d %v %s", code, err, out.String())
	}
}

type newsFailureWriter struct{}

func (newsFailureWriter) Write([]byte) (int, error) { return 0, errors.New("synthetic write failure") }
func TestActivityNewsOutputFailureIsNotSuccess(t *testing.T) {
	newsFixture(t, "news-target")
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	cmd.Flags().Int("limit", 30, "")
	cmd.Flags().Bool("json", false, "")
	cmd.SetOut(newsFailureWriter{})
	if code := cmdActivityNews(cmd, []string{"news-target"}); code != 1 {
		t.Fatal("failed stdout write reported success")
	}
}
