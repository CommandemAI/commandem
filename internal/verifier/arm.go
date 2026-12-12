package verifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// attempt is the state shared by the two arms of one Verify call.
type attempt struct {
	// ctx is the caller's context bounded by the wall budget; caller is the
	// caller's own, kept to tell a cancelled caller from an expired budget.
	ctx    context.Context
	caller context.Context
	req    Request
	deps   Deps
	limit  int
	// env is the pinned environment both arms run in.
	env []string
	// notes are disclosures about how the check ran, copied into the record's
	// limitations.
	mu    sync.Mutex
	notes []string
}

func (a *attempt) note(s string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, n := range a.notes {
		if n == s {
			return
		}
	}
	a.notes = append(a.notes, s)
}

func (a *attempt) now() time.Time {
	if a.deps.Now != nil {
		return a.deps.Now().UTC()
	}
	return time.Now().UTC()
}

func (a *attempt) scratch(repo, label, commit string) (string, func() error, error) {
	if a.deps.Scratch != nil {
		return a.deps.Scratch(repo, label, commit)
	}
	return defaultScratch(repo, label, commit)
}

func (a *attempt) shell(ctx context.Context, dir, command string) ShellResult {
	if a.deps.Shell != nil {
		return a.deps.Shell(ctx, dir, command)
	}
	return shellRun(ctx, dir, command, a.limit, a.env, nil)
}

// armResult is everything one arm learned.
type armResult struct {
	facts     ArmFacts
	rec       ArmRecord
	protected []gatecontract.ProtectedInputFinding
	output    []byte
	redacted  bool
	hit       string
	prepared  prepared
}

func newArm(label ArmLabel, commit string) armResult {
	expected := "rejected"
	if label == ArmWork {
		expected = "passed"
	}
	return armResult{
		facts: ArmFacts{Label: label},
		rec:   ArmRecord{Label: string(label), Commit: commit, Expected: expected, Observed: "not_run"},
	}
}

func (r *armResult) fail(cause string) {
	r.facts.Infra = cause
	r.rec.Infra = cause
	r.rec.Observed = "infrastructure_error"
}

// notRun builds an arm entry for an arm that never started, with the reason.
func notRun(label ArmLabel, commit, cause string) armResult {
	r := newArm(label, commit)
	r.fail(cause)
	return r
}

// runArm checks out commit in a scratch directory, runs the check there, and
// verifies the check left the checkout as it found it. It never returns an
// error: every failure is a cause on the arm.
func (a *attempt) runArm(label ArmLabel, commit string, changed bool, prep prepFn) (res armResult) {
	res = newArm(label, commit)
	res.rec.StartedAt = a.now()
	defer func() { res.rec.FinishedAt = a.now() }()

	dir, discard, err := a.scratch(a.req.Subject.RepoDir, string(label), commit)
	if err != nil {
		res.fail("could not make a scratch checkout: " + err.Error())
		return res
	}
	defer func() {
		if discard != nil {
			_ = discard()
		}
	}()
	head0, _, err := checkoutState(dir)
	if err != nil {
		res.fail("could not inspect the scratch checkout: " + err.Error())
		return res
	}
	if head0 != commit {
		res.fail("scratch checkout is not at the pinned commit")
		return res
	}
	if prep != nil {
		p, err := prep(dir)
		if err != nil {
			res.fail(err.Error())
			return res
		}
		res.prepared = p
		res.rec.Overlaid = p.Overlaid
		changed = p.Changed
	}
	// The baseline is taken after the subject is applied, so a patch's own
	// edits are not mistaken for the check tampering with tracked files.
	_, tracked0, err := checkoutState(dir)
	if err != nil {
		res.fail("could not inspect the scratch checkout: " + err.Error())
		return res
	}
	res.facts.Ran = true
	res.rec.Ran = true

	armCtx, cancel := context.WithTimeout(a.ctx, a.req.Bounds.armTimeout())
	defer cancel()
	started := a.now()
	if a.req.Check.Contract != nil {
		a.runContract(armCtx, dir, changed, &res)
	} else {
		a.runCommand(armCtx, dir, &res)
	}
	res.rec.DurationMS = a.now().Sub(started).Milliseconds()

	head1, tracked1, err := checkoutState(dir)
	switch {
	case err != nil:
		res.facts.TrackedChanged = true
	default:
		res.facts.HeadMoved = head1 != commit
		res.facts.TrackedChanged = tracked1 != tracked0
	}
	// Output is redacted once, here, so every later consumer (the hash, the
	// excerpt, the evidence files) sees only the redacted bytes.
	res.rec.BehavioralReject = res.facts.BehavioralReject
	raw := string(res.output)
	clean := secrets.Apply(strings.ToValidUTF8(raw, "?"))
	res.redacted = clean != raw
	res.output = []byte(clean)
	sum := sha256.Sum256(res.output)
	res.rec.OutputSHA256 = hex.EncodeToString(sum[:])
	res.rec.Excerpt = excerpt(res.output)
	return res
}

