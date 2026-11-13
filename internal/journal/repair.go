package journal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var ErrRepairUnsafe = errors.New("journal repair cannot establish the committed prefix; source left unchanged")
var ErrRepairStale = errors.New("journal repair plan is stale; source left unchanged")
var ErrRepairMayApplied = errors.New("journal repair stopped after a source change; inspect artifacts before another action")

type RepairAction struct {
	Source   string `json:"source"`
	Reason   string `json:"reason"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	SHA256   string `json:"sha256"`
	Artifact string `json:"artifact"`
	Manifest string `json:"manifest"`
	Applied  bool   `json:"applied"`
}
type RepairResult struct {
	DryRun         bool           `json:"dry_run"`
	Disabled       bool           `json:"disabled,omitempty"`
	Actions        []RepairAction `json:"actions"`
	Changed        bool           `json:"changed"`
	ManualRequired bool           `json:"manual_required,omitempty"`
}
type repairFileState struct {
	path   string
	info   os.FileInfo
	digest string
}
type repairPlannedAction struct {
	RepairAction
	file   repairFileState
	remove bool
}
type repairPlan struct {
	checkpoint CommitCheckpoint
	metadata   []repairFileState
	actions    []repairPlannedAction
	dirInfo    os.FileInfo
}

// Repair is an explicit administrative operation; ordinary readers never call
// it. The CLI adds confirmation. No birth/checkpoint is reset or rehashed here.
// A same-user process can rewrite source and metadata together; this is not a
// hostile-same-UID filesystem sandbox.
func (j *Journal) Repair(ctx context.Context, dryRun bool) (result RepairResult, retErr error) {
	result = RepairResult{DryRun: dryRun, Actions: []RepairAction{}}
	defer func() {
		if retErr != nil {
			j.reportRefusalFor("repair", retErr)
		}
	}()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return result, fmt.Errorf("journal repair requires an explicit owner CLI action")
	}
	if err := j.guards(); err != nil {
		return result, err
	}
	qdir := filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".quarantine")
	if err := j.fs().guard(qdir); err != nil {
		return result, err
	}
	_, present, err := j.birthStampOnly()
	if !present && err == nil {
		result.Disabled = true
		return result, nil
	}
	unlock, err := j.lockExisting(ctx)
	if err != nil {
		return result, err
	}
	defer unlock()
	plan, err := j.planRepairLocked(ctx)
	if err != nil {
		result.ManualRequired = true
		return result, err
	}
	for _, a := range plan.actions {
		result.Actions = append(result.Actions, a.RepairAction)
	}
	if dryRun || len(plan.actions) == 0 {
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := j.fs().mkdirAll(qdir, 0700); err != nil {
		return result, err
	}
	fi, err := os.Lstat(qdir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != 0700 {
		return result, ErrRepairUnsafe
	}
	// Preserve every planned byte range AND its deterministic manifest before
	// changing any source. Partial preservation never permits a source change.
	for _, a := range plan.actions {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if err := repairStateStillMatches(ctx, a.file); err != nil {
			return result, err
		}
		if err := j.preserveRepairRange(ctx, qdir, a); err != nil {
			return result, err
		}
	}
	// Lock cooperation plus exact identities/digests detect stale previews. These
	// checks cannot prevent a malicious process racing after the final check.
	if err := j.recheckRepairPlanLocked(ctx, plan); err != nil {
		return result, err
	}
	for i, a := range plan.actions {
		if err := ctx.Err(); err != nil {
			if result.Changed {
				return result, errors.Join(ErrRepairMayApplied, err)
			}
			return result, err
		}
		if err := repairStateStillMatches(ctx, a.file); err != nil {
			if result.Changed {
				return result, errors.Join(ErrRepairMayApplied, err)
			}
			return result, err
		}
		if a.remove {
			if err := os.Remove(a.file.path); err != nil {
				return result, repairApplyError(result.Changed, err)
			}
			result.Changed = true
			if err := syncRepairDir(j.Dir); err != nil {
				return result, errors.Join(ErrRepairMayApplied, err)
			}
		} else {
			f, err := j.fs().openFile(a.file.path, os.O_RDWR, 0600)
			if err != nil {
				return result, repairApplyError(result.Changed, err)
			}
			got, se := f.Stat()
			if se != nil || !os.SameFile(a.file.info, got) || got.Size() != a.file.info.Size() || !got.ModTime().Equal(a.file.info.ModTime()) {
				_ = f.Close()
				return result, repairApplyError(result.Changed, ErrRepairStale)
			}
			if err = f.Truncate(a.Start); err != nil {
				_ = f.Close()
				return result, repairApplyError(result.Changed, err)
			}
			result.Changed = true
			se = f.Sync()
			ce := f.Close()
			if se != nil || ce != nil {
				return result, errors.Join(ErrRepairMayApplied, ErrSyncMayPersist, se, ce)
			}
		}
		result.Actions[i].Applied = true
		raw, _ := json.Marshal(struct {
			V           int    `json:"v"`
			Source      string `json:"source"`
			Applied     bool   `json:"applied"`
			RangeSHA256 string `json:"range_sha256"`
		}{1, a.Source, true, a.SHA256})
		if err := j.publishRepairBytes(ctx, filepath.Join(qdir, a.Manifest+".result.json"), append(raw, '\n')); err != nil {
			return result, errors.Join(ErrRepairMayApplied, err)
		}
	}
	return result, nil
}
func repairApplyError(changed bool, err error) error {
	if changed {
		return errors.Join(ErrRepairMayApplied, err)
	}
	return err
}

func (j *Journal) planRepairLocked(ctx context.Context) (repairPlan, error) {
	return j.planRepairBirthLocked(ctx, false)
}
func (j *Journal) planRepairBirthLocked(ctx context.Context, allowMissingBirth bool) (repairPlan, error) {
	var plan repairPlan
	if err := ctx.Err(); err != nil {
		return plan, err
	}
	b, present, birthErr := j.birthStampOnly()
	c, err := j.readCheckpoint()
	if err != nil {
		return plan, errors.Join(ErrRepairUnsafe, err)
	}
	plan.checkpoint = c
	if c.Phase != phaseActive {
		return plan, fmt.Errorf("%w: known initialization belongs to explicit Enable resume, not repair truncation", ErrRepairUnsafe)
	}
	_, stampErr := os.Lstat(j.birthPath())
	missingStamp := errors.Is(stampErr, os.ErrNotExist)
	if allowMissingBirth && missingStamp {
		b = c.Birth
		present = true
		birthErr = nil
		h, line, he := readBirthHeader(filepath.Join(j.Dir, b.FirstSegment))
		sum := sha256.Sum256(line)
		if he != nil || h.ID != b.FirstHeaderID || !h.TS.Equal(b.EnabledAt) || hex.EncodeToString(sum[:]) != b.FirstHeaderSHA256 {
			return plan, ErrRepairUnsafe
		}
	} else if present && birthErr != nil {
		return plan, birthErr
	}

	dfi, de := os.Lstat(j.Dir)
	if de != nil || !dfi.IsDir() || dfi.Mode()&os.ModeSymlink != 0 || dfi.Mode().Perm() != 0700 {
		return plan, ErrRepairUnsafe
	}
	plan.dirInfo = dfi
	if c.Segment > j.clock().Format("2006-01")+".jsonl" {
		return plan, fmt.Errorf("%w: a committed future segment is never quarantined", ErrRepairUnsafe)
	}
	suffix, err := j.validateCheckpointLocked(c)
	if err != nil {
		return plan, errors.Join(ErrRepairUnsafe, err)
	}
	if present {
		if !(allowMissingBirth && missingStamp) {
			if _, _, err := j.Birth(); err != nil {
				return plan, err
			}
		}
	} else {
		return plan, fmt.Errorf("%w: missing birth stamp needs explicit RestoreBirth from active checkpoint", ErrRepairUnsafe)
	}

	for _, path := range []string{j.birthPath(), j.checkpointPath(), filepath.Join(j.Dir, "journal.lck")} {
		limit := int64(4096)
		if path == j.checkpointPath() {
			limit = maxCheckpointMetadataBytes
		}
		state, err := captureRepairFile(ctx, path, limit, true)
		if err != nil {
			return plan, err
		}
		plan.metadata = append(plan.metadata, state)
	}
	segs, err := j.segments()
	if err != nil {
		return plan, err
	}
	var prior *previousSeal
	committed := 0
	for _, s := range segs {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		if s.Name <= c.Segment {
			if committed == 0 && s.Name != b.FirstSegment {
				return plan, ErrRepairUnsafe
			}
			h, _, err := readBirthHeader(s.Path)
			if err != nil {
				return plan, ErrRepairUnsafe
			}
			var payload struct {
				Prev *previousSeal `json:"prev"`
			}
			if json.Unmarshal(h.Payload, &payload) != nil {
				return plan, ErrRepairUnsafe
			}
			if (prior == nil) != (payload.Prev == nil) || (prior != nil && *prior != *payload.Prev) {
				return plan, ErrRepairUnsafe
			}
			committed++
			committedState, err := captureRepairFile(ctx, s.Path, maxCheckpointSegmentBytes+MaxBatchBytes+2*MaxLine, false)
			if err != nil {
				return plan, err
			}
			plan.metadata = append(plan.metadata, committedState)
			sealState, err := captureRepairFile(ctx, sealPath(j.Dir, s.Month), 8<<10, true)
			if err != nil {
				return plan, err
			}
			plan.metadata = append(plan.metadata, sealState)
			if s.Name < c.Segment {
				seal, ok, err := j.validateExistingSeal(s)
				if err != nil || !ok {
					return plan, errors.Join(ErrRepairUnsafe, err)
				}
				prior = &previousSeal{Segment: seal.Segment, SHA256: seal.SHA256, Bytes: seal.Bytes}
			} else {
				if _, sealed, err := readSeal(j.Dir, s.Month); err != nil {
					return plan, err
				} else if sealed && suffix != 0 {
					return plan, ErrRepairUnsafe
				}
			}
			continue
		}
		state, err := captureRepairFile(ctx, s.Path, maxCheckpointSegmentBytes, false)
		if err != nil {
			return plan, err
		}
		reason := "unreferenced-segment"
		if s.Month > j.clock().Format("2006-01") {
			reason = "future-dated-orphan"
		}
		action, err := newRepairAction(ctx, state, 0, state.info.Size(), reason, true)
		if err != nil {
			return plan, err
		}
		plan.actions = append(plan.actions, action)
	}
	if committed == 0 {
		return plan, ErrRepairUnsafe
	}
	if suffix > 0 {
		state, err := captureRepairFile(ctx, filepath.Join(j.Dir, c.Segment), maxCheckpointSegmentBytes+MaxBatchBytes+2*MaxLine, false)
		if err != nil {
			return plan, err
		}
		if state.info.Mode().Perm() != 0600 {
			return plan, ErrRepairUnsafe
		}
		action, err := newRepairAction(ctx, state, c.Bytes, state.info.Size(), "unpublished-suffix", false)
		if err != nil {
			return plan, err
		}
		plan.actions = append(plan.actions, action)
	}
	entries, err := j.fs().readDir(j.Dir)
	if err != nil {
		return plan, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".seal.json") {
			continue
		}
		segment := strings.TrimSuffix(name, ".seal.json") + ".jsonl"
		if !validSegmentName(segment) || segment <= c.Segment {
			continue
		}
		state, err := captureRepairFile(ctx, filepath.Join(j.Dir, name), 8<<10, false)
		if err != nil {
			return plan, err
		}
		action, err := newRepairAction(ctx, state, 0, state.info.Size(), "unreferenced-seal", true)
		if err != nil {
			return plan, err
		}
		plan.actions = append(plan.actions, action)
	}
	sort.Slice(plan.actions, func(a, b int) bool { return plan.actions[a].Source < plan.actions[b].Source })
	return plan, nil
}
func newRepairAction(ctx context.Context, state repairFileState, start, end int64, reason string, remove bool) (repairPlannedAction, error) {
	digest, err := repairRangeDigest(ctx, state.path, start, end)
	if err != nil {
		return repairPlannedAction{}, err
	}
	stem := fmt.Sprintf("%s.%d-%d.%s", filepath.Base(state.path), start, end, digest[:16])
	return repairPlannedAction{RepairAction: RepairAction{Source: filepath.Base(state.path), Reason: reason, Start: start, End: end, SHA256: digest, Artifact: stem + ".bin", Manifest: stem + ".manifest.json"}, file: state, remove: remove}, nil
}
func captureRepairFile(ctx context.Context, path string, limit int64, missingAllowed bool) (repairFileState, error) {
	state := repairFileState{path: path}
	fi, err := os.Lstat(path)
	if missingAllowed && errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > limit {
		return state, ErrRepairUnsafe
	}
	state.info = fi
	state.digest, err = repairRangeDigest(ctx, path, 0, fi.Size())
	if err != nil {
		return state, err
	}
	return state, nil
}
func repairStateStillMatches(ctx context.Context, state repairFileState) error {
	fi, err := os.Lstat(state.path)
	if state.info == nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return ErrRepairStale
	}
	if err != nil || !fi.Mode().IsRegular() || !os.SameFile(state.info, fi) || fi.Size() != state.info.Size() || fi.Mode() != state.info.Mode() || !fi.ModTime().Equal(state.info.ModTime()) {
		return ErrRepairStale
	}
	digest, err := repairRangeDigest(ctx, state.path, 0, fi.Size())
	if err != nil {
		return err
	}
	if digest != state.digest {
		return ErrRepairStale
	}
	return nil
}
func repairRangeDigest(ctx context.Context, path string, start, end int64) (string, error) {
	if start < 0 || end < start {
		return "", ErrRepairUnsafe
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() < end {
		return "", ErrRepairUnsafe
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	got, err := f.Stat()
	if err != nil || !os.SameFile(fi, got) {
		return "", ErrRepairStale
	}
	h := sha256.New()
	buf := make([]byte, 64<<10)
	reader := io.NewSectionReader(f, start, end-start)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := reader.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			total += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if total != end-start {
		return "", ErrRepairStale
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (j *Journal) recheckRepairPlanLocked(ctx context.Context, plan repairPlan) error {
	for _, state := range plan.metadata {
		if err := repairStateStillMatches(ctx, state); err != nil {
			return err
		}
	}
	dfi, de := os.Lstat(j.Dir)
	if de != nil || !dfi.IsDir() || !os.SameFile(plan.dirInfo, dfi) || dfi.Mode().Perm() != 0700 {
		return ErrRepairStale
	}
	c, err := j.readCheckpoint()
	if err != nil {
		return ErrRepairStale
	}
	before, _ := json.Marshal(plan.checkpoint)
	after, _ := json.Marshal(c)
	if !bytes.Equal(before, after) {
		return ErrRepairStale
	}
	if _, err = j.validateCheckpointLocked(c); err != nil {
		return ErrRepairStale
	}
	for _, a := range plan.actions {
		if err := repairStateStillMatches(ctx, a.file); err != nil {
			return err
		}
	}
	return nil
}
func (j *Journal) preserveRepairRange(ctx context.Context, qdir string, a repairPlannedAction) error {
	f, err := os.Open(a.file.path)
	if err != nil {
		return err
	}
	defer f.Close()
	got, err := f.Stat()
	if err != nil || !os.SameFile(got, a.file.info) {
		return ErrRepairStale
	}
	if err := j.publishRepairReader(ctx, filepath.Join(qdir, a.Artifact), io.NewSectionReader(f, a.Start, a.End-a.Start), a.End-a.Start, a.SHA256); err != nil {
		return err
	}
	raw, err := json.Marshal(repairArtifactManifest{V: 1, Source: a.Source, Reason: a.Reason, Start: a.Start, End: a.End, SHA256: a.SHA256, Artifact: a.Artifact, State: "preserved-before-source-change"})
	if err != nil {
		return err
	}
	return j.publishRepairBytes(ctx, filepath.Join(qdir, a.Manifest), append(raw, '\n'))
}
func (j *Journal) publishRepairBytes(ctx context.Context, path string, raw []byte) error {
	sum := sha256.Sum256(raw)
	return j.publishRepairReader(ctx, path, bytes.NewReader(raw), int64(len(raw)), hex.EncodeToString(sum[:]))
}
func (j *Journal) publishRepairReader(ctx context.Context, path string, source io.Reader, size int64, digest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(path), ".repair-"+id)
	f, err := j.fs().openFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			_ = f.Close()
		}
		_ = os.Remove(tmp)
	}()
	h := sha256.New()
	buf := make([]byte, 64<<10)
	var copied int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, re := source.Read(buf)
		if n > 0 {
			wn, we := f.Write(buf[:n])
			if we != nil {
				return we
			}
			if wn != n {
				return io.ErrShortWrite
			}
			h.Write(buf[:n])
			copied += int64(n)
		}
		if re == io.EOF {
			break
		}
		if re != nil {
			return re
		}
	}
	if copied != size || hex.EncodeToString(h.Sum(nil)) != digest {
		return ErrRepairStale
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	closed = true
	if err = os.Link(tmp, path); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		fi, se := os.Lstat(path)
		if se != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 || fi.Size() != size {
			return ErrRepairUnsafe
		}
		existing, de := repairRangeDigest(ctx, path, 0, size)
		if de != nil || existing != digest {
			return ErrRepairUnsafe
		}
	}
	return syncRepairDir(filepath.Dir(path))
}
func syncRepairDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

type repairArtifactManifest struct {
	V        int    `json:"v"`
	Source   string `json:"source"`
	Reason   string `json:"reason"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	SHA256   string `json:"sha256"`
	Artifact string `json:"artifact"`
	State    string `json:"state"`
}

