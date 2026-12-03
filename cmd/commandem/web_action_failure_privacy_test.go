package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestWebActionFailurePrivacy(t *testing.T) {
	t.Run("comments write", func(t *testing.T) {
		setupWebCommentProject(t)
		s := newTestWebServer(t)
		token, _, err := mintDeviceToken("fixture phone")
		if err != nil {
			t.Fatal(err)
		}
		const target = `"kind":"mission","project_id":"Demo","object_id":"m-deadbeef","body":"fixture"`
		assertWebActionFailure(t, webReq(t, s, http.MethodPost, "/api/comments", token, "{"+target+`,"parent_id":"missing"}`), http.StatusBadRequest,
			map[string]any{"error": "reply parent is missing, deleted, or belongs to another thread"})
		blocked := collabsync.DefaultNativeStore().Path() + ".lck"
		if err := os.Remove(blocked); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(blocked, 0o700); err != nil {
			t.Fatal(err)
		}
		assertWebActionFailure(t, webReq(t, s, http.MethodPost, "/api/comments", token, "{"+target+"}"), http.StatusBadRequest,
			map[string]any{"error": "Could not save the comment. Reload the thread and try again."})
	})
	t.Run("step answer", func(t *testing.T) {
		s, _, row := stepsServer(t)
		t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", filepath.Base(ownerask.AnswersPath()))
		assertWebActionFailure(t, webReq(t, s, http.MethodPost, "/api/steps/answer", s.cfg.Token, stepAnswerBody(row.ID, 1, row.OptionsHash)), http.StatusInternalServerError,
			map[string]any{"ok": false, "id": row.ID, "error": "Could not finish saving the answer. Reload the step and repeat the same choice if it is still open."})
	})
	t.Run("step done", func(t *testing.T) {
		s, _, row := stepsServer(t)
		lockRoot := support.Path("roadmap_locks")
		if err := os.Rename(lockRoot, lockRoot+".fixture"); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.WriteFile(lockRoot, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		assertWebActionFailure(t, webReq(t, s, http.MethodPost, "/api/steps/done", s.cfg.Token, fmt.Sprintf(`{"id":%q}`, row.ID)), http.StatusInternalServerError,
			map[string]any{"ok": false, "id": row.ID, "error": "Could not mark the step done. Reload the step and try again if it is still open."})
	})
	t.Run("admiral say", func(t *testing.T) {
		admiralWebFixture(t, true, "idle")
		s := newTestWebServer(t)
		dir := announce.NamedDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, ".mailbox.lck"), 0o700); err != nil {
			t.Fatal(err)
		}
		assertWebActionFailure(t, webReq(t, s, http.MethodPost, "/api/admiral/say", s.cfg.Token, `{"text":"fixture"}`), http.StatusConflict,
			map[string]any{"ok": false, "schema_version": float64(1), "error": "Could not send the note. Open the Admiral in Commandem and check for it before trying again."})
	})
}

func assertWebActionFailure(t *testing.T, response *httptest.ResponseRecorder, status int, want map[string]any) {
	t.Helper()
	result := response.Result()
	defer result.Body.Close()
	if result.StatusCode != status {
		t.Fatalf("status = %d, want %d", result.StatusCode, status)
	}
	var got map[string]any
	if err := json.NewDecoder(result.Body).Decode(&got); err != nil {
		t.Fatal("failure envelope is not JSON")
	}
	if len(got) != len(want) {
		t.Fatalf("failure envelope has %d fields, want %d", len(got), len(want))
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("field %s deviates from the safe failure envelope (filesystem diagnostic=%t)", key,
				key == "error" && strings.Contains(fmt.Sprint(got[key]), os.Getenv("COMMANDEM_HOME")))
		}
	}
}
