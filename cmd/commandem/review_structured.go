package main

// `commandem review --structured` is the CHANGE-STACK half of the phase-167
// review card (owner decision 2026-08-14: cover CodeRabbit's use cases with
// the owner's OWN agents -- "we're already using agentic agents" -- so the
// semantic grouping is a PROMPT SHAPE routed through commandem's own llm
// stack, never an external review vendor). It returns one project's change
// set as structured intent groups: what changed grouped by intent, the
// contracts/interfaces affected, migration/blast-radius notes, and risk
// flags -- JSON out (a NEW, stable, additive --json contract under the
// "structured_review" key), rendered by the app as card sections.
//
// The super role selects the default judge. Paid providers still require
// --execute, including when a role binding selects them; automatic card
// refreshes cannot silently spend cloud quota.
// Results are CACHED per (HEAD sha + diff hash) under the support dir, so
// nothing re-spends until the change set actually changes; --refresh bypasses.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Scarcrux/commandem/internal/llm"
	"github.com/Scarcrux/commandem/internal/registry"
	"github.com/Scarcrux/commandem/internal/store"
	"github.com/Scarcrux/commandem/internal/support"
	"github.com/spf13/cobra"
)

// StructuredReview is the wire shape under the "structured_review" key.
// Additive-only per the CLI conventions; the app decodes it lossily.
type StructuredReview struct {
	Project     string        `json:"project"`
	Head        string        `json:"head,omitempty"`
	DiffHash    string        `json:"diff_hash,omitempty"`
	Provider    string        `json:"provider,omitempty"`
	Cached      bool          `json:"cached"`
	Available   bool          `json:"available"`
	Reason      string        `json:"reason,omitempty"`
	GeneratedAt string        `json:"generated_at,omitempty"`
	Groups      []IntentGroup `json:"groups,omitempty"`
	Contracts   []string      `json:"contracts,omitempty"`
	Migrations  []string      `json:"migrations,omitempty"`
	Risks       []string      `json:"risks,omitempty"`
	Raw         string        `json:"raw,omitempty"` // unparseable model output, kept for honesty
}

// IntentGroup is one semantic layer of the change set.
type IntentGroup struct {
	Intent  string   `json:"intent"`
	Files   []string `json:"files,omitempty"`
	Summary string   `json:"summary,omitempty"`
}

const structuredReviewPrompt = `Analyze this code diff as a change-review assistant.
Group the changes by INTENT (what each cluster of edits is trying to do), and surface what a reviewer needs beyond the lines themselves.
Respond with STRICT JSON only -- no prose, no code fences -- in exactly this shape:
{"groups":[{"intent":"...","files":["..."],"summary":"..."}],"contracts":["interfaces/contracts/APIs this change affects"],"migrations":["schema/config/data migrations or integration changes, if any"],"risks":["risk flags a reviewer should weigh"]}
Empty arrays are fine. Keep every string short and concrete.
Diff:

`

// structuredReviewSchema is the typed sibling of structuredReviewPrompt's
// prose-described shape, used to request real JSON-Schema-constrained
// output from a provider that supports it (llm.AsStructuredProvider).
var structuredReviewSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"groups": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"intent":  map[string]any{"type": "string"},
					"files":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"summary": map[string]any{"type": "string"},
				},
				"required":             []string{"intent", "files", "summary"},
				"additionalProperties": false,
			},
		},
		"contracts":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"migrations": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"risks":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required":             []string{"groups", "contracts", "migrations", "risks"},
	"additionalProperties": false,
}

// queryForStructuredReview prefers the resolved provider's real JSON-Schema-
// constrained output (llm.AsStructuredProvider) when available, falling
// back to the existing prose-instructed Query for every other provider
// (gemini/local/apple, or claude/openai reached through a path that
// doesn't support it) unchanged.
func queryForStructuredReview(provider llm.Provider, prompt string, maxTokens int) (string, error) {
	if sp, ok := llm.AsStructuredProvider(provider); ok {
		return sp.QueryStructured(prompt, structuredReviewSchema, maxTokens)
	}
	return provider.Query(prompt, maxTokens)
}

// structuredCacheDir is where per-change results live; capped by
// pruneStructuredCache so it can never grow without bound.
func structuredCacheDir() string {
	return filepath.Join(support.Dir(), "structured_reviews")
}

const structuredCacheKeep = 32

// structuredCacheKey derives the spend-once identity of a change set: the
// HEAD sha ties it to the branch state, the diff hash to the uncommitted
// content (a diff mutates under an unmoved HEAD, so sha alone under-keys).
func structuredCacheKey(head, diff string) string {
	sum := sha256.Sum256([]byte(head + "\x00" + diff))
	return hex.EncodeToString(sum[:])[:16]
}

