package agents

// Archived-failure summary: a small DERIVED cache of the failed/killed runs in
// runs_archive.jsonl, so the Inbox can count archived failures without
// scanning the whole archive in every fresh process.
//
// Trigger: "a failed run stays visible until the owner provably clears it"
// needs archived failures countable, and ArchivedReviewRuns scans the full
// JSONL on every call (every Inbox poll is a fresh process).
//
// It is a CACHE, never a source of truth:
//   - It is written by the same code path, under the same lock, that rewrites
//     the archive (archiveRunsLocked), from the lines that path already holds.
//   - Its header pins the archive's identity (present, size, mtime, inode) as
//     of the write. ArchivedFailureSummary stats the archive ONCE and returns
//     "unavailable" on any mismatch, so an older binary that rewrites the
//     archive without knowing this file is detected, never read as current.
//   - The read path opens ONLY the summary file. It never scans the archive.
//     Absence, corruption (quarantined to .corrupt) or mismatch reads
//     unavailable until the next archive append or RebuildArchivedFailureSummary.
//   - Rows carry no task text and no error bodies: the grouping key is the
//     shared runreview classifier's kind plus its sha256 signature digest.
//
// Bounded: at most maxFailureSummaryRows rows and maxFailureSummaryBytes bytes;
// over the cap the newest rows are kept and TruncatedBefore names the oldest
// kept ended_at so a reader can say coverage is partial.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// FailureSummarySchemaVersion is the summary file's schema. Writers refuse
	// to rewrite a file stamped newer; a reader treats a newer file unavailable.
	FailureSummarySchemaVersion = 1
	maxFailureSummaryRows       = 5000
	maxFailureSummaryBytes      = 2 << 20
)

func archivedFailuresPath() string { return support.Path("runs_archive_failures.json") }

// ArchivedFailure is one failed/killed archived run, minimal by design.
type ArchivedFailure struct {
	RunID       string    `json:"run_id"`
	Project     string    `json:"project"`
	BaseProject string    `json:"base_project,omitempty"`
	Phase       Phase     `json:"phase"`
	EndedAt     time.Time `json:"ended_at"`
	// FailureKind and Signature are the Inbox's grouping key (runreview
	// ClassifyRunFailure): a kind such as "run-failed" or "quota" and a sha256
	// digest. Never free text.
	FailureKind string `json:"failure_kind"`
	Signature   string `json:"signature"`
	// Privacy is the run's stamped privacy decision ("" = legacy/unknown). A
	// reader that must exclude private runs filters on it; "" is not "standard".
	Privacy string `json:"privacy,omitempty"`
	// Node is the Outpost/surface name when the archived record carries one;
	// "" is a local run. Remote runs are not normally persisted locally, but a
	// reader applying a local-only rule excludes any row with a Node.
	Node string `json:"node,omitempty"`
	// Kind is the run kind the Inbox uses for notification classification
	// (AgentRun.Kind), distinct from FailureKind.
	Kind string `json:"kind,omitempty"`
}

// CoverageState says how far the returned rows can be trusted.
type CoverageState string

const (
	CoverageAvailable   CoverageState = "available"
	CoverageUnavailable CoverageState = "unavailable"
	CoveragePartial     CoverageState = "partial"
)

// Coverage is the verdict on a summary read. The summary covers LOCALLY
// archived runs only (rows with a Node came from an archived record that named
// one; a reader's local-only rule must exclude them). Unavailable carries Reason and no
// rows; Partial carries Since (rows are complete from that ended_at on).
type Coverage struct {
	State  CoverageState
	Reason string
	Since  time.Time
	Count  int
}

type archiveIdentity struct {
	Present bool   `json:"present"`
	Size    int64  `json:"size"`
	MTimeNs int64  `json:"mtime_ns"`
	Inode   uint64 `json:"inode"`
}

func identityOf(fi os.FileInfo) archiveIdentity {
	return archiveIdentity{Present: true, Size: fi.Size(), MTimeNs: fi.ModTime().UnixNano(), Inode: fileInode(fi)}
}

type failureSummaryFile struct {
	SchemaVersion   int               `json:"schema_version"`
	BuiltAt         time.Time         `json:"built_at"`
	Archive         archiveIdentity   `json:"archive"`
	Count           int               `json:"count"`
	TruncatedBefore *time.Time        `json:"truncated_before,omitempty"`
	Rows            []ArchivedFailure `json:"rows"`
}

