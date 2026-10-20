package privacygate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Scope names WHAT the decision was computed over. The audit that reopened
// Mission 545 found `privacy evaluate` reporting block from a workspace walk
// while the launch gate allowed the same project from a prompt-only scan. A
// decision that does not name its own scope cannot be compared to another one.
type Scope string

const (
	// ScopePrompt inspects only the outgoing text. It is correct for a project
	// whose classification does not authorize workspace-level enforcement.
	ScopePrompt Scope = "prompt"
	// ScopeWorkspace additionally consumes a bounded scan of the tracked
	// working set, because a provider-native client may read those files after
	// spawn regardless of what the current prompt names.
	ScopeWorkspace Scope = "workspace"
)

// ScopeFor is the single rule both `privacy evaluate` and the launch gate
// apply, so the preview and the launch can never disagree about scope.
func ScopeFor(policy privacy.ProjectPolicy) Scope {
	switch policy.EffectiveClassification() {
	case privacy.ClassificationConfidential, privacy.ClassificationRestricted:
		return ScopeWorkspace
	}
	if len(policy.RestrictedPaths) > 0 {
		return ScopeWorkspace
	}
	return ScopePrompt
}

// workspaceCacheEntry is local-only state, never a receipt: it exists so a
// multi-turn run does not re-walk the tree on every turn.
type workspaceCacheEntry struct {
	Key      string             `json:"key"`
	StoredAt time.Time          `json:"stored_at"`
	Scan     privacy.ScanResult `json:"scan"`
}

var workspaceMemo sync.Map // key -> privacy.ScanResult

// WorkspaceScan returns the bounded tracked-file scan for root, cached per
// (HEAD sha, classification hash) so an unchanged commit is walked once.
func WorkspaceScan(root string, policy privacy.ProjectPolicy) (privacy.ScanResult, error) {
	key := workspaceCacheKey(root, policy)
	if cached, ok := workspaceMemo.Load(key); ok {
		return cached.(privacy.ScanResult), nil
	}
	if scan, ok := readWorkspaceCache(key); ok {
		workspaceMemo.Store(key, scan)
		return scan, nil
	}
	scan, err := privacy.ScanProject(root, policy, privacy.ScanOptions{})
	if err != nil {
		return scan, err
	}
	workspaceMemo.Store(key, scan)
	writeWorkspaceCache(key, scan)
	return scan, nil
}

func workspaceCacheKey(root string, policy privacy.ProjectPolicy) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	sum := sha256.New()
	// This source-owned revision binds derived cache entries to scanner semantics.
	// Bump it explicitly when those semantics change; HEAD alone is insufficient.
	fmt.Fprintf(sum, "v2\n%s\n%s\n", abs, headSHA(abs))
	fmt.Fprintf(sum, "%s\n%s\n", policy.EffectiveClassification(), policy.EffectiveMinimumPosture())
	restricted := append([]string(nil), policy.RestrictedPaths...)
	patterns := append([]string(nil), policy.SensitivePatterns...)
	categories := append([]string(nil), policy.Categories...)
	sort.Strings(restricted)
	sort.Strings(patterns)
	sort.Strings(categories)
	fmt.Fprintf(sum, "%s\n%s\n%s\n", strings.Join(restricted, "\x00"), strings.Join(patterns, "\x00"), strings.Join(categories, "\x00"))
	return hex.EncodeToString(sum.Sum(nil))
}

// headSHA is best effort: a dirty or non-git tree yields an empty revision, so
// the cache key changes only when git says the tracked content changed. A
// working tree that is dirty relative to HEAD still keys on HEAD, which is the
// deliberate bound: the cache is a turn-level optimization, not an oracle.
func headSHA(root string) string {
	cmd := exec.Command("git", "-C", root, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func workspaceCachePath() string {
	return filepath.Join(support.Dir(), "privacy_scan_cache.json")
}

const workspaceCacheByteLimit = 16 << 20

// The derived disk cache is optional. Unsupported platforms deliberately miss;
// WorkspaceScan still performs and returns its unchanged authoritative scan.
// The bound applies to serialized input, not every allocation during decoding.
func readWorkspaceCache(key string) (scan privacy.ScanResult, hit bool) {
	flags, supported := workspaceCacheOpenFlags()
	if !supported {
		return privacy.ScanResult{}, false
	}
	path := workspaceCachePath()
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() < 0 || before.Size() > workspaceCacheByteLimit {
		return privacy.ScanResult{}, false
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return privacy.ScanResult{}, false
	}
	defer func() {
		if err := f.Close(); err != nil {
			scan, hit = privacy.ScanResult{}, false
		}
	}()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) ||
		opened.Size() < 0 || opened.Size() > workspaceCacheByteLimit ||
		opened.Size() != before.Size() || !opened.ModTime().Equal(before.ModTime()) {
		return privacy.ScanResult{}, false
	}
	// Capture the admitted extent before allocation. The extra byte detects an
	// observed extension without reading an unbounded growing file.
	data, err := io.ReadAll(io.LimitReader(f, opened.Size()+1))
	if err != nil || int64(len(data)) != opened.Size() {
		return privacy.ScanResult{}, false
	}
	readInfo, err := f.Stat()
	if err != nil || !os.SameFile(opened, readInfo) || readInfo.Size() != opened.Size() ||
		!readInfo.ModTime().Equal(opened.ModTime()) {
		return privacy.ScanResult{}, false
	}
	after, err := os.Lstat(path)
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(opened, after) ||
		after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return privacy.ScanResult{}, false
	}
	var entry workspaceCacheEntry
	if json.Unmarshal(data, &entry) != nil || entry.Key != key {
		return privacy.ScanResult{}, false
	}
	return entry.Scan, true
}

func writeWorkspaceCache(key string, scan privacy.ScanResult) {
	data, err := json.Marshal(workspaceCacheEntry{Key: key, StoredAt: time.Now().UTC(), Scan: scan})
	if err != nil {
		return
	}
	_ = store.WriteAtomic(workspaceCachePath(), data, 0o600)
}
