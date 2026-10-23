// Package coderag is commandem's semantic retrieval over a project's own code and
// docs: ask a question, get the most relevant file regions back. It is the RAG
// layer the power-user community builds by hand -- chunk, embed, retrieve --
// kept local-first and in-scope (it indexes the project commandem already
// coordinates, no external service). When an embedding model is configured
// (COMMANDEM_EMBED_MODEL, the same opt-in as semantic memory) retrieval is cosine
// over embeddings; unconfigured, it falls back to term-overlap ranking, which
// still beats a binary grep match for "what's relevant to this question".
//
// Distinct from `commandem search` (cross-project exact git grep): coderag is
// single-project and RELEVANCE-ranked, for feeding an agent the right context.
package coderag

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/polarisignore"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	chunkLines   = 50         // lines per chunk window
	maxFileBytes = 256 * 1024 // skip files larger than this
	maxChunks    = 4000       // bound the index so a huge repo can't stall
	excerptLines = 8          // lines shown per result
)

// codeExts is the allowlist of text/code/doc extensions worth indexing.
var codeExts = map[string]bool{
	".go": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true,
	".rs": true, ".java": true, ".kt": true, ".c": true, ".h": true, ".cpp": true,
	".cc": true, ".hpp": true, ".rb": true, ".swift": true, ".php": true, ".scala": true,
	".sh": true, ".sql": true, ".md": true, ".txt": true, ".rst": true, ".toml": true,
	".yaml": true, ".yml": true, ".json": true, ".proto": true, ".tf": true, ".lua": true,
}

// Chunk is a contiguous region of one file.
type Chunk struct {
	File  string
	Start int // 1-based first line
	End   int
	Text  string
}

// Result is a retrieved chunk with its relevance score and a short excerpt.
type Result struct {
	File    string  `json:"file"`
	Start   int     `json:"start_line"`
	End     int     `json:"end_line"`
	Score   float64 `json:"score"`
	Excerpt string  `json:"excerpt"`
}

// Truncated reports whether the index hit the maxChunks ceiling (so the caller
// can be honest that coverage was bounded).
type Stats struct {
	Files          int
	Chunks         int
	Truncated      bool
	Semantic       bool   // validated, same-space embeddings were used (vs term overlap)
	FallbackReason string // categorical only; never a raw provider/filesystem error
	RebuildNeeded  bool   // retained cache requires an explicit rebuild
	RebuildCommand string // exact existing command; empty when rebuilding cannot resolve the fallback
}

// gather walks the project's git-tracked files (so .gitignore is respected for
// free) and chunks the indexable ones.
func gather(root string) ([]Chunk, Stats, error) {
	ignorePatterns, _ := polarisignore.Load(root)
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		return nil, Stats{}, err
	}
	var chunks []Chunk
	st := Stats{}
	for _, rel := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if rel == "" || !codeExts[strings.ToLower(filepath.Ext(rel))] {
			continue
		}
		if polarisignore.MatchRel(ignorePatterns, rel) {
			continue
		}
		full := filepath.Join(root, rel)
		info, serr := os.Stat(full)
		if serr != nil || info.IsDir() || info.Size() > maxFileBytes {
			continue
		}
		fileChunks := chunkFile(full, rel)
		if len(fileChunks) == 0 {
			continue
		}
		st.Files++
		for _, c := range fileChunks {
			if len(chunks) >= maxChunks {
				st.Truncated = true
				st.Chunks = len(chunks)
				return chunks, st, nil
			}
			chunks = append(chunks, c)
		}
	}
	st.Chunks = len(chunks)
	return chunks, st, nil
}

func chunkFile(full, rel string) []Chunk {
	b, err := os.ReadFile(full)
	if err != nil || isBinary(b) {
		return nil
	}
	lines := strings.Split(string(b), "\n")
	var chunks []Chunk
	for start := 0; start < len(lines); start += chunkLines {
		end := start + chunkLines
		if end > len(lines) {
			end = len(lines)
		}
		text := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
		if text == "" {
			continue
		}
		chunks = append(chunks, Chunk{File: rel, Start: start + 1, End: end, Text: text})
	}
	return chunks
}

func isBinary(b []byte) bool {
	n := len(b)
	if n > 1024 {
		n = 1024
	}
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}

