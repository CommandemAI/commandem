package main

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func TestWebChatModeContracts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	t.Run("state route", func(t *testing.T) {
		w := webReq(t, s, http.MethodGet, "/api/chat/state", "test-web-token", "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("state without project or session = %d, want 400", w.Code)
		}
	})
	t.Run("modes in options", func(t *testing.T) {
		w := webReq(t, s, http.MethodGet, "/api/chat/options", "test-web-token", "")
		var options struct {
			Providers []struct {
				ID    string                      `json:"id"`
				Modes []contract.ChatProviderMode `json:"modes"`
			} `json:"providers"`
		}
		if w.Code != http.StatusOK {
			t.Fatalf("options = %d", w.Code)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &options); err != nil {
			t.Fatal(err)
		}
		table, err := contract.ChatAgentModes()
		if err != nil {
			t.Fatal(err)
		}
		for _, provider := range options.Providers {
			spec, ok := table.Agents[provider.ID]
			if !ok || len(provider.Modes) != len(table.Modes) {
				t.Errorf("provider %s has an incomplete mode table", provider.ID)
				continue
			}
			for i, row := range provider.Modes {
				if row.ID != table.Modes[i].ID || row.Default != (row.ID == "default") ||
					row.Available != (row.ID != "bypassPermissions" && slices.Contains(spec.Available, row.ID)) || row.Reason != spec.Unavailable[row.ID] {
					t.Errorf("provider %s mode %d = %+v", provider.ID, i, row)
				}
			}
		}
	})
}

func TestWebChatStateUsesObservedLauncherMode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if _, err := registry.Register(registry.ProjectConfig{Name: "xp-state", WorkingDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	row := map[string]any{
		"pid": os.Getpid(), "lstart": workbench.ProcessStart(os.Getpid()),
		"project": "xp-state", "session_id": "xp-session",
		"mode": "plan", "autonomy": "standard", "preset": "plan", "preset_edited": false, "yolo": false,
	}
	s := newTestWebServer(t)
	writeRow := func() {
		t.Helper()
		raw, err := json.Marshal([]map[string]any{row})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(support.InspectionPath("chat_processes.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const path = "/api/chat/state?project=xp-state&session=xp-session"
	writeRow()
	w := webReq(t, s, http.MethodGet, path+"&mode=bypassPermissions", "test-web-token", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mode":"plan"`) {
		t.Fatalf("state = %d %s, want live launcher plan mode", w.Code, w.Body.String())
	}
	row["lstart"] = "stale"
	writeRow()
	w = webReq(t, s, http.MethodGet, path, "test-web-token", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("stale state = %d %s, want 404", w.Code, w.Body.String())
	}
}

func TestWebChatModeOptionsReflectRemoteAdmission(t *testing.T) {
	table, err := contract.ChatAgentModes()
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"codex", "claude", "api:custom", "acp:custom"} {
		t.Run(provider, func(t *testing.T) {
			options := webChatProviderModes(table, provider)
			foundAsk := false
			for _, option := range options {
				if option.ID == "default" && option.Available {
					foundAsk = true
				}
				_, status := remoteChatAutonomy(contract.ChatTurnRequest{Mode: option.ID}, provider)
				if option.Available != (status == 0) {
					t.Errorf("mode %q available = %t, admission status = %d", option.ID, option.Available, status)
				}
			}
			if !foundAsk {
				t.Error("Ask is missing from available modes")
			}
		})
	}
}