// parseStructuredReview extracts the model's JSON, tolerating fences and
// surrounding prose (first '{' to last '}'). A failure returns ok=false --
// the caller keeps the raw text and flags it rather than fabricating.
func parseStructuredReview(out string) (StructuredReview, bool) {
	s := strings.TrimSpace(out)
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		return StructuredReview{}, false
	}
	var sr StructuredReview
	if err := json.Unmarshal([]byte(s[start:end+1]), &sr); err != nil {
		return StructuredReview{}, false
	}
	return sr, true
}

// resolveStructuredProvider picks the analysis backend. No explicit model =
// FREE-ONLY cost-first routing (the card's auto-run path must never silently
// spend cloud quota); an explicit model resolves normally and carries
// review's --execute spend gate for nonzero-cost providers.
func resolveStructuredProvider(model string, execute bool) (llm.Provider, string, error) {
	if model == "" {
		p, _, err := llm.Route(llm.RoutePref{Quality: "low", MaxCost: 0.000001})
		if err != nil || p == nil || !p.Available() {
			return nil, "", fmt.Errorf("no free on-device/local provider available (run with --model auto --execute for a cloud review)")
		}
		return p, p.Name(), nil
	}
	p, err := llm.Resolve(model)
	if err != nil {
		return nil, "", err
	}
	if !p.Available() {
		return nil, "", fmt.Errorf("%s is not configured (missing credentials)", p.Name())
	}
	if p.CostPerMillionTokens() > 0 && !execute {
		return nil, "", fmt.Errorf("%s costs tokens; add --execute to spend (dry-run-first doctrine)", p.Name())
	}
	return p, p.Name(), nil
}

// cmdReviewStructured handles `review <pattern> --structured [--json]`.
func cmdReviewStructured(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	execute, _ := cmd.Flags().GetBool("execute")
	refresh, _ := cmd.Flags().GetBool("refresh")
	// An explicit provider overrides the super role.
	model := ""
	if cmd.Flags().Changed("model") {
		model, _ = cmd.Flags().GetString("model")
	}

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: --structured needs a project pattern (the card is per-project).")
		return 2
	}
	pattern := strings.Join(args, " ")
	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}
	if !isGitRepo(p.WorkingDir) {
		fmt.Fprintf(os.Stderr, "commandem: %s is not a git repository.\n", p.Name)
		return 1
	}

	emit := func(sr StructuredReview) int {
		sr.Project = p.Name
		if asJSON {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"structured_review": sr})
			return 0
		}
		printStructuredReview(sr)
		return 0
	}

	// --range <base>..<branch> scopes the review to a branch's changes (the
	// worktree-branch review surface); default is the uncommitted working tree.
	rng, _ := cmd.Flags().GetString("range")
	var head, diff string
	if strings.TrimSpace(rng) != "" {
		// Head = the branch tip's sha, so the cache key ties to the branch
		// state exactly as the working-tree path ties to HEAD.
		tip := rng
		if i := strings.LastIndex(rng, "."); i >= 0 {
			tip = rng[i+1:]
		}
		headB, _ := exec.Command("git", "-C", p.WorkingDir, "rev-parse", tip).Output()
		head = strings.TrimSpace(string(headB))
		diff = getRangeDiffForReview(p.WorkingDir, rng)
		if strings.TrimSpace(diff) == "" {
			return emit(StructuredReview{Available: false, Head: head,
				Reason: "no changes in range " + rng})
		}
	} else {
		headB, _ := exec.Command("git", "-C", p.WorkingDir, "rev-parse", "HEAD").Output()
		head = strings.TrimSpace(string(headB))
		diff = getProjectDiffForReview(p.WorkingDir)
		if strings.TrimSpace(diff) == "" {
			return emit(StructuredReview{Available: false, Head: head,
				Reason: "no uncommitted changes to analyze"})
		}
	}
	key := structuredCacheKey(head, diff)

	// CACHE FIRST, before any provider resolution: a hit spends nothing and
	// needs nothing configured (also what keeps the e2e case hermetic).
	if !refresh {
		if b, err := os.ReadFile(filepath.Join(structuredCacheDir(), key+".json")); err == nil {
			var sr StructuredReview
			if json.Unmarshal(b, &sr) == nil && sr.Available {
				sr.Cached = true
				return emit(sr)
			}
		}
	}

	var provider llm.Provider
	var providerName string
	var err error
	if model != "" {
		provider, providerName, err = resolveStructuredProvider(model, execute)
	} else {
		cfg, e := registry.LoadManifest(p.WorkingDir)
		if e != nil {
			return emit(StructuredReview{Available: false, Reason: e.Error()})
		}
		binding := reviewRole(cfg, diff, explicitCommandRole(cmd))
		discloseRole(binding)
		provider, err = configuredRoleProvider(binding)
		if err == nil {
			providerName = provider.Name()
			if !provider.Available() {
				err = fmt.Errorf("%s is not configured", providerName)
			} else if provider.CostPerMillionTokens() > 0 && !execute {
				err = fmt.Errorf("%s costs tokens; add --execute to spend (dry-run-first doctrine)", providerName)
			}
		}
	}
	if err != nil {
		return emit(StructuredReview{Available: false, Head: head, DiffHash: key,
			Reason: err.Error()})
	}
	provider = llm.WithPrivacyContext(provider, llm.QueryOptions{Project: p.Name, WorkingDir: p.WorkingDir})

	// Size the diff to the chosen provider (the on-device window is small).
	budget := llm.InputCharBudget(provider, 1600)
	if budget > 16000 {
		budget = 16000
	}
	if len(diff) > budget {
		diff = diff[:budget] + "\n[diff truncated to provider window]"
	}

	out, qerr := queryForStructuredReview(provider, structuredReviewPrompt+diff, 1600)
	if qerr != nil {
		return emit(StructuredReview{Available: false, Head: head, DiffHash: key,
			Provider: providerName, Reason: fmt.Sprintf("analysis failed: %v", qerr)})
	}
	sr, ok := parseStructuredReview(out)
	if !ok {
		sr = StructuredReview{
			Risks: []string{"model returned unstructured output (kept in raw)"},
			Raw:   strings.TrimSpace(out),
		}
	}
	sr.Available = true
	sr.Head = head
	sr.DiffHash = key
	sr.Provider = providerName
	sr.GeneratedAt = time.Now().UTC().Format(time.RFC3339)

	// Persist for the spend-once contract; prune oldest beyond the cap.
	if b, err := json.Marshal(sr); err == nil {
		_ = os.MkdirAll(structuredCacheDir(), 0o755)
		_ = store.WriteAtomic(filepath.Join(structuredCacheDir(), key+".json"), b, 0o644)
		pruneStructuredCache()
	}
	return emit(sr)
}

