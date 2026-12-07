package main

import (
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

// admiralNudgeDisabled is the kill switch: COMMANDEM_NO_LOOKOUT_NUDGE set to
// anything but empty or 0 in the environment, or lookout_nudge_disabled in
// settings.toml. Read on every tick, so a change applies without a restart.
func admiralNudgeDisabled() bool {
	if v := os.Getenv("COMMANDEM_NO_LOOKOUT_NUDGE"); v != "" && v != "0" {
		return true
	}
	prefs, err := support.LoadPreferencesReadOnly()
	return err == nil && prefs.LookoutNudgeDisabled
}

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
		Disabled: admiralNudgeDisabled,
		Dir:      filepath.Join(support.Dir(), admiral.StateDirName),
		Send: func(l rules.AdmIdleLane, text string) error {
			return announce.Write(announce.Record{
				ID: newAnnounceID(), Project: l.Project, Message: text,
				CreatedAt: time.Now().UTC(), To: l.Key,
			})
		},
	}
	_, _ = n.Run(lanes, work)
}
