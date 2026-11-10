package chatchecks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Summary counts recorded candidates, never all historic conversations. It
// does not poll chat transcripts or claim a prior pass covers later edits.
type Summary struct {
	Status     string `json:"status"`
	Reason     string `json:"reason"`
	Linked     int    `json:"linked"`
	Verified   int    `json:"verified"`
	Failed     int    `json:"failed"`
	Unverified int    `json:"unverified"`
}

func boundedRecord(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil, errors.New("chat check record is not a regular file within its 4 MiB read bound")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("chat check record identity changed while opening")
	}
	b, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(b) > 4<<20 {
		return nil, errors.New("chat check record exceeded its read bound")
	}
	return b, nil
}

// history orders by a durable reserved sequence, not a mutable clock/filename.
// A reserved sequence with no record is explicitly inconclusive. It may still
// be running or its record may be lost; an older pass never substitutes.
func (s Store) history(v Scope, budget *int) ([]Attempt, error) {
	names, err := filepath.Glob(filepath.Join(s.Root, v.ID, "checks", "*.json"))
	if err != nil {
		return nil, err
	}
	if v.CheckSequence < 0 || v.CheckSequence > 2048 || len(names) > v.CheckSequence {
		return nil, errors.New("chat check history has a missing or incomplete attempt; older verdicts cannot substitute")
	}
	ordered := make([]Attempt, v.CheckSequence)
	seen := map[int]bool{}
	for _, name := range names {
		b, err := boundedRecord(name)
		if err != nil {
			return nil, err
		}
		*budget -= len(b)
		if *budget < 0 {
			return nil, errors.New("chat check history exceeds its 32 MiB read bound; records preserved")
		}
		var a Attempt
		if json.Unmarshal(b, &a) != nil || a.Sequence < 1 || a.Sequence > v.CheckSequence || a.RecordUnavailable || seen[a.Sequence] || a.ScopeID != v.ID || a.SubjectKind != "chat" || a.Project != v.Project || a.Provider != v.Provider || a.Account != v.Account || a.Base != v.Base || a.GateRevision != v.GateRevision {
			return nil, errors.New("chat check history has invalid or duplicated subject/order evidence")
		}
		seen[a.Sequence] = true
		switch a.Status {
		case "verified":
			if v.SessionID == "" || v.FirstSuccessfulTurn == nil || a.SessionID != v.SessionID || len(a.Candidate) != 64 {
				return nil, errors.New("verified chat record lacks bound candidate/session evidence")
			}
		case "failed", "inconclusive", "unverified":
		default:
			return nil, errors.New("unknown chat check status")
		}
		ordered[a.Sequence-1] = a
	}
	for i := range ordered {
		if !seen[i+1] {
			ordered[i] = Attempt{Sequence: i + 1, ScopeID: v.ID, SubjectKind: "chat",
				Project: v.Project, Provider: v.Provider, Account: v.Account,
				SessionID: v.SessionID, MissionRef: v.MissionRef, Base: v.Base,
				GateRevision: v.GateRevision, Status: "inconclusive", RecordUnavailable: true,
				Reason: "Reserved check has no saved result; it may still be running or its record was lost. No older verdict substitutes."}
		}
	}
	return ordered, nil
}
func (s Store) Summary(project string, roots ...string) (out Summary, err error) {
	out = Summary{Status: "available", Reason: "Recorded isolated chat candidates only; unlinked/shared chats remain Unverified and are not counted. Later edits are not certified by an earlier check."}
	defer func() {
		if err != nil {
			out.Status = "unavailable"
			out.Reason = "Chat check history or project identity could not be completely established; counts are unavailable."
		}
	}()
	entries, err := os.ReadDir(s.Root)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if len(entries) > 512 {
		return out, errors.New("chat scope summary exceeds 512-scope read bound; history preserved")
	}
	expectedRoot := ""
	if len(roots) > 0 {
		expectedRoot, err = filepath.EvalSymlinks(roots[0])
		if err != nil {
			return out, err
		}
	}
	budget := 32 << 20
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, entry := range entries {
		if !safeID.MatchString(entry.Name()) || !entry.IsDir() {
			return out, errors.New("unrecognized chat scope entry; history preserved")
		}
		b, e := boundedRecord(filepath.Join(s.Root, entry.Name(), "scope.json"))
		if e != nil {
			return out, e
		}
		budget -= len(b)
		if budget < 0 {
			return out, errors.New("chat summary exceeds aggregate read bound")
		}
		var v Scope
		if json.Unmarshal(b, &v) != nil || v.ID != entry.Name() || v.SchemaVersion != 1 {
			return out, errors.New("chat scope metadata invalid")
		}
		if v.Project != project {
			continue
		}
		if expectedRoot != "" && v.Root != expectedRoot {
			return out, errors.New("chat checks belong to a different project registration")
		}
		out.Linked++
		records, e := s.history(v, &budget)
		if e != nil {
			return out, e
		}
		if len(records) == 0 {
			out.Unverified++
			continue
		}
		switch records[len(records)-1].Status {
		case "verified":
			current, captureErr := captureScope(ctx, v)
			if captureErr != nil || current.Digest != records[len(records)-1].Candidate {
				out.Unverified++
			} else {
				out.Verified++
			}
		case "failed":
			out.Failed++
		default:
			out.Unverified++
		}
	}
	return out, nil
}