// armTimedOut classifies why an arm's context ended and records the bound.
func (a *attempt) timeoutCause(armCtx context.Context) (cause, hit string, ended bool) {
	switch {
	case a.caller.Err() == context.Canceled:
		return "cancelled before the check finished", hitNone, true
	case a.caller.Err() == context.DeadlineExceeded:
		return "the caller's own deadline passed", hitWall, true
	case a.ctx.Err() == context.DeadlineExceeded:
		return fmt.Sprintf("the overall time budget of %s ran out", a.req.Bounds.wall()), hitWall, true
	case armCtx.Err() == context.DeadlineExceeded:
		return fmt.Sprintf("timed out after %s", a.req.Bounds.armTimeout()), hitArmTimeout, true
	}
	return "", hitNone, false
}

func (a *attempt) runCommand(armCtx context.Context, dir string, res *armResult) {
	command := a.req.Check.Command
	nonce := ""
	var extra []*os.File
	// An injected Shell (a test seam) cannot carry the nonce pipe, so it runs
	// the command as written.
	if !a.req.Check.NoPythonWrap && a.deps.Shell == nil {
		prep := pycheckPrepare(command, a.env, dir, a.req.Check.AllowScriptExit)
		if prep.Note != "" {
			a.note(prep.Note)
		}
		if prep.OK {
			defer prep.Cleanup()
			command, nonce = prep.Command, prep.Nonce
			r, w, err := os.Pipe()
			if err != nil {
				res.fail("could not make the wrapper's nonce pipe: " + err.Error())
				return
			}
			_, _ = w.WriteString(nonce)
			w.Close()
			defer r.Close()
			extra = []*os.File{r}
		}
	}
	var sr ShellResult
	if a.deps.Shell != nil {
		sr = a.deps.Shell(armCtx, dir, command)
	} else {
		sr = shellRun(armCtx, dir, command, a.limit, a.env, extra)
	}
	// The signal is looked for in the whole output; the cap below keeps the
	// head, which would cut a summary line printed at the end.
	missing := ""
	if nonce != "" {
		// The wrapper reports tampering and completion itself.
		done, tampered, incomplete := pycheckVerdict(sr.Output, nonce)
		switch {
		case tampered != "":
			res.facts.HarnessTampered = tampered
		case sr.ExitCode == 0 && !done:
			missing = "the Python check exited 0 but the wrapper never saw it finish"
			if incomplete != "" {
				missing += " (" + incomplete + ")"
			}
		}
	}
	if missing == "" && !sr.TimedOut && sr.StartErr == nil && !sr.Signaled && sr.ExitCode == 0 && res.facts.HarnessTampered == "" {
		// A wrapped check has the wrapper's own finish line, so the runner
		// summary rule (which "pytest -qq" and "-p no:terminal" never print)
		// is skipped; a declared marker still applies.
		cmd := a.req.Check.Command
		if nonce != "" {
			cmd = ""
		}
		missing = signalMissing(cmd, a.req.Check.CompletionSignal, sr.Output)
	}
	if len(sr.Output) > a.limit {
		sr.Output = sr.Output[:a.limit]
	}
	res.output = sr.Output
	code := sr.ExitCode
	res.rec.ExitCode = &code
	if cause, hit, ended := a.timeoutCause(armCtx); ended || sr.TimedOut {
		if cause == "" {
			cause, hit = fmt.Sprintf("timed out after %s", a.req.Bounds.armTimeout()), hitArmTimeout
		}
		res.hit = hit
		res.fail(cause)
		return
	}
	switch {
	case sr.StartErr != nil:
		res.fail("the check could not be started: " + sr.StartErr.Error())
	case sr.Signaled:
		res.fail("the check was killed by a signal")
	case InfraForExit(sr.ExitCode) != "":
		res.fail(InfraForExit(sr.ExitCode))
	case res.facts.HarnessTampered != "":
		res.facts.Status = gatecontract.ResultRejected
		res.rec.Observed = string(gatecontract.ResultRejected)
	case sr.ExitCode == 0 && missing != "":
		// Not a behavioural reject: nothing was shown to fail, so it can never
		// count as the base arm's red.
		res.facts.Status = gatecontract.ResultRejected
		res.facts.SignalMissing = missing
		res.rec.Observed = string(gatecontract.ResultRejected)
	case sr.ExitCode == 0:
		res.facts.Status = gatecontract.ResultPassed
		res.rec.Observed = string(gatecontract.ResultPassed)
	default:
		res.facts.Status = gatecontract.ResultRejected
		res.facts.BehavioralReject = true
		res.rec.Observed = string(gatecontract.ResultRejected)
	}
}

