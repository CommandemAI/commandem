package main

// cmdPostCommit captures a lesson from the most recent git commit (or, under
// COMMANDEM_HOOK_RANGE, every commit in that range). It is designed to run as
// a .git/hooks/post-commit script (installed via --install) so every commit
// in a tracked project is silently recorded.
//
// When called by git, the working directory is the project root. When
// called by a user, the current directory serves the same purpose.
//
// A captured commit lesson reads like:
//   Text:   "<commit subject>\n\n<body>\n\nFiles changed:\n<stat>"
//   Kind:   note
//   Source: commit:<short-sha>
//
// RANGE CAPTURE + PATCH-ID DEDUP (2026-10-13 follow-up to 0e240f3c): a
// workbench (agent/*) commit used to skip this whole function -- the
// post-commit shell script exited before reaching it, so cross-project
// memory silently stopped recording most commits once workbenches became
// the normal way to commit. The shell script now runs capture for a
// workbench commit too (only the INSTALL is skipped there); this is free
// and deterministic (no LLM call), so there's no cost to always recording.
//
// That reopens a different problem: `commandem workbench land` REBASES the
// agent branch onto trunk before the fast-forward (internal/workbench/
// git.go), so a commit captured once in the workbench under its pre-rebase
// SHA gets replayed onto main under a NEW SHA when post-merge re-runs this
// same capture over the landed range (COMMANDEM_HOOK_RANGE=ORIG_HEAD..HEAD).
// Keying dedup on SHA doesn't work here because the SHA is exactly what
// changes. `git patch-id --stable` is content-stable across that rebase (it
// hashes the normalized diff, not the commit metadata), so each capture
// records its patch-id as a tag and a later capture of the same patch under
// a different SHA is skipped -- chosen over "capture only at land" because
// it keeps the workbench-time capture immediate (useful if a workbench is
// never landed, e.g. parked exploratory work) while still landing exactly
// once in the cross-project record.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
)

func cmdPostCommit(cmd *cobra.Command, args []string) int {
	install, _ := cmd.Flags().GetBool("install")

	if install {
		return runInstallPostCommitHook(args)
	}

	// Determine the repo root. When run as a git hook, the CWD is already
	// the repo root, but git -C handles both cases correctly.
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit: %v\n", err)
		return 1
	}
	topLevel, err := runGit(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return 0 // not a git repo; silently exit (safe for a globally installed hook)
	}
	topLevel = strings.TrimSpace(topLevel)

	// Optional positional arg overrides the registry lookup.
	var projectName string
	if len(args) >= 1 {
		match, code := resolveProject(args[0])
		if match == nil {
			return code
		}
		projectName = match.Name
	} else {
		cfgs, _ := registry.Load()
		for _, c := range cfgs {
			if filepath.Clean(c.WorkingDir) == filepath.Clean(topLevel) {
				projectName = c.Name
				break
			}
		}
	}
	if projectName == "" {
		return 0 // untracked repo; silently exit
	}

	// Pre-load this project's already-captured patch-ids once, so a
	// multi-commit range (a land) dedupes against both earlier commits in
	// the SAME range and any workbench-time capture from before the land,
	// without re-reading memory.jsonl per commit.
	seen := capturedPatchIDs(projectName)

	anyErr := false
	for _, sha := range commitsToCapture(cwd) {
		if err := captureCommitLesson(cwd, projectName, sha, seen); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: post-commit capture: %v\n", err)
			anyErr = true
		}
	}
	if anyErr {
		return 1
	}
	return 0
}

// commitsToCapture returns the commit SHAs (oldest first) a post-commit
// invocation should record. COMMANDEM_HOOK_RANGE is set by post-merge after
// `commandem workbench land`'s fast-forward (e.g. "ORIG_HEAD..HEAD"), so a
// land captures every commit it brought onto main, not just the merge's own
// HEAD -- closing the "a 5-commit land records one" gap. Without it (a plain
// commit), capture is just HEAD, as before.
func commitsToCapture(cwd string) []string {
	if r := strings.TrimSpace(os.Getenv("COMMANDEM_HOOK_RANGE")); r != "" {
		if out, err := runGit(cwd, "rev-list", "--reverse", r); err == nil {
			var shas []string
			for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					shas = append(shas, line)
				}
			}
			if len(shas) > 0 {
				return shas
			}
		}
	}
	return []string{"HEAD"}
}

