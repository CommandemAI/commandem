package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/safeerr"
)

// Owner steps for paired clients (Mission m-5ff993a5). The answer route takes
// an index and an options hash, never text, and converges on
// recordOwnerStepAnswer, the same path `owner-steps --answer` uses. Nothing
// here logs a request body, a note or an option: only step ids.

// ownerStepOptionsHash pins a step's options list so an answer cannot land on
// a list that changed after the client rendered it.
func ownerStepOptionsHash(options []string) string {
	sum := sha256.Sum256([]byte(strings.Join(options, "\n")))
	return hex.EncodeToString(sum[:8])
}

func (s *webServer) handleSteps(w http.ResponseWriter, _ *http.Request) {
	now := time.Now()
	open, _, _, code := collectOwnerStepsAll("", false, now)
	if code != 0 {
		_, message := webReadFailureCopy(http.StatusInternalServerError)
		webJSON(w, http.StatusInternalServerError, contract.OwnerStepActionResponse{Error: message})
		return
	}
	q := admiral.BuildStepQueueActive(open, now, admiral.Label, admiralStrandedLookup(), projectLastActivity())
	out := contract.OwnerStepsResponse{Count: q.Count, Awaiting: q.Awaiting, NextID: q.NextID, Steps: []contract.OwnerStepRow{}}
	for _, r := range q.Steps {
		opts := r.Options
		if opts == nil {
			opts = []string{}
		}
		out.Steps = append(out.Steps, contract.OwnerStepRow{
			ID: r.ID, Project: r.Project, TaskID: r.TaskID, MissionID: r.MissionID, MissionTitle: r.MissionTitle,
			Title: r.Title, Note: r.Note, Options: opts, OptionsHash: ownerStepOptionsHash(opts),
			Kind: r.Kind, Status: r.Status, Age: r.Age, AskedBy: r.AskedBy, AnsweredAt: r.AnsweredAt,
		})
	}
	webJSON(w, http.StatusOK, out)
}

// webStepRelayDeps is a seam so tests count relays without a lane ledger.
var webStepRelayDeps = relayDeps

func (s *webServer) handleStepAnswer(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		webJSON(w, http.StatusForbidden, contract.OwnerStepActionResponse{Error: "answering owner steps is disabled; start `commandem web` with --allow-dispatch to enable it"})
		return
	}
	var req contract.OwnerStepAnswerRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil || strings.TrimSpace(req.ID) == "" {
		webJSON(w, http.StatusBadRequest, contract.OwnerStepActionResponse{Error: "invalid request"})
		return
	}
	now := time.Now()
	steps, _, code := collectOwnerSteps("", true, now)
	if code != 0 {
		webJSON(w, http.StatusInternalServerError, contract.OwnerStepActionResponse{Error: "could not read the owner steps"})
		return
	}
	// A step already closed by an earlier answer is the idempotent repeat: it
	// has no open row to hash against, so it goes straight to the shared path.
	if hit := matchOwnerSteps(steps, req.ID); len(hit) == 1 {
		current := ownerStepOptionsHash(admiral.MatchOptions(hit[0].Note))
		if req.OptionsHash == "" || req.OptionsHash != current {
			webJSON(w, http.StatusConflict, contract.OwnerStepActionResponse{ID: hit[0].ID(), Error: "the options changed; reload the step and choose again"})
			return
		}
	}
	out, err := recordOwnerStepAnswer(req.ID, req.OptionIndex, "web", now, webStepRelayDeps())
	if err != nil {
		// The status is assigned from constants (never derived from the error
		// value), so the response carries only fixed codes and Clean-checked text.
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, errAnswerNoStep):
			status = http.StatusNotFound
		case errors.Is(err, errAnswerRange), errors.Is(err, errAnswerNoOption):
			status = http.StatusBadRequest
		case errors.Is(err, errAnswerAmbig):
			status = http.StatusConflict
		}
		var message string
		if status == http.StatusInternalServerError {
			logWebReadFailure("record owner step answer", err)
			message = "Could not finish saving the answer. Reload the step and repeat the same choice if it is still open."
		} else {
			message = safeerr.Clean(err.Error(), "That answer could not be recorded.")
		}
		webJSON(w, status, contract.OwnerStepActionResponse{ID: strings.TrimSpace(req.ID), Error: message})
		return
	}
	webJSON(w, http.StatusOK, contract.OwnerStepActionResponse{OK: true, ID: out.StepID, Recorded: out.Recorded, Closed: out.Closed, Relay: out.Relay})
}

func (s *webServer) handleStepDone(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		webJSON(w, http.StatusForbidden, contract.OwnerStepActionResponse{Error: "completing owner steps is disabled; start `commandem web` with --allow-dispatch to enable it"})
		return
	}
	var req contract.OwnerStepDoneRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil || strings.TrimSpace(req.ID) == "" {
		webJSON(w, http.StatusBadRequest, contract.OwnerStepActionResponse{Error: "invalid request"})
		return
	}
	now := time.Now()
	steps, _, code := collectOwnerSteps("", true, now)
	if code != 0 {
		webJSON(w, http.StatusInternalServerError, contract.OwnerStepActionResponse{Error: "could not read the owner steps"})
		return
	}
	hit := matchOwnerSteps(steps, strings.TrimSpace(req.ID))
	switch len(hit) {
	case 0:
		// Already done is success: the repeat of a completed step.
		webJSON(w, http.StatusOK, contract.OwnerStepActionResponse{OK: true, ID: strings.TrimSpace(req.ID), Closed: true})
		return
	case 1:
	default:
		webJSON(w, http.StatusConflict, contract.OwnerStepActionResponse{Error: safeerr.Clean(errAnswerAmbig.Error(), "That step id matches more than one step.")})
		return
	}
	if err := markOwnerStepDone(hit[0]); err != nil {
		logWebReadFailure("mark owner step done", err)
		webJSON(w, http.StatusInternalServerError, contract.OwnerStepActionResponse{ID: hit[0].ID(), Error: "Could not mark the step done. Reload the step and try again if it is still open."})
		return
	}
	webJSON(w, http.StatusOK, contract.OwnerStepActionResponse{OK: true, ID: hit[0].ID(), Closed: true})
}
