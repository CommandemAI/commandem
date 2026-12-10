package agents

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/log"
)

// Mission m-7d8da19f task 1: the `system` stream events claude emits beyond
// init, compact_boundary and task_progress. Field shapes were read from the
// claude 2.1.322 emitters (not guessed): api_retry carries attempt,
// max_retries, retry_delay_ms, error_status and error; hook_started and
// hook_response carry hook_id, hook_name, hook_event (hook_response adds
// outcome, exit_code, output, stdout, stderr). Re-verify on a claude upgrade.
//
// Retries use a transient notice. Hook events remain system messages. Neither
// echoes claude's error text or a hook's output: both can carry secrets, and the
// count and status are what the owner needs.

const claudeAPIRetryNoticeCategory = "claude_api_retry"

// systemSubtypeTrace counts system subtypes the mapper does not handle, so a
// later session can decide which deserve a visible line.
var systemSubtypeTrace = struct {
	sync.Mutex
	counts map[string]int
}{counts: map[string]int{}}

// DroppedSystemSubtypes returns a copy of the per-subtype count of unhandled
// system events seen by this process.
func DroppedSystemSubtypes() map[string]int {
	systemSubtypeTrace.Lock()
	defer systemSubtypeTrace.Unlock()
	out := make(map[string]int, len(systemSubtypeTrace.counts))
	for k, v := range systemSubtypeTrace.counts {
		out[k] = v
	}
	return out
}

func resetSystemSubtypeTrace() {
	systemSubtypeTrace.Lock()
	systemSubtypeTrace.counts = map[string]int{}
	systemSubtypeTrace.Unlock()
}

// noteDroppedSystemSubtype records one dropped subtype. The first sighting of
// each is also logged at debug level.
func noteDroppedSystemSubtype(subtype string) {
	if subtype == "" {
		subtype = "(none)"
	}
	if len(subtype) > 64 {
		subtype = subtype[:64]
	}
	systemSubtypeTrace.Lock()
	first := systemSubtypeTrace.counts[subtype] == 0
	if first && len(systemSubtypeTrace.counts) >= 64 {
		systemSubtypeTrace.Unlock() // bounded: a hostile stream cannot grow the map
		return
	}
	systemSubtypeTrace.counts[subtype]++
	systemSubtypeTrace.Unlock()
	if first {
		log.Debugf("chat: dropped unhandled claude system subtype %q", subtype)
	}
}

// mapSystemNote maps api_retry, hook_started and hook_response to a one-line
// notice or system message. It returns nil for any other subtype.
func mapSystemNote(subtype string, raw []byte, ts string) []ChatEvent {
	var text string
	switch subtype {
	case "api_retry":
		var r struct {
			Attempt     int  `json:"attempt"`
			MaxRetries  int  `json:"max_retries"`
			RetryDelay  int  `json:"retry_delay_ms"`
			ErrorStatus *int `json:"error_status"`
		}
		_ = json.Unmarshal(raw, &r)
		wait := int(math.Ceil(float64(r.RetryDelay) / 1000))
		parts := []string{}
		if r.Attempt > 0 {
			attempt := fmt.Sprintf("attempt %d", r.Attempt)
			if r.MaxRetries >= r.Attempt {
				attempt += fmt.Sprintf(" of %d", r.MaxRetries)
			}
			parts = append(parts, attempt)
		}
		if wait > 0 {
			parts = append(parts, fmt.Sprintf("waiting %ds", wait))
		}
		if r.ErrorStatus != nil && *r.ErrorStatus > 0 {
			parts = append(parts, fmt.Sprintf("HTTP %d", *r.ErrorStatus))
		}
		text = "Retrying the Claude API"
		if len(parts) > 0 {
			text += " (" + strings.Join(parts, ", ") + ")"
		}
		return []ChatEvent{{Event: "notice", NoticeCategory: claudeAPIRetryNoticeCategory, Ts: ts, Text: text}}
	case "hook_started", "hook_response":
		var h struct {
			Name     string `json:"hook_name"`
			Event    string `json:"hook_event"`
			Outcome  string `json:"outcome"`
			ExitCode *int   `json:"exit_code"`
		}
		_ = json.Unmarshal(raw, &h)
		name := strings.TrimSpace(h.Name)
		if name == "" {
			name = strings.TrimSpace(h.Event)
		}
		if name == "" {
			name = "(unnamed)"
		}
		if r := []rune(name); len(r) > 60 {
			name = string(r[:60]) + "..."
		}
		if subtype == "hook_started" {
			text = "Hook " + name + " started"
			break
		}
		text = "Hook " + name + " finished"
		if h.Outcome != "" {
			text += ": " + clipRunes(h.Outcome, 24)
		}
		if h.ExitCode != nil && *h.ExitCode != 0 {
			text += fmt.Sprintf(" (exit %d)", *h.ExitCode)
		}
	default:
		return nil
	}
	return []ChatEvent{{Event: "message", Role: "system", Ts: ts, Text: text}}
}
