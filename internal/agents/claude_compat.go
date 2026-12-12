package agents

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/clitracking"
)

// Claude 2.1.341 requires explicit account-switch consent for -p resumes.
// The version of the resolved executable decides the flag, so private installs
// and test binaries receive the same gate. Unknown versions retain the older
// argv contract.
const accountSwitchMinVersion = "2.1.341"

// claudeBinKey identifies one build of a binary: a rewritten or upgraded file
// changes its mtime or size and is probed again.
type claudeBinKey struct {
	path  string
	mtime int64
	size  int64
}

var (
	claudeVersionMu     sync.Mutex
	claudeVersionCache  = map[claudeBinKey]string{} // "" records an unreadable version
	claudeVersionProbes atomic.Int64                // exec count, for tests
)

func claudeKeyFor(bin string) (claudeBinKey, bool) {
	st, err := os.Stat(bin) // follows symlinks: the resolved file's identity
	if err != nil {
		return claudeBinKey{}, false
	}
	return claudeBinKey{path: bin, mtime: st.ModTime().UnixNano(), size: st.Size()}, true
}

// rememberClaudeVersion records a version learned without running the binary
// (the session init event reports it), so a later resume needs no probe.
func rememberClaudeVersion(bin, version string) {
	version = strings.TrimSpace(version)
	if bin == "" || version == "" {
		return
	}
	if k, ok := claudeKeyFor(bin); ok {
		claudeVersionMu.Lock()
		claudeVersionCache[k] = version
		claudeVersionMu.Unlock()
	}
}

// claudeVersion returns the cached version of bin. When probe is true and the
// binary has not been seen, it runs `--version` once and caches the answer
// (including a failure, so a broken binary is not retried on every spawn).
func claudeVersion(bin string, probe bool) string {
	k, ok := claudeKeyFor(bin)
	if !ok {
		return ""
	}
	claudeVersionMu.Lock()
	defer claudeVersionMu.Unlock()
	if v, hit := claudeVersionCache[k]; hit {
		return v
	}
	if !probe {
		return ""
	}
	claudeVersionProbes.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// Neutral cwd and minimal environment: the probe must not see the
	// caller's project directory or project env, and anything the binary
	// writes lands in a directory removed afterwards.
	v := ""
	if dir, derr := os.MkdirTemp("", "commandem-claude-version-"); derr == nil {
		defer os.RemoveAll(dir)
		cmd := exec.CommandContext(ctx, bin, "--version")
		cmd.Dir = dir
		cmd.Env = claudebin.EnsurePATH([]string{
			"PATH=" + os.Getenv("PATH"),
			"HOME=" + os.Getenv("HOME"),
			"TMPDIR=" + dir,
			"LANG=" + os.Getenv("LANG"),
		})
		cmd.WaitDelay = 100 * time.Millisecond
		out, err := cmd.Output()
		fields := strings.Fields(string(out))
		if err == nil && len(fields) > 0 {
			v = fields[0]
		}
	}
	claudeVersionCache[k] = v
	return v
}

func accountSwitchFor(version string) []string {
	if version == "" {
		return nil
	}
	order, err := clitracking.CompareVersions(version, accountSwitchMinVersion)
	if err != nil || order < 0 {
		return nil
	}
	return []string{"--allow-account-switch"}
}

// claudeAccountSwitchArgs is called only when --resume is being added. It
// probes an unseen binary once.
func claudeAccountSwitchArgs(bin string) []string {
	if bin == "" {
		return nil
	}
	return accountSwitchFor(claudeVersion(bin, true))
}

// claudeAccountSwitchArgsKnown never runs the binary: a reconnect respawn
// relies on the version the earlier spawn reported, and an unknown version
// keeps the older argv.
func claudeAccountSwitchArgsKnown(bin string) []string {
	if bin == "" {
		return nil
	}
	return accountSwitchFor(claudeVersion(bin, false))
}
