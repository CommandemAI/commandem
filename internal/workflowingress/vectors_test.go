package workflowingress

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The server must accept exactly what the SDK signs. The vectors are read
// from the SDK's own file; there is no second copy.
func TestSDKWireVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "sdk", "workflow", "testdata", "wire-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Header      string                                               `json:"signature_header"`
		Path        string                                               `json:"path"`
		ContentType string                                               `json:"content_type"`
		Key         string                                               `json:"key"`
		Cases       []struct{ Name, Source, ID, Body, Signature string } `json:"cases"`
		RejectedIDs []string                                             `json:"rejected_ids"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Cases) == 0 {
		t.Fatalf("bad vectors: %v", err)
	}
	send := func(h http.Handler, body, sig string) int {
		r := httptest.NewRequest(http.MethodPost, v.Path, strings.NewReader(body))
		r.Header.Set("Content-Type", v.ContentType)
		r.Header.Set(v.Header, sig)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range v.Cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			h, err := New(Config{Dir: filepath.Join(t.TempDir(), "s"), Source: c.Source, Project: "p",
				Workflow: "w@1", Secret: []byte(v.Key)})
			if err != nil {
				t.Fatal(err)
			}
			if code := send(h, c.Body, c.Signature); code != http.StatusAccepted {
				t.Fatalf("vector rejected: %d", code)
			}
			if code := send(h, c.Body+" ", c.Signature); code != http.StatusUnauthorized {
				t.Fatalf("altered body accepted: %d", code)
			}
		})
	}
	// Ids the SDK refuses to send must also be refused by the server.
	c := v.Cases[0]
	h, _ := New(Config{Dir: filepath.Join(t.TempDir(), "s"), Source: c.Source, Project: "p", Workflow: "w@1", Secret: []byte(v.Key)})
	for _, id := range v.RejectedIDs {
		body := fmt.Sprintf(`{"schema_version":1,"id":%q,"source":%q,"type":"feedback","payload":{"message":"m"}}`, id, c.Source)
		if code := send(h, body, signBody([]byte(v.Key), body)); code != http.StatusBadRequest {
			t.Errorf("rejected id %q returned %d, want 400", id, code)
		}
	}
}
