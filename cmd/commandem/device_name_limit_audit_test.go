package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/store"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAuditDeviceNameLimitPreservesPairingCapability(t *testing.T) {
	roleFixture(t, "")
	s := newTestWebServer(t)
	code, err := armPairing("fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{"code": code, "name": strings.Repeat("x", 129)})
	w := webReq(t, s, http.MethodPost, "/api/pair", "", string(raw))
	if w.Code != http.StatusBadRequest {
		t.Errorf("oversized device name accepted: status=%d", w.Code)
	}
	raw, _ = json.Marshal(map[string]string{"code": code, "name": strings.Repeat("📱", 128)})
	w = webReq(t, s, http.MethodPost, "/api/pair", "", string(raw))
	if w.Code != http.StatusOK {
		t.Errorf("name refusal consumed code or rejected 128 Unicode characters: status=%d", w.Code)
	}
}

func TestAuditDeviceNameLimitAppliesAtOwnerEntryPoints(t *testing.T) {
	roleFixture(t, "")
	code, err := armPairing("fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := armPairingWithPreflight(strings.Repeat("x", 129), time.Minute, deviceScopeRead); err == nil {
		t.Error("oversized owner pairing name accepted")
	}
	if _, _, ok := consumePairing(code); !ok {
		t.Error("invalid owner arm replaced an already armed code")
	}
	if _, _, err := mintDeviceTokenWithScope(strings.Repeat("x", 129), deviceScopeRead); err == nil {
		t.Error("oversized direct device name accepted")
	}
}

func TestAuditLegacySuggestedNameCanBeReplacedWithoutBurningCode(t *testing.T) {
	roleFixture(t, "")
	server := newTestWebServer(t)
	code, err := armPairing("fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pairingPath())
	if err != nil {
		t.Fatal(err)
	}
	var legacy pairingState
	if err := json.Unmarshal(data, &legacy); err != nil {
		t.Fatal(err)
	}
	legacy.Name = strings.Repeat("x", 129)
	data, err = json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteAtomic(pairingPath(), data, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{"code": code})
	w := webReq(t, server, http.MethodPost, "/api/pair", "", string(raw))
	if w.Code != http.StatusBadRequest {
		t.Errorf("oversized legacy suggested name accepted: status=%d", w.Code)
	}
	raw, _ = json.Marshal(map[string]string{"code": code, "name": "fixture"})
	w = webReq(t, server, http.MethodPost, "/api/pair", "", string(raw))
	if w.Code != http.StatusOK {
		t.Errorf("legacy name refusal consumed code: status=%d", w.Code)
	}
}