// failureRowsFromLines derives the summary rows from archive lines. Malformed
// lines are skipped (the archive writer quarantines them). Duplicate run ids
// collapse last-wins, matching ArchivedReviewRuns.
func failureRowsFromLines(lines [][]byte) []ArchivedFailure {
	byID := map[string]ArchivedFailure{}
	for _, line := range lines {
		var h struct {
			RunID       string    `json:"run_id"`
			Project     string    `json:"project"`
			BaseProject string    `json:"base_project"`
			Phase       Phase     `json:"phase"`
			Task        string    `json:"task"`
			Err         string    `json:"err"`
			Reason      string    `json:"reason"`
			QuotaWindow string    `json:"quota_window"`
			VerifyCmd   string    `json:"verify_cmd"`
			Agent       string    `json:"agent"`
			Account     string    `json:"account"`
			Privacy     string    `json:"privacy"`
			Node        string    `json:"node"`
			Kind        string    `json:"kind"`
			EndedAt     time.Time `json:"ended_at"`
		}
		if json.Unmarshal(line, &h) != nil || h.RunID == "" {
			continue
		}
		if h.Phase != Failed && h.Phase != Killed {
			delete(byID, h.RunID) // a later non-failure record supersedes
			continue
		}
		f, sig := runreview.ClassifyRunFailure(runreview.FailureFacts{
			Err: h.Err, Task: h.Task, VerifyCmd: h.VerifyCmd, Agent: h.Agent,
			Account: h.Account, Reason: h.Reason, QuotaWindow: h.QuotaWindow,
		})
		byID[h.RunID] = ArchivedFailure{
			RunID: h.RunID, Project: h.Project, BaseProject: h.BaseProject, Phase: h.Phase,
			EndedAt: h.EndedAt, FailureKind: f.Kind, Signature: sig, Privacy: h.Privacy,
			Node: h.Node, Kind: h.Kind,
		}
	}
	rows := make([]ArchivedFailure, 0, len(byID))
	for _, r := range byID {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].EndedAt.Equal(rows[j].EndedAt) {
			return rows[i].EndedAt.Before(rows[j].EndedAt)
		}
		return rows[i].RunID < rows[j].RunID
	})
	return rows
}

