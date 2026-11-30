package main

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

func writeOpaquePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// playUploadFixture returns options wired to a fresh fake, a 0600 key file
// and a valid capture manifest.
func playUploadFixture(t *testing.T) (playUploadOpts, *playfake.Fake, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	f := playfake.New("ai.commandem")
	t.Cleanup(f.Close)
	t.Setenv(playAPIBaseEnv, f.URL)
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	f.PublicKey = &priv.PublicKey
	key := filepath.Join(home, "key.json")
	os.WriteFile(key, f.ServiceAccountJSON(priv), 0o600)

	src := filepath.Join(home, "src")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "app.toml"), []byte("package = \"ai.commandem\"\ndefault_language = \"en-US\"\n[contact]\nwebsite = \"https://commandem.ai\"\n[graphics]\nicon = \"icon.png\"\nfeature_graphic = \"fg.png\"\n"), 0o644)
	os.WriteFile(filepath.Join(src, "listing.en-US.toml"), []byte("title = \"Commandem\"\nshort_description = \"s\"\nfull_description = \"f\"\n"), 0o644)
	writeOpaquePNG(t, filepath.Join(src, "icon.png"), 512, 512)
	writeOpaquePNG(t, filepath.Join(src, "fg.png"), 1024, 500)
	cap := filepath.Join(home, "cap")
	for i, n := range []string{"01-chat-dark.png", "02-status-dark.png"} {
		_ = i
		writeOpaquePNG(t, filepath.Join(cap, "phone", n), 1080, 1920)
	}
	m, err := playstore.BuildManifest(cap, playstore.Meta{AppVersion: "1.2.0", GitCommit: "abc"})
	if err != nil || !m.OK {
		t.Fatalf("manifest: %v %+v", err, m.Sets)
	}
	b, _ := json.Marshal(m)
	mp := filepath.Join(cap, "manifest.json")
	os.WriteFile(mp, b, 0o644)
	return playUploadOpts{ManifestArg: mp, SourceDir: src, KeyFile: key, ReceiptDir: filepath.Join(home, "receipts")}, f, key
}

func TestPlayUploadDryRunReadsOnlyAndLeaksNoKey(t *testing.T) {
	o, f, _ := playUploadFixture(t)
	o.JSON = true
	var out, errb bytes.Buffer
	if code := runPlayUpload(o, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if m := f.Mutating(); len(m) != 0 {
		t.Fatalf("dry run mutated Play: %v", m)
	}
	var got struct {
		PlayUpload struct {
			DryRun  bool             `json:"dry_run"`
			Pending int              `json:"pending"`
			Manual  []map[string]any `json:"manual_checklist"`
		} `json:"play_upload"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || !got.PlayUpload.DryRun || got.PlayUpload.Pending == 0 || len(got.PlayUpload.Manual) < 5 {
		t.Fatalf("json: %v %s", err, out.String())
	}
	for _, bad := range []string{"keyid-SECRET-1234", "BEGIN PRIVATE KEY", "fake-access-token"} {
		if strings.Contains(out.String()+errb.String(), bad) {
			t.Fatalf("output leaks %q", bad)
		}
	}
}

func TestPlayUploadExecuteRefusedInAgentRunAndPlugin(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		o, f, _ := playUploadFixture(t)
		t.Setenv(env, "1")
		o.Execute, o.Yes = true, true
		var out, errb bytes.Buffer
		if code := runPlayUpload(o, strings.NewReader("y\n"), &out, &errb); code == 0 || !strings.Contains(errb.String(), "refused") {
			t.Fatalf("%s: want refusal, got %d %q", env, code, errb.String())
		}
		if len(f.Calls) != 0 {
			t.Fatalf("%s: refusal still called the API: %v", env, f.Calls)
		}
		if out.Len() != 0 {
			t.Fatalf("%s: stdout not clean: %q", env, out.String())
		}
	}
}

func TestPlayUploadExecutePromptsThenCommitsAndWritesReceipt(t *testing.T) {
	o, f, _ := playUploadFixture(t)
	o.Execute = true
	var out, errb bytes.Buffer
	if code := runPlayUpload(o, strings.NewReader("n\n"), &out, &errb); code == 0 || f.Commits != 0 {
		t.Fatalf("declined prompt must fail without commit: %d commits=%d", code, f.Commits)
	}
	out.Reset()
	errb.Reset()
	if code := runPlayUpload(o, strings.NewReader("y\n"), &out, &errb); code != 0 || f.Commits != 1 {
		t.Fatalf("exit %d commits=%d: %s", code, f.Commits, errb.String())
	}
	files, _ := filepath.Glob(filepath.Join(o.ReceiptDir, "play-upload-*.json"))
	if len(files) != 1 {
		t.Fatalf("want one receipt, got %v", files)
	}
	st, _ := os.Stat(files[0])
	b, _ := os.ReadFile(files[0])
	if st.Mode().Perm() != 0o600 || strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "PRIVATE KEY") || !strings.Contains(string(b), "manifest_sha256") {
		t.Fatalf("receipt: mode %o %s", st.Mode().Perm(), b)
	}
}

func TestPlayUploadRefusesWorldReadableKey(t *testing.T) {
	o, _, key := playUploadFixture(t)
	os.Chmod(key, 0o644)
	var out, errb bytes.Buffer
	if code := runPlayUpload(o, strings.NewReader(""), &out, &errb); code == 0 || !strings.Contains(errb.String(), "chmod 600") {
		t.Fatalf("want a 0600 refusal: %d %q", code, errb.String())
	}
}
