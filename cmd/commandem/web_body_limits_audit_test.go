package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAuditChatBodyIsBoundedBeforeDispatch(t *testing.T) {
	roleFixture(t, "")
	s := newTestWebServer(t)
	for _, kind := range []string{"message", "trailing-space"} {
		body := `{"project":"audit-nonexistent-project","message":"x"}`
		if kind == "message" {
			raw, _ := json.Marshal(map[string]string{"project": "audit-nonexistent-project", "message": strings.Repeat("x", (2<<20)+1)})
			body = string(raw)
		} else {
			body += strings.Repeat(" ", (2<<20)+1)
		}
		w := webReq(t, s, http.MethodPost, "/api/chat", "test-web-token", body)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s body not bounded before project/provider work: status=%d", kind, w.Code)
		}
	}
	w := webReq(t, s, http.MethodPost, "/api/chat", "test-web-token", `{"project":"audit-nonexistent-project","message":"small"}`)
	if w.Code != http.StatusNotFound {
		t.Errorf("small valid decode changed: status=%d", w.Code)
	}
}

func TestAuditPairBodyLimitPreservesOneTimeCode(t *testing.T) {
	roleFixture(t, "")
	s := newTestWebServer(t)
	code, err := armPairing("fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{"code": code, "name": "fixture", "padding": strings.Repeat("x", 16<<10)})
	w := webReq(t, s, http.MethodPost, "/api/pair", "", string(raw))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized pairing body accepted: status=%d", w.Code)
	}
	good, _ := json.Marshal(map[string]string{"code": code, "name": "fixture"})
	w = webReq(t, s, http.MethodPost, "/api/pair", "", string(good))
	if w.Code != http.StatusOK {
		t.Errorf("body refusal consumed the owner's code: status=%d", w.Code)
	}
}

func TestAuditPreflightBodyLimitPreservesProof(t *testing.T) {
	roleFixture(t, "")
	s := newTestWebServer(t)
	_, proof, err := armPairingWithPreflight("fixture", time.Minute, deviceScopeRead)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{"proof": proof, "padding": strings.Repeat("x", 16<<10)})
	w := webReq(t, s, http.MethodPost, "/api/pair/preflight", "", string(raw))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized preflight accepted: status=%d", w.Code)
	}
	good, _ := json.Marshal(map[string]string{"proof": proof})
	w = webReq(t, s, http.MethodPost, "/api/pair/preflight", "", string(good))
	if w.Code != http.StatusNoContent {
		t.Errorf("proof changed: status=%d", w.Code)
	}
}

func TestAuditDecisionBodiesAreBoundedBeforeLookup(t *testing.T) {
	roleFixture(t, "")
	s := newTestWebServer(t)
	raw, _ := json.Marshal(map[string]string{"padding": strings.Repeat("x", (2<<20)+1)})
	for _, path := range []string{"/api/approvals/decision", "/api/chat/decision"} {
		w := webReq(t, s, http.MethodPost, path, "test-web-token", string(raw))
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("unbounded decision body at %s: status=%d", path, w.Code)
		}
	}
}

func TestAuditPairingRejectsTrailingJSONBeforeConsumingCode(t *testing.T) {
	roleFixture(t, "")
	s := newTestWebServer(t)
	code, err := armPairing("fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{"code": code, "name": "fixture"})
	w := webReq(t, s, http.MethodPost, "/api/pair", "", string(raw)+` {"extra":true}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("trailing JSON accepted: status=%d", w.Code)
	}
	w = webReq(t, s, http.MethodPost, "/api/pair", "", string(raw))
	if w.Code != http.StatusOK {
		t.Errorf("invalid trailing JSON consumed code: status=%d", w.Code)
	}
}
