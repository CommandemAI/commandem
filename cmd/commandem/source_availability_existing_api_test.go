//go:build darwin || linux

package main

// Draft existing-API receivers: no future production type is referenced.
import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/stream"
)

// Leave room for the instrumented child to start on busy CI. The fake
// blocks beyond this deadline, so the real fan-out must still interrupt it.
const sourceAvailabilityFanoutBudget = "2s"
const sourceAvailabilityBlockedGit = "#!/bin/sh\nprintf invoked > \"$SOURCE_AVAILABILITY_GIT_MARK\"\nexec /bin/sleep 30\n"

func sourceAvailabilityFixture(t *testing.T) (git, marker string) {
	t.Helper()
	home, support := t.TempDir(), t.TempDir()
	for _, key := range []string{"HOME", "CFFIXED_USER_HOME"} {
		t.Setenv(key, home)
	}
	for _, key := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"} {
		t.Setenv(key, support)
	}
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_GH_NO_CACHE", "1")
	t.Setenv("COMMANDEM_TEMP_ATTENTION", "1")
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", sourceAvailabilityFanoutBudget)
	bin := t.TempDir()
	marker = filepath.Join(bin, "owned-git-invoked")
	t.Setenv("SOURCE_AVAILABILITY_GIT_MARK", marker)
	git = filepath.Join(bin, "git")
	for _, name := range []string{"source-fixture-one", "source-fixture-two"} {
		dir := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(git, []byte(sourceAvailabilityBlockedGit), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nif [ \"$1\" = api ]; then printf fixture-user; else printf '[]'; fi\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	return git, marker
}

func sourceAvailabilityRequireIncomplete(t *testing.T, value map[string]any) {
	t.Helper()
	meta, ok := value["source_availability"].(map[string]any)
	if !ok {
		t.Error("SOURCE_AVAILABILITY_MISSING: observed interrupted aggregate has no typed availability")
		return
	}
	for key, want := range map[string]string{"source": "polaris", "state": "incomplete", "reason": "fanout_deadline"} {
		if meta[key] != want {
			t.Errorf("source_availability.%s=%v, want %s", key, meta[key], want)
		}
	}
}

func TestSourceAvailabilityActualAggregateTimeoutKeepsPriorCache(t *testing.T) {
	git, marker := sourceAvailabilityFixture(t)
	prior := []project.Project{{Name: "source-fixture-one", WorkingDir: t.TempDir()}}
	writeBackdatedCacheEntry(t, prior)
	before, ok := cache.ReadLast()
	if !ok {
		t.Fatal("INSTRUMENT_INVALID: missing prior cache")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	snap, err := snapshot.FetchFresh(ctx)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: actual aggregation failed before receiver: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("INSTRUMENT_INVALID: slow git never invoked")
	}
	if len(snap.Projects) != 2 {
		t.Fatal("INSTRUMENT_INVALID: real registry projects not delivered")
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	sourceAvailabilityRequireIncomplete(t, value)
	after, ok := cache.ReadLast()
	if !ok || !after.Timestamp.Equal(before.Timestamp) {
		t.Error("incomplete aggregate changed the prior cache")
	}
	// Opposite uses the actual recovered source, never a renderer-only error.
	if err := os.WriteFile(git, []byte("#!/bin/sh\nprintf '# branch.head main\\n# branch.oid (initial)\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "15s")
	healthy, err := snapshot.FetchFresh(context.Background())
	if err != nil || len(healthy.Projects) != 2 {
		t.Fatalf("healthy recovery failed: %v", err)
	}
	for _, p := range healthy.Projects {
		if p.Error != "" {
			t.Errorf("healthy recovery kept project error: %s", p.Name)
		}
	}
}

func TestSourceAvailabilityActualStreamInitialTimeoutIsTyped(t *testing.T) {
	_, marker := sourceAvailabilityFixture(t)
	writeBackdatedCacheEntry(t, []project.Project{{Name: "prior-only", WorkingDir: t.TempDir()}})
	next, stop := runStreamAndCollect(t)
	defer stop()
	if value := next(); value["event"] != "hello" {
		t.Fatal("INSTRUMENT_INVALID: no actual stream hello")
	}
	if value := next(); value["event"] != "snapshot" || value["stale"] != true {
		t.Fatal("INSTRUMENT_INVALID: prior persisted snapshot not delivered first")
	}
	live := next()
	if live["event"] != "snapshot" || live["stale"] == true {
		t.Fatal("INSTRUMENT_INVALID: actual live aggregate snapshot not reached")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("INSTRUMENT_INVALID: slow source was not invoked")
	}
	sourceAvailabilityRequireIncomplete(t, live)
}

// All three phases call the actual aggregate through the existing tick seam.
// A healthy baseline and a genuine per-project GH failure prevent an always-
// suppress-notifications treatment from making the incomplete phase pass.
func TestSourceAvailabilityActualTickRetainsAttentionBaseline(t *testing.T) {
	git, marker := sourceAvailabilityFixture(t)
	healthyGit := []byte("#!/bin/sh\nprintf '# branch.head main\\n# branch.oid (initial)\\n'\n")
	if err := os.WriteFile(git, healthyGit, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "15s")
	var wire bytes.Buffer
	encoder := stream.NewEncoder(&wire)
	state, err := streamTick(context.Background(), encoder, streamState{})
	if err != nil {
		t.Fatal(err)
	}
	if len(state.attention) != 0 {
		t.Fatal("INSTRUMENT_INVALID: healthy source unexpectedly needs attention")
	}
	wire.Reset()
	if err := os.WriteFile(git, []byte(sourceAvailabilityBlockedGit), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", sourceAvailabilityFanoutBudget)
	state, err = streamTick(context.Background(), encoder, state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("INSTRUMENT_INVALID: actual slow tick not invoked")
	}
	incompleteSnapshots := 0
	for _, event := range sourceAvailabilityEvents(t, wire.Bytes()) {
		if event["event"] == "snapshot" {
			incompleteSnapshots++
			sourceAvailabilityRequireIncomplete(t, event)
		}
		if event["event"] == "attention_enter" || event["event"] == "attention_leave" {
			t.Errorf("incomplete aggregate advanced notification baseline: %v", event["event"])
		}
	}
	if incompleteSnapshots != 1 {
		t.Errorf("actual incomplete tick snapshots=%d want1", incompleteSnapshots)
	}
	if len(state.attention) != 0 {
		t.Error("incomplete aggregate replaced prior healthy attention baseline")
	}
	wire.Reset()
	if err := os.WriteFile(git, healthyGit, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "15s")
	state, err = streamTick(context.Background(), encoder, state)
	if err != nil {
		t.Fatal(err)
	}
	recovered := 0
	for _, event := range sourceAvailabilityEvents(t, wire.Bytes()) {
		if event["event"] == "snapshot" {
			recovered++
			if event["source_availability"] != nil {
				t.Error("healthy recovery fabricated observed source failure")
			}
		}
		if event["event"] == "attention_enter" || event["event"] == "attention_leave" {
			t.Error("recovery from incomplete data fabricated attention transition")
		}
	}
	if recovered != 1 {
		t.Errorf("source recovery must publish immediately; got%d snapshots", recovered)
	}
	wire.Reset()
	// Real completed aggregate, genuine project-specific GH command failure.
	gh := filepath.Join(filepath.Dir(git), "gh")
	if err := os.WriteFile(gh, []byte("#!/bin/sh\nif [ \"$1\" = api ]; then printf fixture-user; exit 0; fi\nprintf invoked > \"$SOURCE_AVAILABILITY_GH_MARK\"\nexit 19\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ghMarker := filepath.Join(filepath.Dir(git), "genuine-gh-invoked")
	t.Setenv("SOURCE_AVAILABILITY_GH_MARK", ghMarker)
	state, err = streamTick(context.Background(), encoder, state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ghMarker); err != nil {
		t.Fatal("INSTRUMENT_INVALID: genuine GH failure not delivered")
	}
	enters := 0
	for _, event := range sourceAvailabilityEvents(t, wire.Bytes()) {
		if event["event"] == "snapshot" && event["source_availability"] != nil {
			t.Error("completed per-project failure mislabeled aggregate interruption")
		}
		if event["event"] == "attention_enter" {
			enters++
		}
	}
	if enters != 2 || len(state.attention) != 2 {
		t.Errorf("genuine errors suppressed: enters=%d baseline=%d want2", enters, len(state.attention))
	}
}

func sourceAvailabilityEvents(t *testing.T, wire []byte) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(wire), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var value map[string]any
		if err := json.Unmarshal(line, &value); err != nil {
			t.Fatalf("INSTRUMENT_INVALID: actual tick JSON: %v", err)
		}
		events = append(events, value)
	}
	return events
}

func TestSourceAvailabilityActualCallerCancellationIsNamed(t *testing.T) {
	_, marker := sourceAvailabilityFixture(t)
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "15s")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		snapshot *snapshot.Snapshot
		err      error
	}
	done := make(chan result, 1)
	go func() { value, err := snapshot.FetchFresh(ctx); done <- result{value, err} }()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(2 * time.Millisecond)
	defer poll.Stop()
	delivered := false
	for !delivered {
		select {
		case <-poll.C:
			_, err := os.Stat(marker)
			delivered = err == nil
		case <-deadline.C:
			cancel()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("INSTRUMENT_INVALID: aggregate did not return after cancelled delivery probe")
			}
			t.Fatal("INSTRUMENT_INVALID: cancellation happened before source delivery")
		}
	}
	cancel()
	select {
	case got := <-done:
		if got.err != nil || got.snapshot == nil {
			t.Fatalf("INSTRUMENT_INVALID: changed actual aggregate return contract: %v", got.err)
		}
		raw, err := json.Marshal(got.snapshot)
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		meta, ok := value["source_availability"].(map[string]any)
		if !ok {
			t.Error("SOURCE_AVAILABILITY_MISSING: observed caller cancellation not reported")
			return
		}
		for key, want := range map[string]string{"source": "polaris", "state": "incomplete", "reason": "fanout_cancelled"} {
			if meta[key] != want {
				t.Errorf("source_availability.%s=%v want%s", key, meta[key], want)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("INSTRUMENT_INVALID: cancelled actual aggregate failed its finite join")
	}
}
