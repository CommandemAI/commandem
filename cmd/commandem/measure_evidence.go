package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Every invocation owns an exclusive directory. The fsynced journal is
// authoritative; measurements.jsonl remains the compatibility history index.
// A killed process leaves status=running, never an inferred success. There is
// no resume or automatic retry: a fresh attempt receives a different RunID.
type measureEvidence struct {
	dir     string
	journal *os.File
	state   measureRunState
	index   func(ctxeval.Result) error
}

type measureRunState struct {
	SchemaVersion         int        `json:"schema_version"`
	RunID                 string     `json:"run_id"`
	Status                string     `json:"status"`
	StopReason            string     `json:"stop_reason,omitempty"`
	Model                 string     `json:"model"`
	SourceVersion         string     `json:"source_version"`
	TaskDefinitionsDigest string     `json:"task_definitions_digest"`
	StartedAt             time.Time  `json:"started_at"`
	FinishedAt            *time.Time `json:"finished_at,omitempty"`
	PlannedOutcomes       int        `json:"planned_outcomes"`
	PlannedCalls          int        `json:"planned_calls"`
	QueryCalls            int        `json:"query_calls"`
	QueryActive           bool       `json:"query_active"`
	OutcomesCheckpointed  int        `json:"outcomes_checkpointed"`
}

func newMeasureEvidence(model string, tasks []ctxeval.Task, workload ctxeval.Workload) (*measureEvidence, error) {
	base := support.Path("measure-runs")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, fmt.Errorf("create measurement evidence root: %w", err)
	}
	dir, err := os.MkdirTemp(base, "run-")
	if err != nil {
		return nil, fmt.Errorf("allocate unique measurement run: %w", err)
	}
	journal, err := os.OpenFile(filepath.Join(dir, "results.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create measurement journal: %w", err)
	}
	e := &measureEvidence{dir: dir, journal: journal, state: measureRunState{
		SchemaVersion: 1, RunID: filepath.Base(dir), Status: "running", Model: model,
		SourceVersion: resolveVersion(), TaskDefinitionsDigest: ctxeval.TaskDefinitionsDigest(tasks),
		StartedAt: time.Now().UTC(), PlannedOutcomes: workload.Outcomes, PlannedCalls: workload.Calls,
	}}
	e.index = func(result ctxeval.Result) error {
		b, err := json.Marshal(result)
		if err != nil {
			return err
		}
		return store.AppendLineCapped(measurementsPath(), b, 0o600, 10000)
	}
	if err := e.writeState(); err != nil {
		journal.Close()
		return nil, err
	}
	return e, nil
}

func (e *measureEvidence) writeState() error {
	b, err := json.Marshal(e.state)
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(e.dir, "run.json"), append(b, '\n'), 0o600)
}

func (e *measureEvidence) checkpoint(result ctxeval.Result, queryCalls int) error {
	if result.RunID != e.state.RunID {
		return fmt.Errorf("measurement result belongs to a different run")
	}
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	line := append(b, '\n')
	n, err := e.journal.Write(line)
	if err != nil {
		return err
	}
	if n != len(line) {
		return fmt.Errorf("short measurement journal write")
	}
	if err := e.journal.Sync(); err != nil {
		return err
	}
	e.state.OutcomesCheckpointed++
	e.state.QueryCalls = queryCalls
	if err := e.writeState(); err != nil {
		return err
	}
	return e.index(result)
}

// Persist intent before invoking Query. A hard-killed process can then leave
// an explicitly unfinalized Query, rather than hide an in-flight attempt.
// This counts harness attempts, not a billed call or confirmed generation.
func (e *measureEvidence) queryStarted(next int) error {
	if e.state.Status != "running" || e.state.QueryActive || next != e.state.QueryCalls+1 || next > e.state.PlannedCalls {
		return fmt.Errorf("invalid measurement Query intent")
	}
	e.state.QueryCalls = next
	e.state.QueryActive = true
	if err := e.writeState(); err != nil {
		e.state.QueryCalls--
		e.state.QueryActive = false
		return err
	}
	return nil
}

func (e *measureEvidence) queryFinished() error {
	if !e.state.QueryActive {
		return fmt.Errorf("no active measurement Query to finish")
	}
	e.state.QueryActive = false
	return e.writeState()
}

func (e *measureEvidence) finish(reason string, queryCalls int) error {
	e.state.Status = "stopped"
	e.state.StopReason = reason
	e.state.QueryCalls = queryCalls
	if reason == "" {
		if e.state.OutcomesCheckpointed != e.state.PlannedOutcomes || e.state.QueryActive {
			return fmt.Errorf("refuse complete measurement with missing outcomes")
		}
		e.state.Status = "complete"
	}
	now := time.Now().UTC()
	e.state.FinishedAt = &now
	return e.writeState()
}
