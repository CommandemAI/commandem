package sessiongraph

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

type FeatureCache struct {
	path    string
	Entries map[string]featureEntry `json:"entries"`
	Hits    int                     `json:"-"`
	Misses  int                     `json:"-"`
	dirty   bool
}

type featureEntry struct {
	Size    int64       `json:"size"`
	ModNS   int64       `json:"mod_ns"`
	Parser  string      `json:"parser"`
	Data    SessionData `json:"data"`
	CWD     string      `json:"cwd,omitempty"`
	Touched time.Time   `json:"touched"`
}

func LoadFeatureCache(path string) *FeatureCache {
	c := &FeatureCache{path: path, Entries: map[string]featureEntry{}}
	b, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	_ = json.Unmarshal(b, c)
	if c.Entries == nil {
		c.Entries = map[string]featureEntry{}
	}
	return c
}

func featureKey(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])
}

func (c *FeatureCache) Get(path, parser string) (SessionData, string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return SessionData{}, "", false
	}
	entry, ok := c.Entries[featureKey(path)]
	if !ok || entry.Parser != parser || entry.Size != info.Size() || entry.ModNS != info.ModTime().UnixNano() {
		c.Misses++
		return SessionData{}, "", false
	}
	c.Hits++
	return entry.Data, entry.CWD, true
}

func (c *FeatureCache) Put(path, parser, cwd string, data SessionData) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	c.Entries[featureKey(path)] = featureEntry{Size: info.Size(), ModNS: info.ModTime().UnixNano(), Parser: parser,
		Data: data, CWD: cwd, Touched: time.Now().UTC()}
	c.dirty = true
}

func (c *FeatureCache) Save() error {
	if c == nil || c.path == "" || !c.dirty {
		return nil
	}
	if len(c.Entries) > 2000 {
		keys := make([]string, 0, len(c.Entries))
		for key := range c.Entries {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return c.Entries[keys[i]].Touched.After(c.Entries[keys[j]].Touched) })
		for _, key := range keys[2000:] {
			delete(c.Entries, key)
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return store.WriteAtomic(c.path, append(b, '\n'), 0o600)
}
