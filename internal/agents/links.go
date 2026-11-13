package agents

// Stage 1 "Links": additive identity fields that tie a receipt to its run, its
// Mission choice, its base project and the binary that wrote it. Every field is
// optional and omitted when empty: absent means UNKNOWN (an older row), never
// "none". Stamping is central (AppendReceipt, Store.PutRun) so no caller can
// forget; callers may pre-set any field and their value always wins.

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// RunLinks is embedded in AgentRun (flattens into the same JSON object).
type RunLinks struct {
	MissionID     string `json:"mission_id,omitempty"`     // bare "m-xxxxxxxx"; with BaseProject, the Mission join key
	MissionBasis  string `json:"mission_basis,omitempty"`  // flag | none | inherited | planned ; "" = not asked
	BaseProject   string `json:"base_project,omitempty"`   // registered project that owns the Missions
	Worktree      string `json:"worktree,omitempty"`       // registered workbench project name when Project is a lane; "" on the base
	BaseBasis     string `json:"base_basis,omitempty"`     // git | name | self | unregistered
	ParentRunID   string `json:"parent_run_id,omitempty"`  // COMMANDEM_RUN_ID seen by the process that created this run
	BinaryVersion string `json:"binary_version,omitempty"` // resolveVersion() of the creating binary
	BinaryCommit  string `json:"binary_commit,omitempty"`  // full vcs.revision of the creating binary, "" if not embedded
	StartCommit   string `json:"start_commit,omitempty"`   // the commit the run's tree started from (worktree base when isolated)
	// RefChanges is ADVISORY: refs outside the run's own branch that changed
	// during the run window (the owner or another lane may have moved them).
	RefChanges []worktree.RefChange `json:"ref_changes,omitempty"`
	// Privacy is the launch's privacy decision, stamped ONCE when the run is
	// first stored and never rewritten: standard, incognito, strict. Absent
	// (a legacy run, or one an older binary rewrote) reads as "unknown", and a
	// journal must refuse to write about a run that is not "standard".
	Privacy string `json:"privacy,omitempty"`
	// WorktreeTip is the commit Commandem recorded when it captured the run's
	// worktree branch. A later Resume compares it, so a branch moved in between
	// (even across a process restart) is refused.
	WorktreeTip string `json:"worktree_tip,omitempty"`
	// NotCaptured lists nested repositories the run created that the capture
	// deliberately did not import (their content stays in the kept worktree).
	NotCaptured []string `json:"not_captured,omitempty"`
	// ReviewCaveats lists paths the run marked assume-unchanged or skip-worktree
	// that the owner's own index did not have: the captured tree may differ from
	// the files on disk there. A review note, not a failure.
	ReviewCaveats []string `json:"review_caveats,omitempty"`
	// UnconfinedCapture is true when the run was created while the owner's
	// COMMANDEM_UNCONFINED_CAPTURE opt-in was in force on a platform with no
	// kernel sandbox: its capture runs as the owner on an untrusted tree.
	UnconfinedCapture bool `json:"unconfined_capture,omitempty"`
	// WorktreeAnchor is the owner's repository (common dir, device, inode) the
	// run's worktree was created against. A resume verifies it, so the anchor
	// lives in the run record rather than only in process memory.
	WorktreeAnchor *WorktreeAnchor `json:"worktree_anchor,omitempty"`
}

// WorktreeAnchor identifies a repository by path, device and inode.
type WorktreeAnchor struct {
	CommonDir string `json:"common_dir"`
	Dev       uint64 `json:"dev"`
	Ino       uint64 `json:"ino"`
}

// sandboxAvailable is a seam for tests.
var sandboxAvailable = sandbox.Available

// RunIDEnv names the variable a child process inherits so a run it creates can
// record parent_run_id. It is attribution, not authority: an agent can unset it.
const RunIDEnv = "COMMANDEM_RUN_ID"

// PrivacyEnv carries the launch privacy to a child commandem so a run it
// creates records it (links.go launchPrivacy reads it).
const PrivacyEnv = "COMMANDEM_PRIVACY_MODE"

// missionIDFromRef extracts the bare Mission id from "<project>@m-xxxxxxxx".
func missionIDFromRef(ref string) string {
	if _, id, ok := strings.Cut(strings.TrimSpace(ref), "@"); ok && strings.HasPrefix(id, "m-") {
		return id
	}
	return ""
}

// prepareRunLinks fills what needs git or the registry, before the store lock:
// the base project, the lane, and the starting commit. Skipped for terminal
// phases so `kill` never waits on git, and for fleet-node runs.
func prepareRunLinks(r *AgentRun) {
	if r.MissionID == "" {
		r.MissionID = missionIDFromRef(r.MissionRef)
	}
	if r.BaseProject != "" || r.Node != "" || isTerminalPhase(r.Phase) {
		return
	}
	b := resolveBaseFor(r.Project)
	r.BaseProject, r.Worktree, r.BaseBasis = b.Project, b.Worktree, b.Basis
	if r.StartCommit == "" {
		r.StartCommit = b.HeadCommit
	}
}

