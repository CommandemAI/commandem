package e2e

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/playstore"
	"github.com/CommandemAI/commandem/internal/playstore/playfake"
)

func storePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 180
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestStoreScreenshotsVerb: a capture that breaks Play's phone rule exits 1
// and says why; a good one passes and --apply writes manifest.json.
func TestStoreScreenshotsVerb(t *testing.T) {
	c := newCLI(t)
	bad := t.TempDir()
	storePNG(t, filepath.Join(bad, "phone", "01-chat-dark.png"), 1080, 2400) // 2.22:1, not 9:16
	storePNG(t, filepath.Join(bad, "phone", "02-status-dark.png"), 1080, 2400)
	out, _, code := c.run("store", "screenshots", bad)
	if code != 1 || !strings.Contains(out, "9:16") || !strings.Contains(out, "dry run") {
		t.Fatalf("bad set: code=%d out=%s", code, out)
	}
	good := t.TempDir()
	storePNG(t, filepath.Join(good, "phone", "01-chat-dark.png"), 1080, 1920)
	storePNG(t, filepath.Join(good, "phone", "02-status-dark.png"), 1080, 1920)
	out, stderr, code := c.run("store", "screenshots", good, "--apply", "--app-version", "1.2.0", "--git-commit", "abc123", "--json")
	if code != 0 {
		t.Fatalf("good set: code=%d out=%s err=%s", code, out, stderr)
	}
	var env struct {
		S struct {
			Manifest playstore.Manifest `json:"manifest"`
		} `json:"store_screenshots"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || !env.S.Manifest.OK || env.S.Manifest.GitCommit != "abc123" {
		t.Fatalf("json: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(good, "manifest.json")); err != nil {
		t.Fatal("manifest.json not written")
	}
}

// TestStorePlayUploadVerb drives the real binary against the fake Play API:
// a dry run reads only and prints the manual checklist, --execute is refused
// in an agent run, and a confirmed --execute pushes and writes a receipt.
func TestStorePlayUploadVerb(t *testing.T) {
	c := newCLI(t)
	f := playfake.New("ai.commandem")
	defer f.Close()
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	f.PublicKey = &priv.PublicKey
	key := filepath.Join(c.home, "key.json")
	os.WriteFile(key, f.ServiceAccountJSON(priv), 0o600)

	src := filepath.Join(c.home, "src")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "app.toml"), []byte("package = \"ai.commandem\"\ndefault_language = \"en-US\"\n[graphics]\nicon = \"icon.png\"\n"), 0o644)
	os.WriteFile(filepath.Join(src, "listing.en-US.toml"), []byte("title = \"Commandem\"\nshort_description = \"s\"\nfull_description = \"f\"\n"), 0o644)
	storePNG(t, filepath.Join(src, "icon.png"), 512, 512)
	cap := filepath.Join(c.home, "cap")
	storePNG(t, filepath.Join(cap, "phone", "01-chat-dark.png"), 1080, 1920)
	storePNG(t, filepath.Join(cap, "phone", "02-status-dark.png"), 1080, 1920)
	if _, e, code := c.run("store", "screenshots", cap, "--apply", "--git-commit", "abc"); code != 0 {
		t.Fatalf("capture: %s", e)
	}
	env := []string{"COMMANDEM_PLAY_API_BASE=" + f.URL}
	args := []string{"store", "play-upload", cap, "--source", src, "--key-file", key}

	out, stderr, code := c.runEnv(env, args...)
	if code != 0 || !strings.Contains(out, "Manual checklist") || !strings.Contains(out, "Data safety") || !strings.Contains(out, "dry run") {
		t.Fatalf("dry run: code=%d out=%s err=%s", code, out, stderr)
	}
	if m := f.Mutating(); len(m) != 0 {
		t.Fatalf("dry run mutated Play: %v", m)
	}
	out, _, code = c.runEnv(env, append(args, "--json")...)
	var j struct {
		P struct {
			DryRun  bool `json:"dry_run"`
			Pending int  `json:"pending"`
		} `json:"play_upload"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &j) != nil || !j.P.DryRun || j.P.Pending == 0 {
		t.Fatalf("json dry run: %d %s", code, out)
	}

	_, stderr, code = c.runEnv(append(env, "COMMANDEM_AGENT_RUN=1"), append(args, "--execute", "--yes")...)
	if code == 0 || !strings.Contains(stderr, "refused") || f.Commits != 0 {
		t.Fatalf("agent run must be refused: code=%d err=%s", code, stderr)
	}

	out, stderr, code = c.runEnv(env, append(args, "--execute", "--yes")...)
	if code != 0 || f.Commits != 1 || !strings.Contains(out, "receipt") {
		t.Fatalf("execute: code=%d commits=%d out=%s err=%s", code, f.Commits, out, stderr)
	}
	for _, s := range []string{out, stderr} {
		if strings.Contains(s, "SECRET") || strings.Contains(s, "PRIVATE KEY") {
			t.Fatalf("key material in output: %s", s)
		}
	}
}
