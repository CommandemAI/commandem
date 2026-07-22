// Package lastaction adds an on-device NATURAL-LANGUAGE summary to a project's
// deterministic "last performed action" line (the sidebar status). The raw
// action ("committed add the pricing page hero", "agent finished refactor the
// parser") is already readable; the summary makes it terser + uniform via a
// FREE on-device model (apple / local), never cloud.
//
// It is CACHED per action text (action_summaries.json), so the always-on stream
// computes each summary at most once, and BACKGROUND-only: the worker runs only
// in a long-lived process that opted in via EnableBackground (the `stream`
// command). A one-shot `status` just reads whatever's already cached and stays
// fast -- it never spawns a model subprocess. Best-effort throughout: no
// summary simply leaves the raw action showing.
package lastaction

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

var (
	mu         sync.Mutex
	cache      map[string]string // actionKey -> summary
	loaded     bool
	queue      = map[string]struct{}{}
	workerLive bool
	background bool // only a long-lived opt-in process (stream) summarizes
)

func cachePath() string { return support.Path("action_summaries.json") }

func actionKey(action string) string {
	sum := sha256.Sum256([]byte(action))
	return hex.EncodeToString(sum[:8])
}

func loadCacheLocked() {
	if loaded {
		return
	}
	loaded = true
	cache = map[string]string{}
	if data, err := os.ReadFile(cachePath()); err == nil {
		_ = json.Unmarshal(data, &cache) // corrupt -> empty, best-effort
	}
}

// maxCacheEntries bounds the summary cache. Actions change rarely, so this is a
// generous ceiling; if a long-lived stream ever crosses it (many repos, churny
// commits), drop the cache and let it refill lazily rather than grow forever.
const maxCacheEntries = 2000

// maxQueue bounds pending summarizations so a stalled worker can't let the
// queue grow without bound.
const maxQueue = 1000

// marshalCacheLocked bounds + serializes the cache to bytes while holding mu.
// The caller writes those bytes to disk AFTER releasing the lock -- WriteAtomic
// does fsync + parent-dir fsync, which must NOT block the Summary() hot-path
// reads for the write duration.
func marshalCacheLocked() []byte {
	if len(cache) > maxCacheEntries {
		cache = map[string]string{}
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return nil
	}
	return data
}

// EnableBackground opts this process into summarizing uncached actions. Call it
// once from a long-lived command (the stream); one-shot commands must NOT, so
// they never spawn the on-device model on their hot path.
func EnableBackground() {
	mu.Lock()
	background = true
	mu.Unlock()
}

// Summary returns the cached NL summary for a raw action line, or "" when not
// yet summarized. In a background-enabled process a miss is enqueued for the
// worker; elsewhere a miss is just "" (the caller shows the raw action).
func Summary(action string) string {
	action = strings.TrimSpace(action)
	if action == "" {
		return ""
	}
	mu.Lock()
	defer mu.Unlock()
	loadCacheLocked()
	if s, ok := cache[actionKey(action)]; ok {
		return s
	}
	if background && len(queue) < maxQueue {
		// Bounded: if the worker stalls (a provider timeout) while callers keep
		// enqueuing, the queue must not grow without bound. Overflow drops the
		// enqueue -- the action stays raw and is re-offered on the next render.
		queue[action] = struct{}{}
		ensureWorkerLocked()
	}
	return ""
}

// ensureWorkerLocked starts the single drain goroutine if a free provider
// exists. Caller holds mu.
func ensureWorkerLocked() {
	if workerLive {
		return
	}
	prov, ok := freeProvider()
	if !ok {
		return // no on-device/local model -> stay deterministic, no goroutine
	}
	workerLive = true
	go worker(prov)
}

func worker(prov llm.Provider) {
	for {
		mu.Lock()
		var action string
		for a := range queue {
			action = a
			break
		}
		if action == "" {
			workerLive = false
			mu.Unlock()
			return
		}
		delete(queue, action)
		mu.Unlock()

		if s := summarize(prov, action); s != "" {
			mu.Lock()
			cache[actionKey(action)] = s
			data := marshalCacheLocked()
			mu.Unlock()
			// Write OUTSIDE the lock: WriteAtomic's fsyncs must not stall
			// concurrent Summary() reads.
			if data != nil {
				_ = store.WriteAtomic(cachePath(), data, 0o644)
			}
		}
		time.Sleep(400 * time.Millisecond) // gentle pacing; on-device is local
	}
}

// summarize asks the model for a terse past-tense status of at most ~6 words.
// Returns "" on any failure or an implausible answer (the raw action stays).
func summarize(prov llm.Provider, action string) string {
	prompt := "Rewrite this developer activity as a TERSE past-tense status update of at most 6 words. " +
		"Plain words, no quotes, no trailing punctuation, no preamble -- output only the phrase.\n" +
		"Activity: " + action + "\nStatus:"
	out, err := prov.Query(prompt, 64)
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(out)
	if i := strings.IndexAny(s, "\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.Trim(strings.TrimSpace(s), "\"'`.")
	// Reject a non-answer (empty, or the model echoing a whole paragraph).
	if s == "" || len([]rune(s)) > 60 {
		return ""
	}
	return s
}

// freeProvider returns a cost-0 available provider (on-device apple / local
// server), or ok=false when only paid cloud providers exist -- so a per-turn
// niceness never silently spends cloud quota.
func freeProvider() (llm.Provider, bool) {
	p, _, err := llm.Route(llm.RoutePref{Quality: "low"})
	if err != nil || p == nil || p.CostPerMillionTokens() != 0 {
		return nil, false
	}
	return p, true
}
