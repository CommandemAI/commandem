package agentpicture

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const fakeKey = "sk-fake-unit-0123456789abcdefghijkl"

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
}

func pngBytes(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestNoneRefusesNamingSetting(t *testing.T) {
	isolate(t)
	c, err := Load()
	if err != nil || c.Provider != ProviderNone {
		t.Fatalf("default must be none: %+v %v", c, err)
	}
	if _, err := Generate(context.Background(), c, "claude-4", "x"); err == nil || !strings.Contains(err.Error(), "image-provider") {
		t.Fatalf("want a refusal naming the setting, got %v", err)
	}
}

func TestConfigRejectsKeyValueAsReference(t *testing.T) {
	isolate(t)
	if err := Save(Config{Provider: ProviderOpenAI, CredentialRef: fakeKey}); err == nil {
		t.Fatal("a key value was accepted as a credential reference")
	} else if strings.Contains(err.Error(), fakeKey) {
		t.Fatal("the error echoed the key")
	}
	if err := Save(Config{Provider: ProviderOpenAI, CredentialRef: "keychain:my-image-key"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.Provider != ProviderOpenAI || c.CredentialRef != "keychain:my-image-key" {
		t.Fatalf("not round-tripped: %+v", c)
	}
}

func TestGenerateGeminiRoundTrip(t *testing.T) {
	isolate(t)
	var gotKey, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath = r.Header.Get("x-goog-api-key"), r.URL.Path
		_, _ = w.Write([]byte(`{"predictions":[{"bytesBase64Encoded":"` + base64.StdEncoding.EncodeToString(pngBytes(t)) + `"}]}`))
	}))
	defer srv.Close()
	t.Setenv(BaseURLEnv, srv.URL)
	t.Setenv("UNIT_IMG_KEY", fakeKey)
	res, err := Generate(context.Background(), Config{Provider: ProviderGemini, CredentialRef: "UNIT_IMG_KEY"}, "claude-4", "a robot")
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != fakeKey || !strings.Contains(gotPath, ":predict") || res.Format != "png" || res.Bytes == 0 {
		t.Fatalf("key %q path %q res %+v", gotKey, gotPath, res)
	}
}

func TestErrorsNeverEchoKeyOrBody(t *testing.T) {
	isolate(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte("bad key " + r.Header.Get("Authorization")))
	}))
	defer srv.Close()
	t.Setenv(BaseURLEnv, srv.URL)
	t.Setenv("UNIT_IMG_KEY", fakeKey)
	_, err := Generate(context.Background(), Config{Provider: ProviderOpenAI, CredentialRef: "UNIT_IMG_KEY"}, "a", "x")
	if err == nil || strings.Contains(err.Error(), fakeKey) || !strings.Contains(err.Error(), "401") {
		t.Fatalf("want an HTTP 401 error without the key: %v", err)
	}
}

func TestNonLoopbackBaseURLIgnored(t *testing.T) {
	t.Setenv(BaseURLEnv, "https://evil.example.com")
	if got := baseURL(ProviderOpenAI); got != "https://api.openai.com" {
		t.Fatalf("a non-loopback override was honored: %s", got)
	}
}

func TestValidateImage(t *testing.T) {
	if _, err := validateImage([]byte("GIF89a....")); err == nil {
		t.Fatal("non-image accepted")
	}
	if _, err := validateImage(append(pngBytes(t), make([]byte, MaxImageBytes)...)); err == nil {
		t.Fatal("oversized accepted")
	}
	if f, err := validateImage(pngBytes(t)); err != nil || f != "png" {
		t.Fatalf("%q %v", f, err)
	}
}
