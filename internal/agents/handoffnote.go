package agents

import (
	"time"

	"github.com/CommandemAI/commandem/internal/handoffnote"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// recordHandoffNote refreshes the project's rolling handoff note from this
// chat's session (mission m-ee802714). It runs at a compaction, at idle (a turn
// result, debounced inside handoffnote) and at session end. Zero model calls,
// best effort, never fatal; nothing is written for Incognito or a non-standard
// privacy mode (handoffnote.Update enforces both).
func recordHandoffNote(opts ChatOpts, sessionID, kind string) {
	if opts.Project == "" || sessionID == "" {
		return
	}
	path, _ := claude.SessionPathAt(opts.AgentHome, opts.WorkingDir, sessionID)
	_ = handoffnote.Update(handoffnote.Input{
		Project: opts.Project, WorkingDir: opts.WorkingDir,
		Session: sessionID, Transcript: path, Kind: kind,
		Privacy: ChatPrivacy(opts), Incognito: opts.Incognito,
	})
}

// recordHandoffAfterCompaction waits briefly for claude to write the compaction
// summary record (it can lag the stream event, like the re-seed distillation),
// then records the note from it.
func recordHandoffAfterCompaction(opts ChatOpts, sessionID string) {
	for attempt := 0; attempt < 6; attempt++ {
		if p, ok := claude.SessionPathAt(opts.AgentHome, opts.WorkingDir, sessionID); ok {
			if _, has := claude.LastCompactSummaryTail(p, 16<<20); has {
				break
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	recordHandoffNote(opts, sessionID, handoffnote.KindCompaction)
}
