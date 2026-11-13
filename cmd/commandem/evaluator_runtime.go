package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/evaluator"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/strutil"
)

// resolveEvaluatorLLM is injectable so the Profile/model/effort handoff is
// proven without spending a provider turn.
var resolveEvaluatorLLM = llm.ResolveConfigured

func prepareIndependentEvaluator(cfg registry.ProjectConfig, seat roleRow) (evaluator.Querier, evaluator.Identity, error) {
	opts := llm.QueryOptions{
		Model: seat.Model, Effort: seat.Effort, Account: seat.Account,
		Project: cfg.Name, WorkingDir: cfg.WorkingDir,
	}
	provider, err := resolveEvaluatorLLM(seat.Agent, opts)
	if err != nil {
		return nil, evaluator.Identity{}, fmt.Errorf("resolve evaluator: %w", err)
	}
	if !provider.Available() {
		return nil, evaluator.Identity{}, fmt.Errorf("evaluator provider %s is unavailable", seat.Agent)
	}
	identity := evaluator.Identity{
		Provider: seat.Agent, Account: seat.Account, Model: seat.Model, Effort: seat.Effort,
	}
	return provider, identity, nil
}

// runIndependentEvaluation resolves one explicit evaluator seat and performs
// one stateless query. The caller must bind the roleRow's account first; live
// autopilot flag/config wiring is a separate slice.
func runIndependentEvaluation(cfg registry.ProjectConfig, seat roleRow, goal, evidence string) (evaluator.Result, error) {
	provider, identity, err := prepareIndependentEvaluator(cfg, seat)
	if err != nil {
		return evaluator.Result{}, err
	}
	return evaluator.Evaluate(provider, identity, goal, evidence)
}

func independentEvaluatorReviewer(provider evaluator.Querier, identity evaluator.Identity, goal string, collect func(string) evaluator.Evidence, record func(evaluator.Result, error)) func(string) (bool, string) {
	return func(lastText string) (bool, string) {
		evidence := evaluator.Evidence{WorkerFinal: lastText}
		if collect != nil {
			evidence = collect(lastText)
		}
		result, err := evaluator.Evaluate(provider, identity, goal, evaluator.BuildEvidence(evidence))
		if record != nil {
			record(result, err)
		}
		if err != nil {
			return false, "Independent evaluator error; completion was not accepted: " + err.Error()
		}
		if !result.Verdict.Pass {
			return false, result.Verdict.Reasoning
		}
		return true, ""
	}
}

func buildEvaluationReceipt(result evaluator.Result, err error, evidenceRefs []string) agents.EvaluationReceipt {
	status := "error"
	var pass *bool
	if err == nil {
		value := result.Verdict.Pass
		pass = &value
		if value {
			status = "passed"
		} else {
			status = "rejected"
		}
	}
	reasoning, _ := secrets.Redact(result.Verdict.Reasoning)
	errorText := ""
	if err != nil {
		errorText, _ = secrets.Redact(err.Error())
	}
	responseHash := ""
	if result.Raw != "" {
		responseHash = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(result.Raw)))
	}
	return agents.EvaluationReceipt{
		Provider:       result.Identity.Provider,
		Account:        result.Identity.Account,
		Model:          result.Identity.Model,
		Effort:         result.Identity.Effort,
		Status:         status,
		Pass:           pass,
		Reasoning:      strutil.Ellipsis(strings.TrimSpace(reasoning), 2_000),
		Error:          strutil.Ellipsis(strings.TrimSpace(errorText), 2_000),
		PromptSHA256:   result.PromptSHA256,
		ResponseSHA256: responseHash,
		EvidenceRefs:   append([]string(nil), evidenceRefs...),
		EvaluatedAt:    time.Now().UTC(),
	}
}

const (
	evaluatorGitOutputBytes = 20 * 1024
	evaluatorStatusBytes    = 4 * 1024
	evaluatorUntrackedBytes = 8 * 1024
)

