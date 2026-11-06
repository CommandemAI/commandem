package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// cmdAdopt registers an EXISTING repository as a tracked commandem project and
// seeds a starter [[mission]] roadmap from its most recent local Claude
// conversation. It is the "web session -> project" onramp.
//
// A claude.ai/code (Claude Code on the web) session reaches your machine ONLY
// via `claude --teleport`, which checks out the cloud branch and loads the
// conversation into a local transcript -- there is no API to enumerate or fetch
// cloud sessions, so commandem can't reach the cloud itself. adopt picks up from
// what teleport left local: the checked-out repo + the `~/.claude` transcript.
// It also works on any local repo that has a Claude session, teleported or not.
//
// Seeding routes cost-first (on-device/local preferred) so it never silently
// spends cloud quota; with no free model it falls back to a heuristic goal.
func cmdAdopt(cmd *cobra.Command, args []string) int {
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOut, _ := cmd.Flags().GetBool("json")
	model, _ := cmd.Flags().GetString("model")

	dir := "."
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		dir = args[0]
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if fi, serr := os.Stat(abs); serr != nil || !fi.IsDir() {
		fmt.Fprintf(os.Stderr, "commandem: %q is not a directory\n", abs)
		return 1
	}
	name := filepath.Base(abs)
	branch := adoptGitBranch(abs)

	// Newest local transcript for this dir (teleport lands one under ~/.claude).
	var turns []claude.Turn
	var sessionID string
	if sess, _ := claude.Sessions(abs); len(sess) > 0 {
		sessionID = sess[0].ID
		turns, _ = claude.Transcript(sess[0].Path, 16)
	}

	missions, seedVia := seedRoadmapFromTranscript(turns, name, abs, model)

	manifestExists := fileExists(filepath.Join(abs, registry.ManifestName)) ||
		fileExists(filepath.Join(abs, registry.LegacyManifestName))
	already := isRegistered(abs)

	if jsonOut && dryRun {
		return emitJSON(adoptPlan(abs, name, branch, sessionID, seedVia, missions, manifestExists, already, true))
	}
	if dryRun {
		printAdoptPlan(abs, name, branch, sessionID, seedVia, missions, manifestExists, already, true)
		return 0
	}

	releaseManifest, lockErr := registry.LockRoadmap(abs)
	if lockErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock adoption manifest: %v\n", lockErr)
		return 1
	}
	defer releaseManifest()
	manifestExists = fileExists(filepath.Join(abs, registry.ManifestName)) || fileExists(filepath.Join(abs, registry.LegacyManifestName))
	// Apply. Scaffold an in-repo commandem.toml if missing (WriteMissions needs it),
	// register in the central registry, then write the seeded roadmap block.
	if !manifestExists {
		if werr := writeAdoptManifest(abs, name); werr != nil {
			fmt.Fprintf(os.Stderr, "commandem: write commandem.toml: %v\n", werr)
			return 1
		}
	}
	if rerr := registerMinimal(name, abs, ""); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: register: %v\n", rerr)
		return 1
	}
	if len(missions) > 0 {
		if perr := registry.WriteMissions(abs, missions); perr != nil {
			fmt.Fprintf(os.Stderr, "commandem: seed roadmap: %v\n", perr)
			return 1
		}
	}

	if jsonOut {
		return emitJSON(adoptPlan(abs, name, branch, sessionID, seedVia, missions, manifestExists, already, false))
	}
	printAdoptPlan(abs, name, branch, sessionID, seedVia, missions, manifestExists, already, false)
	return 0
}

