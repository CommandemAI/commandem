package admiral

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/rules"
)

type nudgeRig struct {
	t     *testing.T
	now   time.Time
	dir   string
	sent  []string
	texts []string
	n     *Nudger
}

func newNudgeRig(t *testing.T) *nudgeRig {
	r := &nudgeRig{t: t, now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), dir: t.TempDir()}
	r.n = &Nudger{
		Dir: r.dir,
		Now: func() time.Time { return r.now },
		Send: func(l rules.AdmIdleLane, text string) error {
			r.sent = append(r.sent, l.Key)
			r.texts = append(r.texts, text)
			return nil
		},
	}
	return r
}

const nudgeKey = "claude@11111111-2222-3333-4444-555555555555"

func idleLane(now time.Time, idle time.Duration) []rules.AdmIdleLane {
	return []rules.AdmIdleLane{{Key: nudgeKey, Name: "claude-9", Project: "Commandem", Agent: "claude", IdleSince: now.Add(-idle)}}
}

var readyWork = []rules.AdmReadyWork{{Project: "Commandem", Count: 2, Mission: "M", Top: "T"}}

func TestNudgeIdleElevenMinutesSendsExactlyOnceWithTheBannerLine(t *testing.T) {
	r := newNudgeRig(t)
	if _, err := r.n.Run(idleLane(r.now, 11*time.Minute), readyWork); err != nil {
		t.Fatal(err)
	}
	if len(r.sent) != 1 || r.sent[0] != nudgeKey {
		t.Fatalf("want exactly one send to %s, got %v", nudgeKey, r.sent)
	}
	if r.texts[0] != contract.LaneContinueLine {
		t.Fatalf("text = %q, want the banner's Continue line %q", r.texts[0], contract.LaneContinueLine)
	}
}

func TestNudgeSecondCheckWithinFifteenMinutesIsSuppressed(t *testing.T) {
	r := newNudgeRig(t)
	lane := func() []rules.AdmIdleLane { return idleLane(r.now, 11*time.Minute) }
	_, _ = r.n.Run(lane(), readyWork)
	r.now = r.now.Add(14 * time.Minute)
	if _, err := r.n.Run(idleLane(r.now, 25*time.Minute), readyWork); err != nil {
		t.Fatal(err)
	}
	if len(r.sent) != 1 {
		t.Fatalf("a check 14 minutes later must be suppressed, sends = %d", len(r.sent))
	}
	r.now = r.now.Add(2 * time.Minute) // 16 minutes after the first send
	_, _ = r.n.Run(idleLane(r.now, 27*time.Minute), readyWork)
	if len(r.sent) != 2 {
		t.Fatalf("after 15 minutes the lane may be nudged again, sends = %d", len(r.sent))
	}
}

func TestNudgeIdleNineMinutesSendsNothing(t *testing.T) {
	r := newNudgeRig(t)
	_, _ = r.n.Run(idleLane(r.now, 9*time.Minute), readyWork)
	if len(r.sent) != 0 {
		t.Fatalf("idle 9 minutes must not send, got %v", r.sent)
	}
}

func TestNudgeControlNoReadyWorkSendsNothing(t *testing.T) {
	r := newNudgeRig(t)
	_, _ = r.n.Run(idleLane(r.now, 11*time.Minute), nil)
	if len(r.sent) != 0 {
		t.Fatalf("a lane with no ready work must not be nudged, got %v", r.sent)
	}
}

func TestNudgeLogsLaneAndReasonAdditively(t *testing.T) {
	r := newNudgeRig(t)
	_, _ = r.n.Run(idleLane(r.now, 11*time.Minute), readyWork)
	f, err := os.Open(filepath.Join(r.dir, "nudges.jsonl"))
	if err != nil {
		t.Fatalf("the send must be logged: %v", err)
	}
	defer f.Close()
	var rows []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, m)
	}
	if len(rows) != 1 || rows[0]["lane"] != "claude-9" || rows[0]["address"] != nudgeKey || rows[0]["ok"] != true {
		t.Fatalf("log rows = %v", rows)
	}
	if reason, _ := rows[0]["reason"].(string); reason == "" {
		t.Fatalf("a log row must state its reason: %v", rows[0])
	}
}

func TestNudgeSkipsALaneWithoutAChatAddress(t *testing.T) {
	r := newNudgeRig(t)
	lanes := idleLane(r.now, 11*time.Minute)
	lanes[0].Key = "session-only-key"
	_, _ = r.n.Run(lanes, readyWork)
	if len(r.sent) != 0 {
		t.Fatalf("a lane with no chat address cannot be reached, got %v", r.sent)
	}
}

func TestNudgeKillSwitchSendsNothingAndLogsNothing(t *testing.T) {
	r := newNudgeRig(t)
	off := true
	r.n.Disabled = func() bool { return off }
	_, _ = r.n.Run(idleLane(r.now, 11*time.Minute), readyWork)
	if len(r.sent) != 0 {
		t.Fatalf("a disabled nudge must send nothing, got %v", r.sent)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "nudges.jsonl")); err == nil {
		t.Fatal("a disabled nudge must not log a send")
	}
	off = false // the switch is read each run: turning it back on resumes nudging
	_, _ = r.n.Run(idleLane(r.now, 11*time.Minute), readyWork)
	if len(r.sent) != 1 {
		t.Fatalf("with the switch off again the lane is nudged once, got %v", r.sent)
	}
}
