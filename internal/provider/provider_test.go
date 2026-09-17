package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestProfileRoundTrip(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("PROFILE_TEST_KEY", "fixture-secret-value")
	p := Profile{Name: "sample", Family: "openai-compatible", BaseURL: "http://localhost:1234/v1", CredentialRef: "PROFILE_TEST_KEY", Headers: map[string]string{"X-Project": "fixture"}, Models: []string{"small"}, DefaultModel: "small", Capabilities: Capabilities{true, true}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Get(p.Name)
	if err != nil || !reflect.DeepEqual(got, p) {
		t.Fatalf("round trip: %#v %v", got, err)
	}
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "fixture-secret-value") || !strings.Contains(string(b), "PROFILE_TEST_KEY") {
		t.Fatal("credential storage violated reference contract")
	}
	st, _ := os.Stat(path())
	if st.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %o", st.Mode().Perm())
	}
	p.Name = "another"
	p.CredentialRef = "keychain:API item"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := Credential(p); err == nil {
		t.Fatal("keychain read must fail explicitly")
	}
	ps, err := List()
	if err != nil || len(ps) != 2 || ps[0].Name != "another" {
		t.Fatalf("list: %v %v", ps, err)
	}
	if err := Remove("sample"); err != nil {
		t.Fatal(err)
	}
	if _, err := Get("sample"); err == nil {
		t.Fatal("removed profile remains")
	}
	if err := Remove("missing"); err == nil {
		t.Fatal("missing remove succeeded")
	}
}
func TestProfileRejectsInlineCredentials(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	p := Profile{Name: "sample", Family: "openai-compatible", BaseURL: "http://localhost/v1"}
	for _, ref := range []string{"sk-fixture-secret", "Bearer abc", "ENV=value"} {
		p.CredentialRef = ref
		if err := Save(p); err == nil {
			t.Fatal("accepted literal credential")
		}
	}
	p.CredentialRef = "ENV_KEY"
	p.Headers = map[string]string{"Authorization": "Bearer fixture"}
	if err := Save(p); err == nil {
		t.Fatal("accepted auth header")
	}
	p.Headers = nil
	p.BaseURL = "http://user:password@localhost/v1"
	if err := Save(p); err == nil {
		t.Fatal("accepted URL credentials")
	}
}
func TestProviderDiscoverAndTest(t *testing.T) {
	t.Setenv("PROFILE_TEST_KEY", "fixture-secret-value")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer fixture-secret-value" || r.Header.Get("X-Project") != "fixture" {
			t.Error("missing headers")
		}
		switch r.URL.Path {
		case "/v1/models":
			if r.Method != "GET" {
				t.Error(r.Method)
			}
			w.Write([]byte(`{"data":[{"id":"z"},{"id":"a"},{"id":"a"}]}`))
		case "/v1/chat/completions":
			var body struct {
				Model     string `json:"model"`
				MaxTokens int    `json:"max_tokens"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if r.Method != "POST" || body.Model != "a" || body.MaxTokens != 2 {
				t.Errorf("bad probe: %s %+v", r.Method, body)
			}
			w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := Profile{Name: "sample", Family: "openai-compatible", BaseURL: srv.URL + "/v1/", CredentialRef: "PROFILE_TEST_KEY", Headers: map[string]string{"X-Project": "fixture"}}
	p, err := Discover(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Models, []string{"a", "z"}) || p.DefaultModel != "a" {
		t.Fatalf("discovery: %+v", p)
	}
	result := Test(p)
	if !result.OK || result.Error != "" || calls != 2 {
		t.Fatalf("probe: %+v calls=%d", result, calls)
	}
}
func TestProviderErrorsDoNotEchoSecrets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte("fixture-secret-value"))
	}))
	defer srv.Close()
	p := Profile{Name: "sample", Family: "openai-compatible", BaseURL: srv.URL, DefaultModel: "small"}
	r := Test(p)
	if r.OK || strings.Contains(r.Error, "fixture-secret-value") || !strings.Contains(r.Error, "401") {
		t.Fatalf("unsafe error: %+v", r)
	}
	p.Family = "anthropic"
	if _, err := Discover(p); err == nil {
		t.Fatal("unsupported discovery succeeded")
	}
}
func TestProfileCorruptStorePreserved(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	b := []byte("broken = [\n")
	if err := os.WriteFile(path(), b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Save(Profile{Name: "sample", Family: "gemini", BaseURL: "https://example.invalid"}); err == nil {
		t.Fatal("overwrote corrupt store")
	}
	got, _ := os.ReadFile(path())
	if string(got) != string(b) {
		t.Fatal("corrupt store modified")
	}
}
