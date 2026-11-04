package outbox

import (
	"os"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func appRunning(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	ok, err := filelock.TryLock(f)
	if err != nil {
		return false
	}
	if ok {
		_ = filelock.Unlock(f)
		return false
	}
	return true
}
