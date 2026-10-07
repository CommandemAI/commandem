package lastaction

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeProvider struct {
	reply string
	err   error
}

func (f fakeProvider) Name() string                  { return "fake" }
func (f fakeProvider) Available() bool               { return true }
func (f fakeProvider) CostPerMillionTokens() float64 { return 0 }
func (f fakeProvider) Query(string, int) (string, error) {
	return f.reply, f.err
}

// resetState points the package at a fresh, isolated support dir, resets all
// package-level mutable state, and clears every env var freeProvider's real
// llm.Route selection reads -- so each test starts from a known, hermetic
// baseline regardless of what ran before it or what the host machine has
// configured (a real local server, an on-device helper, cloud API keys).
func resetState(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	supportDir := filepath.Join(dir, "support")
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "")
	t.Setenv("COMMANDEM_LOCAL_LLM_KEY", "")
	t.Setenv("COMMANDEM_LLM_PROFILE", "")
	t.Setenv("POLARIS_LLM_PROFILE", "")
	t.Setenv("COMMANDEM_GENERATE_HELPER", "")

	mu.Lock()
	loaded, background = false, false
	cache = nil
	queue = map[string]struct{}{}
	workerLive = false
	mu.Unlock()
	return supportDir
}

func TestSummarizeParsing(t *testing.T) {
	cases := []struct {
		reply string
		want  string
	}{
		{"rotated the session key", "rotated the session key"},
		{"  rotated the key.  ", "rotated the key"},          // trailing punct + trim
		{"\"added a pricing hero\"", "added a pricing hero"}, // stripped quotes
		{"added a hero\nand more chatter", "added a hero"},   // first line only
		{"", ""}, // empty -> reject
		{"this is a very long rambling answer that clearly overshot the six word budget by a lot indeed", ""}, // too long -> reject
	}
	for _, c := range cases {
		got := summarize(fakeProvider{reply: c.reply}, "committed something")
		if got != c.want {
			t.Errorf("summarize(%q) = %q, want %q", c.reply, got, c.want)
		}
	}
}

func TestSummarizeProviderError(t *testing.T) {
	got := summarize(fakeProvider{err: errors.New("provider unavailable")}, "committed something")
	if got != "" {
		t.Errorf("summarize with a provider error = %q, want empty", got)
	}
}

