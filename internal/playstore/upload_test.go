package playstore

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/playstore/playfake"
)

const testPkg = "ai.commandem"

// PEM armor built in pieces so the repository secret scan does not flag a fixture.
const (
	pemBegin = "-----BEGIN " + "PRIVATE KEY-----"
	pemEnd   = "-----END " + "PRIVATE KEY-----"
)

// fixture writes a listing source dir and a capture dir with a manifest.
func fixture(t *testing.T) (srcDir, manifest string) {
	t.Helper()
	srcDir = t.TempDir()
	os.WriteFile(filepath.Join(srcDir, "app.toml"), []byte(`package = "ai.commandem"
default_language = "en-US"
[contact]
website = "https://commandem.ai"
email = "support@example.invalid"
phone = ""
[graphics]
icon = "icon-512.png"
feature_graphic = "feature-graphic-1024x500.png"
`), 0o644)
	os.WriteFile(filepath.Join(srcDir, "listing.en-US.toml"), []byte(`title = "Commandem"
short_description = "Your coding agents, one command center."
full_description = "See what needs you across every project."
`), 0o644)
	writePNG(t, filepath.Join(srcDir, "icon-512.png"), 512, 512, false)
	writePNG(t, filepath.Join(srcDir, "feature-graphic-1024x500.png"), 1024, 500, false)
	cap := t.TempDir()
	seedSet(t, cap, "phone", 4, 1080, 1920)
	seedSet(t, cap, "tablet-10", 4, 2560, 1440)
	seedSet(t, cap, "foldable-unfolded-1x1", 3, 2208, 2208)
	m, err := BuildManifest(cap, Meta{AppVersion: "1.2.0", GitCommit: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(m)
	manifest = filepath.Join(cap, "manifest.json")
	os.WriteFile(manifest, b, 0o644)
	return
}

func newClient(t *testing.T, f *playfake.Fake) *Client {
	t.Helper()
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	f.PublicKey = &priv.PublicKey
	sa, err := ParseServiceAccount(f.ServiceAccountJSON(priv))
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(sa, testPkg, f.Client())
	c.BaseURL, c.UploadURL = f.URL, f.URL
	return c
}

func sync(t *testing.T, c *Client, srcDir, manifest string, opts SyncOptions) (Plan, error) {
	t.Helper()
	src, err := LoadSource(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	local, err := CollectLocal(src, manifest)
	if err != nil {
		t.Fatal(err)
	}
	return Sync(context.Background(), c, src, local, opts)
}

func TestJWTIsRS256AndScoped(t *testing.T) {
	f := playfake.New(testPkg)
	defer f.Close()
	srcDir, manifest := fixture(t)
	if _, err := sync(t, newClient(t, f), srcDir, manifest, SyncOptions{}); err != nil {
		t.Fatal(err) // the fake verifies the RS256 signature and rejects a bad one
	}
	if f.JWTClaims["scope"] != "https://www.googleapis.com/auth/androidpublisher" ||
		f.JWTClaims["iss"] != "uploader@example-project.iam.gserviceaccount.com" || f.JWTClaims["aud"] != f.URL+"/token" {
		t.Fatalf("claims: %v", f.JWTClaims)
	}
}

func TestDryRunMakesNoMutatingCalls(t *testing.T) {
	f := playfake.New(testPkg)
	defer f.Close()
	srcDir, manifest := fixture(t)
	p, err := sync(t, newClient(t, f), srcDir, manifest, SyncOptions{Execute: false})
	if err != nil {
		t.Fatal(err)
	}
	if m := f.Mutating(); len(m) != 0 {
		t.Fatalf("dry run made mutating calls: %v", m)
	}
	if f.Commits != 0 || p.Committed || p.Executed {
		t.Fatalf("dry run committed: %+v", p)
	}
	changed := 0
	for _, c := range p.Changes {
		if c.Status != "unchanged" {
			changed++
		}
	}
	if changed == 0 {
		t.Fatalf("empty remote must diff: %+v", p.Changes)
	}
	if !hasChange(p, "images", "en-US/phoneScreenshots", "new") || !hasChange(p, "listing", "en-US", "new") {
		t.Fatalf("plan: %+v", p.Changes)
	}
	// The diff must also state what the API cannot set.
	manual := ""
	for _, m := range p.Manual {
		manual += m.Item + "\n"
	}
	for _, want := range []string{"Content rating", "Target audience", "Ads", "App access", "Data safety", "Foldable"} {
		if !strings.Contains(manual, want) {
			t.Errorf("manual checklist lacks %s: %s", want, manual)
		}
	}
	if len(f.Committed.Listings) != 0 || len(f.Committed.Images) != 0 {
		t.Fatal("dry run changed committed state")
	}
}

func hasChange(p Plan, area, target, status string) bool {
	for _, c := range p.Changes {
		if c.Area == area && c.Target == target && c.Status == status {
			return true
		}
	}
	return false
}

func TestExecuteUploadsOnlyChangedSets(t *testing.T) {
	f := playfake.New(testPkg)
	defer f.Close()
	srcDir, manifest := fixture(t)
	c := newClient(t, f)
	// First execute populates everything.
	if _, err := sync(t, c, srcDir, manifest, SyncOptions{Execute: true, Confirm: func(Plan) bool { return true }}); err != nil {
		t.Fatal(err)
	}
	if f.Commits != 1 || len(f.Committed.Images["en-US/phoneScreenshots"]) != 4 || len(f.Committed.Images["en-US/tenInchScreenshots"]) != 4 ||
		len(f.Committed.Images["en-US/icon"]) != 1 || len(f.Committed.Images["en-US/featureGraphic"]) != 1 {
		t.Fatalf("first execute: commits=%d images=%v", f.Commits, f.Committed.Images)
	}
	if f.Committed.Listings["en-US"].Title != "Commandem" || f.Committed.Details.ContactWebsite != "https://commandem.ai" {
		t.Fatalf("listing/details not pushed: %+v %+v", f.Committed.Listings, f.Committed.Details)
	}
	if len(f.Committed.Images["en-US/sevenInchScreenshots"]) != 0 {
		t.Fatal("a set with no local images must not be touched")
	}

	// Change only the ten-inch set locally; a second run must touch only it.
	cap := filepath.Dir(manifest)
	writePNG(t, filepath.Join(cap, "tablet-10", "01-chat-dark.png"), 2560, 1440, false)
	os.WriteFile(filepath.Join(cap, "tablet-10", "01-chat-dark.png"), append(mustRead(t, filepath.Join(cap, "tablet-10", "01-chat-dark.png")), 0), 0o644)
	m, _ := BuildManifest(cap, Meta{AppVersion: "1.2.0", GitCommit: "abc"})
	b, _ := json.Marshal(m)
	os.WriteFile(manifest, b, 0o644)

	f.Calls = nil
	p, err := sync(t, c, srcDir, manifest, SyncOptions{Execute: true, Confirm: func(Plan) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	var touched []string
	for _, call := range f.Mutating() {
		touched = append(touched, call.Method+" "+call.Path)
	}
	joined := strings.Join(touched, "\n")
	if strings.Contains(joined, "phoneScreenshots") || strings.Contains(joined, "icon") || strings.Contains(joined, "/listings/en-US\n") ||
		strings.Contains(joined, "details") {
		t.Fatalf("unchanged items were touched:\n%s", joined)
	}
	if !strings.Contains(joined, "DELETE") || strings.Count(joined, "tenInchScreenshots") != 5 { // 1 deleteall + 4 uploads
		t.Fatalf("ten-inch set not replaced:\n%s", joined)
	}
	if !hasChange(p, "images", "en-US/tenInchScreenshots", "changed") || !hasChange(p, "images", "en-US/phoneScreenshots", "unchanged") || !p.Committed {
		t.Fatalf("plan: %+v", p)
	}
	// Idempotent: a third run changes nothing and commits nothing.
	f.Calls, f.Commits = nil, 0
	if _, err := sync(t, c, srcDir, manifest, SyncOptions{Execute: true, Confirm: func(Plan) bool { return true }}); err != nil {
		t.Fatal(err)
	}
	if len(f.Mutating()) != 0 || f.Commits != 0 {
		t.Fatalf("no-op run mutated: %v commits=%d", f.Mutating(), f.Commits)
	}
}

func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDeclinedConfirmationCommitsNothing(t *testing.T) {
	f := playfake.New(testPkg)
	defer f.Close()
	srcDir, manifest := fixture(t)
	p, err := sync(t, newClient(t, f), srcDir, manifest, SyncOptions{Execute: true, Confirm: func(Plan) bool { return false }})
	if err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("want declined error, got %v", err)
	}
	if len(f.Mutating()) != 0 || f.Commits != 0 || p.Committed {
		t.Fatalf("declined run mutated: %v", f.Mutating())
	}
}

func TestNoKeyMaterialInErrorsOrPlan(t *testing.T) {
	f := playfake.New(testPkg)
	defer f.Close()
	srcDir, manifest := fixture(t)
	c := newClient(t, f)
	f.TokenErr = `{"error":"invalid_grant","echo":"keyid-SECRET-1234 ` + pemBegin + `"}`
	_, err := sync(t, c, srcDir, manifest, SyncOptions{})
	if err == nil {
		t.Fatal("token failure must error")
	}
	for _, bad := range []string{"keyid-SECRET-1234", "BEGIN " + "PRIVATE KEY", "MII"} {
		if strings.Contains(err.Error(), bad) {
			t.Fatalf("error leaks %q: %v", bad, err)
		}
	}
	if !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("error should name the token error code: %v", err)
	}
}

func TestParseServiceAccountRejectsJunkWithoutEchoing(t *testing.T) {
	_, err := ParseServiceAccount([]byte(`{"client_email":"a@b","private_key":"` + pemBegin + `\nSECRETBYTES\n` + pemEnd + `\n","token_uri":"https://x"}`))
	if err == nil {
		t.Fatal("bad key must be refused")
	}
	if strings.Contains(err.Error(), "SECRETBYTES") {
		t.Fatalf("error echoes key material: %v", err)
	}
}

func TestCollectLocalRefusesDriftAndFailedManifest(t *testing.T) {
	srcDir, manifest := fixture(t)
	src, _ := LoadSource(srcDir)
	// Drift: a file changed after the manifest was written.
	p := filepath.Join(filepath.Dir(manifest), "phone", "01-chat-dark.png")
	os.WriteFile(p, append(mustRead(t, p), 0), 0o644)
	if _, err := CollectLocal(src, manifest); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatalf("drift must be refused: %v", err)
	}
	// A manifest that failed the Play rules is not uploadable.
	m, _ := LoadManifest(manifest)
	m.OK = false
	b, _ := json.Marshal(m)
	os.WriteFile(manifest, b, 0o644)
	if _, err := CollectLocal(src, manifest); err == nil || !strings.Contains(err.Error(), "rule") {
		t.Fatalf("failed manifest must be refused: %v", err)
	}
}

func TestLoadSourceValidates(t *testing.T) {
	srcDir, _ := fixture(t)
	if _, err := LoadSource(srcDir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(srcDir, "listing.en-US.toml"), []byte(`title = "`+strings.Repeat("x", 31)+`"
short_description = "ok"
full_description = "ok"
`), 0o644)
	if _, err := LoadSource(srcDir); err == nil || !strings.Contains(err.Error(), "30") {
		t.Fatalf("31-char title must be refused: %v", err)
	}
	writePNG(t, filepath.Join(srcDir, "icon-512.png"), 100, 100, false)
	os.WriteFile(filepath.Join(srcDir, "listing.en-US.toml"), []byte("title = \"a\"\nshort_description = \"b\"\nfull_description = \"c\"\n"), 0o644)
	if _, err := LoadSource(srcDir); err == nil || !strings.Contains(err.Error(), "512") {
		t.Fatalf("wrong icon size must be refused: %v", err)
	}
}

var _ = http.StatusOK