// stampNewRun runs inside the store lock and touches only memory: the binary
// stamp and the parent run id, once, when the run is first stored.
func stampNewRun(cur, r *AgentRun) {
	if cur != nil {
		mergeStampedLinks(cur, r)
		return
	}
	v, c := BuildStamp()
	if r.BinaryVersion == "" {
		r.BinaryVersion = v
	}
	if r.BinaryCommit == "" {
		r.BinaryCommit = c
	}
	if r.Privacy == "" {
		r.Privacy = launchPrivacy() // once, at creation
	}
	if !r.UnconfinedCapture && os.Getenv("COMMANDEM_UNCONFINED_CAPTURE") == "1" && os.Getenv("COMMANDEM_AGENT_RUN") == "" && !sandboxAvailable() {
		r.UnconfinedCapture = true
	}
	if p := strings.TrimSpace(os.Getenv(RunIDEnv)); p != "" && p != r.RunID && r.ParentRunID == "" {
		r.ParentRunID = p
	}
}

// (Receipt itself carries StartCommit, added on main; it is filled from the run here.)
// ReceiptLinks is embedded in Receipt (its fields flatten into the same JSON
// object). Key is receipt_id, not id: the Swift ReceiptJSON has a computed id.
type ReceiptLinks struct {
	ReceiptID     string   `json:"receipt_id,omitempty"` // "rc-<unix>-<12 hex>", minted in AppendReceipt
	RunOrphan     bool     `json:"run_orphan,omitempty"` // AppendReceipt had to mint RunID: no run record exists
	MissionID     string   `json:"mission_id,omitempty"`
	MissionBasis  string   `json:"mission_basis,omitempty"` // flag | none | inherited | planned
	BaseProject   string   `json:"base_project,omitempty"`
	Worktree      string   `json:"worktree,omitempty"`
	ParentRunID   string   `json:"parent_run_id,omitempty"`
	BinaryVersion string   `json:"binary_version,omitempty"` // the binary that WROTE the receipt
	BinaryCommit  string   `json:"binary_commit,omitempty"`
	Privacy       string   `json:"privacy,omitempty"` // copied from the run (or the launch decision for an orphan)
	NotCaptured   []string `json:"not_captured,omitempty"`
}

// Closed set of privacy values on the wire (contract/vocab.json run_privacy).
const (
	PrivacyStandard  = "standard"
	PrivacyIncognito = "incognito"
	PrivacyStrict    = "strict"
	PrivacyUnknown   = "unknown"
)

// launchPrivacy is the privacy decision of THIS launch, read from the same
// environment the privacy gate and the chat verb use. An unrecognised value is
// "unknown", never silently "standard".
func launchPrivacy() string {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("COMMANDEM_PRIVACY_MODE")))
	switch mode {
	case "", PrivacyStandard:
		if os.Getenv("COMMANDEM_CHAT_INCOGNITO") == "1" {
			return PrivacyIncognito
		}
		return PrivacyStandard
	case PrivacyIncognito, PrivacyStrict:
		return mode
	}
	return PrivacyUnknown
}

// RunPrivacy returns the recorded privacy of a run and whether the run was
// found. A missing run, or a legacy run with no recorded value, is "unknown".
func RunPrivacy(runID string) (string, bool) {
	st, err := LoadStoreReadOnly()
	if err == nil && st != nil {
		if r := st.GetRun(runID); r != nil {
			if r.Privacy == "" {
				return PrivacyUnknown, true
			}
			return r.Privacy, true
		}
	}
	if archived, err := RecentArchivedRuns(0); err == nil {
		for _, r := range archived {
			if r != nil && r.RunID == runID {
				if r.Privacy == "" {
					return PrivacyUnknown, true
				}
				return r.Privacy, true
			}
		}
	}
	return PrivacyUnknown, false
}

var (
	stampMu      sync.RWMutex
	stampVersion string
	stampCommit  string
)

// SetBuildStamp records the running binary's version and full VCS revision
// (cmd/commandem's buildstamp.go calls it from init). A go test binary has
// neither, so its receipts read version "dev" and no commit.
func SetBuildStamp(version, commit string) {
	stampMu.Lock()
	defer stampMu.Unlock()
	stampVersion, stampCommit = version, commit
}

// BuildStamp returns the stamp, defaulting the version to "dev".
func BuildStamp() (version, commit string) {
	stampMu.RLock()
	defer stampMu.RUnlock()
	version = stampVersion
	if version == "" {
		version = "dev"
	}
	return version, stampCommit
}

