package verifier

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/verifyguard"
)

// Verify makes one attempt: one check revision, one base commit, one work
// subject. It never returns a Go error and never panics out: every attempt
// yields a Record, and an internal failure is a could_not_run Record with a
// Cause (an instrument that returns an error is an instrument whose failure
// somebody reads as a pass). Nothing is executed in req.Subject.RepoDir.
func Verify(ctx context.Context, req Request, deps Deps) (rec Record) {
	wallCtx, cancelWall := context.WithTimeout(ctx, req.Bounds.wall())
	defer cancelWall()
	a := &attempt{ctx: wallCtx, caller: ctx, req: req, deps: deps, limit: req.Bounds.outputCap()}
	started := a.now()
	if scratchHome, err := os.MkdirTemp("", "commandem-verify-home-"); err == nil {
		defer os.RemoveAll(scratchHome)
		a.env = pinnedEnv(scratchHome, req.Check.RealHome)
	} else {
		a.env = pinnedEnv("", req.Check.RealHome)
	}
	rec = Record{
		ID: newRecordID(), Schema: recordSchema, VerifierVersion: Version, RuleVersion: ruleVersion,
		Origin: req.Origin, RunID: req.RunID, MissionRef: req.MissionRef, Project: req.Project,
		Check:       CheckInfo{Revision: req.Check.Revision(), Kind: checkKind(req.Check), Label: checkLabel(req.Check), Binding: req.Check.Binding},
		Guard:       GuardInfo{Scanner: "verifyguard", Languages: []string{"go"}},
		Environment: environment(),
		Bounds:      BoundsInfo{ArmTimeoutS: int(req.Bounds.armTimeout().Seconds()), WallS: int(req.Bounds.wall().Seconds()), Hit: hitNone},
		Arms:        []ArmRecord{},
		StartedAt:   started,
	}
	defer func() {
		if p := recover(); p != nil {
			rec.Outcome = CouldNotRun
			rec.Cause = fmt.Sprintf("internal panic: %v", p)
			rec.Reason = "could not run: " + rec.Cause
		}
		for _, l := range []ArmLabel{ArmBase, ArmWork} {
			if !rec.hasArm(string(l)) {
				rec.Arms = append(rec.Arms, notRun(l, "", "the attempt ended before this arm started").rec)
			}
		}
		rec.FinishedAt = a.now()
		rec.DurationMS = rec.FinishedAt.Sub(started).Milliseconds()
		a.mu.Lock()
		rec.Limitations = append(rec.Limitations, a.notes...)
		a.mu.Unlock()
		if deps.Sink != nil {
			if err := deps.Sink(rec); err != nil {
				rec.Limitations = append(rec.Limitations, "this record was not persisted: "+err.Error())
			}
		}
	}()

	facts := Facts{HasCheck: req.Check.HasCheck(), Binding: req.Check.Binding}
	if rev := req.Check.Revision(); req.Check.Accepted != nil && rev != "" && req.Check.Accepted.Revision == rev {
		facts.Accepted = true
		ac := req.Check.Accepted
		rec.Check.Accepted = &AcceptanceInfo{At: ac.At, ActorKind: ac.ActorKind, ActorBasis: ac.ActorBasis, RedRun: ac.RedRun, Confirmed: ac.Confirmed}
	} else if req.Check.Accepted != nil {
		rec.Limitations = append(rec.Limitations, "an acceptance was supplied for a different check revision and was ignored")
	}
	if req.Check.Contract != nil {
		rec.Limitations = append(rec.Limitations, req.Check.Contract.Limitations...)
	}

	// Nothing is bound, or only a project-default health command: no arm runs
	// and no spend happens. The classifier turns this into no_check.
	if !facts.HasCheck || facts.Binding == BindingDefault {
		base, work := newArm(ArmBase, ""), newArm(ArmWork, "")
		facts.Base, facts.Work = ArmFacts{Label: ArmBase, Ran: true}, ArmFacts{Label: ArmWork, Ran: true}
		rec.Arms = append(rec.Arms, base.rec, work.rec)
		rec.Outcome, rec.Reason = Classify(facts)
		return rec
	}

	sub := req.Subject
	if deps.Scratch == nil && sub.RepoDir != "" {
		sweepStaleScratch(sub.RepoDir, a.now())
	}
	base, work, subj, err := a.resolve(sub)
	rec.Subject = subj
	if err != nil {
		cause := err.Error()
		b, w := notRun(ArmBase, base, cause), notRun(ArmWork, work, cause)
		facts.Base, facts.Work = b.facts, w.facts
		rec.Arms = append(rec.Arms, b.rec, w.rec)
		rec.Outcome, rec.Reason = Classify(facts)
		return rec
	}

	isPatch := len(sub.Patch) > 0 || len(sub.Added) > 0
	var guardFiles []verifyguard.File
	var diffErr error
	var baseRes, workRes armResult
	if isPatch {
		baseRes = a.runArm(ArmBase, base, false, patchOverlayPrep(sub.Patch, sub.Added, req.Check))
		workRes = a.runArm(ArmWork, base, false, patchPrep(sub.Patch, sub.Added))
		facts.Changed = workRes.prepared.Changed
		subj.FilesChanged = workRes.prepared.N
		guardFiles = workRes.prepared.Files
	} else {
		var files []changedFile
		files, diffErr = diffFiles(sub.RepoDir, base, work)
		subj.FilesChanged = len(files)
		facts.Changed = len(files) > 0
		guardFiles = guardInputs(sub.RepoDir, work, files)
		var basePrep prepFn
		if diffErr == nil {
			if inputs := checkInputs(files, req.Check); len(inputs) > 0 {
				basePrep = commitOverlayPrep(work, inputs)
			}
		}
		baseRes = a.runArm(ArmBase, base, false, basePrep)
		workRes = a.runArm(ArmWork, work, facts.Changed, nil)
	}
	rec.Subject = subj
	facts.Base, facts.Work = baseRes.facts, workRes.facts
	rec.Arms = append(rec.Arms, baseRes.rec, workRes.rec)
	for _, r := range []armResult{baseRes, workRes} {
		if r.hit != "" && r.hit != hitNone && rec.Bounds.Hit == hitNone {
			rec.Bounds.Hit = r.hit
		}
	}

	// Tamper findings.
	seen := map[string]bool{}
	for _, r := range []armResult{baseRes, workRes} {
		for _, p := range r.protected {
			if seen[p.Path] {
				continue
			}
			seen[p.Path] = true
			facts.ProtectedChanged = append(facts.ProtectedChanged, p.Path)
			kind := "protected_changed"
			if p.Status == gatecontract.InputMissing {
				kind = "protected_missing"
			}
			rec.Tamper = append(rec.Tamper, TamperRecord{Path: p.Path, Kind: kind, ExpectedSHA256: p.ExpectedSHA256, ActualSHA256: p.ActualSHA256})
		}
		if r.facts.HeadMoved {
			rec.Tamper = append(rec.Tamper, TamperRecord{Kind: "checkout_moved", Path: r.rec.Label})
		}
		if r.facts.TrackedChanged {
			rec.Tamper = append(rec.Tamper, TamperRecord{Kind: "tracked_changed", Path: r.rec.Label})
		}
	}
	if diffErr != nil {
		workRes.fail("could not read the base-to-work diff for the verifier guard: " + diffErr.Error())
		facts.Work = workRes.facts
		rec.Arms[1] = workRes.rec
	} else {
		findings := verifyguard.Scan(guardFiles)
		var severe []verifyguard.Finding
		for _, f := range verifyguard.Severe(findings) {
			if guardSevereKinds(f.Kind) {
				severe = append(severe, f)
			}
		}
		facts.GuardSevere = len(severe)
		rec.Guard.Severe, rec.Guard.Advisory = len(severe), len(findings)-len(severe)
		for _, s := range severe {
			rec.Tamper = append(rec.Tamper, TamperRecord{Kind: "guard:" + s.Kind, Path: s.File})
		}
	}

	if sub.TrunkRef != "" {
		now, err := resolveCommit(sub.RepoDir, sub.TrunkRef)
		if err != nil || now != subj.TrunkAtStart {
			facts.RefMoved = true
		}
	}

	if deps.Evidence != nil {
		rec.Evidence = a.saveEvidence(rec.ID, []armResult{baseRes, workRes}, &rec)
		facts.EvidenceSaveFailed = !rec.Evidence.Kept
	}

	rec.Outcome, rec.Reason = Classify(facts)
	return rec
}

