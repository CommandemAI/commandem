package sessiongraph

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
)

const EmbeddingCacheSpaceSchemaVersion = 2

var (
	ErrEmbeddingCacheSpaceUnavailable = errors.New("sessiongraph: embedding cache configured space unavailable")
	ErrCachedEmbeddingInvalid         = errors.New("sessiongraph: cached embedding refused")
	ErrEmbeddingCacheBackendFailed    = errors.New("sessiongraph: embedding cache backend failed")
	ErrGeneratedEmbeddingInvalid      = errors.New("sessiongraph: generated embedding refused")
)

// EmbeddingCacheObservation describes disposable cache admission, not actual
// provider identity or scorer quality. No coordinate hashes leave this surface.
type EmbeddingCacheObservation struct {
	SchemaVersion  int    `json:"schema_version"`
	NamespaceState string `json:"namespace_state"`
	Refusals       int    `json:"refusals"`
	LastRefusal    string `json:"last_refusal,omitempty"`
}

type embeddingSpaceDisk struct {
	SchemaVersion   int                       `json:"schema_version"`
	ConfiguredSpace *memory.EmbeddingSpace    `json:"configured_space"`
	Entries         map[string]embeddingEntry `json:"entries"`
}

// LoadEmbeddingCacheForSpace uses the caller's once-per-build configuration
// snapshot. Dimensions must be zero: each row carries its own observed positive
// dimension. A header mismatch is a normal miss; unknown legacy vectors are not
// retrospectively bound to today's configuration.
func LoadEmbeddingCacheForSpace(path string, configured memory.EmbeddingSpace) *EmbeddingCache {
	c := &EmbeddingCache{path: path, Entries: map[string]embeddingEntry{}, explicitSpace: true,
		observation: EmbeddingCacheObservation{SchemaVersion: 1, NamespaceState: "missing"}}
	if configured.Dimensions != 0 || !configured.SameConfiguration(configured) {
		c.observation.NamespaceState = "configured_space_unavailable"
		return c
	}
	c.configuredSpace = &configured
	descriptor, _ := json.Marshal(configured)
	c.namespace = "configured-space-v2:" + string(descriptor)
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			c.observation.NamespaceState = "cache_read_failed"
		}
		return c
	}
	var disk embeddingSpaceDisk
	if json.Unmarshal(b, &disk) != nil {
		c.observation.NamespaceState = "cache_read_failed"
		return c
	}
	if disk.SchemaVersion == 0 {
		c.observation.NamespaceState = "legacy_unknown_space"
		return c
	}
	if disk.SchemaVersion != EmbeddingCacheSpaceSchemaVersion {
		c.observation.NamespaceState = "cache_format_changed"
		return c
	}
	if disk.ConfiguredSpace == nil {
		c.observation.NamespaceState = "cache_read_failed"
		return c
	}
	if disk.ConfiguredSpace.Dimensions != 0 || !configured.SameConfiguration(*disk.ConfiguredSpace) {
		c.observation.NamespaceState = "configured_space_changed"
		return c
	}
	if disk.Entries == nil {
		c.observation.NamespaceState = "cache_read_failed"
		return c
	}
	c.Entries = disk.Entries
	c.observation.NamespaceState = "compatible"
	return c
}

// Observation returns a value copy and never reads configuration or the backend.
func (c *EmbeddingCache) Observation() EmbeddingCacheObservation {
	if c == nil || !c.explicitSpace {
		return EmbeddingCacheObservation{SchemaVersion: 1, NamespaceState: "legacy_api"}
	}
	return c.observation
}

func (c *EmbeddingCache) refuseSpace(reason string, err error) ([]float32, error) {
	c.observation.Refusals++
	c.observation.LastRefusal = reason
	return nil, err
}

// EmbedWithSpace accepts only rows bound to this captured configured space.
// Malformed existing rows remain item-local errors with no backend retry; the
// caller's existing scorer may use lexical fallback for this item. Configuration
// namespace invalidation instead follows the normal single miss callback.
func (c *EmbeddingCache) EmbedWithSpace(text string, fn func(string) ([]float32, memory.EmbeddingSpace, error)) ([]float32, error) {
	if c == nil || !c.explicitSpace {
		return nil, ErrEmbeddingCacheSpaceUnavailable
	}
	if c.configuredSpace == nil {
		return c.refuseSpace("configured_space_unavailable", ErrEmbeddingCacheSpaceUnavailable)
	}
	sum := sha256.Sum256([]byte(c.namespace + "\x00" + text))
	key := hex.EncodeToString(sum[:])
	if row, ok := c.Entries[key]; ok {
		if row.Space == nil || !c.configuredSpace.SameConfiguration(*row.Space) {
			return c.refuseSpace("cached_space_mismatch", ErrCachedEmbeddingInvalid)
		}
		if !row.Space.Compatible(*row.Space) || memory.ValidateVector(row.Vector, row.Space.Dimensions) != nil {
			return c.refuseSpace("cached_vector_invalid", ErrCachedEmbeddingInvalid)
		}
		c.Hits++
		return append([]float32(nil), row.Vector...), nil
	}
	if fn == nil {
		return c.refuseSpace("backend_failed", ErrEmbeddingCacheBackendFailed)
	}
	vector, bound, err := fn(text)
	if err != nil {
		return c.refuseSpace("backend_failed", ErrEmbeddingCacheBackendFailed)
	}
	if !c.configuredSpace.SameConfiguration(bound) {
		return c.refuseSpace("generated_space_mismatch", ErrGeneratedEmbeddingInvalid)
	}
	if !bound.Compatible(bound) || memory.ValidateVector(vector, bound.Dimensions) != nil {
		return c.refuseSpace("generated_vector_invalid", ErrGeneratedEmbeddingInvalid)
	}
	c.Misses++
	c.Entries[key] = embeddingEntry{Vector: append([]float32(nil), vector...), At: time.Now().UTC(), Space: &bound}
	return vector, nil
}
