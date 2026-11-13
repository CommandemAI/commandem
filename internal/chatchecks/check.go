package chatchecks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/missiongrade"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/verifier"
	"github.com/CommandemAI/commandem/internal/verifyguard"
	"github.com/CommandemAI/commandem/internal/worktree"
)

type Attempt struct {
	RecordUnavailable bool   `json:"record_unavailable,omitempty"`
	Sequence          int    `json:"sequence"`
	Project           string `json:"project"`
	Provider          string `json:"provider"`
	Account           string `json:"account"`
	ID                string `json:"id"`
	ScopeID           string `json:"scope_id"`
	SubjectKind       string `json:"subject_kind"`
	SessionID         string `json:"session_id"`
	MissionRef        string `json:"mission_ref"`
	Base              string `json:"base"`
	Candidate         string `json:"candidate"`
	GateRevision      string `json:"gate_revision"`
	Status            string `json:"status"`
	Reason            string `json:"reason"`
	// The trust state of this attempt from the one rule (missiongrade.Trust),
	// additive since 2026-11-13. Status is a frozen value whose "unverified"
	// still covers a pass on a check nobody approved; under the owner rule
	// that pass is TrustState verified, TrustLabel "Verified by check". A
	// client shows TrustLabel and KnownBy as given.
	TrustState    string                      `json:"trust_state,omitempty"`
	TrustLabel    string                      `json:"trust_label,omitempty"`
	KnownBy       string                      `json:"known_by,omitempty"`
	CheckApproved bool                        `json:"check_approved,omitempty"`
	Files         []string                    `json:"files"`
	Preflight     *gatecontract.GatePreflight `json:"preflight,omitempty"`
	Baseline      *gatecontract.GateResult    `json:"baseline,omitempty"`
	Result        *gatecontract.GateResult    `json:"result,omitempty"`
	StartedAt     time.Time                   `json:"started_at"`
	FinishedAt    time.Time                   `json:"finished_at"`
}
type capturedFile struct {
	Name string
	Data []byte
	Mode os.FileMode
}
type capture struct {
	Head   string
	Patch  []byte
	Added  []capturedFile
	Files  []string
	Digest string
	Kinds  map[string]string
}