// capturedPatchIDs returns the set of "patch:<id>" tags already recorded for
// project, read once per cmdPostCommit invocation.
func capturedPatchIDs(project string) map[string]bool {
	seen := map[string]bool{}
	all, err := memory.All()
	if err != nil {
		return seen
	}
	for _, e := range all {
		if !strings.EqualFold(e.Project, project) {
			continue
		}
		for _, tag := range e.Tags {
			if strings.HasPrefix(tag, "patch:") {
				seen[tag] = true
			}
		}
	}
	return seen
}

// captureCommitLesson records one commit's lesson, deduped against seen by
// its content-stable git patch-id (see the package doc comment for why SHA
// alone can't be the dedup key). seen is updated in place so a multi-commit
// range never records the same patch twice within one call either.
func captureCommitLesson(cwd, projectName, sha string, seen map[string]bool) error {
	subject, _ := runGit(cwd, "show", "-s", "--format=%s", sha)
	body, _ := runGit(cwd, "show", "-s", "--format=%b", sha)
	stat, _ := runGit(cwd, "show", "--stat", "--no-patch", sha)
	shortSHA, _ := runGit(cwd, "rev-parse", "--short", sha)

	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	stat = strings.TrimSpace(stat)
	shortSHA = strings.TrimSpace(shortSHA)
	if shortSHA == "" {
		shortSHA = sha
	}

	if subject == "" || isGeneratedBriefSync(subject) || isBriefOnlyCommit(cwd, sha) {
		return nil
	}

	// Best-effort: a merge commit, a shallow clone missing a parent, or a
	// missing `git patch-id` all just mean no dedup tag -- the safe failure
	// mode is "always capture" (a rare duplicate), never "silently drop".
	patchID, _ := gitPatchID(cwd, sha)
	var tags []string
	if patchID != "" {
		tag := "patch:" + patchID
		if seen[tag] {
			return nil // already captured this change, under a different (pre-rebase) sha
		}
		tags = []string{tag}
	}

	var sb strings.Builder
	sb.WriteString(subject)
	if body != "" {
		sb.WriteString("\n\n")
		sb.WriteString(body)
	}
	if stat != "" {
		const maxStat = 400
		if len(stat) > maxStat {
			stat = stat[:maxStat] + "..."
		}
		sb.WriteString("\n\nFiles changed:\n")
		sb.WriteString(stat)
	}

	if _, err := memory.Add(memory.Entry{
		Project: projectName,
		Kind:    memory.KindNote,
		Text:    sb.String(),
		Source:  "commit:" + shortSHA,
		Tags:    tags,
	}); err != nil {
		return err
	}
	if patchID != "" {
		seen["patch:"+patchID] = true
	}
	return nil
}

// gitPatchID returns sha's content-stable patch-id (git patch-id --stable):
// identical across a rebase that replays the same diff onto a new parent,
// unlike the commit SHA itself.
func gitPatchID(cwd, sha string) (string, error) {
	show := exec.Command("git", "-C", cwd, "show", sha)
	showOut, err := show.StdoutPipe()
	if err != nil {
		return "", err
	}
	patchid := exec.Command("git", "-C", cwd, "patch-id", "--stable")
	patchid.Stdin = showOut
	var out bytes.Buffer
	patchid.Stdout = &out
	if err := show.Start(); err != nil {
		return "", err
	}
	runErr := patchid.Run()
	// Release the parent's reader before waiting: an early consumer exit must
	// let the producer observe a broken pipe instead of blocking on its write.
	_ = showOut.Close()
	waitErr := show.Wait()
	if runErr != nil {
		return "", runErr
	}
	if waitErr != nil {
		return "", waitErr
	}
	fields := strings.Fields(out.String())
	if len(fields) == 0 {
		return "", errors.New("commandem: empty git patch-id output")
	}
	return fields[0], nil
}

