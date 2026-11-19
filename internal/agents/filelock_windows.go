//go:build windows

package agents

import (
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func withFileLock(path string, fn func()) error {
	lf, err := os.OpenFile(path+".lck", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("open agent lock %s.lck: %w", path, err)
	}
	defer lf.Close()
	if err := filelock.Lock(lf); err != nil {
		return fmt.Errorf("lock agent state %s.lck: %w", path, err)
	}
	defer filelock.Unlock(lf)
	fn()
	return nil
}
