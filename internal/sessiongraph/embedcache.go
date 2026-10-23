package sessiongraph

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/store"
)

// EmbeddingCache makes graph refresh incremental: unchanged bounded summaries
// do not call the embedding runtime again. Namespace identifies the configured
// backend/model, so switching models cannot reuse incompatible vectors.
type EmbeddingCache struct {
	path            string
	namespace       string
	Entries         map[string]embeddingEntry `json:"entries"`
	Hits            int                       `json:"-"`
	Misses          int                       `json:"-"`
	configuredSpace *memory.EmbeddingSpace
	explicitSpace   bool
	observation     EmbeddingCacheObservation
}

type embeddingEntry struct {
	Vector []float32              `json:"vector"`
	At     time.Time              `json:"at"`
	Space  *memory.EmbeddingSpace `json:"embedding_space,omitempty"`
}

func LoadEmbeddingCache(path, namespace string) *EmbeddingCache {
	c := &EmbeddingCache{path: path, namespace: namespace, Entries: map[string]embeddingEntry{}}
	b, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var disk struct {
		Namespace *string                   `json:"namespace"`
		Entries   map[string]embeddingEntry `json:"entries"`
	}
	if json.Unmarshal(b, &disk) == nil && disk.Namespace != nil && *disk.Namespace == namespace && disk.Entries != nil {
		c.Entries = disk.Entries
	}
	return c
}

func (c *EmbeddingCache) Embed(text string, fn func(string) ([]float32, error)) ([]float32, error) {
	if c != nil && c.explicitSpace {
		return nil, ErrEmbeddingCacheSpaceUnavailable
	}
	if c == nil || fn == nil {
		return nil, errors.New("sessiongraph: embedding cache needs a backend")
	}
	sum := sha256.Sum256([]byte(c.namespace + "\x00" + text))
	key := hex.EncodeToString(sum[:])
	if entry, ok := c.Entries[key]; ok && len(entry.Vector) > 0 {
		c.Hits++
		return append([]float32(nil), entry.Vector...), nil
	}
	vector, err := fn(text)
	if err != nil {
		return nil, err
	}
	c.Misses++
	c.Entries[key] = embeddingEntry{Vector: append([]float32(nil), vector...), At: time.Now().UTC()}
	return vector, nil
}

func (c *EmbeddingCache) Save() error {
	if c == nil || c.path == "" || c.Misses == 0 {
		return nil
	}
	if c.explicitSpace && c.configuredSpace == nil {
		return ErrEmbeddingCacheSpaceUnavailable
	}
	// Keep the newest 2,000 summaries this writer persists. Existing cache reads
	// remain unbounded; this writer cap is not hostile-file decode admission.
	if len(c.Entries) > 2000 {
		keys := make([]string, 0, len(c.Entries))
		for key := range c.Entries {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return c.Entries[keys[i]].At.After(c.Entries[keys[j]].At) })
		for _, key := range keys[2000:] {
			delete(c.Entries, key)
		}
	}
	disk := any(struct {
		Namespace string                    `json:"namespace"`
		Entries   map[string]embeddingEntry `json:"entries"`
	}{c.namespace, c.Entries})
	if c.explicitSpace {
		disk = embeddingSpaceDisk{EmbeddingCacheSpaceSchemaVersion, c.configuredSpace, c.Entries}
	}
	b, err := json.Marshal(disk)
	if err != nil {
		return err
	}
	return store.WriteAtomic(c.path, append(b, '\n'), 0o600)
}