// getProjectDiffForReview is the single-project diff read (worktree changes
// vs HEAD, untracked excluded -- same surface the review verb prices).
func getProjectDiffForReview(dir string) string {
	out, err := exec.Command("git", "-C", dir, "diff", "HEAD").Output()
	if err != nil {
		// A repo with no commits yet: fall back to the plain worktree diff.
		out, _ = exec.Command("git", "-C", dir, "diff").Output()
	}
	return string(out)
}

// getRangeDiffForReview is the branch-scoped variant: the changes a branch
// introduced since it diverged from base. THREE-DOT on purpose (base...branch =
// branch-side changes since the merge-base), so unrelated commits that landed
// on base after the branch forked are not counted as this branch's work -- the
// same thing a merge/PR review shows. Used to give the worktree-branch review
// surface (BranchReviewDialog) a real Change Stack, which the working-tree-only
// path could not (roadmap phase 167's recorded gap: the card is project-scoped,
// a branch row is a committed branch).
func getRangeDiffForReview(dir, rng string) string {
	// Normalize "base..branch" to the three-dot form; accept either as input.
	spec := rng
	if strings.Contains(rng, "..") && !strings.Contains(rng, "...") {
		spec = strings.Replace(rng, "..", "...", 1)
	}
	out, _ := exec.Command("git", "-C", dir, "diff", spec).Output()
	return string(out)
}

func pruneStructuredCache() {
	entries, err := os.ReadDir(structuredCacheDir())
	if err != nil || len(entries) <= structuredCacheKeep {
		return
	}
	type aged struct {
		name string
		mod  time.Time
	}
	var files []aged
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() {
			files = append(files, aged{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files[:len(files)-structuredCacheKeep] {
		_ = os.Remove(filepath.Join(structuredCacheDir(), f.name))
	}
}

func printStructuredReview(sr StructuredReview) {
	if !sr.Available {
		fmt.Printf("structured review unavailable: %s\n", sr.Reason)
		return
	}
	src := sr.Provider
	if sr.Cached {
		src += " (cached)"
	}
	fmt.Printf("Structured review for %s  [%s]\n", sr.Project, src)
	for _, g := range sr.Groups {
		fmt.Printf("\n  %s\n", g.Intent)
		if g.Summary != "" {
			fmt.Printf("    %s\n", g.Summary)
		}
		if len(g.Files) > 0 {
			fmt.Printf("    files: %s\n", strings.Join(g.Files, ", "))
		}
	}
	section := func(name string, items []string) {
		if len(items) == 0 {
			return
		}
		fmt.Printf("\n  %s:\n", name)
		for _, it := range items {
			fmt.Printf("    - %s\n", it)
		}
	}
	section("contracts affected", sr.Contracts)
	section("migrations / integrations", sr.Migrations)
	section("risk flags", sr.Risks)
	if sr.Raw != "" {
		fmt.Printf("\n  raw output:\n%s\n", sr.Raw)
	}
}
