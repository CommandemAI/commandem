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
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
)

// ReceiptLinks is embedded in Receipt (its fields flatten into the same JSON
// object). Key is receipt_id, not id: the Swift ReceiptJSON has a computed id.
type ReceiptLinks struct {
	ReceiptID     string `json:"receipt_id,omitempty"` // "rc-<unix>-<12 hex>", minted in AppendReceipt
	RunOrphan     bool   `json:"run_orphan,omitempty"` // AppendReceipt had to mint RunID: no run record exists
	MissionID     string `json:"mission_id,omitempty"`
	MissionBasis  string `json:"mission_basis,omitempty"` // flag | none | inherited | planned
	BaseProject   string `json:"base_project,omitempty"`
	Worktree      string `json:"worktree,omitempty"`
	ParentRunID   string `json:"parent_run_id,omitempty"`
	BinaryVersion string `json:"binary_version,omitempty"` // the binary that WROTE the receipt
	BinaryCommit  string `json:"binary_commit,omitempty"`
	StartCommit   string `json:"start_commit,omitempty"`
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
	}
}
