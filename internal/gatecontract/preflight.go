package gatecontract

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
)

const maxPreflightOutput = 4096

type CommandExecution struct {
	ExitCode   int
	Output     []byte
	Duration   time.Duration
	TimedOut   bool
	StartError error
}

type CommandRunner func(context.Context, string, GateCheck, string, string) CommandExecution

// Preflight executes a contract's declared controls without running an agent.
// The fixture path and control kind are exposed through environment variables;
// the authored command remains the exact command later attached to the run.
func Preflight(ctx context.Context, contract GateContract, projectRoot string, now time.Time, runner CommandRunner) GatePreflight {
	return preflight(ctx, contract, projectRoot, now, runner, false)
}

// PreflightWithExecution is Preflight plus one run of each controlled check
// against the real checkout as the verifier will run it (no fixture, control
// kind "execution"). It is separate because that run executes the check's
// real command, which fixtures and planning paths must never do; the
// `gate preflight --execution` opt-in uses it.
func PreflightWithExecution(ctx context.Context, contract GateContract, projectRoot string, now time.Time, runner CommandRunner) GatePreflight {
	return preflight(ctx, contract, projectRoot, now, runner, true)
}

func preflight(ctx context.Context, contract GateContract, projectRoot string, now time.Time, runner CommandRunner, probe bool) GatePreflight {
	if runner == nil {
		runner = RunControl
	}
	revision, revisionErr := contract.ComputeRevision()
	checkSetHash, checkSetErr := contract.CheckSetHash()
	out := GatePreflight{
		SchemaVersion: SchemaVersion, ContractID: contract.ID, ContractRevision: revision,
		CheckSetHash: checkSetHash, Status: PreflightPassed, BaseRevision: contract.BaseRevision,
		StartedAt: now.UTC(), Checks: []PreflightCheck{}, ProtectedInputs: []ProtectedInputSnapshot{},
		Diagnostics: []PreflightDiagnostic{},
	}
	if !contract.Provenance.Reviewed {
		out.Status = PreflightFailed
		out.Diagnostics = append(out.Diagnostics, preflightDiagnostic("needs_review", "review the contract before preflight"))
		out.FinishedAt = out.StartedAt
		return out
	}
	if revisionErr != nil {
		out.Status = PreflightInfrastructureError
		out.Diagnostics = append(out.Diagnostics, preflightDiagnostic("schema", revisionErr.Error()))
	}
	if checkSetErr != nil {
		out.Status = PreflightInfrastructureError
		out.Diagnostics = append(out.Diagnostics, preflightDiagnostic("schema", checkSetErr.Error()))
	}

	for _, input := range contract.ProtectedInputs {
		snapshot, diagnostic, behavioralFailure := inspectProtectedInput(projectRoot, input)
		out.ProtectedInputs = append(out.ProtectedInputs, snapshot)
		if diagnostic != nil {
			out.Diagnostics = append(out.Diagnostics, *diagnostic)
			if behavioralFailure {
				if out.Status == PreflightPassed {
					out.Status = PreflightFailed
				}
			} else {
				out.Status = PreflightInfrastructureError
			}
		}
	}

	for _, claim := range contract.Claims {
		for _, check := range claim.Checks {
			hash, err := check.Hash()
			checkResult := PreflightCheck{ClaimID: claim.ID, CheckID: check.ID, CheckHash: hash}
			if err != nil {
				out.Status = PreflightInfrastructureError
				out.Diagnostics = append(out.Diagnostics, PreflightDiagnostic{
					ClaimID: claim.ID, CheckID: check.ID, Code: "hash", Message: err.Error(),
				})
				out.Checks = append(out.Checks, checkResult)
				continue
			}
			if check.NegativeControl != nil {
				evidence, diagnostic := runControl(ctx, projectRoot, check, "negative", *check.NegativeControl, runner)
				checkResult.Negative = &evidence
				out.applyControlDiagnostic(claim.ID, check.ID, evidence, diagnostic)
			}
			if check.PositiveControl != nil {
				evidence, diagnostic := runControl(ctx, projectRoot, check, "positive", *check.PositiveControl, runner)
				checkResult.Positive = &evidence
				out.applyControlDiagnostic(claim.ID, check.ID, evidence, diagnostic)
			}
			if probe && (check.Kind == CheckCommand || check.Kind == CheckTest) && (check.NegativeControl != nil || check.PositiveControl != nil) {
				checkResult.Execution = out.probeExecution(ctx, projectRoot, claim.ID, check, runner)
			}
			out.Checks = append(out.Checks, checkResult)
		}
	}
	out.FinishedAt = time.Now().UTC()
	if out.FinishedAt.Before(out.StartedAt) {
		out.FinishedAt = out.StartedAt
	}
	return out
}

