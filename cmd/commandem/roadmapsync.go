package main

// The app-first roadmap<->GitHub sync's IMPURE half: gh shelling, the
// flock-serialized sync engine, and the fire-and-forget auto-spawn that makes
// the sync opportunistic (roadmap tab open + after mutations) with NO daemon.
// The conflict policy + checklist round-trip live in internal/roadmap/sync.go.
//
// gh is OPTIONAL tooling (the doctor --deps discipline): every auto path
// degrades silently when gh, auth, the network, or a remote is absent, and
// sync never blocks or errors a local mutation. Outward writes (issue edits /
// closes) ride ONLY issues the user explicitly created via --promote; sync
// NEVER creates an issue and never reopens a closed one.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/roadmapsyncstate"
	"github.com/CommandemAI/commandem/internal/support"
)

// roadmapSyncMode selects the engine's direction.
type roadmapSyncMode int

const (
	// roadmapSyncFull is the bidirectional `--sync`: push app-side edits to the
	// linked issues (app wins) and pull GitHub-side checkbox edits + closes.
	roadmapSyncFull roadmapSyncMode = iota
	// roadmapSyncPullOnly is `--pull`: only the GitHub->local half (closed ->
	// done, checkbox edits -> task states); no outward writes at all.
	roadmapSyncPullOnly
)

// noAutoSyncEnv disables the opportunistic auto-spawn (tests, scripts).
const noAutoSyncEnv = "COMMANDEM_NO_ROADMAP_AUTOSYNC"

// roadmapSyncSummary is the structured outcome of one project's sync pass -- the
// signal the SCHEDULED poll (`roadmap --poll`) classifies into health
// (ok/unreachable/error). The interactive `--sync`/`--pull` ignore it.
type roadmapSyncSummary struct {
	GHMissing bool
	Linked    int // Missions linked to an Issue
	Synced    int // Missions that produced a write-back outcome (push/pull/merge)
	Skipped   int // linked Missions whose Issue was unreachable this pass
	Conflicts int // true conflicts recorded
	Failed    int // issue edit/close operations that failed this pass
}

// runRoadmapSync is the engine behind `roadmap --sync` and `roadmap --pull`
// (and, via the detached auto-spawn, the app's opportunistic sync). It
// serializes against concurrent syncs of the same project with a flock, then
// reconciles each linked mission per the field-level merge policy. Per-issue
// failures (offline, unauthenticated, missing remote) are noted and SKIPPED --
// a sync can degrade to a no-op but not to an error, so it exits 0 unless gh
// itself is missing (the explicit-invocation honesty line, matching --promote).
func runRoadmapSync(wd, project string, mode roadmapSyncMode) int {
	code, _ := runRoadmapSyncSummary(wd, project, mode)
	return code
}

