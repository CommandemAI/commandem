package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type checkpointRunState struct {
	RunID                string `json:"run_id"`
	Status               string `json:"status"`
	StopReason           string `json:"stop_reason"`
	QueryCalls           int    `json:"query_calls"`
	QueryActive          bool   `json:"query_active"`
	OutcomesCheckpointed int    `json:"outcomes_checkpointed"`
}

func onlyCheckpointRun(t *testing.T, root string) (checkpointRunState, string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, "measure-runs", "run-*", "run.json"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("expected one run manifest, got %v, %v", paths, err)
	}
	b, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var state checkpointRunState
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	return state, filepath.Join(filepath.Dir(paths[0]), "results.jsonl")
}

func TestMeasureCheckpointsBeforeNextQueryAndStopsWithoutLeakingError(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "study")
	const privateFragment = "provider-error-prompt-fragment-must-not-persist"
	var queries atomic.Int32
	var sawCheckpoint atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := queries.Add(1)
		if n == 2 {
			paths, _ := filepath.Glob(filepath.Join(root, "measure-runs", "run-*", "results.jsonl"))
			if len(paths) == 1 {
				b, _ := os.ReadFile(paths[0])
				if strings.Count(string(b), "\n") == 1 {
					sawCheckpoint.Store(true)
				}
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(privateFragment))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"TestRetryBackoff still fails."}}]}`))
	}))
	defer server.Close()
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + root, "COMMANDEM_LOCAL_LLM_URL=" + server.URL + "/v1", "COMMANDEM_LOCAL_LLM_MODEL=synthetic-pilot"},
		"measure", "directives", "--task", "directive-finish-ladder-1", "--trials", "5", "--max-calls", "10", "--model", "local", "--execute", "--yes", "--json")
	if code != 1 || out != "" || !strings.Contains(stderr, "provider_error") || queries.Load() != 2 || !sawCheckpoint.Load() {
		t.Fatalf("failure boundary: code=%d calls=%d checkpoint=%v stdout=%s stderr=%s", code, queries.Load(), sawCheckpoint.Load(), out, stderr)
	}
	state, journal := onlyCheckpointRun(t, root)
	if state.Status != "stopped" || state.StopReason != "provider_error" || state.OutcomesCheckpointed != 2 || state.QueryCalls != 2 || state.QueryActive {
		t.Fatalf("provider failure claimed a complete run: %+v", state)
	}
	b, err := os.ReadFile(journal)
	if err != nil || strings.Count(string(b), "\n") != 2 {
		t.Fatalf("error outcome not retained: %s %v", b, err)
	}
	if strings.Contains(string(b)+out+stderr, privateFragment) {
		t.Fatal("untrusted provider error leaked into evidence")
	}
}

func TestMeasureStopsOnHistoryWriteFailureWithJournalRetained(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "study")
	if err := os.MkdirAll(filepath.Join(root, "measurements.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	var queries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"TestRetryBackoff still fails."}}]}`))
	}))
	defer server.Close()
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + root, "COMMANDEM_LOCAL_LLM_URL=" + server.URL + "/v1", "COMMANDEM_LOCAL_LLM_MODEL=synthetic-pilot"},
		"measure", "directives", "--task", "directive-finish-ladder-1", "--trials", "5", "--max-calls", "10", "--model", "local", "--execute", "--yes", "--json")
	if code != 1 || out != "" || !strings.Contains(stderr, "checkpoint_error") || queries.Load() != 1 {
		t.Fatalf("continued after write failure: code=%d queries=%d %s %s", code, queries.Load(), out, stderr)
	}
	state, journal := onlyCheckpointRun(t, root)
	if state.Status != "stopped" || state.OutcomesCheckpointed != 1 || state.StopReason != "checkpoint_error" {
		t.Fatalf("lost evidence claimed completion: %+v", state)
	}
	if b, err := os.ReadFile(journal); err != nil || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("authoritative row lost: %s %v", b, err)
	}
}

func TestMeasureCheckpointPreflightFailureSpendsNothing(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "study")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(root, "measure-runs"), "not a directory")
	var queries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { queries.Add(1); w.WriteHeader(500) }))
	defer server.Close()
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + root, "COMMANDEM_LOCAL_LLM_URL=" + server.URL + "/v1", "COMMANDEM_LOCAL_LLM_MODEL=synthetic-pilot"},
		"measure", "--task", "directive-finish-ladder-1", "--model", "local", "--execute", "--yes", "--json")
	if code != 1 || out != "" || !strings.Contains(stderr, "nothing executed") || queries.Load() != 0 {
		t.Fatalf("unsafe preflight: code=%d queries=%d %s %s", code, queries.Load(), out, stderr)
	}
}

func TestMeasureHardInterruptionKeepsOutcomeAndUnfinalizedQuery(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "study")
	secondQuery := make(chan struct{})
	releaseHandler := make(chan struct{})
	var queries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if queries.Add(1) == 2 {
			close(secondQuery)
			select {
			case <-r.Context().Done():
			case <-releaseHandler:
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"TestRetryBackoff still fails."}}]}`))
	}))
	defer server.Close()
	defer close(releaseHandler)
	cmd := exec.Command(binPath, "measure", "--task", "directive-finish-ladder-1", "--trials", "5", "--max-calls", "10", "--model", "local", "--execute", "--yes", "--json")
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_HOME=" + root, "COMMANDEM_LOCAL_LLM_URL=" + server.URL + "/v1", "COMMANDEM_LOCAL_LLM_MODEL=synthetic-pilot"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill() // Only this fixture process, never shared workers.
	select {
	case <-secondQuery:
	case <-time.After(15 * time.Second):
		cmd.Process.Kill()
		cmd.Wait()
		t.Fatalf("synthetic fixture never reached its second Query: %s", stderr.String())
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("hard-killed fixture reported success")
	}
	state, journal := onlyCheckpointRun(t, root)
	if state.Status != "running" || state.OutcomesCheckpointed != 1 || state.QueryCalls != 2 || !state.QueryActive {
		t.Fatalf("interruption lost in-flight accounting or inferred completion: %+v", state)
	}
	if b, err := os.ReadFile(journal); err != nil || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("completed outcome lost on hard kill: %s %v", b, err)
	}
	if stdout.Len() != 0 {
		t.Fatal("interrupted run emitted completed JSON")
	}
}