// seedRoadmapFromTranscript derives a small starter roadmap from a conversation.
// It asks a cost-first model (on-device/local preferred, or an explicit --model)
// for a few imperative next-step missions; with no free model or on any error it
// falls back to a single "now" mission from the first user prompt. Returns the
// missions and a short "via" label for the summary. Empty transcript -> no missions.
func seedRoadmapFromTranscript(turns []claude.Turn, name, workingDir, model string) ([]registry.Mission, string) {
	if len(turns) == 0 {
		return nil, "no conversation found"
	}

	// Pick a provider WITHOUT silently spending cloud quota: explicit --model is
	// a choice; otherwise a free on-device/local model, else heuristic.
	var prov llm.Provider
	if model != "" && !strings.EqualFold(model, "auto") {
		if p, rerr := llm.Resolve(model); rerr == nil {
			prov = p
		}
	} else if p, ok := freeProvider(); ok {
		prov = p
	}
	if prov == nil {
		return heuristicMissions(turns), "heuristic (no free model)"
	}
	prov = llm.WithPrivacyContext(prov, llm.QueryOptions{Project: name, WorkingDir: workingDir})

	prompt := buildAdoptSeedPrompt(turns, name, llm.InputCharBudget(prov, 512))
	out, qerr := prov.Query(prompt, 400)
	if qerr != nil {
		return heuristicMissions(turns), "heuristic (" + prov.Name() + " failed)"
	}
	missions := parseSeedMissions(out)
	if len(missions) == 0 {
		return heuristicMissions(turns), "heuristic (" + prov.Name() + " returned none)"
	}
	return missions, prov.Name()
}

// adoptPlaceholderRE matches the bracketed tool placeholders the transcript
// renders ("[tool_result]", "[tool_use: Bash]", "[image]") -- plumbing, not
// dialogue, so it must not leak into a seeded goal or the model prompt.
var adoptPlaceholderRE = regexp.MustCompile(`\[[^\]]{0,40}\]`)

// cleanTurn strips tool placeholders and collapses whitespace, returning "" for
// a turn that was nothing but plumbing.
func cleanTurn(s string) string {
	s = adoptPlaceholderRE.ReplaceAllString(s, " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

// buildAdoptSeedPrompt renders the conversation (clipped to the provider's input
// budget) into a roadmap-extraction prompt.
func buildAdoptSeedPrompt(turns []claude.Turn, name string, charBudget int) string {
	var convo strings.Builder
	for _, t := range turns {
		line := cleanTurn(t.Text)
		if line == "" {
			continue
		}
		convo.WriteString(t.Role)
		convo.WriteString(": ")
		convo.WriteString(line)
		convo.WriteString("\n")
	}
	body := convo.String()
	// Reserve room for the instruction; clip the conversation to the rest.
	reserve := 400
	if charBudget > reserve && len(body) > charBudget-reserve {
		body = body[len(body)-(charBudget-reserve):] // keep the most recent
	}
	var b strings.Builder
	fmt.Fprintf(&b, "A developer had this coding conversation on the %q project.\n", name)
	b.WriteString("Extract a short project roadmap: 3 to 5 concrete NEXT-STEP Missions, each an\n")
	b.WriteString("imperative title of at most 8 words, ordered by priority (most urgent first).\n")
	b.WriteString("Output ONLY the Mission titles, one per line, with NO numbering, bullets, or quotes.\n\n")
	b.WriteString("Conversation (oldest to newest):\n")
	b.WriteString(body)
	return b.String()
}

var adoptListPrefixRE = regexp.MustCompile(`^\s*(?:[-*#•]+\s+|\d{1,3}[.)]\s+)`)

// parseSeedMissions turns a model's line-per-title output into missions, assigning
// workflow statuses: the first (most-urgent) is "now", then "next", the rest
// "later" -- so an adopted mid-flight project opens with a current focus.
func parseSeedMissions(out string) []registry.Mission {
	var missions []registry.Mission
	seen := map[string]bool{}
	for _, raw := range strings.Split(out, "\n") {
		line := adoptListPrefixRE.ReplaceAllString(strings.TrimSpace(raw), "")
		line = strings.TrimSpace(strings.Trim(line, "\"'`"))
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		if len([]rune(line)) < 3 {
			continue
		}
		line = clipTitle(line, 60)
		key := strings.ToLower(line)
		if seen[key] {
			continue
		}
		seen[key] = true
		missions = append(missions, registry.Mission{Title: line, Status: seedStatus(len(missions))})
		if len(missions) >= 5 {
			break
		}
	}
	return missions
}

// heuristicMissions is the zero-model fallback: one "now" mission capturing the
// goal from the first user message, so an adopted project isn't roadmap-empty.
func heuristicMissions(turns []claude.Turn) []registry.Mission {
	for _, t := range turns {
		if t.Role != "user" {
			continue
		}
		g := clipTitle(cleanTurn(t.Text), 60)
		if len([]rune(g)) >= 8 { // skip acks / placeholder-only turns
			return []registry.Mission{{Title: g, Status: "now"}}
		}
	}
	return nil
}

func seedStatus(i int) string {
	switch i {
	case 0:
		return "now"
	case 1:
		return "next"
	default:
		return "later"
	}
}

func clipTitle(s string, max int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		return strings.TrimSpace(string(r[:max]))
	}
	return s
}

// adoptGitBranch returns the current branch (the cloud branch after a teleport),
// or "" when the dir isn't a git repo.
func adoptGitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// isRegistered reports whether a registry entry already points at this dir.
func isRegistered(abs string) bool {
	configs, err := registry.Load()
	if err != nil {
		return false
	}
	for _, c := range configs {
		if ap, _ := filepath.Abs(c.WorkingDir); ap == abs {
			return true
		}
	}
	return false
}

// writeAdoptManifest writes a minimal in-repo commandem.toml (WriteMissions appends
// the managed roadmap block after it). Comments hint at the mode fields.
func writeAdoptManifest(dir, name string) error {
	content := fmt.Sprintf(`name = %q

# commandem.toml -- this project's machine contract. Set a mode so commandem knows
# how to check or run it, e.g.:
#   check_command = "go test ./..."   # periodic health check
#   run_command   = "..."              # long-running process
# See SPEC.md or `+"`commandem manifest -h`"+`.
`, name)
	return os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(content), 0o644)
}

