package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/playstore/aabtest"
	"github.com/CommandemAI/commandem/internal/playstore/playfake"
)

type releaseFx struct {
	o      playReleaseOpts
	f      *playfake.Fake
	signer *aabtest.Signer
	home   string
}

// releaseFixture wires a fake Play, a 0600 key, an app.toml pinning the test
// signer's fingerprint, and a bundle at versionCode 20 on a Play whose
// highest code is 12.
func releaseFixture(t *testing.T) releaseFx {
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
	signer := aabtest.NewSigner("upload")
	src := filepath.Join(home, "src")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "app.toml"), []byte("package = \"ai.commandem\"\nupload_key_sha256 = \""+signer.SHA256()+"\"\n"), 0o644)
	bundle := filepath.Join(home, "app.aab")
	os.WriteFile(bundle, aabtest.Build(signer, "ai.commandem", 20, "1.2.0"), 0o644)
	f.SeedTrack("internal", "completed", 11)
	f.SeedTrack("alpha", "completed", 12)
	return releaseFx{o: playReleaseOpts{Bundle: bundle, SourceDir: src, KeyFile: key, Track: "internal",
		ReceiptDir: filepath.Join(home, "receipts")}, f: f, signer: signer, home: home}
}

func runRel(o playReleaseOpts, in string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runPlayRelease(o, strings.NewReader(in), &out, &errb)
	return code, out.String(), errb.String()
}

func TestPlayReleaseDryRunMakesNoMutatingCall(t *testing.T) {
	x := releaseFixture(t)
	code, out, errs := runRel(x.o, "")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if m := x.f.Mutating(); len(m) != 0 {
		t.Fatalf("dry run mutated Play: %v", m)
	}
	if len(x.f.Uploads) != 0 || x.f.Commits != 0 {
		t.Fatalf("dry run uploaded or committed")
	}
	for _, want := range []string{"versionCode 20", x.signer.SHA256(), "highest versionCode on Play: 12", "dry run"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	// the throwaway edit was opened for reading and then deleted
	var del bool
	for _, c := range x.f.Calls {
		del = del || c.Method == "DELETE"
	}
	if !del {
		t.Fatalf("throwaway edit not deleted: %v", x.f.Calls)
	}
}

func TestPlayReleaseRefusesVersionCodeNotHigher(t *testing.T) {
	for _, code := range []int64{12, 5, 11} { // equal to alpha, below both, equal to internal
		x := releaseFixture(t)
		os.WriteFile(x.o.Bundle, aabtest.Build(x.signer, "ai.commandem", code, "1.0"), 0o644)
		c, out, errs := runRel(x.o, "")
		if c == 0 || !strings.Contains(errs, "not higher") || out != "" {
			t.Fatalf("code %d: want refusal, got %d out=%q err=%q", code, c, out, errs)
		}
		if len(x.f.Mutating()) != 0 {
			t.Fatalf("refusal mutated Play")
		}
	}
}

func TestPlayReleaseRefusesFingerprintMismatchBeforeAnyCall(t *testing.T) {
	x := releaseFixture(t)
	other := aabtest.NewSigner("other")
	os.WriteFile(x.o.Bundle, aabtest.Build(other, "ai.commandem", 20, "1.2.0"), 0o644)
	c, out, errs := runRel(x.o, "")
	if c == 0 || !strings.Contains(errs, "signing key mismatch") || out != "" {
		t.Fatalf("want mismatch, got %d out=%q err=%q", c, out, errs)
	}
	if len(x.f.Calls) != 0 {
		t.Fatalf("mismatch still reached Play: %v", x.f.Calls)
	}
}

func TestPlayReleaseRefusesWhenNoExpectedKeyConfigured(t *testing.T) {
	x := releaseFixture(t)
	os.WriteFile(filepath.Join(x.o.SourceDir, "app.toml"), []byte("package = \"ai.commandem\"\n"), 0o644)
	if c, _, errs := runRel(x.o, ""); c == 0 || !strings.Contains(errs, "upload_key_sha256") {
		t.Fatalf("want a missing-key refusal: %d %q", c, errs)
	}
}

func TestPlayReleaseRefusesProductionAndBeta(t *testing.T) {
	for _, tr := range []string{"production", "beta", "internal2"} {
		x := releaseFixture(t)
		x.o.Track, x.o.Execute, x.o.Yes = tr, true, true
		c, out, errs := runRel(x.o, "")
		if c == 0 || !strings.Contains(errs, "refused") || out != "" {
			t.Fatalf("%s: want refusal, got %d out=%q err=%q", tr, c, out, errs)
		}
		if len(x.f.Calls) != 0 {
			t.Fatalf("%s: refusal reached Play", tr)
		}
	}
}

func TestPlayReleaseExecuteUploadsOneBundleUpdatesOnlyThatTrackThenCommits(t *testing.T) {
	x := releaseFixture(t)
	x.o.Execute, x.o.Notes = true, "Fixes pairing."
	if c, _, _ := runRel(x.o, "n\n"); c == 0 || x.f.Commits != 0 || len(x.f.Uploads) != 0 {
		t.Fatalf("declined prompt must change nothing: %d commits=%d uploads=%d", c, x.f.Commits, len(x.f.Uploads))
	}
	c, out, errs := runRel(x.o, "y\n")
	if c != 0 {
		t.Fatalf("exit %d: %s", c, errs)
	}
	if len(x.f.Uploads) != 1 || x.f.Uploads[0].VersionCode != 20 || x.f.Commits != 1 {
		t.Fatalf("uploads=%+v commits=%d", x.f.Uploads, x.f.Commits)
	}
	var puts, other []string
	for _, m := range x.f.Mutating() {
		switch {
		case m.Method == "PUT" && strings.HasSuffix(m.Path, "/tracks/internal"):
			puts = append(puts, m.Path)
		case strings.HasSuffix(m.Path, "/bundles"), strings.HasSuffix(m.Path, ":commit"):
		default:
			other = append(other, m.Method+" "+m.Path)
		}
	}
	if len(puts) != 1 || len(other) != 0 {
		t.Fatalf("track updates %v, other mutations %v", puts, other)
	}
	in, al := x.f.CommittedTrack("internal"), x.f.CommittedTrack("alpha")
	rel := in.Releases[0]
	if len(in.Releases) != 1 || rel.Status != "completed" || strings.Join(rel.VersionCodes, ",") != "20" ||
		len(rel.ReleaseNotes) != 1 || rel.ReleaseNotes[0].Language != "en-US" || rel.ReleaseNotes[0].Text != "Fixes pairing." {
		t.Fatalf("internal release: %+v", in)
	}
	if al.Releases[0].VersionCodes[0] != "12" {
		t.Fatalf("alpha changed: %+v", al)
	}
	if !strings.Contains(out, "Publish changes") {
		t.Fatalf("no managed publishing note: %s", out)
	}
	files, _ := filepath.Glob(filepath.Join(x.o.ReceiptDir, "play-release-*.json"))
	if len(files) != 1 {
		t.Fatalf("receipts: %v", files)
	}
	st, _ := os.Stat(files[0])
	b, _ := os.ReadFile(files[0])
	if st.Mode().Perm() != 0o600 || !strings.Contains(string(b), `"version_code": 20`) || !strings.Contains(string(b), "edit_id") {
		t.Fatalf("receipt: %o %s", st.Mode().Perm(), b)
	}
}

func TestPlayReleaseExecuteRefusedInAgentRunAndPlugin(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		x := releaseFixture(t)
		t.Setenv(env, "1")
		x.o.Execute, x.o.Yes = true, true
		c, out, errs := runRel(x.o, "y\n")
		if c == 0 || !strings.Contains(errs, "refused") || out != "" || len(x.f.Calls) != 0 {
			t.Fatalf("%s: code=%d out=%q err=%q calls=%v", env, c, out, errs, x.f.Calls)
		}
	}
}