// runRoadmapSyncSummary is runRoadmapSync with its structured outcome exposed
// for the scheduled poll's health classification.
func runRoadmapSyncSummary(wd, project string, mode roadmapSyncMode) (int, roadmapSyncSummary) {
	var summary roadmapSyncSummary
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required. Install it: https://cli.github.com/")
		summary.GHMissing = true
		return 1, summary
	}
	unlock, lockErr := lockRoadmapSyncChecked(project)
	if lockErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: roadmap sync: %v\n", lockErr)
		return 1, summary
	}
	defer unlock()

	cfg, err := registry.LoadManifest(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1, summary
	}
	missions := cfg.Missions

	linked := 0
	for _, mission := range missions {
		if mission.Issue > 0 {
			linked++
		}
	}
	summary.Linked = linked
	if linked == 0 {
		fmt.Println("No Missions linked to GitHub issues (link one with `roadmap --promote N`).")
		return 0, summary
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// Remembered conflict resolutions ("users do not want to manually resolve
	// repeatedly") are loaded ONCE and passed into the PURE Reconcile; one-shot
	// resolutions consumed this pass are cleared after a successful write-back.
	remembered := roadmapsyncstate.LoadRules(project)

	// Reconcile + outward writes against a snapshot; local write-back happens
	// against FRESH state afterwards, so a mutation landing mid-sync (the app
	// is live) is never clobbered. The merge is field-level (local vs GitHub vs
	// the SyncBaseline): both directions can land in one pass.
	type outcome struct {
		issue  int
		merged registry.Mission
		// reconciledAgainst is the snapshot mission's fingerprint; the merged
		// write-back applies only while the FRESH mission still matches it (one
		// unified mid-sync-edit guard for both push and pull directions).
		reconciledAgainst    string
		markDone             bool
		pushed               bool
		resolvedKeys         []string
		githubTitlePreserved string
	}
	var outcomes []outcome
	skipped := 0
	conflictsFound := 0
	for i := range missions {
		mission := missions[i]
		if mission.Issue <= 0 {
			continue
		}
		gh, err := ghIssueView(ctx, wd, mission.Issue)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: issue #%d unreachable (offline or no remote?) -- skipped: %v\n", mission.Issue, err)
			skipped++
			continue
		}
		if err := roadmap.ValidateTaskBlock(gh.Body); err != nil {
			summary.Failed++
			fmt.Fprintf(os.Stderr, "commandem: issue #%d not synced: %v; no issue write or synchronization stamp change.\n", mission.Issue, err)
			continue
		}
		act := roadmap.Reconcile(mission, gh, remembered)

		// Record THIS mission's true conflicts (observational; independent of
		// write-back). Replaces only this mission's entries, so a mission
		// skipped above keeps its prior conflicts (no whole-project clear).
		recordMissionConflicts(project, mission.Id, act.Conflicts)
		conflictsFound += len(act.Conflicts)

		// Prune a stale one-shot the two sides converged past before it could be
		// consumed (a clean pass with nothing to resolve) -- else it lingers and
		// silently resolves a LATER unrelated conflict on this mission. Pass only
		// the choices observed before gh GET, never a fresh reload: later inserted
		// keys and changed choices must not be mistaken for that stale snapshot.
		// A one-shot
		// CONSUMED this pass (ResolvedConflictKeys) is left to the write-back's
		// exact-key clear, which only fires on a successful apply (so a mid-sync
		// edit that skips write-back re-applies it next pass instead of losing it).
		if len(act.Conflicts) == 0 && len(act.ResolvedConflictKeys) == 0 {
			if err := roadmapsyncstate.ClearMissionOneShotRules(project, roadmap.ConflictKeyPrefix(mission), remembered.ByConflict); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: clear stale one-shot conflict rules: %v\n", err)
			}
		}

		if act.Push {
			if mode == roadmapSyncPullOnly {
				fmt.Printf("  Mission %d %q has app-side edits (push them with --sync)\n", i+1, mission.Title)
				continue // app wins; pushing is --sync's job, --pull stays read-only
			}
			// The gh GET may have taken long enough for an owner edit to land.
			// Never send a snapshot already known to be stale to the remote issue.
			current, err := registry.LoadManifest(wd)
			if err != nil {
				summary.Failed++
				fmt.Fprintf(os.Stderr, "commandem: re-read before issue push: %v\n", err)
				continue
			}
			stillCurrent := false
			for _, fresh := range current.Missions {
				if fresh.Id == mission.Id && fresh.Issue == mission.Issue && roadmap.MissionFingerprint(fresh) == roadmap.MissionFingerprint(mission) {
					stillCurrent = true
					break
				}
			}
			if !stillCurrent {
				skipped++
				fmt.Printf("  Mission %d changed while its issue was read; push skipped for a fresh sync.\n", i+1)
				continue
			}
			body := roadmap.UpsertStatusFooter(roadmap.UpsertTaskBlock(gh.Body, act.Merged.Tasks), act.Merged.Status, act.Merged.Due)
			if err := ghIssueEdit(ctx, wd, mission.Issue, act.Merged.Title, body); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: issue #%d edit failed -- skipped: %v\n", mission.Issue, err)
				summary.Failed++
				continue
			}
			if act.Close {
				if err := ghIssueClose(ctx, wd, mission.Issue); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: issue #%d close failed: %v\n", mission.Issue, err)
					summary.Failed++
					continue // no agreed baseline until every requested remote effect succeeds
				} else {
					fmt.Printf("  Mission %d %q -> pushed to #%d and closed it\n", i+1, mission.Title, mission.Issue)
				}
			} else {
				fmt.Printf("  Mission %d %q -> pushed to #%d\n", i+1, mission.Title, mission.Issue)
			}
			outcomes = append(outcomes, outcome{issue: mission.Issue, merged: act.Merged, reconciledAgainst: roadmap.MissionFingerprint(mission), markDone: act.MarkDone, pushed: true, resolvedKeys: act.ResolvedConflictKeys, githubTitlePreserved: act.GitHubTitlePreserved})
			continue
		}
		if act.Changed {
			if act.MarkDone {
				fmt.Printf("  Mission %d %q -> done (issue #%d closed)\n", i+1, mission.Title, mission.Issue)
			} else {
				fmt.Printf("  Mission %d %q <- merged GitHub-side edits from #%d\n", i+1, mission.Title, mission.Issue)
			}
			if act.GitHubTitlePreserved != "" {
				fmt.Printf("  Mission %d %q: GitHub title preserved as a comment (%q)\n", i+1, mission.Title, act.GitHubTitlePreserved)
			}
			outcomes = append(outcomes, outcome{issue: mission.Issue, merged: act.Merged, reconciledAgainst: roadmap.MissionFingerprint(mission), markDone: act.MarkDone, resolvedKeys: act.ResolvedConflictKeys, githubTitlePreserved: act.GitHubTitlePreserved})
		}
	}
	summary.Skipped = skipped
	summary.Conflicts = conflictsFound
	summary.Synced = len(outcomes)
	if conflictsFound > 0 {
		fmt.Printf("  %d field conflict(s) need you -- review with `commandem inbox` (resolve with `commandem roadmap %s --resolve-conflict ...`)\n", conflictsFound, project)
	}
	if len(outcomes) == 0 {
		if summary.Failed > 0 {
			fmt.Printf("Nothing synced (%d issue operation(s) failed; synchronization stamps were not advanced).\n", summary.Failed)
		} else if skipped > 0 {
			fmt.Println("Nothing synced (linked issues unreachable).")
		} else if conflictsFound > 0 {
			fmt.Println("Conflicts recorded; nothing auto-merged this pass.")
		} else {
			fmt.Println("Roadmap and linked issues already agree.")
		}
		return 0, summary
	}

	// Fresh-state write-back: apply the MERGED mission onto the manifest as it
	// is NOW, keyed by issue number. A mission edited since our snapshot (its
	// fresh fingerprint differs from what we reconciled against) skips its
	// write-back -- that edit's own auto-sync re-runs the reconcile.
	releaseManifest, err := registry.LockRoadmap(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock sync write-back: %v\n", err)
		return 1, summary
	}
	defer releaseManifest()
	fresh, err := registry.LoadManifest(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: re-read for write-back: %v\n", err)
		return 1, summary
	}
	fp := fresh.Missions
	wrote := false
	var accepted []registry.Mission
	var consumedKeys []string
	now := time.Now().Format(time.RFC3339)
	for _, oc := range outcomes {
		for i := range fp {
			if fp[i].Issue != oc.issue {
				continue
			}
			if roadmap.MissionFingerprint(fp[i]) != oc.reconciledAgainst {
				break // edited mid-sync; the next sync re-reconciles against fresh state
			}
			prevHash := fp[i].SyncHash
			applyMergedMission(&fp[i], oc.merged, now, oc.githubTitlePreserved)
			wrote = true
			// Only a mission whose STAMP advanced counts as an accepted sync for
			// the downstream planning-sync baseline capture (a conflict- or
			// reactivation-divergence outcome writes its safe field merges but
			// deliberately keeps its old stamp, so it is not "accepted"). One-shot
			// resolutions ride the same stamp-advance gate.
			if fp[i].SyncHash != prevHash {
				accepted = append(accepted, fp[i])
				consumedKeys = append(consumedKeys, oc.resolvedKeys...)
			}
			break
		}
	}
	if wrote {
		if err := registry.WriteMissions(wd, fp); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1, summary
		}
		// One-shot resolutions consumed by an accepted write-back are cleared so
		// they fire exactly once; a persistent by-kind rule is untouched.
		if len(consumedKeys) > 0 {
			if err := roadmapsyncstate.ClearOneShotRules(project, consumedKeys); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: clear one-shot conflict resolutions: %v\n", err)
			}
		}
		store := collabsync.NewOperationsStore(support.InspectionPath("collaboration-operations.json"), nil)
		if err := recordAcceptedRoadmapMissionStamps(ctx, wd, project, accepted, store, roadmapSyncCLIExecutor{workingDir: wd}); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: accepted Mission field baseline was not recorded; verification failed or source/binding evidence changed")
		}
	}
	return 0, summary
}