// writeFailureSummaryLocked writes the summary for lines, pinning the archive's
// CURRENT identity. The caller holds the archive lock and has just written (or
// confirmed) the archive. A failure here is never fatal to the archive.
func writeFailureSummaryLocked(lines [][]byte) error {
	dst := archivedFailuresPath()
	// Schema ceiling: never rewrite a summary a newer binary stamped.
	if b, err := os.ReadFile(dst); err == nil {
		var head struct {
			SchemaVersion int `json:"schema_version"`
		}
		if json.Unmarshal(b, &head) == nil && head.SchemaVersion > FailureSummarySchemaVersion {
			return fmt.Errorf("archived failure summary is schema %d, newer than this binary's %d; not rewriting", head.SchemaVersion, FailureSummarySchemaVersion)
		}
	}
	ident := archiveIdentity{}
	if fi, err := os.Lstat(archivedRunsPath()); err == nil {
		ident = identityOf(fi)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rows := failureRowsFromLines(lines)
	sum := failureSummaryFile{SchemaVersion: FailureSummarySchemaVersion, BuiltAt: time.Now().UTC(), Archive: ident}
	var data []byte
	for {
		if len(rows) > maxFailureSummaryRows {
			rows = rows[len(rows)-maxFailureSummaryRows:]
			t := rows[0].EndedAt
			sum.TruncatedBefore = &t
		}
		sum.Rows, sum.Count = rows, len(rows)
		if sum.Rows == nil {
			sum.Rows = []ArchivedFailure{}
		}
		var err error
		if data, err = json.Marshal(sum); err != nil {
			return err
		}
		if len(data) <= maxFailureSummaryBytes || len(rows) == 0 {
			break
		}
		// Over the byte cap: drop the oldest tenth (at least one) and retry.
		drop := len(rows)/10 + 1
		rows = rows[drop:]
		if len(rows) == 0 {
			// A cache cannot represent even this single header within its byte
			// bound. Preserve the archive and report unavailable; publishing
			// available/empty would conceal an archived failure.
			return fmt.Errorf("archived failure header exceeds %d-byte summary limit; cache unavailable", maxFailureSummaryBytes)
		}
		t := rows[0].EndedAt
		sum.TruncatedBefore = &t
	}
	return store.WriteAtomic(dst, data, 0600)
}

func unavailable(reason string) ([]ArchivedFailure, Coverage, error) {
	return nil, Coverage{State: CoverageUnavailable, Reason: reason}, nil
}

// ArchivedFailureSummary returns the archived failed/killed runs from the
// maintained summary. It opens ONLY the summary file and stats the archive
// once; it never reads or scans runs_archive.jsonl. Unavailable (absent,
// corrupt and quarantined, newer schema, or identity mismatch with the archive)
// returns no rows; the next archive append or RebuildArchivedFailureSummary
// restores it. The error is non-nil only for an unexpected I/O failure.
func ArchivedFailureSummary() ([]ArchivedFailure, Coverage, error) {
	archiveFI, aerr := os.Lstat(archivedRunsPath())
	archivePresent := aerr == nil
	if aerr != nil && !errors.Is(aerr, os.ErrNotExist) {
		return nil, Coverage{State: CoverageUnavailable, Reason: "archive stat failed"}, aerr
	}
	if archivePresent && !archiveFI.Mode().IsRegular() {
		return unavailable("archive is not a regular file")
	}
	path := archivedFailuresPath()
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if !archivePresent {
			// No archive and no summary: there is nothing archived to count.
			return nil, Coverage{State: CoverageAvailable}, nil
		}
		return unavailable("summary absent; rebuilt on the next archive append")
	}
	if err != nil {
		return nil, Coverage{State: CoverageUnavailable, Reason: "summary stat failed"}, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxFailureSummaryBytes+(64<<10) {
		return quarantineSummary(path, "summary is not a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, Coverage{State: CoverageUnavailable, Reason: "summary unreadable"}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFailureSummaryBytes+(64<<10)+1))
	f.Close()
	if err != nil {
		return nil, Coverage{State: CoverageUnavailable, Reason: "summary unreadable"}, err
	}
	var sum failureSummaryFile
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&sum); err != nil || sum.SchemaVersion < 1 || sum.Count != len(sum.Rows) {
		return quarantineSummary(path, "summary corrupt; quarantined")
	}
	if sum.SchemaVersion > FailureSummarySchemaVersion {
		return unavailable(fmt.Sprintf("summary schema %d is newer than this binary's %d", sum.SchemaVersion, FailureSummarySchemaVersion))
	}
	if !archivePresent {
		if sum.Archive.Present {
			return unavailable("archive is gone since the summary was built")
		}
	} else if !sum.Archive.Present || sum.Archive.Size != archiveFI.Size() ||
		sum.Archive.MTimeNs != archiveFI.ModTime().UnixNano() || sum.Archive.Inode != fileInode(archiveFI) {
		return unavailable("archive changed since the summary was built")
	}
	cov := Coverage{State: CoverageAvailable, Count: len(sum.Rows)}
	if sum.TruncatedBefore != nil {
		cov.State, cov.Since = CoveragePartial, *sum.TruncatedBefore
	}
	return sum.Rows, cov, nil
}

func quarantineSummary(path, reason string) ([]ArchivedFailure, Coverage, error) {
	if q, err := store.QuarantineCorrupt(path); err == nil {
		log.Warnf("agents: archived failure summary corrupt; quarantined to %s", q)
	}
	return unavailable(reason)
}

// RebuildArchivedFailureSummary rebuilds the summary from the archive under the
// archive lock. This is the maintenance path (and the repair after an older
// binary rewrote the archive); it reads the archive, bounded to the archive's
// own 128 MiB ceiling. It never rewrites the archive.
func RebuildArchivedFailureSummary() error {
	path := archivedRunsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	release, err := lockArchive(path)
	if err != nil {
		return err
	}
	defer release()
	var lines [][]byte
	if f, err := os.Open(path); err == nil {
		data, rerr := io.ReadAll(io.LimitReader(f, archiveCeiling+1))
		f.Close()
		if rerr != nil {
			return rerr
		}
		if len(data) > archiveCeiling {
			return fmt.Errorf("run archive exceeds 128 MiB; summary not rebuilt")
		}
		lines = store.SplitLines(data)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeFailureSummaryLocked(lines)
}
