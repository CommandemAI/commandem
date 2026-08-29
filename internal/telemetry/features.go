// Package telemetry turns a parsed agent session (internal/sessiontrace) into
// the PER-TURN feature rows the early-failure predictor trains on (the study
// Exp A). The premise: from streaming run telemetry -- tool-error rate,
// repeated edits to the same file (a stuck loop), token/tool burn -- can you
// predict MID-RUN that an autopilot run will fail, early enough to kill it and
// save the remaining spend?
//
// Each row is the CUMULATIVE snapshot a predictor would see AT that turn (no
// look-ahead), so a model trained on {row at turn k -> did the whole run fail}
// is doing genuine early prediction, not hindsight. The run-level LABEL
// (failed/killed vs verified/done) comes from the receipt, joined on the
// session id (agents.Receipt.SessionID, shipped) -- this package computes the
// FEATURES; the join happens at analysis time.
package telemetry

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/sessiontrace"
)

// TurnFeatures is one mid-run snapshot: everything observable up to and
// including assistant turn TurnIdx. All fields are cumulative unless named
// "ThisTurn".
type TurnFeatures struct {
	SessionID string `json:"session_id"`
	TurnIdx   int    `json:"turn_idx"` // 1-based assistant-turn index

	ToolCallsCum   int     `json:"tool_calls_cum"`
	ToolErrorsCum  int     `json:"tool_errors_cum"`
	ErrorRate      float64 `json:"error_rate"` // errors / calls so far (0 when no calls)
	DistinctTools  int     `json:"distinct_tools"`
	DistinctFiles  int     `json:"distinct_files"`   // files touched by Edit/Write/Read
	RepeatEditsCum int     `json:"repeat_edits_cum"` // edits to an already-edited file (loop signal)

	ToolCallsThisTurn  int `json:"tool_calls_this_turn"`
	ToolErrorsThisTurn int `json:"tool_errors_this_turn"`

	ElapsedMsCum int64 `json:"elapsed_ms_cum"` // summed tool latency so far
}

// fileTools are the tools whose key arg (Event.Detail) is a file path.
var fileTools = map[string]bool{"Edit": true, "Write": true, "Read": true, "NotebookEdit": true}

// Extract walks a trace's events in order and emits one TurnFeatures per
// ASSISTANT TURN (a run of tool calls following a prompt; a new prompt or the
// end closes the turn). A trace with no tool activity yields no rows.
func Extract(tr sessiontrace.Trace) []TurnFeatures {
	var rows []TurnFeatures

	// Running cumulative state.
	toolCalls, toolErrors, repeatEdits := 0, 0, 0
	var elapsedMs int64
	seenTools := map[string]bool{}
	editedFiles := map[string]bool{} // files touched by a WRITE/EDIT (repeat = loop)
	touchedFiles := map[string]bool{}

	turnIdx := 0
	inTurn := false
	callsThisTurn, errsThisTurn := 0, 0

	flush := func() {
		if !inTurn {
			return
		}
		rate := 0.0
		if toolCalls > 0 {
			rate = float64(toolErrors) / float64(toolCalls)
		}
		rows = append(rows, TurnFeatures{
			SessionID: tr.SessionID, TurnIdx: turnIdx,
			ToolCallsCum: toolCalls, ToolErrorsCum: toolErrors, ErrorRate: rate,
			DistinctTools: len(seenTools), DistinctFiles: len(touchedFiles),
			RepeatEditsCum:     repeatEdits,
			ToolCallsThisTurn:  callsThisTurn,
			ToolErrorsThisTurn: errsThisTurn,
			ElapsedMsCum:       elapsedMs,
		})
	}

	for _, e := range tr.Events {
		switch e.Kind {
		case "prompt":
			// A prompt closes the previous assistant turn and opens the next.
			flush()
			turnIdx++
			inTurn = true
			callsThisTurn, errsThisTurn = 0, 0
		case "tool":
			if !inTurn { // tool activity before any prompt (rare) still counts as turn 1
				turnIdx = 1
				inTurn = true
			}
			toolCalls++
			callsThisTurn++
			seenTools[e.Tool] = true
			if e.IsError {
				toolErrors++
				errsThisTurn++
			}
			elapsedMs += e.DurMS
			if fileTools[e.Tool] {
				path := fileKey(e.Detail)
				if path != "" {
					touchedFiles[path] = true
					if e.Tool == "Edit" || e.Tool == "Write" || e.Tool == "NotebookEdit" {
						if editedFiles[path] {
							repeatEdits++ // editing a file we already edited: a stuck-loop signal
						}
						editedFiles[path] = true
					}
				}
			}
		}
	}
	flush()
	return rows
}

// fileKey normalizes a tool's key-arg detail to a comparable file path (the
// detail may carry extra context after the path). Best-effort: take the first
// whitespace-delimited token, trim quotes.
func fileKey(detail string) string {
	d := strings.TrimSpace(detail)
	if d == "" {
		return ""
	}
	if i := strings.IndexAny(d, " \t"); i > 0 {
		d = d[:i]
	}
	return strings.Trim(d, `"'`)
}

// Last returns the final (whole-run) snapshot, or a zero value + false when the
// run had no turns. Convenience for run-level features.
func Last(rows []TurnFeatures) (TurnFeatures, bool) {
	if len(rows) == 0 {
		return TurnFeatures{}, false
	}
	return rows[len(rows)-1], true
}
