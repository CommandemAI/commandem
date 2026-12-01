package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/ownerask"
)

func stepsServer(t *testing.T) (*webServer, *recordRig, contract.OwnerStepRow) {
	t.Helper()
	rig := recordFixture(t, "decision")
	webStepRelayDeps = func() ownerask.RelayDeps { return rig.deps }
	t.Cleanup(func() { webStepRelayDeps = relayDeps })
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/steps", s.cfg.Token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/steps: %d %s", w.Code, w.Body.String())
	}
	var got contract.OwnerStepsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Steps) != 1 {
		t.Fatalf("steps body: %v %s", err, w.Body.String())
	}
	row := got.Steps[0]
	if len(row.Options) != 3 || row.OptionsHash == "" {
		t.Fatalf("row must carry options and a hash: %+v", row)
	}
	return s, rig, row
}

func stepAnswerBody(id string, n int, hash string) string {
	return fmt.Sprintf(`{"id":%q,"option_index":%d,"options_hash":%q}`, id, n, hash)
}

func TestWebStepAnswerConvergesOnRecordAnswerAndIsIdempotent(t *testing.T) {
	s, rig, row := stepsServer(t)
	w := webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, stepAnswerBody(row.ID, 2, row.OptionsHash))
	if w.Code != http.StatusOK {
		t.Fatalf("answer: %d %s", w.Code, w.Body.String())
	}
	e := ownerask.ReadAnswers().Answers[row.ID]
	if !e.Answered || e.Source != "web" || e.Excerpt != "Wait a day" || e.Rule != ownerask.AnswerRuleDecisionStrict {
		t.Fatalf("the web answer must be the same sidecar entry the CLI writes: %+v", e)
	}
	if len(rig.staged) != 1 {
		t.Fatalf("one relay expected, got %d", len(rig.staged))
	}
	w = webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, stepAnswerBody(row.ID, 2, row.OptionsHash))
	if w.Code != http.StatusOK || len(rig.staged) != 1 {
		t.Fatalf("repeat: %d %s staged=%d", w.Code, w.Body.String(), len(rig.staged))
	}
}

func TestWebStepAnswerStaleOptionsHashIs409(t *testing.T) {
	s, rig, row := stepsServer(t)
	w := webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, stepAnswerBody(row.ID, 1, "deadbeef00000000"))
	if w.Code != http.StatusConflict {
		t.Fatalf("stale hash: %d %s", w.Code, w.Body.String())
	}
	if ownerask.ReadAnswers().Answers[row.ID].Answered || len(rig.staged) != 0 {
		t.Fatal("a stale hash must record and relay nothing")
	}
	if w = webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, stepAnswerBody(row.ID, 1, "")); w.Code != http.StatusConflict {
		t.Fatalf("missing hash: %d", w.Code)
	}
}

func TestWebStepAnswerReadScopeDeviceIs403(t *testing.T) {
	s, rig, row := stepsServer(t)
	token, _, err := mintDeviceTokenWithScope("reader", "read")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/steps/answer", "/api/steps/done"} {
		w := webReq(t, s, "POST", path, token, stepAnswerBody(row.ID, 1, row.OptionsHash))
		if !webRouteBlockedByScope(w) {
			t.Fatalf("%s: read device must be scope-blocked, got %d %s", path, w.Code, w.Body.String())
		}
	}
	if w := webReq(t, s, "GET", "/api/steps", token, ""); w.Code != http.StatusOK {
		t.Fatalf("a read device may list steps: %d", w.Code)
	}
	if ownerask.ReadAnswers().Answers[row.ID].Answered || len(rig.staged) != 0 {
		t.Fatal("a blocked answer must record nothing")
	}
}

func TestWebStepAnswerNeedsAllowDispatch(t *testing.T) {
	_, _, row := stepsServer(t)
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	w := webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, stepAnswerBody(row.ID, 1, row.OptionsHash))
	if w.Code != http.StatusForbidden {
		t.Fatalf("dispatch off: %d", w.Code)
	}
}

func TestWebStepAnswerRangeAndUnknown(t *testing.T) {
	s, _, row := stepsServer(t)
	if w := webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, stepAnswerBody(row.ID, 9, row.OptionsHash)); w.Code != http.StatusBadRequest {
		t.Fatalf("out of range: %d %s", w.Code, w.Body.String())
	}
	if w := webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, stepAnswerBody("t-nope", 1, "x")); w.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d %s", w.Code, w.Body.String())
	}
}

func TestWebStepDoneIsIdempotent(t *testing.T) {
	s, _, row := stepsServer(t)
	for i := 0; i < 2; i++ {
		w := webReq(t, s, "POST", "/api/steps/done", s.cfg.Token, fmt.Sprintf(`{"id":%q}`, row.ID))
		if w.Code != http.StatusOK {
			t.Fatalf("done #%d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if p := stepAnswers(t); len(p.OwnerSteps) != 0 {
		t.Fatalf("step must be done: %+v", p.OwnerSteps)
	}
}

// The request body (here a marker in an extra field and an unknown id) never
// reaches the process logs or stderr.
func TestWebStepRoutesNeverLogTheRequestBody(t *testing.T) {
	s, _, row := stepsServer(t)
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	const marker = "SECRET-MARKER-9f3a"
	webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token,
		fmt.Sprintf(`{"id":%q,"option_index":1,"options_hash":%q,"note":%q}`, row.ID, row.OptionsHash, marker))
	webReq(t, s, "POST", "/api/steps/answer", s.cfg.Token, `{"id":"`+marker+`","option_index":1,"options_hash":"x"}`)
	webReq(t, s, "POST", "/api/steps/done", s.cfg.Token, `{"id":"`+marker+`"}`)
	if strings.Contains(buf.String(), marker) || strings.Contains(buf.String(), "Wait a day") {
		t.Fatalf("log leaked request or option text: %q", buf.String())
	}
}

func TestOwnerStepRelayStatusesMatchContract(t *testing.T) {
	var v struct {
		S []string `json:"owner_step_relay_statuses"`
	}
	b, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "owner_step_relay_statuses",
		[]string{ownerask.RelayStaged, ownerask.RelayDelivered, ownerask.RelayFailed, ownerask.RelayGaveUp, "none"}, v.S)
}