func (p *GatePreflight) applyControlDiagnostic(claimID, checkID string, evidence ControlEvidence, diagnostic *PreflightDiagnostic) {
	if diagnostic != nil {
		diagnostic.ClaimID = claimID
		diagnostic.CheckID = checkID
		p.Diagnostics = append(p.Diagnostics, *diagnostic)
	}
	if evidence.Observed == ControlInfrastructureError {
		p.Status = PreflightInfrastructureError
	} else if evidence.Observed != evidence.Expected && p.Status == PreflightPassed {
		p.Status = PreflightFailed
	}
}

// probeExecution runs the check the way the verifier will: in the real
// checkout, with no fixture and the "execution" control kind. Fixtures can make
// a check look healthy while the live tree lacks a file it reads, so a run whose
// output says a path does not exist fails preflight. The exit code is recorded
// but not judged: the real checkout is allowed to be RED.
func (p *GatePreflight) probeExecution(ctx context.Context, root, claimID string, check GateCheck, runner CommandRunner) *ExecutionEvidence {
	if fixtureOnly(check.Command) {
		return &ExecutionEvidence{Skipped: "fixture-only check: its command reads COMMANDEM_GATE_FIXTURE without a branch for an empty one, so a real run has no input to read"}
	}
	execution := runner(ctx, root, check, "", "execution")
	sum := sha256.Sum256(execution.Output)
	evidence := &ExecutionEvidence{DurationMS: execution.Duration.Milliseconds(), OutputSHA256: hex.EncodeToString(sum[:]), OutputExcerpt: boundedOutput(execution.Output)}
	if execution.StartError != nil || execution.TimedOut {
		return evidence
	}
	evidence.ExitCode = &execution.ExitCode
	if bytes.Contains(execution.Output, []byte("No such file or directory")) {
		evidence.MissingInput = true
		if p.Status == PreflightPassed {
			p.Status = PreflightFailed
		}
		p.Diagnostics = append(p.Diagnostics, PreflightDiagnostic{ClaimID: claimID, CheckID: check.ID, Code: "execution-missing-input",
			Message: "the check, run against the real checkout with no fixture, read a path that does not exist; declare it as an input or fix the command: " + evidence.OutputExcerpt})
	}
	return evidence
}

var fixtureBranch = regexp.MustCompile(`-[nz]\s+"?\$\{?COMMANDEM_GATE_FIXTURE|COMMANDEM_GATE_FIXTURE:[-=?+]`)

// fixtureOnly reports a command that reads the fixture and never tests it for
// emptiness, i.e. it has no real-run path.
func fixtureOnly(command string) bool {
	return strings.Contains(command, "COMMANDEM_GATE_FIXTURE") && !fixtureBranch.MatchString(command)
}

func runControl(ctx context.Context, root string, check GateCheck, controlKind string, spec ControlSpec, runner CommandRunner) (ControlEvidence, *PreflightDiagnostic) {
	evidence := ControlEvidence{Fixture: spec.Fixture, FixtureSHA256: spec.FixtureSHA256, Expected: spec.Expected}
	fixturePath, err := projectPath(root, spec.Fixture)
	if err != nil {
		evidence.Observed = ControlInfrastructureError
		return evidence, &PreflightDiagnostic{Path: spec.Fixture, Code: "fixture-path", Message: err.Error()}
	}
	data, err := os.ReadFile(fixturePath)
	if err != nil {
		evidence.Observed = ControlInfrastructureError
		return evidence, &PreflightDiagnostic{Path: spec.Fixture, Code: "fixture-read", Message: err.Error()}
	}
	actual := sha256.Sum256(data)
	actualHex := hex.EncodeToString(actual[:])
	if actualHex != spec.FixtureSHA256 {
		evidence.Observed = ControlInfrastructureError
		return evidence, &PreflightDiagnostic{Path: spec.Fixture, Code: "fixture-drift", Message: fmt.Sprintf("fixture hash is %s, expected %s", actualHex, spec.FixtureSHA256)}
	}
	execution := runner(ctx, root, check, fixturePath, controlKind)
	evidence.DurationMS = execution.Duration.Milliseconds()
	evidence.ExitCode = &execution.ExitCode
	outputHash := sha256.Sum256(execution.Output)
	evidence.OutputSHA256 = hex.EncodeToString(outputHash[:])
	evidence.OutputExcerpt = boundedOutput(execution.Output)
	if execution.StartError != nil || execution.TimedOut {
		evidence.Observed = ControlInfrastructureError
		message := "check could not start"
		code := "command-start"
		if execution.TimedOut {
			message = fmt.Sprintf("check exceeded its %ds timeout", check.TimeoutSeconds)
			code = "timeout"
		} else if execution.StartError != nil {
			message = execution.StartError.Error()
		}
		return evidence, &PreflightDiagnostic{Code: code, Message: message}
	}
	wantExit := 0
	if check.Expected.ExitCode != nil {
		wantExit = *check.Expected.ExitCode
	}
	if execution.ExitCode == wantExit {
		evidence.Observed = ControlGreen
	} else {
		evidence.Observed = ControlRed
	}
	if evidence.Observed != evidence.Expected {
		return evidence, &PreflightDiagnostic{Code: "control-mismatch", Message: fmt.Sprintf("%s control observed %s, expected %s", controlKind, evidence.Observed, evidence.Expected)}
	}
	return evidence, nil
}

