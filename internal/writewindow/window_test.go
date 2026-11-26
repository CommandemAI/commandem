package writewindow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOpenHoldAndReleaseWindow(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "write windows")
	s := New(dir)
	if lease, err := s.Read("Alpha"); err != nil || lease != (Lease{}) {
		t.Fatalf("Read missing window = %+v, %v", lease, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Read missing window created state: %v", err)
	}
	steps := []struct {
		transition func(string, string) (Lease, error)
		state      State
		reason     string
	}{
		{s.Open, Open, "prepare merge"},
		{s.Hold, Held, "push running"},
		{s.Release, Released, "push ended"},
	}
	for _, step := range steps {
		want := Lease{Project: "Alpha", State: step.state, Reason: step.reason}
		if got, err := step.transition("Alpha", step.reason); err != nil || got.Project != want.Project || got.State != want.State || got.Reason != want.Reason {
			t.Fatalf("%s transition = %+v, %v; want %+v", step.state, got, err, want)
		}
		if got, err := New(dir).Read("alpha"); err != nil || got.Project != want.Project || got.State != want.State || got.Reason != want.Reason {
			t.Fatalf("read persisted %s = %+v, %v; want %+v", step.state, got, err, want)
		}
	}
	if got, err := s.Open("Alpha", "next merge"); err != nil || got.State != Open {
		t.Fatalf("reopen = %+v, %v", got, err)
	}
	if got, err := s.Release("Alpha", "opened window ended"); err != nil || got.State != Released {
		t.Fatalf("release open window = %+v, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		path, err := s.path("Alpha")
		if err != nil {
			t.Fatal(err)
		}
		for file, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
			fi, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if got := fi.Mode().Perm(); got != want {
				t.Errorf("%s mode = %04o; want %04o", file, got, want)
			}
		}
	}
}

func TestHeldLeaseRefusesReplacementAndIsolatesProjects(t *testing.T) {
	s := New(t.TempDir())
	original, err := s.Hold("Alpha", "push 37 running")
	if err != nil {
		t.Fatal(err)
	}
	for name, transition := range map[string]func(string, string) (Lease, error){"open": s.Open, "hold": s.Hold} {
		if _, err := transition("alpha", "second request"); !errors.Is(err, ErrHeld) || !strings.Contains(err.Error(), original.Reason) {
			t.Errorf("second %s = %v; want the original hold reason", name, err)
		}
	}
	if got, err := s.Open("Beta", "independent"); err != nil || got.State != Open {
		t.Fatalf("other project open = %+v, %v", got, err)
	}
	if got, err := s.Read("Alpha"); err != nil || got != original {
		t.Fatalf("original hold changed: %+v, %v; want %+v", got, err, original)
	}
	if got, err := s.Release("Alpha", "push ended"); err != nil || got.State != Released {
		t.Fatalf("release held window = %+v, %v", got, err)
	}
	if _, err := s.Hold("Alpha", "another push started"); err != nil {
		t.Fatalf("hold after release: %v", err)
	}
}

