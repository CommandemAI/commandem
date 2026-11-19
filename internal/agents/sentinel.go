package agents

import (
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/support"
)

// The runner stop sentinel is the hard, out-of-band brake on the
// unattended runtime. `commandem kill` writes it; the runner loop
// (inc7) checks StopRequested() every tick AND before dequeuing, so a
// looping runner halts even if it is mid-task and unreachable by
// signal. A fresh `commandem runner` clears it on startup (starting is
// an explicit intent to run); `commandem kill --clear` clears it
// without starting. Deliberately a filesystem flag, not in-memory:
// it must work cross-process (the killer and the runner are different
// processes) and survive a wedged runner.
func stopSentinelPath() string { return support.Path("agents.runner.stop") }

// RequestStop writes the sentinel. Idempotent. Ensures the support
// dir exists first (mirrors the stores' save()), so it works on a
// machine that has never run commandem.
func RequestStop() error {
	p := stopSentinelPath()
	if p == "" {
		return os.ErrInvalid
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte("stop\n"), 0o644)
}

// StopRequested reports whether the sentinel is present.
func StopRequested() bool {
	_, err := os.Stat(stopSentinelPath())
	return err == nil
}

// ClearStop removes the sentinel. Absent file is success (idempotent).
func ClearStop() error {
	if err := os.Remove(stopSentinelPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