// preflightEnvironment permits only build/runtime paths and locale from the
// parent. Contract context is generated here, never inherited; credentials and
// shell startup variables cannot enter through the parent environment.
func preflightEnvironment(checkID, fixturePath, controlKind string) []string {
	env := make([]string, 0, 10)
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "LANG", "GOCACHE", "GOPATH"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return append(env,
		"COMMANDEM_GATE_CONTROL="+controlKind,
		"COMMANDEM_GATE_FIXTURE="+fixturePath,
		"COMMANDEM_GATE_CHECK_ID="+checkID,
	)
}

// RunControl is the default bounded, non-login shell runner with an allowlisted
// environment. It passes fixture paths and identifiers, never fixture contents.
func RunControl(parent context.Context, root string, check GateCheck, fixturePath, controlKind string) CommandExecution {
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
	cmd.Env = preflightEnvironment(check.ID, fixturePath, controlKind)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	result := CommandExecution{Output: output.Bytes(), Duration: time.Since(started)}
	if ctx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.ExitCode = -1
		return result
	}
	if err == nil {
		return result
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		return result
	}
	result.ExitCode = -1
	result.StartError = err
	return result
}

func inspectProtectedInput(root string, input ProtectedInput) (ProtectedInputSnapshot, *PreflightDiagnostic, bool) {
	snapshot := ProtectedInputSnapshot{Kind: input.Kind, Path: input.Path, Revision: input.Revision, ExpectedSHA256: input.SHA256}
	if input.Kind == ProtectedBaseRevision {
		cmd := safegit.Command(nil, root, "rev-parse", "HEAD")
		out, err := cmd.Output()
		if err != nil {
			snapshot.Status = InputMissing
			snapshot.Detail = "base revision unavailable"
			return snapshot, &PreflightDiagnostic{Code: "base-revision", Message: "could not read the project HEAD revision"}, false
		}
		snapshot.Revision = strings.TrimSpace(string(out))
		if input.Revision != "" && !strings.HasPrefix(snapshot.Revision, input.Revision) {
			snapshot.Status = InputChanged
			snapshot.Detail = fmt.Sprintf("HEAD is %s, expected %s", snapshot.Revision, input.Revision)
			return snapshot, &PreflightDiagnostic{Code: "base-drift", Message: snapshot.Detail}, true
		}
		snapshot.Status = InputUnchanged
		return snapshot, nil, false
	}
	path, err := projectPath(root, input.Path)
	if err != nil {
		snapshot.Status = InputMissing
		return snapshot, &PreflightDiagnostic{Path: input.Path, Code: "protected-path", Message: err.Error()}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		snapshot.Status = InputMissing
		snapshot.Detail = err.Error()
		return snapshot, &PreflightDiagnostic{Path: input.Path, Code: "protected-missing", Message: err.Error()}, false
	}
	sum := sha256.Sum256(data)
	snapshot.SHA256 = hex.EncodeToString(sum[:])
	if input.SHA256 != "" && snapshot.SHA256 != input.SHA256 {
		snapshot.Status = InputChanged
		snapshot.Detail = fmt.Sprintf("hash is %s, expected %s", snapshot.SHA256, input.SHA256)
		return snapshot, &PreflightDiagnostic{Path: input.Path, Code: "protected-drift", Message: snapshot.Detail}, true
	}
	snapshot.Status = InputUnchanged
	return snapshot, nil, false
}

func projectPath(root, relative string) (string, error) {
	if !validProjectPath(relative) {
		return "", fmt.Errorf("path must stay inside the project")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(rootAbs, filepath.FromSlash(relative))
	rel, err := filepath.Rel(rootAbs, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes the project")
	}
	return candidate, nil
}

func boundedOutput(output []byte) string {
	redacted := []byte(secrets.Apply(string(output)))
	if len(redacted) <= maxPreflightOutput {
		return string(redacted)
	}
	const marker = "\n… output truncated …\n"
	keep := maxPreflightOutput - len(marker)
	return string(redacted[:keep/2]) + marker + string(redacted[len(redacted)-(keep-keep/2):])
}

func preflightDiagnostic(code, message string) PreflightDiagnostic {
	return PreflightDiagnostic{Code: code, Message: message}
}
