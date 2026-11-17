package instructions

import (
	"fmt"
	"strings"
	"time"
)

// CommitInfo is the git evidence for one file.
type CommitInfo struct {
	Hash      string
	Author    string
	Committer string
	When      time.Time
	CleanTree bool
	InWindow  bool
	Owner     bool
}

// Evidence is everything gathered for one change. The classifier never reads
// anything else.
type Evidence struct {
	From, To   time.Time
	Commit     *CommitInfo
	Runs       []RunEvidence // runs alive in the window, any project
	Deps       []string      // lockfile or dependency-directory changes in the window
	PrevTrust  Trust
	Kind       string // repo | memory
	Engine     string
	Project    string
	OtherAlive bool // set by Classify for the unknown branch
}

// Attribution is the classifier verdict. Evidence lists every piece found.
type Attribution struct {
	Writer   Writer
	Evidence []string
	Alert    bool
	RunID    string
	Engine   string
	Hash     string
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

// Classify attributes a change from evidence only. Order, first match wins:
// commit, unattended agent run, dependency install, chat, then owner_presumed
// or unknown. Each result lists every piece of evidence that was found.
func Classify(ev Evidence) Attribution {
	var notes []string
	// Runs in this worktree (repo file) or owning this engine's home (memory).
	var here, other []RunEvidence
	for _, r := range ev.Runs {
		if !r.aliveIn(ev.From, ev.To) {
			continue
		}
		mine := r.Project == ev.Project
		if ev.Kind == "memory" && ev.Project == "" {
			mine = r.Engine == ev.Engine
		}
		if mine && (ev.Kind == "repo" || r.Engine == ev.Engine) {
			here = append(here, r)
		} else if r.Engine == ev.Engine {
			other = append(other, r)
		}
	}
	for _, r := range other {
		notes = append(notes, fmt.Sprintf("%s run %s was active in %s", r.Engine, r.ID, nonEmpty(r.Project, "another folder")))
	}

	// 1. Committed.
	if c := ev.Commit; c != nil && c.InWindow && c.CleanTree {
		notes = append(notes, fmt.Sprintf("commit %s by %s", shortHash(c.Hash), c.Author))
		if c.Owner {
			return Attribution{Writer: WriterOwnerCommit, Evidence: notes, Hash: c.Hash}
		}
		return Attribution{Writer: WriterThirdPartyCommit, Evidence: notes, Hash: c.Hash,
			Alert: ev.PrevTrust == TrustUntrusted}
	} else if c != nil && c.InWindow {
		notes = append(notes, fmt.Sprintf("commit %s in the window, but the file also has uncommitted edits", shortHash(c.Hash)))
	}
	// 2. Unattended agent run.
	for _, r := range here {
		if r.Unattended {
			notes = append(notes, fmt.Sprintf("unattended %s run %s was active in the window", r.Engine, r.ID))
			return Attribution{Writer: WriterAgentRun, Evidence: notes, Alert: true, RunID: r.ID, Engine: r.Engine}
		}
	}
	// 3. Dependency install.
	if len(ev.Deps) > 0 {
		notes = append(notes, ev.Deps...)
		return Attribution{Writer: WriterDependencyInstall, Evidence: notes, Alert: true}
	}
	// 5. Interactive chat (quiet: the owner directs chats).
	for _, r := range here {
		if !r.Unattended {
			notes = append(notes, fmt.Sprintf("interactive %s chat %s was open in the window", r.Engine, r.ID))
			return Attribution{Writer: WriterChat, Evidence: notes}
		}
	}
	// 6. No evidence, or conflicting evidence.
	if len(other) > 0 || (ev.Commit != nil && ev.Commit.InWindow) {
		notes = append(notes, "no commit by you and no run in this folder explains it")
		return Attribution{Writer: WriterUnknown, Evidence: notes}
	}
	notes = append(notes, "no commit, agent run, chat or install was seen in the window")
	return Attribution{Writer: WriterOwnerPresumed, Evidence: notes}
}

func nonEmpty(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func engineLabel(e string) string {
	switch e {
	case "claude":
		return "Claude"
	case "codex":
		return "Codex"
	case "gemini":
		return "Gemini"
	}
	return e
}

// Describe builds the plain-sentence Log title and the Suggest line.
func Describe(t Tracked, project string, a Attribution, added, removed int) (title, suggest string) {
	what := t.Name
	if t.Kind == "memory" {
		what = "A " + engineLabel(t.Engine) + " memory file"
	}
	lines := fmt.Sprintf(" %d lines added, %d removed.", added, removed)
	switch a.Writer {
	case WriterOwnerCommit:
		return fmt.Sprintf("%s changed in %s (your commit %s).%s", what, project, shortHash(a.Hash), lines), ""
	case WriterThirdPartyCommit:
		return fmt.Sprintf("%s changed in %s (commit %s by someone else).%s", what, project, shortHash(a.Hash), lines),
			boolStr(a.Alert, fmt.Sprintf("Review the change to %s from commit %s.", t.Name, shortHash(a.Hash)))
	case WriterAgentRun:
		return fmt.Sprintf("%s changed in %s during agent run %s (%s). Review the change.", what, project, a.RunID, engineLabel(a.Engine)),
			fmt.Sprintf("Review the change to %s made during run %s.", t.Name, a.RunID)
	case WriterDependencyInstall:
		dep := ""
		if len(a.Evidence) > 0 {
			dep = " (" + strings.TrimSuffix(a.Evidence[len(a.Evidence)-1], ".") + ")"
		}
		return fmt.Sprintf("%s changed in %s while a dependency install was running%s.", what, project, dep),
			fmt.Sprintf("Review the change to %s made during the dependency install.", t.Name)
	case WriterChat:
		return fmt.Sprintf("%s changed while the chat in %s was open.", what, project), ""
	case WriterUnknown:
		return fmt.Sprintf("%s changed in %s. Writer unknown: %s.", what, project, strings.Join(a.Evidence, "; ")), ""
	}
	return fmt.Sprintf("%s changed in %s. No agent run was active, so this is treated as your edit.", what, project), ""
}

func boolStr(b bool, s string) string {
	if b {
		return s
	}
	return ""
}