func (a *attempt) runContract(armCtx context.Context, dir string, changed bool, res *armResult) {
	contract := *a.req.Check.Contract
	runner := a.deps.GateRunner
	if runner == nil {
		runner = a.pinnedGateRunner()
	}
	var sawTimeout bool
	var startErr error
	wrapped := func(ctx context.Context, root string, check gatecontract.GateCheck, fixture, kind string) gatecontract.CommandExecution {
		ex := runner(ctx, root, check, fixture, kind)
		if ex.TimedOut {
			sawTimeout = true
		}
		if ex.StartError != nil && startErr == nil {
			startErr = ex.StartError
		}
		return ex
	}
	out := gatecontract.Evaluate(armCtx, contract, dir, "verify:"+string(res.facts.Label), changed, wrapped)
	res.facts.Status = out.Status
	res.rec.Observed = string(out.Status)
	res.rec.Claims = out.Claims
	res.rec.Gate = &out
	res.output = []byte(contractOutput(out))

	kinds := map[string]gatecontract.CheckKind{}
	for _, claim := range contract.Claims {
		for _, check := range claim.Checks {
			kinds[claim.ID+"/"+check.ID] = check.Kind
		}
	}
	infra := ""
	for _, claim := range out.Claims {
		for _, check := range claim.Checks {
			kind := kinds[claim.ClaimID+"/"+check.CheckID]
			if check.ExitCode != nil && infra == "" {
				switch c := *check.ExitCode; {
				case InfraForExit(c) != "":
					infra = InfraForExit(c)
				case c < 0 && (kind == gatecontract.CheckCommand || kind == gatecontract.CheckTest):
					infra = "the check was killed by a signal or could not be started"
				}
			}
			if check.Status == gatecontract.ResultInfrastructureError && infra == "" {
				infra = "a check could not run"
			}
			if check.Status == gatecontract.ResultRejected && (kind == gatecontract.CheckCommand || kind == gatecontract.CheckTest) {
				res.facts.BehavioralReject = true
			}
			if check.Status == gatecontract.ResultInconclusive && kind == gatecontract.CheckManualReview {
				res.facts.ManualRemaining++
			}
		}
	}
	// A rejected command inside an aggregation that still passed overall (any)
	// is not red for the arm, and a tampered arm earns no red at all.
	if st := res.facts.Status; st != gatecontract.ResultRejected && st != gatecontract.ResultInconclusive {
		res.facts.BehavioralReject = false
	}
	if startErr != nil && infra == "" {
		infra = "the check could not be started: " + startErr.Error()
	}
	if cause, hit, ended := a.timeoutCause(armCtx); ended || sawTimeout {
		if cause == "" {
			cause, hit = "a check timed out", hitArmTimeout
		}
		res.hit = hit
		infra = cause
	}
	for _, p := range out.ProtectedInputs {
		if p.Status == gatecontract.InputChanged || p.Status == gatecontract.InputMissing {
			res.protected = append(res.protected, p)
		}
	}
	if infra != "" {
		res.fail(infra)
	}
}

func contractOutput(r gatecontract.GateResult) string {
	var parts []string
	for _, claim := range r.Claims {
		for _, check := range claim.Checks {
			if check.Detail != "" {
				parts = append(parts, claim.ClaimID+"/"+check.CheckID+": "+check.Detail)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// excerpt is the redacted tail of an arm's output, bounded.
func excerpt(out []byte) string {
	if len(out) > excerptBytes {
		out = out[len(out)-excerptBytes:]
	}
	return secrets.Apply(strings.ToValidUTF8(string(out), "?"))
}

// pinnedGateRunner is gatecontract.RunControl with the pinned environment: the
// same bounded non-login shell and per-check timeout, but HOME, GOFLAGS and the
// Go env file are fixed instead of inherited.
func (a *attempt) pinnedGateRunner() gatecontract.CommandRunner {
	return func(parent context.Context, root string, check gatecontract.GateCheck, fixturePath, controlKind string) gatecontract.CommandExecution {
		started := time.Now()
		timeout := time.Duration(check.TimeoutSeconds) * time.Second
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		workingDir := root
		if check.WorkingDirectory != "" && check.WorkingDirectory != "." {
			workingDir = filepath.Join(root, filepath.FromSlash(check.WorkingDirectory))
		}
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", check.Command)
		cmd.Dir = workingDir
		cmd.Env = append(append([]string(nil), a.env...),
			"COMMANDEM_GATE_CONTROL="+controlKind, "COMMANDEM_GATE_FIXTURE="+fixturePath, "COMMANDEM_GATE_CHECK_ID="+check.ID)
		setProcessGroup(cmd)
		cmd.WaitDelay = 2 * time.Second
		out := &cappedBuffer{limit: a.limit}
		cmd.Stdout, cmd.Stderr = out, out
		err := cmd.Run()
		res := gatecontract.CommandExecution{Output: out.buf.Bytes(), Duration: time.Since(started)}
		if ctx.Err() == context.DeadlineExceeded {
			res.TimedOut, res.ExitCode = true, -1
			return res
		}
		if err == nil {
			return res
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
			return res
		}
		res.ExitCode, res.StartError = -1, err
		return res
	}
}
