package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/secrets"
)

type turnContextCapture struct {
	RunID       func() string
	Project     string
	WorkingDir  string
	FirstTask   string
	FirstPrompt string
	StateSeed   string
	Memory      memorySeedCapture
	Sequence    *int
}

func withContextCapture(base autopilot.TurnFunc, role roleRow, capture turnContextCapture) autopilot.TurnFunc {
	return func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
		(*capture.Sequence)++
		seq := *capture.Sequence
		runID := capture.RunID()
		m := contextmanifest.New(runID, resumeID, seq, role.Agent, role.Model, role.Effort,
			capture.Project, role.Account, len([]byte(task)))
		firstRequest := resumeID == "" && task == capture.FirstPrompt
		taskText := task
		if firstRequest && capture.FirstTask != "" {
			taskText = capture.FirstTask
		}
		m.Entries = append(m.Entries, contextmanifest.TextEntry("delivered", "task",
			fmt.Sprintf("turn:%d", seq), taskText, capture.Project, role.Account, "user",
			&contextmanifest.Ref{Kind: "transcript", ID: firstNonEmpty(resumeID, runID)}))
		if firstRequest {
			appendSeedContext(&m, capture, role)
		}
		m.Entries = append(m.Entries, availableProjectContext(capture.WorkingDir, capture.Project, role.Account)...)
		if _, err := contextmanifest.Write(m); err != nil {
			contextmanifest.RecordFailure(runID, seq, err)
		}
		result, sessionID, cost, err := base(ctx, task, resumeID)
		rewrite := false
		if sessionID != "" && sessionID != m.SessionID {
			m.SessionID = sessionID
			rewrite = true
		}
		for _, observation := range agents.ClaimContinuityForManifest(sessionID) {
			m.Continuity = append(m.Continuity, contextmanifest.ContinuityEvidence{
				Reason: string(observation.Reason), ObservedAt: observation.ObservedAt,
			})
			rewrite = true
		}
		if rewrite {
			if _, writeErr := contextmanifest.Write(m); writeErr != nil {
				contextmanifest.RecordFailure(runID, seq, writeErr)
			}
		}
		return result, sessionID, cost, err
	}
}

func appendSeedContext(m *contextmanifest.Manifest, capture turnContextCapture, role roleRow) {
	if capture.StateSeed != "" {
		m.Entries = append(m.Entries, contextmanifest.TextEntry("delivered", "directive_block",
			"commandem:live-project-state", capture.StateSeed, capture.Project, role.Account, "project", nil))
	}
	if capture.Memory.Text == "" {
		return
	}
	m.Entries = append(m.Entries, contextmanifest.TextEntry("delivered", "memory_seed",
		"commandem:cross-project-memory", capture.Memory.Text, capture.Project, role.Account, "mission", nil))
	query, _ := secrets.Redact(capture.FirstTask)
	var rankingTrace *contextmanifest.RankingTrace
	if trace := capture.Memory.Trace; trace != nil {
		rankingTrace = &contextmanifest.RankingTrace{
			ConfiguredBackend: trace.ConfiguredBackend, Attempted: trace.Attempted,
			EffectiveRanker: trace.EffectiveRanker, FallbackReason: trace.FallbackReason, RebuildCommand: trace.RebuildCommand,
			AlgorithmRevision: trace.AlgorithmRevision, ModelRevision: trace.ModelRevision,
		}
	}
	for i, candidate := range capture.Memory.Candidates {
		state, exclusion := "considered", "not_selected"
		if i < len(capture.Memory.Delivered) {
			state, exclusion = "delivered", ""
		}
		m.Entries = append(m.Entries, contextmanifest.IdentityEntry(state, "search_result",
			"memory:"+candidate.ID, revision([]byte(candidate.Text)), candidate.Project, role.Account,
			"allowed", "mission", exclusion, len([]byte(candidate.Text)),
			&contextmanifest.Retrieval{Query: query, Ranker: capture.Memory.Ranker,
				Score: candidate.Score, Rank: i + 1, Candidates: len(capture.Memory.Candidates), RankingTrace: rankingTrace},
			&contextmanifest.Ref{Kind: "memory", ID: candidate.ID, URL: "commandem://memory/" + candidate.ID}))
	}
}

func availableProjectContext(workingDir, project, account string) []contextmanifest.Entry {
	return contextmanifest.ProjectEntries(workingDir, project, account)
}

func revision(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
