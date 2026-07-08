package reseed

// Per-session ledger persistence (roadmap phase 31 P2). The re-seed ledger is
// no longer a per-turn throwaway: each compaction's distilled facts are MERGED
// into a durable, deduped, bounded ledger under the support dir, so facts don't
// decay across repeated compactions (the "structured slots carried verbatim"
// idea) and the whole accumulated ledger seeds the next turn. The file is plain
// markdown -- the user can open and edit it, and the next re-seed reads the
// edited version (`sessions --ledger` shows it + its path).

import (
	"os"
	"strings"

	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// maxLedgerLines bounds the accumulated ledger so injecting it every turn stays
// cheap; when over, the most RECENT facts are kept (closest to the live task).
const maxLedgerLines = 40

// Path returns the on-disk ledger file for a session ("" if the support dir or
// session id is unresolved). Exposed so `sessions --ledger` can print where to
// edit it.
func Path(session string) string {
	if session == "" {
		return ""
	}
	return support.Path("reseed", session+".md")
}

// Load reads a session's persisted ledger; "" (no error) when there is none.
func Load(session string) (string, error) {
	p := Path(session)
	if p == "" {
		return "", nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(b), nil
}

// Append merges freshly distilled facts into the session's ledger -- deduped (a
// fact already present isn't repeated) and bounded to the most recent
// maxLedgerLines -- and returns the resulting accumulated ledger. Missing dir is
// created by store.WriteAtomic.
func Append(session, facts string) (string, error) {
	p := Path(session)
	if p == "" {
		return "", nil
	}
	existing, _ := Load(session)
	merged := mergeFacts(existing, facts)
	if merged == "" {
		return "", nil
	}
	if err := store.WriteAtomic(p, []byte(merged+"\n"), 0o644); err != nil {
		return "", err
	}
	return merged, nil
}

// mergeFacts unions the "- " fact lines of existing + facts (case-insensitive
// dedup, existing order first so a manual edit is preserved), keeping the last
// maxLedgerLines. Non-bullet lines (a user's own prose edit) are dropped on
// merge -- the ledger is a fact list by contract.
func mergeFacts(existing, facts string) string {
	seen := map[string]bool{}
	var lines []string
	add := func(block string) {
		for _, ln := range strings.Split(block, "\n") {
			t := strings.TrimSpace(ln)
			if !strings.HasPrefix(t, "- ") {
				continue
			}
			norm := "- " + strings.TrimSpace(strings.TrimPrefix(t, "-"))
			key := strings.ToLower(norm)
			if seen[key] {
				continue
			}
			seen[key] = true
			lines = append(lines, norm)
		}
	}
	add(existing)
	add(facts)
	if len(lines) > maxLedgerLines {
		lines = lines[len(lines)-maxLedgerLines:]
	}
	return strings.Join(lines, "\n")
}
