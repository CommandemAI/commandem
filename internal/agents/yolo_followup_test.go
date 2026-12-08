package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Fable LAND WITH NOTES on the YOLO stack (Mission m-9f0d252a).

// (1) yoloDecide itself refuses an owner Deny, whatever runs before it.
func TestYOLODecideRefusesDenyDirectly(t *testing.T) {
	f, _ := yoloFixture(t, true)
	if err := os.WriteFile(filepath.Join(f.root, "commandem.toml"), []byte("[policy]\ndeny = ['ssh']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
	done, d, _ := f.g.yoloDecide("Bash", "ssh -V", "", eff, nil, "")
	if !done || d.Decision != "deny" || !strings.Contains(d.Reason, "YOLO never overrides a Deny") {
		t.Fatalf("YOLO_DECIDE_DENY: done=%v %+v", done, d)
	}
}

// (2) The start notice describes the grant that was armed, not the request.
func TestYOLOStartNoticeUsesTheSanitizedGrant(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.yolo = newChatYOLOState(customAutoOpts(), f.state)
	var notices []string
	line := `{"type":"yolo","op":"on","grant":{"id":"y-leave","scope":"tab","until_i_leave":true}}`
	handleYOLOLine([]byte(line), customAutoOpts(), f.g, func(e ChatEvent) { notices = append(notices, e.Text) })
	if len(notices) != 1 || strings.Contains(notices[0], "you leave") {
		t.Fatalf("YOLO_START_NOTICE_UNSANITIZED: %v", notices)
	}
	_ = time.Now
}

// (4) The Deny layer reads the gate's actions, so a WebFetch Deny counts.
func TestYOLODecideRefusesAWebFetchDeny(t *testing.T) {
	f, _ := yoloFixture(t, true)
	if err := os.WriteFile(filepath.Join(f.root, "commandem.toml"), []byte("[policy]\ndeny = ['WebFetch']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(f.root))
	in := []byte(`{"url":"https://example.com","prompt":"x"}`)
	actions := sharedActions(f.root, hookPayload{ToolName: "WebFetch", ToolInput: in})
	done, d, _ := f.g.yoloDecide("WebFetch", "", "", eff, nil, "", actions...)
	if !done || d.Decision != "deny" {
		t.Fatalf("YOLO_DECIDE_WEBFETCH_DENY: done=%v %+v (actions %v)", done, d, actions)
	}
}

// (5) A chat that exits ends its grant with chat_ended.
func TestYOLOChatExitEndsTheRecord(t *testing.T) {
	f, _ := yoloFixture(t, true)
	f.g.yolo.endChat()
	doc, err := f.g.yolo.store.Load()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].EndedAt == nil || doc.Grants[0].EndReason != "chat_ended" {
		t.Fatalf("YOLO_CHAT_EXIT_NOT_ENDED: %+v %v", doc.Grants, err)
	}
	var nilState *yoloState
	nilState.endChat() // a chat without YOLO exits cleanly
}