func captureScope(ctx context.Context, v Scope) (capture, error) {
	var c capture
	if _, err := git(ctx, v.Workspace, nil, "merge-base", "--is-ancestor", v.Base, "HEAD"); err != nil {
		return c, errors.New("chat branch no longer descends from its recorded base")
	}
	h, err := git(ctx, v.Workspace, nil, "rev-parse", "HEAD")
	if err != nil {
		return c, err
	}
	c.Head = strings.TrimSpace(string(h))
	c.Patch, err = git(ctx, v.Workspace, nil, "diff", "--binary", "--no-ext-diff", "--no-textconv", v.Base, "--")
	if err != nil {
		return c, err
	}
	if len(c.Patch) > 32<<20 {
		return c, errors.New("chat diff exceeds the 32 MiB capture bound")
	}
	tracked, err := git(ctx, v.Workspace, nil, "diff", "--name-status", "--no-renames", "-z", v.Base, "--")
	if err != nil {
		return c, err
	}
	c.Kinds = map[string]string{}
	parts := bytes.Split(bytes.TrimSuffix(tracked, []byte{0}), []byte{0})
	if len(tracked) > 0 {
		if len(parts)%2 != 0 {
			return c, errors.New("changed-path report is incomplete")
		}
		for i := 0; i < len(parts); i += 2 {
			kind := string(parts[i])
			if kind != "A" && kind != "M" && kind != "D" {
				return c, errors.New("unsupported chat path mutation")
			}
			c.Kinds[string(parts[i+1])] = kind
		}
	}
	unknown, err := git(ctx, v.Workspace, nil, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return c, err
	}
	for _, name := range bytes.Split(unknown, []byte{0}) {
		if len(name) == 0 {
			continue
		}
		c.Kinds[string(name)] = "A"
	}
	if len(c.Kinds) > 500 {
		return c, errors.New("chat changes exceed the 500-path capture bound")
	}
	var body bytes.Buffer
	body.WriteString(v.Base)
	body.WriteString(c.Head)
	body.Write(c.Patch)
	for name := range c.Kinds {
		c.Files = append(c.Files, name)
	}
	sort.Strings(c.Files)
	total := len(c.Patch)
	for _, name := range c.Files {
		path := filepath.Join(v.Workspace, name)
		rel, err := filepath.Rel(v.Workspace, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(name) {
			return c, errors.New("changed path leaves chat workspace")
		}
		if c.Kinds[name] == "D" {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return c, fmt.Errorf("chat path %q is unreadable or not a regular file", name)
		}
		canonical, err := filepath.EvalSymlinks(path)
		if err != nil {
			return c, err
		}
		canonicalRoot, err := filepath.EvalSymlinks(v.Workspace)
		if err != nil {
			return c, err
		}
		r, err := filepath.Rel(canonicalRoot, canonical)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return c, errors.New("chat path resolves outside its workspace")
		}
		if info.Size() > 32<<20 {
			return c, errors.New("changed file exceeds capture bound")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return c, err
		}
		total += len(b)
		if total > 32<<20 {
			return c, errors.New("chat changes exceed aggregate capture bound")
		}
		if _, err := git(ctx, v.Workspace, nil, "ls-files", "--error-unmatch", "--", name); err != nil {
			c.Added = append(c.Added, capturedFile{name, b, info.Mode().Perm()})
		}
		body.WriteString(name)
		body.WriteString(info.Mode().String())
		body.WriteString(digest(b))
	}
	c.Digest = digest(body.Bytes())
	return c, nil
}
func allowed(name string, patterns []string) bool {
	for _, p := range patterns {
		if p == "**" {
			return true
		}
		if strings.HasSuffix(p, "/**") && strings.HasPrefix(name, strings.TrimSuffix(p, "**")) {
			return true
		}
		if ok, err := filepath.Match(p, name); err == nil && ok {
			return true
		}
	}
	return false
}
func mutationGuard(v Scope, c capture, gate gatecontract.GateContract) error {
	var scan []verifyguard.File
	for _, name := range c.Files {
		patterns := gate.MutationPolicy.Change
		switch c.Kinds[name] {
		case "A":
			patterns = gate.MutationPolicy.Add
		case "D":
			patterns = gate.MutationPolicy.Delete
		}
		if !allowed(name, patterns) {
			return fmt.Errorf("Mission mutation policy does not allow %s of %q", c.Kinds[name], name)
		}
		if strings.HasSuffix(name, ".go") {
			var b []byte
			var err error
			if c.Kinds[name] != "D" {
				b, err = os.ReadFile(filepath.Join(v.Workspace, name))
				if err != nil {
					return err
				}
			}
			scan = append(scan, verifyguard.File{Path: name, Content: string(b), Changed: true, Added: c.Kinds[name] == "A", Deleted: c.Kinds[name] == "D"})
		}
	}
	if len(verifyguard.Severe(verifyguard.Scan(scan))) > 0 {
		return errors.New("Go verifier integrity guard requires review of the changed source or tests")
	}
	return nil
}
func redactResult(r *gatecontract.GateResult) {
	if r == nil {
		return
	}
	for i := range r.Claims {
		for j := range r.Claims[i].Checks {
			r.Claims[i].Checks[j].Detail, _ = secrets.Redact(r.Claims[i].Checks[j].Detail)
		}
	}
}