func newReceiptID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("rc-%d-%s", time.Now().Unix(), hex.EncodeToString(b[:]))
}

// stampReceipt fills the link fields of a receipt that is about to be written.
// It never overwrites a value the caller set and never refuses: most callers
// discard AppendReceipt's error, so refusing would lose the audit row.
func stampReceipt(r *Receipt) {
	if r.ReceiptID == "" {
		r.ReceiptID = newReceiptID()
	}
	v, c := BuildStamp()
	if r.BinaryVersion == "" {
		r.BinaryVersion = v
	}
	if r.BinaryCommit == "" {
		r.BinaryCommit = c
	}
	if r.RunID == "" {
		r.RunID, r.RunOrphan = NewRunID(), true
		log.Warnf("receipt %s for %s has no run record; minted run id %s and marked it orphan", r.ReceiptID, r.Project, r.RunID)
	} else if run := loadRunForReceipt(r.RunID); run != nil {
		// Fill any EMPTY link field from the run; never overwrite a caller value.
		fill := func(dst *string, src string) {
			if *dst == "" {
				*dst = src
			}
		}
		fill(&r.MissionID, run.MissionID)
		fill(&r.MissionBasis, run.MissionBasis)
		fill(&r.BaseProject, run.BaseProject)
		fill(&r.Worktree, run.Worktree)
		fill(&r.ParentRunID, run.ParentRunID)
		fill(&r.StartCommit, run.StartCommit)
		if len(r.NotCaptured) == 0 {
			r.NotCaptured = run.NotCaptured
		}
		if run.Privacy != "" {
			fill(&r.Privacy, run.Privacy)
		} else {
			fill(&r.Privacy, PrivacyUnknown) // a legacy run: say so, do not invent
		}
	}
	if r.Privacy == "" {
		if orphan := r.RunOrphan; orphan {
			r.Privacy = launchPrivacy() // no run exists: this launch's own decision
		} else {
			r.Privacy = PrivacyUnknown // a run id was supplied but its record could not be read
		}
	}
	if r.MissionID == "" {
		r.MissionID = missionIDFromRef(r.MissionRef)
	}
	if r.BaseProject == "" && r.Project != "" {
		b := resolveBaseFor(r.Project)
		r.BaseProject = b.Project
		if r.Worktree == "" {
			r.Worktree = b.Worktree
		}
	}
}

func loadRunForReceipt(runID string) *AgentRun {
	st, err := LoadStoreReadOnly()
	if err != nil || st == nil {
		return nil
	}
	return st.GetRun(runID)
}

// resolveBaseFor uses git unless this is the private demo, which forbids any
// external process (its sentinel git fails the run); there the registry and the
// name rule decide.
func resolveBaseFor(project string) workbench.Base {
	if os.Getenv("COMMANDEM_PRIVATE_DEMO") == "1" {
		return workbench.ResolveBaseNoGit(project)
	}
	return workbench.ResolveBase(project)
}

// mergeStampedLinks enforces "stamped once" when a caller puts a FRESH struct
// for an existing run: every link field the stored record already holds wins
// (a stamped value is never overwritten and a dropped one is restored), and an
// empty stored value is never invented. start_commit is the one exception: a
// later writer may set it (the worktree base is only known after enqueue), so
// the caller's non-empty value wins and the stored one fills an empty one.
func mergeStampedLinks(cur, r *AgentRun) {
	keep := func(dst *string, stored string) {
		if stored != "" {
			*dst = stored
		}
	}
	keep(&r.MissionID, cur.MissionID)
	keep(&r.MissionBasis, cur.MissionBasis)
	keep(&r.BaseProject, cur.BaseProject)
	keep(&r.Worktree, cur.Worktree)
	keep(&r.BaseBasis, cur.BaseBasis)
	keep(&r.ParentRunID, cur.ParentRunID)
	keep(&r.BinaryVersion, cur.BinaryVersion)
	keep(&r.BinaryCommit, cur.BinaryCommit)
	keep(&r.Privacy, cur.Privacy)
	if r.StartCommit == "" {
		r.StartCommit = cur.StartCommit
	}
	if r.WorktreeTip == "" {
		r.WorktreeTip = cur.WorktreeTip
	}
	if len(r.RefChanges) == 0 {
		r.RefChanges = cur.RefChanges
	}
	if len(r.NotCaptured) == 0 {
		r.NotCaptured = cur.NotCaptured
	}
	if len(r.ReviewCaveats) == 0 {
		r.ReviewCaveats = cur.ReviewCaveats
	}
	if cur.UnconfinedCapture {
		r.UnconfinedCapture = true
	}
	if r.WorktreeAnchor == nil {
		r.WorktreeAnchor = cur.WorktreeAnchor
	}
}

// LaunchPrivacy exposes this launch's privacy decision to verbs that stage runs.
func LaunchPrivacy() string { return launchPrivacy() }
