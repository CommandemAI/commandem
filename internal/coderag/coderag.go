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
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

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
	Files     int
	Chunks    int
	Truncated bool
	Semantic  bool // embeddings were used (vs term-overlap fallback)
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

// Search returns the top-k most relevant chunks for the query. When embed is
// non-nil and works, retrieval is cosine over embeddings (cached on disk per
// chunk content, so a re-query only embeds changed regions); otherwise it ranks
// by term overlap. reindex drops the cached vectors first.
func Search(ctx context.Context, project, root, query string, k int, embed EmbedFn, reindex bool) ([]Result, Stats, error) {
	chunks, st, err := gather(root)
	if err != nil {
		return nil, st, err
	}
	if len(chunks) == 0 {
		return nil, st, nil
	}

	type scored struct {
		c     Chunk
		score float64
	}
	var ranked []scored

	if embed != nil {
		cache := loadCache(project, reindex)
		qv, qerr := embed(ctx, query)
		if qerr == nil && len(qv) > 0 {
			dirty := false
			for _, c := range chunks {
				key := hashText(c.Text)
				vec, ok := cache[key]
				if !ok {
					v, eerr := embed(ctx, c.Text)
					if eerr != nil {
						// an embed failure mid-run drops us to the fallback wholesale
						ranked = nil
						embed = nil
						break
					}
					vec = v
					cache[key] = v
					dirty = true
				}
				ranked = append(ranked, scored{c, cosine(qv, vec)})
			}
			// Persist any newly-computed vectors even if an embed failed mid-run
			// and dropped us to the fallback (embed==nil): the embeddings already
			// paid for are cache-reusable on the next query, so a single transient
			// failure doesn't discard all the work done before it.
			if dirty {
				saveCache(project, cache)
			}
			if embed != nil {
				st.Semantic = true
			}
		} else {
			embed = nil // query embed failed -> fallback
		}
	}

	if !st.Semantic {
		qset := wordSet(query)
		ranked = ranked[:0]
		for _, c := range chunks {
			ranked = append(ranked, scored{c, overlap(qset, wordSet(c.Text))})
		}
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
		results = append(results, Result{
			File: r.c.File, Start: r.c.Start, End: r.c.End,
			Score: round2(r.score), Excerpt: excerpt(r.c.Text),
		})
	}
	return results, st, nil
}

func excerpt(text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) > excerptLines {
		lines = lines[:excerptLines]
		lines = append(lines, "...")
	}
	return strings.Join(lines, "\n")
}

// --- embedding cache (per-project, keyed by chunk content hash) ---

func cachePath(project string) string {
	return support.Path("coderag", hashText(project)+".json")
}

func loadCache(project string, reindex bool) map[string][]float32 {
	if reindex {
		return map[string][]float32{}
	}
	p := cachePath(project)
	if p == "" {
		return map[string][]float32{}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return map[string][]float32{}
	}
	m := map[string][]float32{}
	if json.Unmarshal(b, &m) != nil {
		return map[string][]float32{}
	}
	return m
}

func saveCache(project string, m map[string][]float32) {
	p := cachePath(project)
	if p == "" {
		return
	}
	if b, err := json.Marshal(m); err == nil {
		_ = store.WriteAtomic(p, b, 0o644)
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