// Check records every admitted attempt, including refusal/inconclusive outcomes.
// A frozen checkout is evaluated; the live chat's index is never touched.
func (s Store) Check(ctx context.Context, id string, runner gatecontract.CommandRunner) (a Attempt, err error) {
	v, err := s.Load(id)
	if err != nil {
		return a, err
	}
	p, _ := s.path(id)
	// Serialize checks separately; successful chat turn binding uses only the
	// short scope metadata lock and must not wait for a running gate.
	finishCheck, err := store.Lock(filepath.Join(s.Root, id, "check-operation"))
	if err != nil {
		return a, err
	}
	defer finishCheck()
	release, err := store.Lock(p)
	if err != nil {
		return a, err
	}
	locked := true
	defer func() {
		if locked {
			release()
		}
	}()
	v, err = s.Load(id)
	if err != nil {
		return a, err
	}
	if v.CheckSequence >= 2048 {
		return a, errors.New("this chat reached the 2048-check read bound; history is preserved; review before creating a new epoch")
	}
	v.CheckSequence++
	if err := s.save(v); err != nil {
		return a, fmt.Errorf("cannot reserve durable chat-check order: %w", err)
	}
	release()
	locked = false
	a = Attempt{Sequence: v.CheckSequence, Project: v.Project, Provider: v.Provider, Account: v.Account, ID: nonce(), ScopeID: id, SubjectKind: "chat", SessionID: v.SessionID, MissionRef: v.MissionRef, Base: v.Base, GateRevision: v.GateRevision, Status: "inconclusive", Files: []string{}, StartedAt: time.Now().UTC()}
	defer func() {
		finishWrite, lockErr := store.Lock(p)
		if lockErr != nil {
			err = fmt.Errorf("cannot finalize chat-check evidence: %w", lockErr)
			a.Status = "inconclusive"
			return
		}
		defer finishWrite()
		if err != nil {
			a.Reason = "Chat check could not establish a bound verdict: " + err.Error()
		}
		a.Reason, _ = secrets.Redact(a.Reason)
		if a.Preflight != nil {
			for i := range a.Preflight.Checks {
				for _, control := range []*gatecontract.ControlEvidence{a.Preflight.Checks[i].Negative, a.Preflight.Checks[i].Positive} {
					if control != nil {
						control.OutputExcerpt, _ = secrets.Redact(control.OutputExcerpt)
					}
				}
			}
		}
		redactResult(a.Baseline)
		redactResult(a.Result)
		a.FinishedAt = time.Now().UTC()
		b, e := json.MarshalIndent(a, "", "  ")
		if e == nil && len(b) > 4<<20 {
			e = errors.New("chat check record exceeds its 4 MiB write bound")
		}
		if e == nil {
			e = store.WriteAtomic(filepath.Join(s.Root, id, "checks", fmt.Sprintf("%020d-%s.json", a.Sequence, a.ID)), append(b, '\n'), 0600)
		}
		if e != nil {
			err = fmt.Errorf("chat check evidence could not be saved: %w", e)
			a.Status = "inconclusive"
			a.Reason = "Check evidence could not be saved; no bound verdict is available."
		}
	}()
	if _, err := s.Route(ctx, id, v.Project, v.Provider, v.Account, v.SessionID, false); err != nil {
		return a, err
	}
	if v.SessionID == "" || v.FirstSuccessfulTurn == nil {
		return a, errors.New("no successful provider turn is bound to this isolated chat; it remains Unverified")
	}
	raw, err := os.ReadFile(filepath.Join(v.Workspace, v.GatePath))
	if err != nil || digest(raw) != v.GateSHA256 {
		return a, errors.New("Mission checker changed since this chat scope was created")
	}
	gate, err := gatecontract.DecodeContract(raw)
	if err != nil || gate.Revision != v.GateRevision || gate.Readiness(time.Now(), 24*time.Hour) != gatecontract.ReadinessPreflighted {
		return a, errors.New("frozen Mission gate is unavailable or stale")
	}
	captured, err := captureScope(ctx, v)
	if err != nil {
		return a, err
	}
	a.Candidate = captured.Digest
	a.Files = captured.Files
	if err := mutationGuard(v, captured, gate); err != nil {
		return a, err
	}
	// The candidate checkout exists only so the frozen gate's controls and
	// protected inputs can be preflighted against the real candidate. The
	// verdict itself comes from one verifier attempt over a patch subject.
	candidate, err := worktree.CreateAt(v.Root, "chat-candidate", a.ID, v.Base)
	if err != nil {
		return a, err
	}
	defer candidate.Discard()
	if len(captured.Patch) > 0 {
		if _, err := git(ctx, candidate.Dir, captured.Patch, "apply", "--binary", "-"); err != nil {
			return a, err
		}
	}
	added := make([]verifier.AddedFile, 0, len(captured.Added))
	for _, f := range captured.Added {
		p := filepath.Join(candidate.Dir, f.Name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			return a, err
		}
		if err := os.WriteFile(p, f.Data, f.Mode); err != nil {
			return a, err
		}
		added = append(added, verifier.AddedFile{Name: f.Name, Data: f.Data, Mode: f.Mode})
	}
	after, err := captureScope(ctx, v)
	if err != nil || after.Digest != captured.Digest {
		return a, errors.New("chat changed during candidate capture; no verdict is bound")
	}
	preflight := gatecontract.Preflight(ctx, gate, candidate.Dir, time.Now(), runner)
	a.Preflight = &preflight
	if preflight.Status != gatecontract.PreflightPassed {
		return a, errors.New("candidate controls or protected inputs no longer qualify the frozen gate")
	}
	gate.Preflight = &preflight
	check := verifier.Check{Contract: &gate, Binding: verifier.BindingMissionRef}
	if Acceptance != nil {
		check.Accepted = Acceptance(gate)
	}
	rec := verifier.Verify(ctx, verifier.Request{
		Project: v.Project, MissionRef: v.MissionRef, RunID: a.ID, Origin: "chat",
		Subject: verifier.Subject{RepoDir: v.Root, BaseCommit: v.Base, Patch: captured.Patch, Added: added},
		Check:   check,
		Bounds:  armBounds(gate),
	}, verifier.Deps{GateRunner: runner})
	for _, arm := range rec.Arms {
		switch arm.Label {
		case "base":
			a.Baseline = arm.Gate
		case "work":
			a.Result = arm.Gate
		}
	}
	// The chat itself must not have moved while the check ran: the verdict is
	// bound to the captured candidate or to nothing.
	afterLive, lerr := captureScope(ctx, v)
	if lerr != nil || afterLive.Digest != captured.Digest {
		return a, errors.New("chat or evaluated candidate changed during checking; retained result is not a bound verdict")
	}
	a.Status, a.Reason = chatStatus(rec)
	tr := chatTrust(rec, a)
	a.TrustState, a.TrustLabel, a.KnownBy, a.CheckApproved = string(tr.State), tr.Label, tr.KnownBy, tr.Approved
	return a, nil
}

