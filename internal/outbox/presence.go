package outbox

import (
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func appRunning(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	// A failed try can be another probe holding the lock for microseconds,
	// not the app. Retry briefly so a closed app is not reported as running;
	// only a lock that stays held through every try counts.
	for i := 0; i < probeTries; i++ {
		ok, err := filelock.TryLock(f)
		if err != nil {
			return false
		}
		if ok {
			_ = filelock.Unlock(f)
			return false
		}
		if i < probeTries-1 {
			time.Sleep(probeGap)
		}
	}
	return true
}

const (
	probeTries = 4
	probeGap   = 10 * time.Millisecond
)
