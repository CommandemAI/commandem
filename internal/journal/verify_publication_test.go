package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestVerifyCompleteOpenLineDeletionNamesCheckpointIntegrity(t *testing.T) {
	j := integratedFixture(t, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	for i := 0; i < 2; i++ {
		if _, err := j.Append(context.Background(), event(t)); err != nil {
			t.Fatal(err)
		}
	}
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.Dir, c.Segment)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(before, []byte{'\n'})
	if len(lines) < 4 {
		t.Fatal("complete-line deletion fixture missing")
	}
	changed := append(append([]byte(nil), lines[0]...), bytes.Join(lines[2:], nil)...)
	if err = os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, present, err := j.Birth(); err != nil || !present {
		t.Fatalf("birth/header opposite failed: %v %v", present, err)
	}
	r := j.Verify()
	if !r.HasSevere() || r.Count("checkpoint_integrity") < 1 {
		t.Fatalf("valid line deletion not attributed to committed prefix: %+v", r)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(changed, after) {
		t.Fatal("Verify repaired or rewrote deleted source")
	}
}
func TestVerifySealLineCountMismatchIsNamed(t *testing.T) {
	first := time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC)
	j := integratedFixture(t, first)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	j.now = func() time.Time { return first.Add(2 * time.Hour) }
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	s, ok, err := readSeal(j.Dir, "2026-10")
	if err != nil || !ok {
		t.Fatalf("seal not delivered: %v %v", ok, err)
	}
	s.Lines++
	raw, _ := json.Marshal(s)
	path := sealPath(j.Dir, "2026-10")
	if err = os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	r := j.Verify()
	if !r.HasSevere() || r.Count("seal_mismatch") < 1 {
		t.Fatalf("seal line count mismatch not named: %+v", r)
	}
}
func TestVerifyProofOriginUsePhysicalUnknownDuplicates(t *testing.T) {
	j := integratedFixture(t, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	e := Event{V: Version, ID: id, TS: j.clock(), Type: "unknown.fixture", Idem: "same-unknown-key", Actor: Actor{Kind: "owner", Basis: "claimed", Proof: &Proof{Method: "touchid", KeyID: "fixture", Sig: "synthetic"}}, Origin: Origin{Test: true}, Payload: json.RawMessage(`{}`)}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	f, err := os.OpenFile(filepath.Join(j.Dir, c.Segment), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = f.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	unlock, err := j.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = j.publishCheckpointLocked(c.Segment, c.Bytes+int64(2*len(raw)))
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	ops := j.fs()
	ops.isDefault = func(string) bool { return true }
	j.ops = &ops
	r := j.Verify()
	if r.Count("proof_present") != 2 || r.Count("test_origin") < 2 || !r.HasSevere() {
		t.Fatalf("physical unknown/duplicate proof was filtered away: %+v", r)
	}
}
func TestVerifyWaitsForWriterPublicationBeforeClassification(t *testing.T) {
	j := integratedFixture(t, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "1s")
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var observe atomic.Bool
	classification := make(chan struct{}, 1)
	ops := j.fs()
	publish := ops.writeCheckpoint
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ops.writeCheckpoint = func(path string, raw []byte) error {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return publish(path, raw)
	}
	ops.isDefault = func(string) bool {
		if observe.Load() {
			select {
			case classification <- struct{}{}:
			default:
			}
		}
		return false
	}
	j.ops = &ops
	writerDone := make(chan struct{})
	verifyDone := make(chan struct{})
	verifyStarted := false
	var writerErr error
	var report Report
	defer func() {
		once.Do(func() { close(release) })
		cancel()
		wait := func(done <-chan struct{}, label string) {
			timer := time.NewTimer(1500 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-done:
			case <-timer.C:
				t.Error(label + " did not close within cleanup bound")
			}
		}
		wait(writerDone, "writer")
		if verifyStarted {
			wait(verifyDone, "verifier")
		}
	}()
	prepared := event(t)
	go func() { _, writerErr = j.Append(ctx, prepared); close(writerDone) }()
	select {
	case <-entered:
	case <-writerDone:
		t.Fatalf("writer closed before publication prerequisite: %v", writerErr)
	case <-ctx.Done():
		t.Fatal("writer never reached post-Sync publication boundary")
	}
	observe.Store(true)
	verifyStarted = true
	go func() { report = j.Verify(); close(verifyDone) }()
	timer := time.NewTimer(30 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-classification:
		t.Error("Verify classified integrity before acquiring writer publication lock")
	case <-verifyDone:
		t.Error("Verify returned while unpublished writer still held the lock")
	case <-timer.C:
	}
	once.Do(func() { close(release) })
	select {
	case <-writerDone:
	case <-ctx.Done():
		t.Fatal("writer closure missing")
	}
	select {
	case <-verifyDone:
	case <-ctx.Done():
		t.Fatal("verifier closure missing")
	}
	if writerErr != nil {
		t.Fatal(writerErr)
	}
	if report.HasSevere() {
		t.Fatalf("cooperating append became false corruption: %+v", report)
	}
	select {
	case <-classification:
	default:
		t.Fatal("classification opposite was never delivered")
	}
}
func TestVerifyKnownActivationDeletionNeverReadsNeverWritten(t *testing.T) {
	j := activationBare(t)
	if _, err := j.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(j.Dir); err != nil {
		t.Fatal(err)
	}
	r := j.Verify()
	if r.NeverWritten || r.Count("birth_integrity") != 1 || !r.HasSevere() {
		t.Fatalf("outside metadata ignored after deletion: %+v", r)
	}
	if _, err := os.Stat(j.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read-only Verify recreated deleted tree")
	}
}