// defaultChatArmTimeout is how long one arm of a chat check may take unless the
// contract's own per-check timeouts add up to more. Main had no overall bound,
// only each check's timeout_seconds; the verifier's 120 s default would read
// every slower gate as inconclusive (audit V3).
const defaultChatArmTimeout = 10 * time.Minute

// armBounds sizes one verifier attempt for a contract: each arm gets 10
// minutes, or the sum of the contract's own check timeouts (30 s for a check
// that declares none) plus a minute, whichever is larger. The wall budget
// covers both arms.
func armBounds(gate gatecontract.GateContract) verifier.Bounds {
	var sum time.Duration
	for _, claim := range gate.Claims {
		for _, check := range claim.Checks {
			t := time.Duration(check.TimeoutSeconds) * time.Second
			if t <= 0 {
				t = 30 * time.Second
			}
			sum += t
		}
	}
	arm := defaultChatArmTimeout
	if need := sum + time.Minute; need > arm {
		arm = need
	}
	return verifier.Bounds{ArmTimeout: arm, Wall: 2*arm + 2*time.Minute}
}

// Acceptance returns the acceptance recorded for exactly this gate revision,
// or nil. No acceptance store exists yet, so it is nil and no chat check can
// read "verified" in production; the hook exists so tests can exercise the
// accepted path (replaced when check acceptance ships).
var Acceptance func(gate gatecontract.GateContract) *verifier.Acceptance

// chatStatus maps a verifier outcome to the chat-check wording. Only an
// accepted check passing from a behavioural red is "verified".
func chatStatus(rec verifier.Record) (status, reason string) {
	switch rec.Outcome {
	case verifier.Verified:
		return "verified", "The isolated chat candidate passed its frozen Mission gate after a behavioral baseline rejection."
	case verifier.PassedUnapproved:
		return "unverified", "passed a check nobody approved"
	case verifier.Failed:
		return "failed", "The isolated candidate failed its frozen Mission check."
	case verifier.Tampered:
		return "failed", "The isolated candidate failed its frozen Mission check: " + rec.Reason
	case verifier.CouldNotRun, verifier.NeedsPerson:
		return "inconclusive", "The gate could not establish an outcome: " + rec.Reason
	}
	return "unverified", "No nonvacuous baseline rejection and changed candidate pair was established."
}

// chatTrust asks the one rule (missiongrade.Trust) what a chat check attempt
// shows. The verifier ran both arms, so its outcome and the base arm's
// behavioural rejection are the whole input.
//
// Trigger: branch audit 2026-11-13. chatStatus maps a base-red, work-green
// pass on an unapproved check to (owner request), which contradicted the owner
// rule ("Verified = fails on base, passes on work; approval optional").
func chatTrust(rec verifier.Record, a Attempt) missiongrade.TrustResult {
	f := missiongrade.Finding{
		Kind: missiongrade.FindingOutcomeGate, Check: a.GateRevision, Run: "chat check " + a.ID,
		Outcome: rec.Outcome, At: a.StartedAt, WorkRef: "the chat candidate",
	}
	if len(a.Base) >= 7 {
		f.BaseRef = a.Base[:7]
	}
	for _, arm := range rec.Arms {
		if arm.Label == "base" {
			f.BaseRejected = arm.BehavioralReject && arm.Observed == string(gatecontract.ResultRejected)
		}
	}
	return missiongrade.Trust(missiongrade.TrustInput{Findings: []missiongrade.Finding{f}, Attempted: true, AttemptRef: f.Run})
}

// CurrentTrustReading is a current binding read, separate from the retained
// attempt. It never rewrites the check record or its historical trust fields.
type CurrentTrustReading struct {
	TrustState    string `json:"trust_state"`
	TrustLabel    string `json:"trust_label"`
	KnownBy       string `json:"known_by"`
	CheckApproved bool   `json:"check_approved,omitempty"`
}

