package workflowingress_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/workflowingress"
)

func TestFixtureWebsiteStagesFeedback(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	state := filepath.Join(t.TempDir(), "state")
	key := []byte("fixture-only-secret-32-minimum-length")
	handler, err := workflowingress.New(workflowingress.Config{
		Dir: state, Source: "fixture", Project: "sample-project", Workflow: "intake@1", Secret: key,
	})
	if err != nil {
		t.Fatal(err)
	}
	gateway := httptest.NewServer(handler)
	defer gateway.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `<form method="post"><label>Feedback <textarea name="message"></textarea></label><button>Send</button></form>`)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		body, _ := json.Marshal(map[string]any{
			"schema_version": 1, "id": "form-1", "source": "fixture", "type": "feedback",
			"payload": map[string]string{"message": r.FormValue("message")},
		})
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, gateway.URL+"/v1/events", strings.NewReader(string(body)))
		if err != nil {
			http.Error(w, "request failed", http.StatusInternalServerError)
			return
		}
		mac := hmac.New(sha256.New, key)
		mac.Write(body)
		req.Header.Set("X-Commandem-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		req.Header.Set("Content-Type", "application/json")
		res, err := gateway.Client().Do(req)
		if err != nil {
			http.Error(w, "gateway unavailable", http.StatusBadGateway)
			return
		}
		defer res.Body.Close()
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
	}))
	defer site.Close()

	page, err := site.Client().Get(site.URL)
	if err != nil {
		t.Fatal(err)
	}
	markup, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != 200 || !strings.Contains(string(markup), `<form method="post">`) ||
		strings.Contains(string(markup), string(key)) {
		t.Fatalf("unexpected fixture page: %s", markup)
	}

	var previous string
	for range 2 {
		res, err := site.Client().PostForm(site.URL, url.Values{"message": {"Add a keyboard shortcut"}})
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 202 || (previous != "" && string(body) != previous) {
			t.Fatalf("unexpected submission result: %d %s %v", res.StatusCode, body, err)
		}
		previous = string(body)
	}
	files, err := filepath.Glob(filepath.Join(state, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("wanted one staged record: %v %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var staged struct {
		Project  string
		Workflow string
		Event    struct {
			Payload struct{ Message string }
		}
		Receipt json.RawMessage
	}
	if err := json.Unmarshal(data, &staged); err != nil {
		t.Fatal(err)
	}
	if staged.Project != "sample-project" || staged.Workflow != "intake@1" ||
		staged.Event.Payload.Message != "Add a keyboard shortcut" ||
		string(staged.Receipt) != strings.TrimSpace(previous) {
		t.Fatalf("independent readback differs: %s", data)
	}
}