// RestoreBirth exclusively restores the ORIGINAL final stamp from an active,
// corroborated outside checkpoint. It never creates a new time/ID, fabricates a
// missing header, replaces an existing stamp, or enables an initializing tree.
func (j *Journal) RestoreBirth(ctx context.Context, dryRun bool) (result RepairResult, retErr error) {
	result = RepairResult{DryRun: dryRun, Actions: []RepairAction{}}
	defer func() {
		if retErr != nil {
			j.reportRefusalFor("repair", retErr)
		}
	}()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return result, fmt.Errorf("journal birth restoration requires an explicit owner CLI action")
	}
	if err := j.guards(); err != nil {
		return result, err
	}
	if err := j.fs().guard(j.birthPath()); err != nil {
		return result, err
	}
	qdir := filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".quarantine")
	if err := j.fs().guard(qdir); err != nil {
		return result, err
	}
	unlock, err := j.lockExisting(ctx)
	if err != nil {
		return result, err
	}
	defer unlock()
	// An existing unknown/newer/malformed stamp is never replaced. Even a valid
	// existing stamp is no-op only after its whole committed source validates.
	if _, err := os.Lstat(j.birthPath()); err == nil {
		if _, err := j.planRepairLocked(ctx); err != nil {
			result.ManualRequired = true
			return result, err
		}
		return result, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	plan, err := j.planRepairBirthLocked(ctx, true)
	if err != nil {
		result.ManualRequired = true
		return result, err
	}
	raw, err := json.Marshal(plan.checkpoint.Birth)
	if err != nil {
		return result, err
	}
	raw = append(raw, '\n')
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	stem := filepath.Base(j.birthPath()) + ".restore." + digest[:16]
	action := RepairAction{Source: filepath.Base(j.birthPath()), Reason: "restore-original-birth-from-active-checkpoint", Start: 0, End: int64(len(raw)), SHA256: digest, Artifact: stem + ".bin", Manifest: stem + ".manifest.json"}
	result.Actions = append(result.Actions, action)
	if dryRun {
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := j.fs().mkdirAll(qdir, 0700); err != nil {
		return result, err
	}
	qfi, err := os.Lstat(qdir)
	if err != nil || !qfi.IsDir() || qfi.Mode()&os.ModeSymlink != 0 || qfi.Mode().Perm() != 0700 {
		return result, ErrRepairUnsafe
	}
	// The artifact is the exact prospective stamp, not a fictitious copy of a
	// missing old file. The manifest names that distinction explicitly.
	if err := j.publishRepairBytes(ctx, filepath.Join(qdir, action.Artifact), raw); err != nil {
		return result, err
	}
	manifest, _ := json.Marshal(repairArtifactManifest{V: 1, Source: action.Source, Reason: action.Reason, Start: 0, End: action.End, SHA256: action.SHA256, Artifact: action.Artifact, State: "exact-checkpoint-template-before-exclusive-restore"})
	if err := j.publishRepairBytes(ctx, filepath.Join(qdir, action.Manifest), append(manifest, '\n')); err != nil {
		return result, err
	}
	if err := j.recheckRepairPlanLocked(ctx, plan); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := publishBirth(j.birthPath(), raw); err != nil {
		if _, se := os.Lstat(j.birthPath()); se == nil {
			return result, errors.Join(ErrRepairMayApplied, err)
		}
		return result, err
	}
	result.Changed = true
	result.Actions[0].Applied = true
	done, _ := json.Marshal(struct {
		V       int    `json:"v"`
		Source  string `json:"source"`
		Applied bool   `json:"applied"`
		SHA256  string `json:"sha256"`
	}{1, action.Source, true, action.SHA256})
	if err := j.publishRepairBytes(ctx, filepath.Join(qdir, action.Manifest+".result.json"), append(done, '\n')); err != nil {
		return result, errors.Join(ErrRepairMayApplied, err)
	}
	return result, nil
}
