package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestVerifyFlagsEditedSealedSegment(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	at(t, j, "2026-11-01T01:00:00Z")
	addEvent(t, j)
	path := filepath.Join(j.Dir, "2026-10.jsonl")
	b := contents(t, path)
	b[0] = '['
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0400); err != nil {
		t.Fatal(err)
	}
	if r := j.Verify(); r.Count("seal_mismatch") != 1 || !r.HasSevere() {
		t.Fatalf("edited sealed bytes not convicted: %+v", r)
	}
	before := contents(t, path)
	_ = j.Verify()
	if _, err := j.Append(context.Background(), event(t)); err == nil {
		t.Fatal("append accepted corrupted sealed history")
	} // Preserve/refuse, never rebaseline the seal.
	if r := j.Verify(); r.Count("seal_mismatch") != 1 {
		t.Fatalf("append repaired an edited sealed segment: %+v", r)
	}
	if !bytes.Equal(before, contents(t, path)) {
		t.Error("Verify repaired/tampered with sealed bytes")
	}
}
func TestVerifyFlagsUnexplainedInvalidLine(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	appendFixturePublished(t, j, []byte("{broken\n"))
	if r := j.Verify(); r.Count("invalid_unexplained") != 1 || !r.HasSevere() {
		t.Fatalf("unexplained invalid line not severe: %+v", r)
	}
}
func TestVerifyFlagsTestOriginInDefaultDir(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	ops := j.fs()
	ops.isDefault = func(string) bool { return true }
	j.ops = &ops
	if r := j.Verify(); r.Count("test_origin") != 2 || !r.HasSevere() {
		t.Fatalf("default-dir test origin not severe: %+v", r)
	}
}
func TestVerifyFlagsForgedProof(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	e, err := j.prepare(event(t))
	if err != nil {
		t.Fatal(err)
	}
	e.Actor = Actor{Kind: "owner", Basis: "touchid", Proof: &Proof{Method: "touchid", KeyID: "forged", Sig: "not-a-proof"}}
	raw, _ := json.Marshal(e)
	appendFixturePublished(t, j, append(raw, '\n'))
	if Confirmed(e) {
		t.Fatal("raw proof fabricated confirmation")
	}
	if r := j.Verify(); r.Count("proof_present") != 1 || !r.HasSevere() {
		t.Fatalf("forged proof not severe: %+v", r)
	}
}
func TestVerifyFlagsWrongPreviousSeal(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	at(t, j, "2026-11-01T01:00:00Z")
	addEvent(t, j)
	path := filepath.Join(j.Dir, "2026-11.jsonl")
	lines := bytes.Split(contents(t, path), []byte{'\n'})
	var header Event
	if err := json.Unmarshal(lines[0], &header); err != nil {
		t.Fatal(err)
	}
	header.Payload = json.RawMessage(`{"prev":{"segment":"2026-10","sha256":"wrong","bytes":1}}`)
	lines[0], _ = json.Marshal(header)
	publishFixtureBytes(t, j, func(target string) {
		if target != path {
			t.Fatal("wrong active fixture target")
		}
		if err := os.WriteFile(path, bytes.Join(lines, []byte{'\n'}), 0600); err != nil {
			t.Fatal(err)
		}
	})
	if r := j.Verify(); r.Count("link_mismatch") != 1 || !r.HasSevere() {
		t.Fatalf("broken previous seal not severe: %+v", r)
	}
}
func TestVerifyReportsUnknownAndNewerWithoutRewriting(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	e, err := j.prepare(event(t))
	if err != nil {
		t.Fatal(err)
	}
	e.Type = "future.known-shape"
	raw, _ := json.Marshal(e)
	appendFixturePublished(t, j, append(raw, '\n'))
	appendFixturePublished(t, j, []byte("{\"v\":2,\"id\":\"future-id\",\"type\":\"future.new-envelope\"}\n"))
	before := contents(t, j.segmentPath())
	unknownCallback := false
	_, st, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.V == 1 && strings.HasPrefix(e.Type, "future.") {
			unknownCallback = true
		}
		return true
	})
	if err != nil || st.UnknownType != 2 || st.Newer != 1 || unknownCallback {
		t.Fatalf("unknown/newer handling=%+v callback=%v err=%v", st, unknownCallback, err)
	}
	r := j.Verify()
	if r.Count("unknown_type") != 2 || r.Count("newer_version") != 1 || r.HasSevere() {
		t.Fatalf("future facts falsely severe: %+v", r)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("read rewrote future bytes")
	}
}
func TestVerifyReportsUnsealedPastMonth(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	at(t, j, "2026-11-01T01:00:00Z")
	r := j.Verify()
	if r.Count("unsealed_past_month") != 1 || r.HasSevere() {
		t.Fatalf("past unsealed is report-only: %+v", r)
	}
}
func TestJournalNotInSyncAllowlist(t *testing.T) {
	for _, name := range support.StateSyncEntries() {
		if strings.Contains(strings.ToLower(name), "journal") {
			t.Fatalf("journal unexpectedly syncs: %s", name)
		}
	}
}