func TestConcurrentHoldsPublishOneReason(t *testing.T) {
	s := New(t.TempDir())
	type result struct {
		reason string
		err    error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := range cap(results) {
		wg.Go(func() {
			reason := fmt.Sprintf("holder %d", i)
			_, err := s.Hold("Alpha", reason)
			results <- result{reason, err}
		})
	}
	wg.Wait()
	close(results)
	var winner string
	for result := range results {
		if result.err == nil {
			if winner != "" {
				t.Errorf("two holders succeeded: %q and %q", winner, result.reason)
			}
			winner = result.reason
		} else if !errors.Is(result.err, ErrHeld) {
			t.Errorf("unexpected hold failure for %q: %v", result.reason, result.err)
		}
	}
	if got, err := s.Read("Alpha"); err != nil || winner == "" || got.State != Held || got.Reason != winner {
		t.Fatalf("persisted hold = %+v, %v; want winner %q", got, err, winner)
	}
}

func TestCorruptLeaseQuarantinesOnlyThatProject(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.Hold("Beta", "other project"); err != nil {
		t.Fatal(err)
	}
	broken := []byte(`{"schema_version":1,"project":"Alpha","state":"held"`)
	p := writeFixture(t, s, broken)
	if got, err := s.Read("Alpha"); err != nil || got != (Lease{}) {
		t.Fatalf("corrupt Read = %+v, %v; want empty", got, err)
	}
	if got, err := os.ReadFile(p + ".corrupt"); err != nil || string(got) != string(broken) {
		t.Fatalf("quarantine = %q, %v; want original bytes", got, err)
	}
	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("corrupt current lease still exists: %v", err)
	}
	if got, err := s.Read("Beta"); err != nil || got.State != Held {
		t.Fatalf("other project changed: %+v, %v", got, err)
	}
	if got, err := s.Open("Alpha", "replace quarantined state"); err != nil || got.State != Open {
		t.Fatalf("open after quarantine = %+v, %v", got, err)
	}
}

func TestFutureLeaseVersionRefusesAllWrites(t *testing.T) {
	s := New(t.TempDir())
	future := []byte(`{"schema_version":99,"project":"Alpha","state":"held","reason":"migration","extra":true}`)
	p := writeFixture(t, s, future)
	if got, err := s.Read("Alpha"); err != nil || got.State != Held || got.Reason != "migration" {
		t.Fatalf("read recognizable future lease = %+v, %v", got, err)
	}
	for name, transition := range map[string]func(string, string) (Lease, error){"open": s.Open, "hold": s.Hold, "release": s.Release} {
		if _, err := transition("Alpha", "attempted rewrite"); !errors.Is(err, ErrNewerSchema) {
			t.Errorf("%s on future schema = %v; want ErrNewerSchema", name, err)
		}
	}
	if got, err := os.ReadFile(p); err != nil || string(got) != string(future) {
		t.Fatalf("future state changed: %q, %v", got, err)
	}
	if _, err := os.Lstat(p + ".corrupt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("future state was quarantined: %v", err)
	}
	incompatible := []byte(`{"schema_version":99,"project":"Alpha","state":{"status":"future"},"reason":"migration"}`)
	p = writeFixture(t, s, incompatible)
	if _, err := s.Read("Alpha"); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("incompatible future read = %v; want ErrNewerSchema", err)
	}
	if got, err := os.ReadFile(p); err != nil || string(got) != string(incompatible) {
		t.Fatalf("incompatible future state changed: %q, %v", got, err)
	}
}

func TestFailedReleasePreservesHold(t *testing.T) {
	s := New(t.TempDir())
	original, err := s.Hold("Alpha", "push still running")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.path("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", filepath.Base(p))
	if _, err := s.Release("Alpha", "release attempt"); err == nil {
		t.Fatal("release unexpectedly succeeded with an injected atomic write fault")
	}
	if got, err := s.Read("Alpha"); err != nil || got != original {
		t.Fatalf("failed release cleared the hold: %+v, %v; want %+v", got, err, original)
	}
}

