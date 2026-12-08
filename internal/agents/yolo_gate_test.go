package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/timedgrant"
)

// Mission m-9f0d252a, YO-3/YO-5: the YOLO grant in the Claude gate.

type yoloClock struct{ t time.Time }

func (c *yoloClock) now() time.Time { return c.t }

// yoloFixture is a Custom auto gate with a live one-hour YOLO grant: the
// record on disk and the same grant armed in the gate's memory.
func yoloFixture(t *testing.T, writeRecord bool) (*fullAccessFixture, *yoloClock) {
	t.Helper()
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	clk := &yoloClock{t: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	end := clk.t.Add(time.Hour)
	g := timedgrant.Grant{ID: "y-1", Scope: timedgrant.ScopeTab, Project: "fixture", Conversation: "fixture", CreatedAt: clk.t, ExpiresAt: &end}
	st := timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), clk.now)
	if writeRecord {
		if err := st.Add(g); err != nil {
			t.Fatal(err)
		}
	}
	f.g.yolo = newYOLOState(st, clk.now)
	if err := f.g.yolo.arm(g); err != nil {
		t.Fatal(err)
	}
	return f, clk
}

func TestYOLOAllowsAndLogsAFloorCommand(t *testing.T) {
	f, _ := yoloFixture(t, true)
	d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"})
	if d.Decision != "allow" || strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("YOLO_FLOOR_NOT_ALLOWED: %+v", d)
	}
	found := false
	for _, r := range f.auditRows(t) {
		found = found || (r["cause"] == CauseYOLO && r["decider"] == "yolo" && r["decision"] == "allow")
	}
	if !found {
		t.Fatalf("YOLO_ALLOW_NOT_LOGGED: %v", f.auditRows(t))
	}
}

func TestYOLORefusesPublishing(t *testing.T) {
	f, _ := yoloFixture(t, true)
	d := f.ask(t, "Bash", map[string]string{"command": "npm publish"})
	if d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") || !strings.Contains(d.Reason, "publishing") {
		t.Fatalf("YOLO_PUBLISHING_NOT_REFUSED: %+v", d)
	}
}

func TestYOLOCardsAnApprovalListEntry(t *testing.T) {
	f, _ := yoloFixture(t, true)
	if d := f.ask(t, "Bash", map[string]string{"command": "rm -rf ~"}); !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("YOLO_WIPE_NOT_CARDED: %+v", d)
	}
}

func TestYOLOExpiryReturnsToCustomAuto(t *testing.T) {
	f, clk := yoloFixture(t, true)
	clk.t = clk.t.Add(time.Hour + time.Second)
	d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"})
	if d.Decision == "allow" {
		t.Fatalf("YOLO_EXPIRED_STILL_ALLOWS: %+v", d)
	}
	f.ask(t, "Bash", map[string]string{"command": "ssh -V"})
	ends := 0
	for _, ev := range f.seen {
		if ev.Event == "notice" && strings.Contains(ev.Text, "YOLO ended (expired)") {
			ends++
		}
	}
	if ends != 1 {
		t.Fatalf("YOLO_END_NOTICE: want exactly one, got %d (%v)", ends, f.seen)
	}
}

// The file is a record, not authority: no record, or an ended one, is off.
func TestYOLOMissingOrEndedRecordIsOff(t *testing.T) {
	f, _ := yoloFixture(t, false)
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision == "allow" {
		t.Fatalf("YOLO_ON_WITHOUT_RECORD: %+v", d)
	}
	f2, _ := yoloFixture(t, true)
	if err := f2.g.yolo.store.End("y-1", timedgrant.EndOwnerOff); err != nil {
		t.Fatal(err)
	}
	if d := f2.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision == "allow" {
		t.Fatalf("YOLO_ON_AFTER_RECORD_ENDED: %+v", d)
	}
}

func TestYOLOAdmission(t *testing.T) {
	base := ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}
	if !yoloAdmitted(base) {
		t.Fatal("YOLO must be admitted for an interactive Custom auto tab")
	}
	un := base
	un.Unattended = true
	if yoloAdmitted(un) {
		t.Fatal("YOLO_ADMITTED_UNATTENDED")
	}
	guarded := base
	guarded.Autonomy = AutonomyGuarded
	if yoloAdmitted(guarded) {
		t.Fatal("YOLO_ADMITTED_OUTSIDE_CUSTOM_AUTO")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if yoloAdmitted(base) {
		t.Fatal("YOLO_ADMITTED_IN_AGENT_RUN")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if yoloAdmitted(base) {
		t.Fatal("YOLO_ADMITTED_IN_PLUGIN")
	}
}

// The agentpolicy causes are the journal's causes.
func TestYOLOCausesMatchJournal(t *testing.T) {
	if agentpolicy.YOLOCauseYOLO != CauseYOLO || agentpolicy.YOLOCauseYOLOPub != CauseYOLOPublishing ||
		agentpolicy.YOLOCausePublishing != CausePublishing || agentpolicy.YOLOCauseApproval != CauseApprovalList ||
		agentpolicy.YOLOCauseFloorLift != CauseFloorLift {
		t.Fatal("YOLO_CAUSE_DRIFT")
	}
}

// Fable on 3e987a8c2 (1): an owner Deny beats YOLO, pinned at session start
// or added to the live policy after YOLO was armed.
func TestYOLORefusesAPinnedDeny(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "[policy]\ndeny = ['ssh']\n")
	clk := &yoloClock{t: time.Now()}
	end := clk.t.Add(time.Hour)
	g := timedgrant.Grant{ID: "y-d", Scope: timedgrant.ScopeTab, CreatedAt: clk.t, ExpiresAt: &end}
	st := timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), clk.now)
	_ = st.Add(g)
	f.g.yolo = newYOLOState(st, clk.now)
	_ = f.g.yolo.arm(g)
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision == "allow" {
		t.Fatalf("YOLO_BEAT_PINNED_DENY: %+v", d)
	} else {
		t.Logf("YOLO_BEAT_PINNED_DENY reason: %s", d.Reason)
	}
}

func TestYOLORefusesADenyAddedAfterArming(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "name = \"fixture\"\n")
	clk := &yoloClock{t: time.Now()}
	end := clk.t.Add(time.Hour)
	g := timedgrant.Grant{ID: "y-l", Scope: timedgrant.ScopeTab, CreatedAt: clk.t, ExpiresAt: &end}
	st := timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), clk.now)
	_ = st.Add(g)
	f.g.yolo = newYOLOState(st, clk.now)
	_ = f.g.yolo.arm(g)
	f.ask(t, "Bash", map[string]string{"command": "go version"}) // the session pins its policy here
	if err := os.WriteFile(filepath.Join(f.root, "commandem.toml"), []byte("[policy]\ndeny = ['ssh']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision == "allow" {
		t.Fatalf("YOLO_BEAT_LIVE_DENY: %+v", d)
	} else {
		t.Logf("YOLO_BEAT_LIVE_DENY reason: %s", d.Reason)
	}
}
