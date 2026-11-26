package e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeImageKey = "sk-fake-e2e-not-a-real-key-0123456789abcdef"

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func genSetup(t *testing.T) *cli {
	t.Helper()
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "claude-4", "--role", "builder", "--agent", "claude", "--model", "sonnet", "--in-process"); code != 0 {
		t.Fatalf("join: %s", e)
	}
	return c
}

func TestProfileGenerateNoneRefusesAndNamesSetting(t *testing.T) {
	c := genSetup(t)
	for _, args := range [][]string{
		{"profile", "generate", "claude-4", "--prompt", "a robot", "--dry-run"},
		{"profile", "generate", "claude-4", "--prompt", "a robot"},
	} {
		out, e, code := c.run(args...)
		if code == 0 || out != "" || !strings.HasPrefix(e, "commandem: ") || !strings.Contains(e, "image-provider") {
			t.Fatalf("provider none must refuse on stderr naming the setting: %d %q %q", code, out, e)
		}
	}
}

func TestProfileGenerateDryRunShowsProviderAndCost(t *testing.T) {
	c := genSetup(t)
	if _, e, code := c.run("profile", "image-provider", "openai", "--credential-ref", "E2E_IMG_KEY"); code != 0 {
		t.Fatal(e)
	}
	out, e, code := c.run("profile", "generate", "claude-4", "--prompt", "a robot", "--dry-run", "--json")
	if code != 0 {
		t.Fatal(e)
	}
	var r struct {
		Generation struct {
			DryRun bool `json:"dry_run"`
			Plan   struct {
				Provider string  `json:"provider"`
				Model    string  `json:"model"`
				USD      float64 `json:"estimated_cost_usd"`
				Source   string  `json:"price_source"`
			} `json:"plan"`
		} `json:"generation"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || !r.Generation.DryRun || r.Generation.Plan.Provider != "openai" ||
		r.Generation.Plan.USD <= 0 || r.Generation.Plan.Source == "" || r.Generation.Plan.Model == "" {
		t.Fatalf("dry run plan: %v\n%s", err, out)
	}
	if got := profileList(t, c, "claude-4"); got[0].Picture.Kind == "image" {
		t.Fatal("dry run changed the picture")
	}
}

func fakeProvider(t *testing.T, status int, body func() string, gotAuth *string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body()))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestProfileGenerateRoundTripSavesAndNeverLeaksKey(t *testing.T) {
	c := genSetup(t)
	var auth string
	okBody := func() string {
		return `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(tinyPNG(t)) + `"}]}`
	}
	srv := fakeProvider(t, 200, okBody, &auth)
	if _, e, code := c.run("profile", "image-provider", "openai", "--credential-ref", "E2E_IMG_KEY"); code != 0 {
		t.Fatal(e)
	}
	env := []string{"E2E_IMG_KEY=" + fakeImageKey, "COMMANDEM_IMAGE_BASE_URL=" + srv.URL}
	out, e, code := c.runEnv(env, "profile", "generate", "claude-4", "--prompt", "a friendly robot", "--json")
	if code != 0 {
		t.Fatalf("generate: %s", e)
	}
	if auth != "Bearer "+fakeImageKey {
		t.Fatalf("the provider did not receive the key: %q", auth)
	}
	got := profileList(t, c, "claude-4")
	if got[0].Picture.Kind != "image" || !strings.Contains(got[0].Picture.Path, "agent-pictures") {
		t.Fatalf("picture not set: %+v", got[0].Picture)
	}
	if st, err := os.Stat(got[0].Picture.Path); err != nil || st.Size() == 0 {
		t.Fatalf("image not saved: %v", err)
	}
	all := out + e
	_ = filepath.Walk(c.home, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() && info.Size() < 1<<20 {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), fakeImageKey) {
				t.Errorf("the key was written to %s", p)
			}
		}
		return nil
	})
	if strings.Contains(all, fakeImageKey) {
		t.Fatal("the key appeared in output")
	}
}

func TestProfileGenerateRefusesBadResponses(t *testing.T) {
	for name, body := range map[string]func() string{
		"not an image": func() string {
			return `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString([]byte("hello world")) + `"}]}`
		},
		"oversized": func() string {
			return `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(append(tinyPNG(t), make([]byte, 9<<20)...)) + `"}]}`
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := genSetup(t)
			var auth string
			srv := fakeProvider(t, 200, body, &auth)
			if _, e, code := c.run("profile", "image-provider", "openai", "--credential-ref", "E2E_IMG_KEY"); code != 0 {
				t.Fatal(e)
			}
			_, e, code := c.runEnv([]string{"E2E_IMG_KEY=" + fakeImageKey, "COMMANDEM_IMAGE_BASE_URL=" + srv.URL},
				"profile", "generate", "claude-4", "--prompt", "x")
			if code == 0 || !strings.HasPrefix(e, "commandem: ") || strings.Contains(e, fakeImageKey) {
				t.Fatalf("must refuse: %d %q", code, e)
			}
			if got := profileList(t, c, "claude-4"); got[0].Picture.Kind == "image" {
				t.Fatal("a bad image became the picture")
			}
		})
	}
}

func TestProfileGenerateRefusedInsideAgentRunAndPlugin(t *testing.T) {
	c := genSetup(t)
	if _, e, code := c.run("profile", "image-provider", "openai"); code != 0 {
		t.Fatal(e)
	}
	for _, v := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		_, e, code := c.runEnv([]string{v}, "profile", "generate", "claude-4", "--prompt", "x", "--dry-run")
		if code == 0 || !strings.Contains(e, "refused") {
			t.Fatalf("%s must refuse: %d %q", v, code, e)
		}
	}
}

func TestProfileGenerateLocalCommand(t *testing.T) {
	c := genSetup(t)
	if _, e, code := c.run("profile", "image-provider", "local"); code != 0 {
		t.Fatal(e)
	}
	_, e, code := c.run("profile", "generate", "claude-4", "--prompt", "x")
	if code == 0 || !strings.Contains(e, "command") {
		t.Fatalf("local without a command must refuse: %d %q", code, e)
	}
	dir := t.TempDir()
	img := filepath.Join(dir, "src.png")
	if err := os.WriteFile(img, tinyPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "gen.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat > /dev/null\ncp '"+img+"' \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, e, code := c.run("profile", "image-provider", "local", "--command", script); code != 0 {
		t.Fatal(e)
	}
	if _, e, code := c.run("profile", "generate", "claude-4", "--prompt", "x"); code != 0 {
		t.Fatalf("local generate: %s", e)
	}
	if got := profileList(t, c, "claude-4"); got[0].Picture.Kind != "image" {
		t.Fatalf("picture not set: %+v", got[0].Picture)
	}
}
