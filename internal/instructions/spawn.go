package instructions

import (
	"os"
	"sort"
	"time"
)

// SpawnDisclosure runs before a chat or run starts. It checks and fingerprints
// the worktree's instruction files (recording any change as an event) and
// returns one plain line per file that came from a third-party clone and has
// not been marked as the owner's. It never refuses a spawn and swallows its own
// errors: a missing store simply discloses nothing.
func SpawnDisclosure(env Env, t Target) []string {
	if env.Paths.Store == "" || t.Dir == "" {
		return nil
	}
	env.Apply = true
	env.Origin = OriginSessionStart
	if env.Now.IsZero() {
		env.Now = time.Now()
	}
	if _, err := Check(env, []Target{t}); err != nil {
		return nil
	}
	sf, err := LoadStore(env.Paths)
	if err != nil {
		return nil
	}
	var lines []string
	for _, tr := range TrackedFiles(t) {
		if tr.Kind != "repo" {
			continue
		}
		if fp := sf.Files[tr.Path]; fp != nil && fp.Trust == TrustUntrusted {
			if _, err := os.Lstat(tr.Path); err == nil {
				lines = append(lines, "This repository's "+tr.Name+" came with the clone and was not written by you. Run `commandem instructions trust "+t.Project+" "+tr.Name+" --apply` once you have read it.")
			}
		}
	}
	sort.Strings(lines)
	return lines
}
