package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListLocalModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "qwen2.5-coder:32b"}, {"id": "llama3.2:3b"}, {"id": ""}},
		})
	}))
	defer srv.Close()

	got, err := ListLocalModels(context.Background(), srv.URL+"/v1")
	if err != nil {
		t.Fatalf("ListLocalModels: %v", err)
	}
	// The empty id is dropped -- a server can legally return junk.
	if len(got) != 2 || got[0] != "qwen2.5-coder:32b" || got[1] != "llama3.2:3b" {
		t.Fatalf("got %v", got)
	}
}

func TestListLocalModelsUnreachable(t *testing.T) {
	if _, err := ListLocalModels(context.Background(), "http://127.0.0.1:1/v1"); err == nil {
		t.Fatal("want an error from a dead server, got nil")
	}
}

// The picker's whole value is telling the user, BEFORE they choose, whether a
// model will actually be preferred over the fixed-small on-device one. That
// promise is only true if TierForModel/BeatsOnDevice agree with the router's
// own localLeanCovers rule -- so pin the pairing.
func TestTierAndOnDevicePromotionAgreeWithRouter(t *testing.T) {
	t.Setenv("COMMANDEM_SYSTEM_RAM_GB", "128") // all listed fixtures fit this explicit budget
	cases := []struct {
		model      string
		wantTier   string
		beatsApple bool
	}{
		{"qwen2.5-coder:32b", "high", true},
		{"qwen3:30b-a3b", "high", true},
		{"mistral:7b-instruct", "medium", true},
		{"llama3.2:3b", "low", false},
		{"some-unknown-model", "medium", true}, // unknown -> assume mid-capable
	}
	t.Setenv("HOME", t.TempDir()) // isolate the grade cache: measured tiers must not leak in
	for _, c := range cases {
		if got := TierForModel(c.model); got != c.wantTier {
			t.Errorf("TierForModel(%q) = %q, want %q", c.model, got, c.wantTier)
		}
		if got := BeatsOnDevice(TierForModel(c.model)); got != c.beatsApple {
			t.Errorf("BeatsOnDevice(%q) = %v, want %v", c.model, got, c.beatsApple)
		}
		// The claim the picker prints must match what the router actually does:
		// a promoted tier is exactly one that covers the cost-first band.
		t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
		t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", c.model)
		t.Setenv("COMMANDEM_LOCAL_LLM_TIER", "")
		if got := localLeanCovers("low"); got != c.beatsApple {
			t.Errorf("router disagrees with the picker for %q: localLeanCovers(low)=%v, picker said %v",
				c.model, got, c.beatsApple)
		}
	}
}

func TestLocalServerName(t *testing.T) {
	if got := LocalServerName("http://localhost:11434/v1"); got != "ollama" {
		t.Errorf("got %q", got)
	}
	if got := LocalServerName("http://example.com/v1"); got != "" {
		t.Errorf("unknown server should be unlabeled, got %q", got)
	}
}
