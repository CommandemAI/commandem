package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/contract"
)

// The approval success was already {ok,id,decision}, while the dispatch
// registry incorrectly claimed its {ok,error} contract covered this route.
// Drive the real handler and synthetic owning gate before inspecting that
// declaration, so a missing new type cannot masquerade as a runtime failure.
func TestApprovalDecisionContractMatchesRealSuccess(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(key, home)
	}
	s := newTestWebServer(t)
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("cm-contract-%d-%d.sock", os.Getpid(), time.Now().UnixNano()))
	listener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close(); _ = os.Remove(sock) })
	type delivery struct {
		message map[string]string
		err     error
	}
	received := make(chan delivery, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			received <- delivery{err: err}
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		var message map[string]string
		err = json.NewDecoder(conn).Decode(&message)
		if err == nil {
			_, err = conn.Write([]byte("{\"ok\":true}\n"))
		}
		received <- delivery{message, err}
	}()
	const id = "contract-synthetic-approval"
	if err := approvals.Write(approvals.Entry{ID: id, Project: "fixture", Tool: "Bash", Preview: "fixture", Kind: "ask", Socket: sock, Nonce: "synthetic-server-nonce"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { approvals.Remove(id) })
	w := webReq(t, s, http.MethodPost, "/api/approvals/decision", "test-web-token", `{"id":"`+id+`","decision":"allow"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("real approval decision status=%d, expected 200", w.Code)
	}
	var instance map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &instance); err != nil || len(instance) != 3 || instance["ok"] != true || instance["id"] != id || instance["decision"] != "allow" {
		t.Fatal("real handler did not emit the observed {ok,id,decision} success")
	}
	select {
	case receipt := <-received:
		if receipt.err != nil || receipt.message["id"] != id || receipt.message["decision"] != "allow" || receipt.message["nonce"] != "synthetic-server-nonce" {
			t.Fatal("synthetic owning approval gate did not receive the exact decision")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("synthetic owning gate did not terminate")
	}
	var responseSchema []byte
	for _, spec := range contract.Payloads() {
		if spec.ID == "dispatch" && strings.Contains(spec.Description, "/api/approvals/decision") {
			t.Fatal("dispatch contract falsely covers real approval success: declared {ok,error}, observed {ok,id,decision}")
		}
		if spec.ID == "approval_decision_response" {
			responseSchema, err = contract.GenerateSchema(spec)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(responseSchema) == 0 {
		t.Fatal("missing dedicated approval-decision response contract")
	}
	if err := validateAgainstContractSchema(instance, responseSchema); err != nil {
		t.Fatalf("actual approval success fails its dedicated schema: %v", err)
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	}
	if err := json.Unmarshal(responseSchema, &schema); err != nil {
		t.Fatal(err)
	}
	sort.Strings(schema.Required)
	if len(schema.Properties) != 3 || strings.Join(schema.Required, ",") != "decision,id,ok" {
		t.Fatal("approval response contract lost its required decision identity")
	}
	for _, bad := range []map[string]any{{"ok": true}, {"ok": "yes", "id": id, "decision": "allow"}} {
		if err := validateAgainstContractSchema(bad, responseSchema); err == nil {
			t.Fatal("incomplete or wrongly typed approval response passed its schema")
		}
	}
}

func TestMobileNamedResponsesMatchRealPairAndOptions(t *testing.T) {
	validate := func(t *testing.T, id string, raw []byte) {
		t.Helper()
		var instance any
		if err := json.Unmarshal(raw, &instance); err != nil {
			t.Fatal("real handler returned invalid JSON")
		}
		for _, spec := range contract.Payloads() {
			if spec.ID != id {
				continue
			}
			schema, err := contract.GenerateSchema(spec)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateAgainstContractSchema(instance, schema); err != nil {
				t.Fatalf("real %s handler shape differs from its named contract: %v", id, err)
			}
			return
		}
		t.Fatalf("named response contract %s absent", id)
	}
	for _, allowDispatch := range []bool{false, true} {
		t.Run(fmt.Sprintf("pair/server-dispatch-%t", allowDispatch), func(t *testing.T) {
			home := t.TempDir()
			for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
				t.Setenv(key, home)
			}
			s := newTestWebServer(t, func(cfg *webConfig) { cfg.AllowDispatch = allowDispatch })
			code, err := armPairing("fixture-device", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			w := webReq(t, s, http.MethodPost, "/api/pair", "", `{"code":"`+code+`"}`)
			if w.Code != http.StatusOK {
				t.Fatalf("synthetic pair status=%d, expected 200", w.Code)
			}
			validate(t, "pair_response", w.Body.Bytes())
			var result contract.PairResponse
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Name != "fixture-device" || result.Scope != "read" || len(result.Token) != 64 || result.AllowDispatch != allowDispatch {
				t.Fatal("pair response lost token/scope or confused device and server authority")
			}
			denied := webReq(t, s, http.MethodPost, "/api/dispatch", result.Token, `{"action":"kill","flags":{"run":"fixture-run"}}`)
			if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), deviceScopeDeniedMessage) {
				t.Fatal("read-scoped pair did not preserve the server's mutation denial reason")
			}
			stored, err := os.ReadFile(devicesPath())
			if err != nil || strings.Contains(string(stored), result.Token) {
				t.Fatal("synthetic paired token was stored in plaintext")
			}
		})
	}
	t.Run("chat-options", func(t *testing.T) {
		home := t.TempDir()
		for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME"} {
			t.Setenv(key, home)
		}
		received := make(chan struct{}, 1)
		catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/models" {
				http.Error(w, "fixture only serves model metadata", http.StatusNotFound)
				return
			}
			received <- struct{}{}
			_, _ = w.Write([]byte(`{"data":[{"id":"fixture-model"}]}`))
		}))
		defer catalog.Close()
		t.Setenv("COMMANDEM_LOCAL_LLM_URL", catalog.URL)
		s := newTestWebServer(t)
		w := webReq(t, s, http.MethodGet, "/api/chat/options", "test-web-token", "")
		if w.Code != http.StatusOK {
			t.Fatalf("real chat-options status=%d, expected 200", w.Code)
		}
		validate(t, "chat_options", w.Body.Bytes())
		select {
		case <-received:
		default:
			t.Fatal("real options handler did not use the local fake catalog")
		}
		var result contract.ChatOptionsResponse
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Providers) < 5 {
			t.Fatal("real provider catalog lost its typed options")
		}
		for _, provider := range result.Providers {
			if provider.ID == "local" {
				for _, model := range provider.Models {
					if model == "fixture-model" {
						return
					}
				}
			}
		}
		t.Fatal("named response lost fake local model metadata")
	})
}
