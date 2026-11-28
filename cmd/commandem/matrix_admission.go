package main

import (
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Reason words a Matrix reader reports about the local index. They cross to
// clients through contract/vocab.json (matrix_index_reasons); index_missing is
// reserved for a file that is genuinely absent.
const (
	matrixReasonIndexMissing      = "index_missing"
	matrixReasonRegistryChanged   = "registry_changed"
	matrixReasonSchemaMismatch    = "schema_mismatch"
	matrixReasonProjectionMissing = "projection_missing"
	matrixReasonStale             = "stale"
	matrixReasonCachedSnapshot    = "cached_snapshot"
	matrixReasonCachedOnly        = "cached_only"
)

// matrixIndexStaleAfter is the age past which a reader labels an otherwise
// usable index "stale". It is a label, not a refusal.
const matrixIndexStaleAfter = 6 * time.Hour

// matrixAvailability is one reader's verdict on the index file.
type matrixAvailability struct {
	State     string // unavailable | cached
	Reason    string
	UpdatedAt time.Time
	Age       time.Duration
}

// matrixIndexAvailability explains why an index can or cannot be served. The
// reason is derived from the file's real condition, never defaulted.
func matrixIndexAvailability(idx MatrixIndex, file matrixIndexFile, registryID string, now time.Time) matrixAvailability {
	out := matrixAvailability{State: "unavailable"}
	stamp := file.ModTime
	if idx.present {
		stamp = idx.UpdatedAt
	}
	out.UpdatedAt = stamp
	if !stamp.IsZero() {
		out.Age = now.Sub(stamp)
		if out.Age < 0 {
			out.Age = 0
		}
	}
	switch {
	case file.State == "absent":
		out.Reason = matrixReasonIndexMissing
	case !idx.present:
		out.Reason = matrixReasonSchemaMismatch
	default:
		// A registry change no longer refuses the index: readers admit entries
		// one by one (matrixEntryAdmitted) and report what is missing.
		out.State = "cached"
		switch {
		case idx.Registry != registryID:
			out.Reason = matrixReasonRegistryChanged
		case out.Age > matrixIndexStaleAfter:
			out.Reason = matrixReasonStale
		case idx.Projection == nil || !idx.Projection.IndexUpdatedAt.Equal(idx.UpdatedAt):
			out.Reason = matrixReasonProjectionMissing
		default:
			out.Reason = matrixReasonCachedSnapshot
		}
	}
	return out
}

// matrixEntryAdmitted is the reader-side per-entry check against the current
// profiles: the account must still exist and the entry's root must lie under
// that account's current home. A nil profile map admits everything (callers
// that have no profile context).
func matrixEntryAdmitted(e matrixIndexEntry, profiles map[string][]agentaccount.Profile) bool {
	if profiles == nil {
		return true
	}
	for _, p := range profiles[e.Provider] {
		if p.Name != e.Account {
			continue
		}
		home := matrixCanonicalPath(p.Home)
		root := matrixCanonicalPath(e.Root)
		return e.Root == "" || root == home || strings.HasPrefix(root, home+"/")
	}
	return false
}

// matrixMissingRoots lists current projects and account roots the index never
// scanned: "project/<name>" and "<provider>/<account>". An index written
// before roots were recorded falls back to the accounts that have entries.
func matrixMissingRoots(idx MatrixIndex, configs []registry.ProjectConfig, profiles map[string][]agentaccount.Profile) []string {
	var missing []string
	if len(idx.ProjectPaths) > 0 {
		known := map[string]bool{}
		for _, p := range idx.ProjectPaths {
			known[p] = true
		}
		projects, _ := matrixProjects(configs)
		for _, p := range projects {
			if !known[p.path] {
				missing = append(missing, "project/"+p.name)
			}
		}
	}
	scanned := map[string]bool{}
	if len(idx.Roots) > 0 {
		for _, r := range idx.Roots {
			scanned[r.Provider+"\x00"+r.Account] = true
		}
	} else {
		for _, e := range idx.Entries {
			scanned[e.Provider+"\x00"+e.Account] = true
		}
	}
	for provider, list := range profiles {
		for _, p := range list {
			if !scanned[provider+"\x00"+p.Name] {
				missing = append(missing, provider+"/"+p.Name)
			}
		}
	}
	sort.Strings(missing)
	return missing
}
