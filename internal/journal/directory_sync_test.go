package journal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestActivationDataDirectorySyncFailureLeavesKnownIntent(t *testing.T) {
	j := activationBare(t)
	ops := j.fs()
	calls := 0
	ops.syncDir = func(path string) error {
		calls++
		if path != j.Dir {
			t.Error("wrong data-directory sync target")
		}
		return errors.New("synthetic directory sync failure")
	}
	j.ops = &ops
	b, err := j.Enable(context.Background())
	if !errors.Is(err, ErrSyncMayPersist) || calls != 1 {
		t.Fatalf("data directory sync fence not delivered: calls=%d err=%v", calls, err)
	}
	c, err := j.readCheckpoint()
	if err != nil || c.Phase != "initializing" || !sameBirth(b, c.Birth) {
		t.Fatalf("activation published despite directory-sync failure: %+v %v", c, err)
	}
	if _, err = os.Stat(j.birthPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed directory fence published final birth")
	}
}
func TestRolloverDataDirectorySyncPrecedesOutsidePublication(t *testing.T) {
	first := time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC)
	j := integratedFixture(t, first)
	j.now = func() time.Time { return first.Add(2 * time.Hour) }
	ops := j.fs()
	syncDirectory := ops.syncDir
	publish := ops.writeCheckpoint
	var steps []string
	ops.syncDir = func(path string) error { steps = append(steps, "data-dir-sync"); return syncDirectory(path) }
	ops.writeCheckpoint = func(path string, raw []byte) error {
		var c CommitCheckpoint
		if json.Unmarshal(raw, &c) == nil && c.Segment == "2026-11.jsonl" {
			steps = append(steps, "new-pointer")
		}
		return publish(path, raw)
	}
	j.ops = &ops
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(steps, ",")
	if !strings.HasPrefix(joined, "data-dir-sync,new-pointer") {
		t.Fatalf("outside checkpoint did not follow data-directory entry fence: %s", joined)
	}
}