// applyMergedMission copies the merged mission's SYNCABLE content + stamp onto a
// fresh manifest mission in place, preserving every field the sync doesn't own.
// Comments are NEVER overwritten wholesale: MissionFingerprint excludes comments
// (so a GitHub prose edit never marks a mission touched), which means the
// mid-sync-edit guard cannot see a comment added via `roadmap --add-comment`
// while the gh round-trip was in flight (up to 90s). Overwriting with the
// pre-sync snapshot would silently drop that comment, so the only comment
// mutation here is APPENDING the one preserved-title comment onto the FRESH
// comment thread when GitHub's title actually diverged.
func applyMergedMission(dst *registry.Mission, merged registry.Mission, now string, githubTitlePreserved string) {
	dst.Title = merged.Title
	dst.Status = merged.Status
	dst.Due = merged.Due
	// IDs can be backfilled while the network read is in flight. They do not
	// affect the sync fingerprint, so keep fresh identity for the same ordered
	// titles rather than replacing it with the older snapshot's missing IDs.
	freshTasks := dst.Tasks
	dst.Tasks = append([]registry.MissionTask(nil), merged.Tasks...)
	for i := range dst.Tasks {
		if i < len(freshTasks) && freshTasks[i].Title == dst.Tasks[i].Title && freshTasks[i].Id != "" {
			dst.Tasks[i].Id = freshTasks[i].Id
		}
	}
	if githubTitlePreserved != "" {
		dst.Comments = append(dst.Comments, registry.MissionComment{
			Text: "GitHub edit preserved: " + githubTitlePreserved,
			At:   now,
		})
	}
	dst.SyncHash = merged.SyncHash
	dst.SyncBaseline = merged.SyncBaseline
	dst.SyncedAt = now
}

