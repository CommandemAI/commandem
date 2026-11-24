package workflowingress

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPendingReviewOperatorList(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	config := Config{
		Dir: filepath.Join(t.TempDir(), "state"), Source: "website",
		Project: "fixture-project", Workflow: "intake@1", Secret: bytes.Repeat([]byte("k"), 32),
	}
	post := func(destination Config, id string) string {
		t.Helper()
		handler, err := New(destination)
		if err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"schema_version":1,"id":%q,"source":%q,"type":"feedback","payload":{"message":"private fixture"}}`, id, destination.Source)
		r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		mac := hmac.New(sha256.New, destination.Secret)
		fmt.Fprint(mac, body)
		r.Header.Set("X-Commandem-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var accepted receipt
		if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &accepted) != nil || accepted.ID == "" {
			t.Fatalf("could not stage fixture: %d %s", w.Code, w.Body)
		}
		return accepted.ID
	}

	want := []string{post(config, "event-one"), post(config, "event-two")}
	slices.Sort(want)
	foreign := config
	foreign.Project = "foreign-project"
	foreignID := post(foreign, "other-project")
	foreign = config
	foreign.Workflow = "intake@2"
	foreignRevisionID := post(foreign, "other-revision")
	foreign = config
	foreign.Source = "other-source"
	foreignSourceID := post(foreign, "other-source")

	const operator = "fixture-operator-key-000000000000"
	config.OperatorToken = []byte(operator)
	handler, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	get := func(handler http.Handler, method, token, query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/v1/reviews/pending"+query, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, token := range []string{"", "wrong-token", string(config.Secret)} {
		w := get(handler, http.MethodGet, token, "")
		if w.Code != http.StatusUnauthorized {
			t.Errorf("non-operator status = %d, want 401", w.Code)
		}
		if strings.Contains(w.Body.String(), want[0]) || strings.Contains(w.Body.String(), "private fixture") {
			t.Error("non-operator response exposed private data")
		}
	}
	if w := get(handler, http.MethodPost, operator, ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("review mutation status = %d, want 405", w.Code)
	}
	for _, query := range []string{"?limit=0", "?limit=101", "?cursor=invalid", "?project=foreign-project", "?limit=1&limit=2"} {
		if w := get(handler, http.MethodGet, operator, query); w.Code != http.StatusBadRequest {
			t.Errorf("invalid list query %q returned %d", query, w.Code)
		}
	}

	query := "?limit=1"
	for i, id := range want {
		w := get(handler, http.MethodGet, operator, query)
		var page struct {
			Version int `json:"schema_version"`
			Reviews []struct {
				ID       string `json:"receipt_id"`
				Status   string `json:"status"`
				Project  string `json:"project"`
				Workflow string `json:"workflow"`
			} `json:"reviews"`
			Next string `json:"next_cursor"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil ||
			page.Version != 1 || len(page.Reviews) != 1 {
			t.Fatalf("invalid page: %d %s", w.Code, w.Body)
		}
		row := page.Reviews[0]
		if row.ID != id || row.Status != "pending_review" || row.Project != config.Project || row.Workflow != config.Workflow {
			t.Errorf("unexpected review row: %+v", row)
		}
		if w.Header().Get("Cache-Control") != "no-store" || (page.Next != "") != (i == 0) {
			t.Fatalf("wrong caching or pagination: %v %s", w.Header(), w.Body)
		}
		for _, private := range []string{"private fixture", "payload", "fingerprint", "event-one", "event-two",
			"foreign-project", foreignID, foreignRevisionID, foreignSourceID, operator} {
			if strings.Contains(w.Body.String(), private) {
				t.Errorf("operator list exposed data outside its metadata scope")
			}
		}
		query = "?limit=1&cursor=" + page.Next
	}

	config.OperatorToken = nil
	withoutOperator, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if w := get(withoutOperator, http.MethodGet, operator, ""); w.Code != http.StatusNotFound {
		t.Errorf("unconfigured operator list status = %d, want 404", w.Code)
	}
	config.OperatorToken = config.Secret
	if _, err := New(config); err == nil {
		t.Error("same credential must not grant both roles")
	}
}