// isGeneratedBriefSync prevents the output of `commandem brief --apply` from
// becoming a new input lesson. Capturing these mechanical commits creates a
// self-referential loop: committing a current brief immediately makes it stale.
//
// This is deliberately narrow (one exact prefix) and is NOT the only guard --
// see isBriefOnlyCommit, which closed the gap this one alone left open
// (2026-10-13): a brief-apply commit made under this project's own Commit
// Conventions `claude` scope ("docs(claude): resync the managed directive
// block ...") never matched "docs(brief): sync ", so it was captured as a
// fresh lesson. The next `ProjectLessons()` picked that commit up as the
// newest entry, which changed the composed "Lessons from your own history"
// section -- so `brief` (dry-run) reported the managed files changed again
// immediately after an apply, even though no standing directive had
// actually changed. Kept (not replaced) because a cheap subject check
// short-circuits before the file-set check needs a `git show` at all.
func isGeneratedBriefSync(subject string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(subject)), "docs(brief): sync ")
}

// isBriefOnlyCommit reports whether sha touches ONLY the brief's own managed
// target files (CLAUDE.md / AGENTS.md / GEMINI.md). That is the robust,
// wording-independent half of the self-referential-loop guard above: a
// commit limited to those files IS a directive sync, whatever its subject
// says, so it must never re-seed the memory the next compose reads from. A
// commit that also touches real source alongside CLAUDE.md remains eligible
// for capture (it is not a pure brief sync). Best-effort: a `git show`
// failure returns false (the safe default is "capture", never "silently
// drop" -- the same posture captureCommitLesson's patch-id dedup takes).
func isBriefOnlyCommit(cwd, sha string) bool {
	out, err := runGit(cwd, "show", "--name-only", "--format=", sha)
	if err != nil {
		return false
	}
	targets := map[string]bool{}
	for _, name := range brief.Targets(cwd, true) {
		targets[name] = true
	}
	touchedAny := false
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		touchedAny = true
		if !targets[filepath.Base(line)] {
			return false
		}
	}
	return touchedAny
}

// runInstallPostCommitHook writes the commandem invocation into the git
// post-commit hook of the target project (or the current repo if no
// project pattern is given). It appends rather than overwrites so it
// composes with existing hooks.
func runInstallPostCommitHook(args []string) int {
	var topLevel string

	if len(args) >= 1 {
		match, code := resolveProject(args[0])
		if match == nil {
			return code
		}
		topLevel = match.WorkingDir
	} else {
		cwd, _ := os.Getwd()
		top, err := runGit(cwd, "rev-parse", "--show-toplevel")
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: post-commit --install: not in a git repo")
			return 1
		}
		topLevel = strings.TrimSpace(top)
	}

	// Use the real git dir so gitdir-pointer repos work correctly.
	gitDirRaw, err := runGit(topLevel, "rev-parse", "--git-dir")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: %v\n", err)
		return 1
	}
	gitDir := strings.TrimSpace(gitDirRaw)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(topLevel, gitDir)
	}

	hookDir := filepath.Join(gitDir, "hooks")
	hookPath := filepath.Join(hookDir, "post-commit")

	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: mkdir: %v\n", err)
		return 1
	}

	existing, _ := os.ReadFile(hookPath)
	if strings.Contains(string(existing), "commandem post-commit") {
		fmt.Printf("commandem: post-commit hook already present at %s.\n", hookPath)
		return 0
	}

	var script string
	if len(existing) == 0 {
		script = "#!/bin/sh\ncommandem post-commit 2>/dev/null || true\n"
	} else {
		script = "\ncommandem post-commit 2>/dev/null || true\n"
	}

	f, err := os.OpenFile(hookPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o755)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: %v\n", err)
		return 1
	}
	_, werr := fmt.Fprint(f, script)
	f.Close()
	if werr != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: write: %v\n", werr)
		return 1
	}
	if err := os.Chmod(hookPath, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: post-commit --install: chmod: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: post-commit hook installed at %s.\n", hookPath)
	fmt.Println("commandem: lessons will be captured automatically after each commit.")
	return 0
}

// runGit runs a git command under dir and returns stdout as a string.
// runGitRO is runGit for read-only observers: no opportunistic index refresh.
func runGitRO(dir string, args ...string) (string, error) {
	out, err := gitro.Apply(exec.Command("git", append([]string{"-C", dir}, args...)...)).Output()
	return string(out), err
}

func runGit(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return string(out), err
}