// recordMissionConflicts persists one mission's detected true conflicts into the
// durable pending-conflicts ledger (the inbox reads them back in a later
// invocation). Best-effort: a store error is logged, never fatal to the sync.
func recordMissionConflicts(project, missionID string, conflicts []roadmap.FieldConflict) {
	at := time.Now().UTC()
	recs := make([]roadmapsyncstate.PendingConflict, 0, len(conflicts))
	for _, c := range conflicts {
		recs = append(recs, roadmapsyncstate.FromFieldConflict(project, c, at))
	}
	if err := roadmapsyncstate.ReplaceMissionConflicts(project, missionID, recs); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: record roadmap-sync conflicts: %v\n", err)
	}
}

// roadmapSyncDebounceOK rate-limits read-triggered auto-syncs to one attempt
// per window per project (mtime of a stamp file), touching the stamp when it
// grants a run.
func roadmapSyncDebounceOK(project string) bool {
	const window = 60 * time.Second
	dir := roadmapSyncStateDir()
	if dir == "" {
		return false
	}
	p := filepath.Join(dir, registry.Slug(project)+".at")
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) < window {
		return false
	}
	_ = os.MkdirAll(dir, 0o755)
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		f.Close()
	}
	_ = os.Chtimes(p, time.Now(), time.Now())
	return true
}

func roadmapSyncStateDir() string {
	base := support.Dir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "roadmap_sync")
}

// roadmapSyncLog opens the append-only diagnostic log the detached children
// write to (a fire-and-forget child's output would otherwise vanish). nil when
// no log location resolves.
func roadmapSyncLog() *os.File {
	dir := support.LogDir()
	if dir == "" {
		return nil
	}
	_ = os.MkdirAll(dir, 0o755)
	lf, err := os.OpenFile(filepath.Join(dir, "commandem-roadmap-sync.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	return lf
}

// --- gh plumbing (each an external `gh` CLI contract) ---

// ghIssueView fetches a linked issue's state/title/body.
func ghIssueView(ctx context.Context, workingDir string, number int) (roadmap.IssueSide, error) {
	c := exec.CommandContext(ctx, "gh", "issue", "view", strconv.Itoa(number), "--json", "state,title,body")
	c.Dir = workingDir
	c.Stderr = io.Discard
	out, err := c.Output()
	if err != nil {
		return roadmap.IssueSide{}, err
	}
	var v struct {
		State string `json:"state"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return roadmap.IssueSide{}, fmt.Errorf("parse gh issue view: %w", err)
	}
	body := strings.ReplaceAll(v.Body, "\r\n", "\n")
	return roadmap.IssueSide{
		Closed: strings.EqualFold(v.State, "CLOSED"),
		Title:  v.Title,
		Body:   body,
		// GitHub's view of the due date, read back out of the status footer for
		// the "earlier date wins" rule (the only field that round-trips through
		// the footer; status stays app-owned, never read back as authoritative).
		Due: roadmap.ParseStatusFooterDue(body),
	}, nil
}

// ghIssueEdit rewrites a linked issue's title + body from local state.
func ghIssueEdit(ctx context.Context, workingDir string, number int, title, body string) error {
	c := exec.CommandContext(ctx, "gh", "issue", "edit", strconv.Itoa(number), "--title", title, "--body", body)
	c.Dir = workingDir
	c.Stdout, c.Stderr = io.Discard, io.Discard
	return c.Run()
}

// ghIssueClose closes a linked issue (a mission marked done in the app).
func ghIssueClose(ctx context.Context, workingDir string, number int) error {
	c := exec.CommandContext(ctx, "gh", "issue", "close", strconv.Itoa(number))
	c.Dir = workingDir
	c.Stdout, c.Stderr = io.Discard, io.Discard
	return c.Run()
}
