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
	Quick         Quick     `json:"quick"`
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
func CachePath(dir, project, agent, profile string) string {
	sum := sha256.Sum256([]byte(project + "\x00" + agent + "\x00" + profile))
	name := keyPart(project) + "__" + keyPart(agent) + "__" + keyPart(profile) + "-" + hex.EncodeToString(sum[:])[:8] + ".json"
	return filepath.Join(dir, name)
}

// ReadCache returns nil,nil when there is no usable cache: absent, corrupt
// (quarantined to <name>.corrupt) or written by a newer schema.
func ReadCache(path string) (*CacheFile, error) {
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
	if c.SchemaVersion > CacheSchemaVersion || c.SchemaVersion == 0 {
		return nil, nil
	}
	return &c, nil
}

// WriteCache atomically writes the cache (0600), refusing to overwrite a file
// stamped by a newer schema.
func WriteCache(path string, q Quick, at time.Time) error {
	if b, err := os.ReadFile(path); err == nil {
		var head struct {
			SchemaVersion int `json:"schema_version"`
		}
		if json.Unmarshal(b, &head) == nil && head.SchemaVersion > CacheSchemaVersion {
			return ErrNewerSchema
		}
	}
	q.Pinned, q.SourceMS, q.Cache, q.CachedAt, q.Stale = nil, nil, "", "", false
	b, err := json.Marshal(CacheFile{SchemaVersion: CacheSchemaVersion, CachedAt: at.UTC(), Quick: q})
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, b, 0o600)
}

// WithholdFrequent returns a copy of q whose Frequent section carries no
// prompt text, for classifications that must not persist prompts.
func WithholdFrequent(q Quick, classification string) Quick {
	q.Frequent = FrequentSection{
		Section: Unavailable("not cached: project classification is " + classification),
		Items:   []FrequentItem{},
	}
	return q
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