func TestVerifyUnrepairedUnterminatedTailIsSevere(t *testing.T) {
	for _, shape := range []string{"partial-json", "valid-json-without-newline"} {
		t.Run(shape, func(t *testing.T) {
			j := fixture(t)
			enableFixture(t, j)
			addEvent(t, j)
			raw := []byte(`{"v":1,"unfinished":`)
			if shape == "valid-json-without-newline" {
				e, err := j.prepare(event(t))
				if err != nil {
					t.Fatal(err)
				}
				raw, err = json.Marshal(e)
				if err != nil {
					t.Fatal(err)
				}
			}
			appendRaw(t, j.segmentPath(), raw)
			before := contents(t, j.segmentPath())
			business := 0
			_, _, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
				if e.Type == OwnerSeen {
					business++
				}
				return true
			})
			if !errors.Is(err, ErrUnpublishedBatch) || business != 1 {
				t.Fatalf("Scan admitted unfinished bytes: business=%d err=%v", business, err)
			}
			r := j.Verify()
			if r.Count("unpublished_batch") != 1 || !r.HasSevere() {
				t.Fatalf("unfinished tail was reported intact: %+v", r)
			}
			if !bytes.Equal(before, contents(t, j.segmentPath())) {
				t.Error("Verify repaired an unfinished tail")
			}
		})
	}
}
func TestVerifyDefaultDirectoryClassificationIsOnce(t *testing.T) {
	j := enabledFixture(t)
	for i := 0; i < 20; i++ {
		addEvent(t, j)
	}
	ops := j.fs()
	classify := ops.isDefault
	calls := 0
	ops.isDefault = func(dir string) bool { calls++; return classify(dir) }
	j.ops = &ops
	r := j.Verify()
	if r.HasSevere() {
		t.Fatalf("healthy fixture verify=%+v", r)
	}
	if calls != 1 {
		t.Errorf("Verify classified the support path %d times for21 records; want once", calls)
	}
}

func TestVerifyUnsafeLockSentinelsAreNotOpened(t *testing.T) {
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			j := fixture(t)
			enableFixture(t, j)
			addEvent(t, j)
			lock := filepath.Join(j.Dir, "journal.lck")
			if err := os.Remove(lock); err != nil {
				t.Fatal(err)
			}
			var target string
			if kind == "directory" {
				if err := os.Mkdir(lock, 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				target = filepath.Join(t.TempDir(), "owned-lock-target")
				if err := os.WriteFile(target, []byte("owned target\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, lock); err != nil {
					t.Fatal(err)
				}
			}
			r := j.Verify()
			if !r.HasSevere() || r.Count("source_busy_or_unavailable") != 1 || r.Writable {
				t.Fatalf("unsafe %s lock reported intact/writable: %+v", kind, r)
			}
			named := false
			for _, s := range r.Sources {
				if s.Name == "journal.lck" && !s.OK && s.Error != "" {
					named = true
				}
			}
			if !named {
				t.Fatalf("unsafe sentinel error not named: %+v", r.Sources)
			}
			if target != "" {
				if got, err := os.ReadFile(target); err != nil || string(got) != "owned target\n" {
					t.Errorf("Verify changed target: %q %v", got, err)
				}
				if fi, err := os.Stat(target); err != nil || fi.Mode().Perm() != 0600 {
					t.Errorf("Verify changed target mode: %v %v", fi, err)
				}
			}
		})
	}
}
func TestVerifyEarlyScanListingErrorIsSevereAndNamed(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	ops := j.fs()
	readDir := ops.readDir
	calls := 0
	ops.readDir = func(path string) ([]os.DirEntry, error) {
		calls++
		if calls == 1 {
			return nil, fmt.Errorf("synthetic initial scan listing failure")
		}
		return readDir(path)
	}
	j.ops = &ops
	r := j.Verify()
	if calls < 1 {
		t.Fatal("scan listing discriminator was not delivered")
	}
	if !r.HasSevere() || r.Count("source_error") < 1 {
		t.Fatalf("Scan failed before Sources but Verify reported intact: %+v", r)
	}
	named := false
	for _, s := range r.Sources {
		if s.Name == "journal" && !s.OK && strings.Contains(s.Error, "initial scan listing") {
			named = true
		}
	}
	if !named {
		t.Fatalf("early Scan listing error lacks journal source: %+v", r.Sources)
	}
}