func TestPlayReleaseNoKeyMaterialInOutputAndJSONShape(t *testing.T) {
	x := releaseFixture(t)
	x.o.Execute, x.o.Yes, x.o.JSON = true, true, true
	c, out, errs := runRel(x.o, "")
	if c != 0 {
		t.Fatalf("exit %d: %s", c, errs)
	}
	for _, bad := range []string{"keyid-SECRET-1234", "BEGIN PRIVATE KEY", "fake-access-token"} {
		if strings.Contains(out+errs, bad) {
			t.Fatalf("output leaks %q", bad)
		}
	}
	var got struct {
		R struct {
			Package   string `json:"package"`
			Track     string `json:"track"`
			DryRun    bool   `json:"dry_run"`
			Committed bool   `json:"committed"`
			EditID    string `json:"edit_id"`
			Receipt   string `json:"receipt"`
			Bundle    struct {
				VersionCode   int64  `json:"version_code"`
				SigningSHA256 string `json:"signing_sha256"`
			} `json:"bundle"`
			Match bool `json:"signing_key_matches"`
		} `json:"play_release"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v %s", err, out)
	}
	r := got.R
	if r.Package != "ai.commandem" || r.Track != "internal" || r.DryRun || !r.Committed || r.EditID == "" || r.Receipt == "" ||
		r.Bundle.VersionCode != 20 || r.Bundle.SigningSHA256 != x.signer.SHA256() || !r.Match {
		t.Fatalf("shape: %+v", r)
	}
}
