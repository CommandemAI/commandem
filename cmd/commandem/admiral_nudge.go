package main

import (
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

// admiralNudge is the Lookout tick's auto-nudge hook: a lane with ready work
// that sat idle past the threshold gets the banner's Continue line, staged as
// a note to that one lane. Best effort and silent; the send log is the record.
func admiralNudge() {
	src := admiralSources(false)
	if src.IdleLanes == nil || src.ReadyWork == nil {
		return
	}
	lanes, err := src.IdleLanes()
	if err != nil {
		return
	}
	work, err := src.ReadyWork()
	if err != nil {
		return
	}
	n := &admiral.Nudger{
		Dir: filepath.Join(support.Dir(), admiral.StateDirName),
		Send: func(l rules.AdmIdleLane, text string) error {
			return announce.Write(announce.Record{
				ID: newAnnounceID(), Project: l.Project, Message: text,
				CreatedAt: time.Now().UTC(), To: l.Key,
			})
		},
	}
	_, _ = n.Run(lanes, work)
}