// untrustedCurrentReading lowers a contradictory record through the same
// Mission rule; retained attempt fields are never rewritten on a read.
func untrustedCurrentReading(a Attempt, reason string) *CurrentTrustReading {
	tr := missiongrade.Trust(missiongrade.TrustInput{Attempted: true,
		Findings: []missiongrade.Finding{{Kind: missiongrade.FindingOutcomeGate,
			Check: a.GateRevision, Run: "chat check " + a.ID, Untrusted: reason}}})
	return &CurrentTrustReading{TrustState: string(tr.State), TrustLabel: tr.Label,
		KnownBy: tr.KnownBy, CheckApproved: tr.Approved}
}

func currentReadingForRecordedAttempt(a Attempt) *CurrentTrustReading {
	if a.TrustState == "" {
		return nil
	} // legacy record with no additive reading
	known := false
	for _, state := range missiongrade.AllTrustStates() {
		if state == a.TrustState {
			known = true
			break
		}
	}
	state := missiongrade.TrustState(a.TrustState)
	if !known || a.KnownBy == "" {
		return untrustedCurrentReading(a, "Stored check trust is unknown or lacks its evidence explanation.")
	}
	if (state == missiongrade.TrustStateVerified && a.Status != "verified" && a.Status != "unverified") ||
		(a.Status == "verified" && state != missiongrade.TrustStateVerified) {
		return untrustedCurrentReading(a, "Stored check status contradicts its claimed trust; a failed or inconclusive attempt cannot certify the candidate.")
	}
	// A display label is not evidence. Regenerate it from the one rule's
	// current state and optional approval; never promote a raw stored label.
	approved := state == missiongrade.TrustStateVerified && a.CheckApproved
	return &CurrentTrustReading{TrustState: string(state), TrustLabel: missiongrade.TrustLabel(state, approved),
		KnownBy: a.KnownBy, CheckApproved: approved}
}

type Debrief struct {
	SubjectKind  string               `json:"subject_kind"`
	Scope        Scope                `json:"scope"`
	Status       string               `json:"status"`
	Latest       *Attempt             `json:"latest_check"`
	Trust        *CurrentTrustReading `json:"trust,omitempty"`
	Checks       int                  `json:"checks"`
	CostEvidence string               `json:"cost_evidence"`
	Limitations  []string             `json:"limitations"`
}

func (s Store) Debrief(ctx context.Context, id string) (Debrief, error) {
	v, err := s.Load(id)
	if err != nil {
		return Debrief{}, err
	}
	d := Debrief{SubjectKind: "chat", Scope: v, Status: "unverified", CostEvidence: "not_reported", Limitations: []string{"Isolated-workspace attribution is not proof of which same-user process wrote each byte.", "Same-user mutable local records are not cryptographically authenticated.", "No paid run or cost is invented. Existing shared/older chat work is not certified.", "Unicode Foundation argument transport and live provider/app restoration require separate qualification."}}
	budget := 32 << 20
	records, err := s.history(v, &budget)
	if err != nil {
		return d, err
	}
	d.Checks = len(records)
	if len(records) > 0 {
		last := records[len(records)-1]
		d.Latest = &last
	}
	if d.Latest != nil {
		a := d.Latest
		d.Status = a.Status
		d.Trust = currentReadingForRecordedAttempt(*a)
		// The frozen status also includes an unapproved discriminating pass.
		// Recheck every recorded verification claim, approved or not. A newer
		// failed/integrity reading remains decisive; no older pass substitutes.
		integrityRefused := d.Trust != nil && d.Trust.TrustState == string(missiongrade.TrustStateRecordUntrusted)
		if !integrityRefused && (a.Status == "verified" || a.TrustState == string(missiongrade.TrustStateVerified)) {
			bound := v.SessionID != "" && v.FirstSuccessfulTurn != nil && a.SessionID == v.SessionID && len(a.Candidate) == 64
			if bound {
				_, routeErr := s.Route(ctx, v.ID, v.Project, v.Provider, v.Account, v.SessionID, false)
				bound = routeErr == nil
			}
			if bound {
				current, captureErr := captureScope(ctx, v)
				bound = captureErr == nil && current.Digest == a.Candidate
			}
			if !bound {
				// Keep historical latest_check exactly as recorded. Only this
				// additive reading and the existing current status are lowered.
				if d.Status == "verified" {
					d.Status = "unverified"
				}
				reason := "Workspace or session binding changed or cannot be read since the retained check; current work is unchecked."
				d.Limitations = append(d.Limitations, reason)
				d.Trust = untrustedCurrentReading(*a, reason)
			}
		}
	}
	return d, nil
}