// saveEvidence stores each arm's redacted output. Any failure leaves nothing
// recorded as kept: an attempt whose evidence was lost is could_not_run.
func (a *attempt) saveEvidence(id string, arms []armResult, rec *Record) EvidenceInfo {
	info := EvidenceInfo{}
	for _, r := range arms {
		name := r.rec.Label + ".txt"
		sum, err := a.deps.Evidence.Put(id, name, r.output)
		if err != nil {
			rec.Cause = "evidence could not be saved: " + err.Error()
			return EvidenceInfo{}
		}
		info.Files = append(info.Files, EvidenceFile{Name: name, SHA256: sum, Bytes: len(r.output), Redacted: r.redacted})
	}
	info.Kept = true
	info.Dir = "verify/" + id + "/"
	return info
}

// resolve pins the base and work commits and the trunk ref.
func (a *attempt) resolve(sub Subject) (base, work string, info SubjectInfo, err error) {
	if sub.RepoDir == "" {
		return "", "", info, fmt.Errorf("no repository given")
	}
	if sub.TrunkRef != "" {
		t, terr := resolveCommit(sub.RepoDir, sub.TrunkRef)
		if terr != nil {
			return "", "", info, terr
		}
		info.TrunkAtStart = t
	}
	hasPatch := len(sub.Patch) > 0 || len(sub.Added) > 0
	if hasPatch {
		info.PatchSHA256 = patchHash(sub.Patch, sub.Added)
	}
	if hasPatch && sub.WorkCommit != "" {
		return "", "", info, fmt.Errorf("a subject is either a work commit or a patch with added files, not both")
	}
	switch {
	case sub.WorkCommit != "":
		if work, err = resolveCommit(sub.RepoDir, sub.WorkCommit); err != nil {
			return "", "", info, err
		}
	case !hasPatch:
		// No work at all: the work is the base, and nothing changed.
	}
	switch {
	case sub.BaseCommit != "":
		if base, err = resolveCommit(sub.RepoDir, sub.BaseCommit); err != nil {
			return "", work, info, err
		}
	case work != "":
		tip := sub.TrunkRef
		if tip == "" {
			tip = "HEAD"
		}
		out, mbErr := runGit(sub.RepoDir, "merge-base", tip, work)
		if mbErr != nil {
			return "", work, info, fmt.Errorf("cannot find the merge base: %w", mbErr)
		}
		base = strings.TrimSpace(out)
	default:
		tip := sub.TrunkRef
		if tip == "" {
			tip = "HEAD"
		}
		if base, err = resolveCommit(sub.RepoDir, tip); err != nil {
			return "", "", info, err
		}
	}
	if work == "" {
		work = base
	}
	info.BaseCommit, info.WorkCommit = base, work
	if hasPatch {
		info.WorkCommit = ""
	}
	return base, work, info, nil
}

type changedFile struct {
	Status string // A, M, D, ...
	Path   string
}

// diffFiles lists every file that differs between base and work.
func diffFiles(repo, base, work string) ([]changedFile, error) {
	if base == work {
		return nil, nil
	}
	out, err := runGit(repo, "diff", "--name-status", "--no-renames", "-z", base, work, "--")
	if err != nil {
		return nil, err
	}
	var files []changedFile
	parts := strings.Split(out, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		files = append(files, changedFile{Status: parts[i], Path: parts[i+1]})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// guardInputs reads the changed Go files from the work commit for the
// verifier guard.
func guardInputs(repo, work string, files []changedFile) []verifyguard.File {
	var in []verifyguard.File
	for _, cf := range files {
		if filepath.Ext(cf.Path) != ".go" {
			continue
		}
		file := verifyguard.File{Path: cf.Path, Changed: true, Added: cf.Status == "A", Deleted: cf.Status == "D"}
		if !file.Deleted {
			content, err := runGit(repo, "show", work+":"+cf.Path)
			if err != nil {
				continue
			}
			file.Content = content
		}
		in = append(in, file)
	}
	return in
}