// collectEvaluatorDiff captures the repository state against the immutable
// launch-time HEAD. For a non-isolated run the label explicitly warns that
// pre-existing dirt may be present; the evaluator must not attribute it all to
// the worker. Output is capped at collection time as well as prompt-build time
// so a giant diff cannot first exhaust Commandem's memory.
func collectEvaluatorDiff(ctx context.Context, dir, base string, isolated bool) string {
	scope := "isolated worktree changes since launch"
	if !isolated {
		scope = "current checkout changes since launch-time HEAD; may include changes that predated this run"
	}
	if strings.TrimSpace(base) == "" {
		return "scope: " + scope + "\n[unavailable: launch-time git base was not captured]"
	}

	status, statusErr := boundedGitOutput(ctx, dir, evaluatorStatusBytes,
		"status", "--porcelain=v1", "-z", "--untracked-files=all")
	diff, diffErr := boundedGitOutput(ctx, dir, evaluatorGitOutputBytes,
		"diff", "--no-ext-diff", base, "--")

	var b strings.Builder
	fmt.Fprintf(&b, "scope: %s\nbase: %s\n", scope, base)
	if statusErr != nil {
		fmt.Fprintf(&b, "status: [unavailable: %v]\n", statusErr)
	} else if status == "" {
		b.WriteString("status: clean\n")
	} else {
		b.WriteString("status (porcelain):\n")
		b.WriteString(strings.ReplaceAll(status, "\x00", "\n"))
		if !strings.HasSuffix(status, "\x00") {
			b.WriteByte('\n')
		}
	}

	untracked := collectUntrackedEvidence(dir, status)
	if untracked != "" {
		b.WriteString("untracked file excerpts:\n")
		b.WriteString(untracked)
		if !strings.HasSuffix(untracked, "\n") {
			b.WriteByte('\n')
		}
	}
	if diffErr != nil {
		fmt.Fprintf(&b, "tracked diff: [unavailable: %v]", diffErr)
	} else if strings.TrimSpace(diff) == "" {
		b.WriteString("tracked diff: none")
	} else {
		b.WriteString("tracked diff:\n")
		b.WriteString(diff)
	}
	return b.String()
}

func boundedGitOutput(ctx context.Context, dir string, limit int64, args ...string) (string, error) {
	cmd := safegit.Command(ctx, dir, args...)
	stdout := cappedOutput{limit: int(limit)}
	stderr := cappedOutput{limit: 2048}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := stdout.buf.String()
	if stdout.truncated {
		out += "\n[collection truncated]\n"
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.buf.String())
		if detail != "" {
			return out, fmt.Errorf("%v: %s", err, detail)
		}
		return out, err
	}
	return out, nil
}

type cappedOutput struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *cappedOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := w.limit - w.buf.Len()
	if remaining <= 0 {
		w.truncated = w.truncated || n > 0
		return n, nil
	}
	if n > remaining {
		_, _ = w.buf.Write(p[:remaining])
		w.truncated = true
		return n, nil
	}
	_, _ = w.buf.Write(p)
	return n, nil
}

// collectUntrackedEvidence includes bounded regular-file excerpts because git
// diff omits newly created files. Symlinks and non-regular files are named but
// never followed. Ignored files are absent from porcelain status and therefore
// never read.
func collectUntrackedEvidence(dir, porcelain string) string {
	remaining := int64(evaluatorUntrackedBytes)
	var b strings.Builder
	for _, entry := range strings.Split(porcelain, "\x00") {
		if remaining <= 0 || !strings.HasPrefix(entry, "?? ") {
			continue
		}
		rel := strings.TrimPrefix(entry, "?? ")
		clean := filepath.Clean(rel)
		if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			fmt.Fprintf(&b, "--- %s [unsafe path omitted]\n", rel)
			continue
		}
		path := filepath.Join(dir, clean)
		info, err := os.Lstat(path)
		if err != nil {
			fmt.Fprintf(&b, "--- %s [unavailable: %v]\n", rel, err)
			continue
		}
		if !info.Mode().IsRegular() {
			fmt.Fprintf(&b, "--- %s [non-regular file omitted]\n", rel)
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintf(&b, "--- %s [unavailable: %v]\n", rel, err)
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(f, remaining+1))
		_ = f.Close()
		if readErr != nil {
			fmt.Fprintf(&b, "--- %s [unavailable: %v]\n", rel, readErr)
			continue
		}
		if bytes.IndexByte(data, 0) >= 0 {
			fmt.Fprintf(&b, "--- %s [binary file omitted]\n", rel)
			continue
		}
		truncated := int64(len(data)) > remaining
		if truncated {
			data = data[:remaining]
		}
		fmt.Fprintf(&b, "--- /dev/null\n+++ %s\n%s", rel, data)
		remaining -= int64(len(data))
		if truncated {
			b.WriteString("\n[untracked excerpt truncated]\n")
		} else if !bytes.HasSuffix(data, []byte("\n")) {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