// EmbedFn embeds one text into a vector. Pass memory.Embed when available; nil
// selects the term-overlap fallback.
type EmbedFn func(ctx context.Context, text string) ([]float32, error)

// Search preserves the original opaque-callback API. A callback alone does not
// establish a vector-space identity, so this entry point uses term overlap and
// never reads or writes a vector cache. Explicit callers use SearchWithSpace.
func Search(ctx context.Context, project, root, query string, k int, embed EmbedFn, reindex bool) ([]Result, Stats, error) {
	return SearchWithSpace(ctx, project, root, query, k, embed, memory.EmbeddingSpace{}, reindex)
}

// SearchWithSpace ranks using vectors only when the caller supplies the exact
// configured namespace together with its callback. Dimensions may be zero before
// the query; the validated query binds the actual dimension. Callers using
// memory.Embed capture CurrentEmbeddingSpace and bind EmbedForSpace before this
// call. The descriptor is configured identity, not provider/model attestation.
//
// A missing cache can be built. Legacy, incompatible or malformed retained
// caches are preserved and require reindex=true before replacement. No callback
// identity is guessed from environment variables or function addresses here.
func SearchWithSpace(ctx context.Context, project, root, query string, k int, embed EmbedFn, space memory.EmbeddingSpace, reindex bool) ([]Result, Stats, error) {
	chunks, st, err := gather(root)
	if err != nil {
		return nil, st, err
	}
	if len(chunks) == 0 {
		return nil, st, nil
	}

	var semanticScores []float64
	switch {
	case embed == nil:
		st.FallbackReason = "embedding_unavailable"
	case !space.SameConfiguration(space):
		st.FallbackReason = "embedding_space_unknown"
	default:
		semanticScores, st.FallbackReason = rankSemantic(ctx, project, query, chunks, embed, space, reindex)
		st.Semantic = st.FallbackReason == ""
		if strings.HasPrefix(st.FallbackReason, "cache_") {
			st.RebuildNeeded = true
			st.RebuildCommand = "commandem context " + quoteArgument(project) + " " + quoteArgument(query) + " --reindex"
		}
	}

	type scored struct {
		c     Chunk
		score float64
	}
	ranked := make([]scored, 0, len(chunks))
	qset := wordSet(query)
	for i, c := range chunks {
		score := overlap(qset, wordSet(c.Text))
		if st.Semantic {
			score = semanticScores[i]
		}
		ranked = append(ranked, scored{c, score})
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	if k <= 0 {
		k = 8
	}
	var results []Result
	for _, r := range ranked {
		if len(results) >= k || r.score <= 0 {
			break
		}
		results = append(results, Result{File: r.c.File, Start: r.c.Start, End: r.c.End, Score: round2(r.score), Excerpt: excerpt(r.c.Text)})
	}
	return results, st, nil
}

func rankSemantic(ctx context.Context, project, query string, chunks []Chunk, embed EmbedFn, space memory.EmbeddingSpace, reindex bool) ([]float64, string) {
	qv, err := embed(ctx, query)
	if err != nil {
		return nil, embeddingFailureReason(err, "query")
	}
	if memory.ValidateVector(qv, space.Dimensions) != nil {
		return nil, "query_vector_invalid"
	}
	qv = append([]float32(nil), qv...)
	bound, err := space.WithDimensions(len(qv))
	if err != nil {
		return nil, "embedding_space_unknown"
	}
	cached, reason := loadSpaceCache(project, bound, reindex)
	if reason != "" {
		return nil, reason
	}
	scores := make([]float64, 0, len(chunks))
	current := make(map[string][]float32, len(chunks))
	dirty := reindex || cached == nil
	for _, c := range chunks {
		key := hashText(c.Text)
		vec, ok := current[key]
		if !ok {
			vec, ok = cached[key]
		}
		if !ok {
			vec, err = embed(ctx, c.Text)
			if err != nil {
				return nil, embeddingFailureReason(err, "chunk")
			}
			dirty = true
		}
		if memory.ValidateVector(vec, bound.Dimensions) != nil {
			return nil, "chunk_vector_invalid"
		}
		score := cosine(qv, vec)
		if math.IsNaN(score) || math.IsInf(score, 0) {
			return nil, "chunk_vector_invalid"
		}
		scores = append(scores, score)
		current[key] = append([]float32(nil), vec...)
	}
	// Never retain a partial run or an invalid vector. A cache write failure
	// does not invalidate the validated vectors used by this request.
	if dirty {
		saveSpaceCache(project, bound, current)
	}
	return scores, ""
}

func embeddingFailureReason(err error, stage string) string {
	switch {
	case errors.Is(err, memory.ErrEmbeddingEmptyVector), errors.Is(err, memory.ErrEmbeddingInvalidVector):
		return stage + "_vector_invalid"
	case errors.Is(err, memory.ErrEmbeddingConfigurationChanged):
		return "embedding_configuration_changed"
	case errors.Is(err, memory.ErrEmbeddingSpaceUnavailable):
		return "embedding_space_unknown"
	default:
		return stage + "_embedding_failed"
	}
}

func quoteArgument(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func excerpt(text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) > excerptLines {
		lines = lines[:excerptLines]
		lines = append(lines, "...")
	}
	return strings.Join(lines, "\n")
}

// --- versioned embedding cache (exact configured space + actual dimension) ---

const codeCacheSchemaVersion = 2
const maxCodeCacheBytes int64 = 64 << 20

type embeddingCache struct {
	SchemaVersion int                   `json:"schema_version"`
	Space         memory.EmbeddingSpace `json:"space"`
	Vectors       map[string][]float32  `json:"vectors"`
}

func cachePath(project string) string {
	return support.Path("coderag", hashText(project)+".json")
}

func loadSpaceCache(project string, space memory.EmbeddingSpace, reindex bool) (map[string][]float32, string) {
	if reindex {
		return nil, ""
	}
	path := cachePath(project)
	if path == "" {
		return nil, "cache_unavailable"
	}
	before, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ""
	}
	if err != nil || !before.Mode().IsRegular() || before.Size() < 0 || before.Size() > maxCodeCacheBytes {
		return nil, "cache_invalid"
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "cache_unavailable"
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		_ = file.Close()
		return nil, "cache_invalid"
	}
	body, readErr := io.ReadAll(io.LimitReader(file, maxCodeCacheBytes+1))
	after, statErr := file.Stat()
	closeErr := file.Close()
	if readErr != nil || statErr != nil || closeErr != nil || int64(len(body)) > maxCodeCacheBytes || info.Size() != int64(len(body)) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return nil, "cache_invalid"
	}

	var header struct {
		SchemaVersion *int `json:"schema_version"`
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(body, &header) != nil {
		return nil, "cache_invalid"
	}
	if header.SchemaVersion == nil {
		return nil, "cache_legacy_space_unknown"
	}

	var cached embeddingCache
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var trailing any
	if decoder.Decode(&cached) != nil || decoder.Decode(&trailing) != io.EOF || cached.SchemaVersion != codeCacheSchemaVersion || cached.Vectors == nil || len(cached.Vectors) > maxChunks {
		return nil, "cache_invalid"
	}
	if !cached.Space.Compatible(space) {
		return nil, "cache_space_mismatch"
	}
	for key, vec := range cached.Vectors {
		if len(key) != 32 || !validChunkHash(key) || memory.ValidateVector(vec, space.Dimensions) != nil {
			return nil, "cache_invalid"
		}
	}
	return cached.Vectors, ""
}

func validChunkHash(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

func saveSpaceCache(project string, space memory.EmbeddingSpace, vectors map[string][]float32) {
	path := cachePath(project)
	if path == "" {
		return
	}
	cached := embeddingCache{SchemaVersion: codeCacheSchemaVersion, Space: space, Vectors: vectors}
	if body, err := json.Marshal(cached); err == nil && int64(len(body)) <= maxCodeCacheBytes {
		_ = store.WriteAtomic(path, body, 0o600)
	}
}

func hashText(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:16])
}

// --- similarity primitives ---

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func overlap(q, c map[string]bool) float64 {
	if len(q) == 0 || len(c) == 0 {
		return 0
	}
	shared := 0
	for w := range q {
		if c[w] {
			shared++
		}
	}
	return float64(shared) / float64(len(q))
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_')
	}) {
		if len(w) >= 3 {
			out[w] = true
		}
	}
	return out
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
