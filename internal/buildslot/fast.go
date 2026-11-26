package buildslot

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// The fast lane is one extra slot, outside the N general slots, that only fast
// jobs (pushes, landings, short focused tests) may take. Background and normal
// jobs never try it, so a push cannot sit behind a release build: it waits only
// for another fast job. Fast jobs have their own FIFO queue for the same
// reason. It is not counted in N, so raising or scaling N never starves it.

func fastPath() string { return filepath.Join(Dir(), "fast-0.lock") }

func tryAcquireFast(rec Holder) (*Held, error) {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(fastPath(), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	ok, err := filelock.TryLock(f)
	if err != nil || !ok {
		_ = f.Close()
		return nil, err
	}
	b, _ := json.Marshal(rec)
	_ = f.Truncate(0)
	_, _ = f.WriteAt(b, 0)
	return &Held{Slot: 0, Fast: true, f: f}, nil
}

// FastStatus reports the reserved fast slot. It is kept out of Status so
// existing callers that count busy general slots keep their meaning.
func FastStatus() SlotState {
	s := SlotState{Slot: 0, Lane: "fast"}
	f, err := os.OpenFile(fastPath(), os.O_RDWR, 0o644)
	if err != nil {
		return s // never taken
	}
	defer f.Close()
	ok, err := filelock.TryLock(f)
	if err == nil && ok {
		_ = filelock.Unlock(f)
		return s
	}
	s.Busy = true
	if b, rerr := os.ReadFile(fastPath()); rerr == nil && len(b) > 0 {
		var h Holder
		if json.Unmarshal(b, &h) == nil {
			s.Holder = &h
		}
	}
	return s
}