// Summary reads a cached entry and, with background OFF, never enqueues/spawns.
func TestSummaryCacheHitNoBackground(t *testing.T) {
	support := resetState(t)

	action := "committed rotate the key"
	// Seed the cache file directly.
	if err := os.MkdirAll(support, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	seed := map[string]string{actionKey(action): "rotated the key"}
	data, _ := json.Marshal(seed)
	if err := os.WriteFile(cachePath(), data, 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if got := Summary(action); got != "rotated the key" {
		t.Errorf("cache hit: Summary = %q, want %q", got, "rotated the key")
	}
	// A miss with background OFF returns "" and does NOT enqueue.
	if got := Summary("committed something else"); got != "" {
		t.Errorf("miss (bg off): Summary = %q, want empty", got)
	}
	mu.Lock()
	n := len(queue)
	mu.Unlock()
	if n != 0 {
		t.Errorf("background off must not enqueue; queue has %d", n)
	}
}

func TestSummary_EmptyAction(t *testing.T) {
	resetState(t)
	if got := Summary("   "); got != "" {
		t.Errorf("Summary(whitespace) = %q, want empty", got)
	}
	mu.Lock()
	n := len(queue)
	l := loaded
	mu.Unlock()
	if n != 0 {
		t.Errorf("an empty/whitespace action must not enqueue, queue has %d", n)
	}
	if l {
		t.Errorf("an empty action must short-circuit before touching the cache")
	}
}

func TestSummary_TrimsBeforeHashing(t *testing.T) {
	support := resetState(t)
	if err := os.MkdirAll(support, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	action := "committed rotate the key"
	seed := map[string]string{actionKey(action): "rotated the key"}
	data, _ := json.Marshal(seed)
	if err := os.WriteFile(cachePath(), data, 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Leading/trailing whitespace must resolve to the SAME cache entry as the
	// trimmed action -- Summary trims before calling actionKey.
	if got := Summary("  " + action + "  \n"); got != "rotated the key" {
		t.Errorf("Summary(untrimmed) = %q, want %q", got, "rotated the key")
	}
}

func TestSummary_CacheMissEnqueuesWhenBackgroundOnEvenWithNoProvider(t *testing.T) {
	resetState(t)
	EnableBackground()

	action := "committed something nobody has summarized yet"
	if got := Summary(action); got != "" {
		t.Errorf("Summary(miss) = %q, want empty", got)
	}
	mu.Lock()
	_, queued := queue[action]
	mu.Unlock()
	if !queued {
		t.Errorf("a cache miss with background on must enqueue the action even when no free provider is configured")
	}
}

func TestSummary_CacheMissWhileWorkerBusyStillEnqueues(t *testing.T) {
	resetState(t)
	EnableBackground()
	mu.Lock()
	workerLive = true // simulate an already-running drain goroutine
	mu.Unlock()

	action := "committed yet another thing"
	if got := Summary(action); got != "" {
		t.Errorf("Summary(miss) = %q, want empty", got)
	}
	mu.Lock()
	_, queued := queue[action]
	live := workerLive
	mu.Unlock()
	if !queued {
		t.Errorf("a miss while the worker is busy must still enqueue for it to pick up")
	}
	if !live {
		t.Errorf("workerLive should remain true; ensureWorkerLocked must not reset an already-live worker")
	}
}

func TestSummary_QueueOverflowDropsEnqueue(t *testing.T) {
	resetState(t)
	EnableBackground()

	mu.Lock()
	for i := 0; i < maxQueue; i++ {
		queue[fmt.Sprintf("filler-%d", i)] = struct{}{}
	}
	mu.Unlock()

	action := "committed one too many"
	if got := Summary(action); got != "" {
		t.Errorf("Summary(miss) = %q, want empty", got)
	}
	mu.Lock()
	_, queued := queue[action]
	n := len(queue)
	mu.Unlock()
	if queued {
		t.Errorf("an enqueue past maxQueue should have been dropped")
	}
	if n != maxQueue {
		t.Errorf("queue length = %d, want unchanged %d", n, maxQueue)
	}
}

func TestActionKey(t *testing.T) {
	if got := actionKey("x"); len(got) != 16 {
		t.Errorf("actionKey length = %d, want 16 (sha256 truncated to 8 bytes, hex-encoded)", len(got))
	}
	if actionKey("same action") != actionKey("same action") {
		t.Errorf("actionKey is not deterministic for identical input")
	}
	if actionKey("action a") == actionKey("action b") {
		t.Errorf("actionKey collided for two distinct inputs")
	}
	// actionKey itself does no normalization -- Summary() trims before calling
	// it, so a raw call sees surrounding whitespace as significant.
	if actionKey(" x ") == actionKey("x") {
		t.Errorf("actionKey should not normalize whitespace on its own")
	}
}

func TestLoadCacheLocked_MissingFile(t *testing.T) {
	resetState(t)
	mu.Lock()
	loadCacheLocked()
	n := len(cache)
	l := loaded
	mu.Unlock()
	if !l {
		t.Errorf("loaded = false, want true after loadCacheLocked")
	}
	if n != 0 {
		t.Errorf("cache has %d entries, want 0 (no file present)", n)
	}
}

func TestLoadCacheLocked_CorruptFile(t *testing.T) {
	support := resetState(t)
	if err := os.MkdirAll(support, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(cachePath(), []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}
	mu.Lock()
	loadCacheLocked()
	n := len(cache)
	mu.Unlock()
	if n != 0 {
		t.Errorf("a corrupt cache file should degrade to an empty cache, got %d entries", n)
	}
}

func TestLoadCacheLocked_ValidFile(t *testing.T) {
	support := resetState(t)
	if err := os.MkdirAll(support, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	seed := map[string]string{"abc": "did a thing", "def": "did another"}
	data, _ := json.Marshal(seed)
	if err := os.WriteFile(cachePath(), data, 0o644); err != nil {
		t.Fatalf("write cache: %v", err)
	}
	mu.Lock()
	loadCacheLocked()
	got := make(map[string]string, len(cache))
	for k, v := range cache {
		got[k] = v
	}
	mu.Unlock()
	if len(got) != len(seed) {
		t.Fatalf("loaded %d entries, want %d", len(got), len(seed))
	}
	for k, v := range seed {
		if got[k] != v {
			t.Errorf("cache[%q] = %q, want %q", k, got[k], v)
		}
	}
}

func TestLoadCacheLocked_OnlyLoadsOnce(t *testing.T) {
	resetState(t)
	mu.Lock()
	loadCacheLocked()
	cache["manual"] = "entry" // simulate state accumulated after the first load
	loadCacheLocked()         // a second call must be a no-op (the `loaded` guard)
	got := cache["manual"]
	mu.Unlock()
	if got != "entry" {
		t.Errorf("a second loadCacheLocked() call reset the cache; the `loaded` guard was not honored")
	}
}

func TestMarshalCacheLocked_BoundsOversizedCache(t *testing.T) {
	resetState(t)
	mu.Lock()
	loadCacheLocked()
	for i := 0; i < maxCacheEntries+1; i++ {
		cache[fmt.Sprintf("k%d", i)] = "v"
	}
	data := marshalCacheLocked()
	n := len(cache)
	mu.Unlock()

	if n != 0 {
		t.Errorf("cache should have been dropped once it exceeded maxCacheEntries, has %d entries", n)
	}
	if string(data) != "{}" {
		t.Errorf("marshalCacheLocked() after the drop = %s, want {}", data)
	}
}

func TestMarshalCacheLocked_NormalCache(t *testing.T) {
	resetState(t)
	mu.Lock()
	loadCacheLocked()
	cache["a"] = "b"
	data := marshalCacheLocked()
	mu.Unlock()

	var got map[string]string
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("marshalCacheLocked produced invalid JSON: %v", err)
	}
	if got["a"] != "b" {
		t.Errorf("round-trip mismatch: got %v", got)
	}
}

func TestEnableBackground(t *testing.T) {
	resetState(t)
	mu.Lock()
	before := background
	mu.Unlock()
	if before {
		t.Fatalf("background should start false after reset")
	}
	EnableBackground()
	mu.Lock()
	after := background
	mu.Unlock()
	if !after {
		t.Errorf("EnableBackground did not set background=true")
	}
}

func TestEnsureWorkerLocked_IdempotentWhenAlreadyLive(t *testing.T) {
	resetState(t)
	mu.Lock()
	workerLive = true
	ensureWorkerLocked() // must be a no-op: a worker is already live
	still := workerLive
	mu.Unlock()
	if !still {
		t.Errorf("workerLive flipped unexpectedly on an idempotent call")
	}
}

func TestEnsureWorkerLocked_NoFreeProviderNeverSpawns(t *testing.T) {
	resetState(t)
	mu.Lock()
	ensureWorkerLocked()
	live := workerLive
	mu.Unlock()
	if live {
		t.Errorf("workerLive = true with no free provider configured (apple has no helper beside the test binary, local has no URL)")
	}
}

// With a free provider configured, ensureWorkerLocked must spawn the drain
// goroutine. The queue is left empty on purpose: the goroutine's first
// iteration then finds nothing to do and exits immediately, so this proves
// the spawn decision without ever calling summarize/Query (no network, no
// privacy-gate scan).
func TestEnsureWorkerLocked_ProviderFoundSpawnsAndDrainsEmptyQueue(t *testing.T) {
	resetState(t)
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://127.0.0.1:1")

	mu.Lock()
	ensureWorkerLocked()
	live := workerLive
	mu.Unlock()
	if !live {
		t.Fatalf("expected workerLive=true immediately after ensureWorkerLocked spawns the worker")
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		live = workerLive
		mu.Unlock()
		if !live {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker never exited after draining an empty queue")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestFreeProvider_NoneAvailable(t *testing.T) {
	resetState(t)
	// freeProvider only ever returns ok=true for a COST-0 provider; whatever
	// paid providers the host machine happens to have configured (claude,
	// gemini, openai) are filtered out by construction, so this holds
	// regardless of the machine it runs on.
	if prov, ok := freeProvider(); ok {
		t.Errorf("expected no free provider, got %v", prov)
	}
}

func TestFreeProvider_LocalAvailable(t *testing.T) {
	resetState(t)
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://127.0.0.1:1")

	prov, ok := freeProvider()
	if !ok {
		t.Fatalf("expected a free provider to be found once a local server URL is configured")
	}
	if prov == nil {
		t.Fatalf("expected a non-nil provider")
	}
	if prov.Name() != "local" {
		t.Errorf("Name() = %q, want %q", prov.Name(), "local")
	}
	if prov.CostPerMillionTokens() != 0 {
		t.Errorf("CostPerMillionTokens() = %v, want 0", prov.CostPerMillionTokens())
	}
}

func TestWorker_DrainsQueueAndCachesSummary(t *testing.T) {
	resetState(t)
	action := "committed add the pricing hero"

	mu.Lock()
	loadCacheLocked() // establishes the non-nil cache map Summary() would have
	queue[action] = struct{}{}
	mu.Unlock()

	worker(fakeProvider{reply: "added the pricing hero"})

	mu.Lock()
	got := cache[actionKey(action)]
	live := workerLive
	_, stillQueued := queue[action]
	mu.Unlock()

	if got != "added the pricing hero" {
		t.Errorf("cache[action] = %q, want %q", got, "added the pricing hero")
	}
	if live {
		t.Errorf("worker should clear workerLive before returning")
	}
	if stillQueued {
		t.Errorf("worker should have removed the drained action from the queue")
	}

	onDisk, err := os.ReadFile(cachePath())
	if err != nil {
		t.Fatalf("read cache file: %v", err)
	}
	var persisted map[string]string
	if err := json.Unmarshal(onDisk, &persisted); err != nil {
		t.Fatalf("cache file is not valid JSON: %v", err)
	}
	if persisted[actionKey(action)] != "added the pricing hero" {
		t.Errorf("persisted cache[action] = %q, want %q", persisted[actionKey(action)], "added the pricing hero")
	}
}

func TestWorker_ProviderErrorSkipsCacheWrite(t *testing.T) {
	resetState(t)
	action := "committed a change that will fail to summarize"

	mu.Lock()
	loadCacheLocked()
	queue[action] = struct{}{}
	mu.Unlock()

	worker(fakeProvider{err: errors.New("provider unavailable")})

	mu.Lock()
	_, cached := cache[actionKey(action)]
	mu.Unlock()
	if cached {
		t.Errorf("a provider error must not populate the cache")
	}
	if _, err := os.Stat(cachePath()); !os.IsNotExist(err) {
		t.Errorf("no cache file should be written when nothing was summarized, stat err = %v", err)
	}
}

func TestWorker_EmptyReplySkipsCacheWrite(t *testing.T) {
	resetState(t)
	action := "committed a change with an unparseable reply"

	mu.Lock()
	loadCacheLocked()
	queue[action] = struct{}{}
	mu.Unlock()

	worker(fakeProvider{reply: ""})

	mu.Lock()
	_, cached := cache[actionKey(action)]
	mu.Unlock()
	if cached {
		t.Errorf("an empty summarize() result must not populate the cache")
	}
}
