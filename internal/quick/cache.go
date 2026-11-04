package quick

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// CacheSchemaVersion is the quick_cache file schema this binary writes.
const CacheSchemaVersion = 1

// CacheFile is the on-disk cache of one project+agent+profile listing.
type CacheFile struct {
	SchemaVersion int       `json:"schema_version"`
	CachedAt      time.Time `json:"cached_at"`
	Project       string    `json:"project"`
	WorkdirHash   string    `json:"workdir_hash"`
	// Head is the short git HEAD when the cache was written ("" if unknown).
	Head  string `json:"head,omitempty"`
	Quick Quick  `json:"quick"`
}

var unsafeKeyRE = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func keyPart(s string) string {
	c := strings.Trim(unsafeKeyRE.ReplaceAllString(s, "_"), "._")
	if len(c) > 40 {
		c = c[:40]
	}
	if c == "" {
		c = "-"
	}
	return c
}

// CachePath is <dir>/<project>__<agent>__<profile>-<hash>.json. The hash of
// the raw triple keeps sanitized-equal keys ("a/b" vs "a_b") distinct.
func CachePath(dir, project, workdirHash, agent, profile string) string {
	sum := sha256.Sum256([]byte(project + "\x00" + workdirHash + "\x00" + agent + "\x00" + profile))
	name := keyPart(project) + "__" + keyPart(agent) + "__" + keyPart(profile) + "-" + hex.EncodeToString(sum[:])[:8] + ".json"
	return filepath.Join(dir, name)
}

// ReadCache returns nil,nil when there is no usable cache: absent, corrupt
// (quarantined to <name>.corrupt), written by a newer schema, or written for
// a different folder (workdirHash mismatch).
func ReadCache(path, workdirHash string) (*CacheFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var c CacheFile
	if err := json.Unmarshal(b, &c); err != nil {
		_, _ = store.QuarantineCorrupt(path)
		return nil, nil
	}
	if c.SchemaVersion > CacheSchemaVersion || c.SchemaVersion == 0 || c.WorkdirHash != workdirHash {
		return nil, nil
	}
	return &c, nil
}

// WriteCache atomically writes the cache (0600), refusing to overwrite a file
// stamped by a newer schema.
func WriteCache(path, project, workdirHash, head string, q Quick, at time.Time) error {
	if b, err := os.ReadFile(path); err == nil {
		var head struct {
			SchemaVersion int `json:"schema_version"`
		}
		if json.Unmarshal(b, &head) == nil && head.SchemaVersion > CacheSchemaVersion {
			return ErrNewerSchema
		}
	}
	q.Pinned, q.SourceMS, q.Cache, q.CachedAt, q.Stale = nil, nil, "", "", false
	b, err := json.Marshal(CacheFile{SchemaVersion: CacheSchemaVersion, CachedAt: at.UTC(), Project: project, WorkdirHash: workdirHash, Head: head, Quick: q})
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, b, 0o600)
}

// WithholdSensitive returns a copy of q with no prompt text and no repository
// content (Frequent and Context), for classifications that must not persist
// them.
func WithholdSensitive(q Quick, classification string) Quick {
	why := "not cached: project classification is " + classification
	q.Frequent = FrequentSection{Section: Unavailable(why), Items: []FrequentItem{}}
	q.Context = ContextSection{Section: Unavailable(why), Items: []ContextItem{}}
	return q
}

// PurgeCache deletes every cache file recorded for project (all agent/profile
// keys, all folders). A file too corrupt to name its project is left to the
// normal quarantine path.
func PurgeCache(dir, project string) (int, error) { return purgeCache(dir, project, false) }

// PurgeCacheContent deletes only the project's cache files that still hold
// prompt text or repository content, leaving already-withheld copies (which
// keep Saved and Scripts fast) in place.
func PurgeCacheContent(dir, project string) (int, error) { return purgeCache(dir, project, true) }

func purgeCache(dir, project string, onlyContent bool) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var head struct {
			Project string `json:"project"`
			Quick   struct {
				Frequent struct {
					Items []json.RawMessage `json:"items"`
				} `json:"frequent"`
				Context struct {
					Items []json.RawMessage `json:"items"`
				} `json:"context"`
			} `json:"quick"`
		}
		if json.Unmarshal(b, &head) != nil || head.Project != project {
			continue
		}
		if onlyContent && len(head.Quick.Frequent.Items) == 0 && len(head.Quick.Context.Items) == 0 {
			continue
		}
		{
			if os.Remove(p) == nil {
				n++
			}
		}
	}
	return n, nil
}

// Agent/profile ranking boost. Bounded multipliers: ranking only, never a filter.
const (
	agentBoost   = 1.25
	profileBoost = 1.25
)

// BoostFrequent applies the bounded agent/profile boost, re-sorts (stable) and
// truncates to limit. With no agent/profile it only truncates.
func BoostFrequent(items []FrequentItem, agent, profile string, limit int) []FrequentItem {
	out := append([]FrequentItem(nil), items...)
	if agent != "" || profile != "" {
		for i := range out {
			m := 1.0
			agentMatch := agent != "" && out[i].Agent == agent
			if agentMatch {
				m *= agentBoost
			}
			if profile != "" && out[i].Profile == profile && (agent == "" || agentMatch) {
				m *= profileBoost
			}
			if m > 1 {
				out[i].Score *= m
				label := agent
				if profile != "" {
					label += "/" + profile
				}
				note := "boosted: " + label + " ranking only, not a filter"
				if out[i].Reason == "" {
					out[i].Reason = note
				} else {
					out[i].Reason += " (" + note + ")"
				}
			}
		}
		sortStableByScore(out)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func sortStableByScore(a []FrequentItem) {
	// insertion sort: n is tiny (<= ~30) and it is stable.
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j].Score > a[j-1].Score; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}