func printAdoptPlan(abs, name, branch, sessionID, seedVia string, missions []registry.Mission, manifestExists, already, dry bool) {
	verb := "Adopted"
	if dry {
		verb = "Would adopt"
	}
	fmt.Printf("%s %s\n", verb, abs)
	if branch != "" {
		fmt.Printf("  branch: %s\n", branch)
	}
	if sessionID != "" {
		fmt.Printf("  seeded from session %s (via %s)\n", shortID(sessionID), seedVia)
	} else {
		fmt.Printf("  no local Claude conversation found to seed from\n")
	}
	if already {
		fmt.Printf("  registry: already tracked (re-seeding roadmap)\n")
	} else {
		fmt.Printf("  registry: %s\n", ternary(dry, "would register", "registered"))
	}
	if !manifestExists {
		fmt.Printf("  commandem.toml: %s\n", ternary(dry, "would create", "created"))
	}
	if len(missions) > 0 {
		fmt.Printf("  roadmap (%d Missions):\n", len(missions))
		for _, p := range missions {
			fmt.Printf("    [%s] %s\n", p.Status, p.Title)
		}
	} else {
		fmt.Printf("  roadmap: none seeded\n")
	}
	if dry {
		fmt.Println("\n(re-run without --dry-run to apply)")
	} else {
		fmt.Printf("\nNext: commandem roadmap %q   |   commandem status\n", name)
	}
}

func adoptPlan(abs, name, branch, sessionID, seedVia string, missions []registry.Mission, manifestExists, already, dry bool) map[string]any {
	return map[string]any{
		"project":          name,
		"working_dir":      abs,
		"branch":           branch,
		"session_id":       sessionID,
		"seed_via":         seedVia,
		"missions":         missions,
		"registered":       !already,
		"manifest_created": !manifestExists,
		"dry_run":          dry,
	}
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