func TestTransitionsRequireProjectAndReason(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uncreated")
	s := New(dir)
	for name, transition := range map[string]func(string, string) (Lease, error){"open": s.Open, "hold": s.Hold, "release": s.Release} {
		if _, err := transition("Alpha", "  "); err == nil {
			t.Errorf("%s accepted a blank reason", name)
		}
		if _, err := transition("  ", "reason"); err == nil {
			t.Errorf("%s accepted a blank project", name)
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid requests touched the store: %v", err)
	}
}

func TestHoldMetadataAndDerivedExpiry(t *testing.T) {
	s := New(t.TempDir())
	start := time.Date(2026, 11, 26, 13, 0, 0, 0, time.FixedZone("fixed", -5*60*60))
	now := start
	s.now = func() time.Time { return now }
	held, err := s.HoldWithOptions("Alpha", "push running", HoldOptions{HolderSession: "session-1"})
	if err != nil {
		t.Fatal(err)
	}
	if held.HolderSession != "session-1" || held.HeldAt != start.UTC() ||
		held.UpdatedAt != start.UTC() || held.ExpiresAt != start.Add(2*time.Hour).UTC() {
		t.Errorf("hold metadata = %+v; want session-1 and UTC timestamps with 2h expiry", held)
	}
	path, err := s.path("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(before, &wire); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"holder_session", "held_at", "updated_at", "expires_at"} {
		if _, found := wire[name]; !found {
			t.Errorf("durable metadata omitted %q", name)
		}
	}
	if _, found := wire["expired"]; found {
		t.Error("derived expiry is stored")
	}
	now = start.Add(2*time.Hour - time.Nanosecond)
	if fresh, err := s.Read("Alpha"); err != nil || fresh != held || fresh.Expired {
		t.Errorf("read just before deadline = %+v, %v; want original fresh hold", fresh, err)
	}
	if _, err := s.Open("Alpha", "blocked by fresh hold"); !errors.Is(err, ErrHeld) {
		t.Errorf("open with fresh hold = %v; want ErrHeld", err)
	}
	now = start.Add(2 * time.Hour)
	want := held
	want.Expired = true
	if expired, err := s.Read("Alpha"); err != nil || expired != want {
		t.Errorf("read at deadline = %+v, %v; want same hold with derived expiry", expired, err)
	}
	now = start.Add(3 * time.Hour)
	if expired, err := s.Read("Alpha"); err != nil || expired != want {
		t.Errorf("reread past deadline = %+v, %v; want stable hold and update times", expired, err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Error("observing expiry modified the persisted lease")
	}
}

func TestHoldSupportsExplicitTTLAndExpiredReplacement(t *testing.T) {
	s := New(t.TempDir())
	now := time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	ttl := 25 * time.Minute
	start := now
	got, err := s.HoldWithOptions("Alpha", "first", HoldOptions{HolderSession: "session-1", TTL: ttl})
	if err != nil || !got.ExpiresAt.Equal(start.Add(ttl)) {
		t.Errorf("explicit TTL = %+v, %v; want expiry after %s", got, err, ttl)
	}
	now = start.Add(ttl + time.Second)
	got, err = s.HoldWithOptions("Alpha", "replacement", HoldOptions{HolderSession: "session-2"})
	if err != nil || got.State != Held || got.HolderSession != "session-2" || got.Expired || !got.HeldAt.Equal(now) {
		t.Errorf("replacement hold = %+v, %v", got, err)
	}
	if _, err := s.HoldWithOptions("Beta", "invalid", HoldOptions{TTL: -time.Second}); err == nil {
		t.Error("HoldWithOptions accepted a negative TTL")
	}
}

func TestLegacyHeldLeaseHasNoImplicitExpiry(t *testing.T) {
	s := New(t.TempDir())
	s.now = func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	data := []byte(`{"schema_version":1,"project":"Alpha","state":"held","reason":"legacy hold"}`)
	p := writeFixture(t, s, data)
	want := Lease{Project: "Alpha", State: Held, Reason: "legacy hold"}
	if got, err := s.Read("Alpha"); err != nil || got != want {
		t.Fatalf("legacy hold = %+v, %v; want active hold with unknown metadata", got, err)
	}
	if _, err := s.Open("Alpha", "still blocked"); !errors.Is(err, ErrHeld) {
		t.Errorf("open with legacy hold = %v; want ErrHeld", err)
	}
	if after, err := os.ReadFile(p); err != nil || string(after) != string(data) {
		t.Error("observing legacy hold modified the persisted lease")
	}
}

func writeFixture(t *testing.T, s Store, data []byte) string {
	t.Helper()
	p, err := s.path("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}
