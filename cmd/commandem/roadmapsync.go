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
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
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

// runRoadmapSync is the engine behind `roadmap --sync` and `roadmap --pull`
// (and, via the detached auto-spawn, the app's opportunistic sync). It
// serializes against concurrent syncs of the same project with a flock, then
// reconciles each linked mission per the app-wins policy. Per-issue failures
// (offline, unauthenticated, missing remote) are noted and SKIPPED -- a sync
// can degrade to a no-op but not to an error, so it exits 0 unless gh itself
// is missing (the explicit-invocation honesty line, matching --promote).
func runRoadmapSync(wd, project string, mode roadmapSyncMode) int {
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required. Install it: https://cli.github.com/")
		return 1
	}
	unlock := lockRoadmapSync(project)
	defer unlock()

	cfg, err := registry.LoadManifest(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	missions := cfg.Missions

	linked := 0
	for _, mission := range missions {
		if mission.Issue > 0 {
			linked++
		}
	}
	if linked == 0 {
		fmt.Println("No Missions linked to GitHub issues (link one with `roadmap --promote N`).")
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// Reconcile + outward writes against a snapshot; local write-back happens
	// against FRESH state afterwards, so a mutation landing mid-sync (the app
	// is live) is never clobbered.
	type outcome struct {
		issue int
		act   roadmap.SyncAction
		// pushedAgainst is the mission fingerprint the push represented; the
		// stamp applies only while the fresh mission still matches it.
		pushedAgainst string
	}
	var outcomes []outcome
	skipped := 0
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
		act := roadmap.Reconcile(mission, gh)
		if act.Push {
			if mode == roadmapSyncPullOnly {
				fmt.Printf("  Mission %d %q has app-side edits (push them with --sync)\n", i+1, mission.Title)
				continue // app wins; pushing is --sync's job, --pull stays read-only
			}
			body := roadmap.UpsertStatusFooter(roadmap.UpsertTaskBlock(gh.Body, mission.Tasks), mission.Status, mission.Due)
			if err := ghIssueEdit(ctx, wd, mission.Issue, mission.Title, body); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: issue #%d edit failed -- skipped: %v\n", mission.Issue, err)
				continue
			}
			if act.Close {
				if err := ghIssueClose(ctx, wd, mission.Issue); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: issue #%d close failed: %v\n", mission.Issue, err)
				} else {
					fmt.Printf("  Mission %d %q -> pushed to #%d and closed it\n", i+1, mission.Title, mission.Issue)
				}
			} else {
				fmt.Printf("  Mission %d %q -> pushed to #%d\n", i+1, mission.Title, mission.Issue)
			}
			outcomes = append(outcomes, outcome{issue: mission.Issue, act: act, pushedAgainst: roadmap.MissionFingerprint(mission)})
			continue
		}
		if act.Changed {
			if act.MarkDone {
				fmt.Printf("  Mission %d %q -> done (issue #%d closed)\n", i+1, mission.Title, mission.Issue)
			}
			if act.Tasks != nil {
				fmt.Printf("  Mission %d %q <- task states from #%d\n", i+1, mission.Title, mission.Issue)
			}
			outcomes = append(outcomes, outcome{issue: mission.Issue, act: act})
		}
	}
	if len(outcomes) == 0 {
		if skipped > 0 {
			fmt.Println("Nothing synced (linked issues unreachable).")
		} else {
			fmt.Println("Roadmap and linked issues already agree.")
		}
		return 0
	}

	// Fresh-state write-back: apply pulls + stamps onto the manifest as it is
	// NOW, keyed by issue number. A mission edited since our snapshot skips its
	// write-back (that edit's own auto-sync re-runs the reconcile).
	fresh, err := registry.LoadManifest(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: re-read for write-back: %v\n", err)
		return 1
	}
	fp := fresh.Missions
	wrote := false
	now := time.Now().Format(time.RFC3339)
	for _, oc := range outcomes {
		for i := range fp {
			if fp[i].Issue != oc.issue {
				continue
			}
			cur := roadmap.MissionFingerprint(fp[i])
			switch {
			case oc.pushedAgainst != "":
				if cur != oc.pushedAgainst {
					break // edited mid-sync; the next sync re-pushes
				}
				fp[i].SyncHash, fp[i].SyncedAt = oc.act.NewStamp, now
				wrote = true
			default:
				// A pull applies only while the mission is STILL untouched
				// since its stamp (or unstamped) -- app wins to the last
				// millisecond.
				if fp[i].SyncHash != "" && cur != fp[i].SyncHash {
					break
				}
				if oc.act.Tasks != nil {
					fp[i].Tasks = oc.act.Tasks
				}
				if oc.act.MarkDone {
					fp[i].Status = "done"
				}
				if oc.act.NewStamp != "" {
					fp[i].SyncHash = oc.act.NewStamp
				}
				fp[i].SyncedAt = now
				wrote = true
			}
			break
		}
	}
	if wrote {
		if err := registry.WriteMissions(wd, fp); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	return 0
}

// maybeAutoSyncRoadmap opportunistically spawns a DETACHED, fire-and-forget
// `commandem roadmap <project> --sync` -- the no-daemon auto-sync. Called after
// a roadmap mutation (push the edit through promptly) and on a plain roadmap
// read (the app's tab open; debounced to stay bounded + quiet). It never
// blocks, never errors, and is a no-op when nothing is linked or gh is absent.
func maybeAutoSyncRoadmap(wd, project string, missions []registry.Mission, afterMutation bool) {
	if os.Getenv(noAutoSyncEnv) == "1" || project == "" {
		return
	}
	linked, dirty := false, false
	for _, mission := range missions {
		if mission.Issue <= 0 {
			continue
		}
		linked = true
		if roadmap.MissionFingerprint(mission) != mission.SyncHash {
			dirty = true
		}
	}
	if !linked {
		return
	}
	if afterMutation && !dirty {
		return // e.g. a task toggled and untoggled; nothing to push
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return
	}
	if !afterMutation && !roadmapSyncDebounceOK(project) {
		return // a read only re-syncs occasionally; mutations always push through
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	child := exec.Command(exe, "roadmap", project, "--sync")
	child.Env = os.Environ()
	child.Stdin = nil
	if lf := roadmapSyncLog(); lf != nil {
		fmt.Fprintf(lf, "\n=== roadmap sync %s @ %s ===\n", project, time.Now().Format(time.RFC3339))
		child.Stdout, child.Stderr = lf, lf
		defer lf.Close()
	}
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if child.Start() == nil {
		_ = child.Process.Release()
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

// lockRoadmapSync serializes syncs of one project across processes (a toggle
// burst spawns several children; they run in turn, each against fresh state,
// so the last one pushes the final shape). Returns the unlock func; lock
// failures degrade to running unserialized rather than not at all.
func lockRoadmapSync(project string) func() {
	dir := roadmapSyncStateDir()
	if dir == "" {
		return func() {}
	}
	_ = os.MkdirAll(dir, 0o755)
	lf, err := os.OpenFile(filepath.Join(dir, registry.Slug(project)+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return func() {}
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		lf.Close()
		return func() {}
	}
	return func() {
		_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
		lf.Close()
	}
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
	return roadmap.IssueSide{
		Closed: strings.EqualFold(v.State, "CLOSED"),
		Title:  v.Title,
		Body:   strings.ReplaceAll(v.Body, "\r\n", "\n"),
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
