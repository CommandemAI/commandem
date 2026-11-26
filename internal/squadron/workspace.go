package squadron

import (
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
)

// Workspace is what the expanded squadron view shows about a member's
// workbench. It is computed with the same bounded git observation as the rest
// of the view (cached per refresh by the caller's Deps.Git). A dir that is
// missing, not git, or not recorded reports a Reason instead of facts.
type Workspace struct {
	Dir        string           `json:"dir,omitempty"`
	Branch     string           `json:"branch,omitempty"`
	Ahead      int              `json:"ahead"`
	Behind     int              `json:"behind"`
	DirtyCount int              `json:"dirty_count"`
	LastCommit *WorkspaceCommit `json:"last_commit,omitempty"`
	Build      *WorkspaceBuild  `json:"build,omitempty"`
	Reason     string           `json:"reason,omitempty"`
	State      wblease.State    `json:"state,omitempty"`
}

// WorkspaceCommit is the newest commit's subject and time.
type WorkspaceCommit struct {
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
}

// WorkspaceBuild says whether a build-slot job is running for the member.
type WorkspaceBuild struct {
	Label   string `json:"label,omitempty"`
	Running bool   `json:"running"`
}

func observeWorkspace(m Member, d Deps) *Workspace {
	if m.WorkbenchDir == "" {
		return &Workspace{Reason: "no workbench folder recorded (joined without --dir)"}
	}
	w := &Workspace{Dir: m.WorkbenchDir}
	if d.WorkbenchState != nil {
		w.State = wblease.Unknown
	}
	var g GitState
	ok := false
	if d.Git != nil {
		g, ok = d.Git(m.WorkbenchDir)
	}
	if !ok {
		w.Reason = "folder is missing or not a git worktree"
		return w
	}
	w.Branch, w.Ahead, w.Behind, w.DirtyCount = g.Branch, g.Ahead, g.Behind, g.DirtyCount
	if d.WorkbenchState != nil {
		w.State = d.WorkbenchState(g)
	}
	if g.Commit != nil {
		w.LastCommit = &WorkspaceCommit{Subject: g.Commit.Subject, At: g.Commit.At}
	}
	if d.Build != nil {
		label, running := d.Build(m)
		if label != "" || running {
			w.Build = &WorkspaceBuild{Label: label, Running: running}
		}
	}
	return w
}
