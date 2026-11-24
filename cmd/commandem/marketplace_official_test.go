package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateMarketplace(t *testing.T) {
	t.Helper()
	// Physical path: the watermark binding refuses symlinked locations
	// (macOS temp dirs sit behind /var -> /private/var).
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_RECIPE_REGISTRY", "")
}

func tarball(t *testing.T, top string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: top + "/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestDefaultRegistryMatchesContract(t *testing.T) {
	isolateMarketplace(t)
	v := loadVocab(t)
	if v.DefaultRegistryURL != defaultRegistryURL {
		t.Fatalf("contract/vocab.json default_registry_url %q != Go default %q", v.DefaultRegistryURL, defaultRegistryURL)
	}
	if skillRegistryBase() != defaultRegistryURL {
		t.Fatalf("skills path default %q != %q", skillRegistryBase(), defaultRegistryURL)
	}
	t.Setenv("COMMANDEM_RECIPE_REGISTRY", "https://example.test/")
	if skillRegistryBase() != "https://example.test" {
		t.Fatalf("env must override the default, got %q", skillRegistryBase())
	}
}

func TestPluginsSearchUnreachableFallsBackToBuiltinFeatured(t *testing.T) {
	isolateMarketplace(t)
	code, out := execVerbStdout(t, "plugins", "search", "--json", "--registry", "http://127.0.0.1:1")
	if code != 0 {
		t.Fatalf("unreachable registry must degrade, not fail: %d %s", code, out)
	}
	var res struct {
		Plugins []struct {
			Slug     string `json:"slug"`
			Featured bool   `json:"featured"`
			Official bool   `json:"official"`
		} `json:"plugins"`
		Featured      []string `json:"featured"`
		RegistryError string   `json:"registry_error"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("bad json %q: %v", out, err)
	}
	if len(res.Plugins) == 0 || res.Plugins[0].Slug != "watermark-remover" || !res.Plugins[0].Featured || !res.Plugins[0].Official {
		t.Fatalf("builtin featured watermark remover missing first: %+v", res.Plugins)
	}
	code, show := execVerbStdout(t, "plugins", "show", "watermark-remover")
	if code != 0 || !strings.Contains(show, "Third-party plugin") ||
		!strings.Contains(show, "by guillaumemeyer") || strings.Contains(show, "Official plugin") {
		t.Fatalf("pinned plugin must identify its upstream author: %d %s", code, show)
	}
	if !strings.Contains(res.RegistryError, "unreachable") || strings.Contains(res.RegistryError, `Get "`) {
		t.Fatalf("error must be readable, got %q", res.RegistryError)
	}
}

func TestPluginsSearchFeaturedFilterMergesRegistryList(t *testing.T) {
	isolateMarketplace(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"plugins":[` +
			`{"slug":"plain","version":"1.0.0","manifest":{"name":"plain","version":"1.0.0","description":"p"},"downloads":9},` +
			`{"slug":"star","version":"1.0.0","manifest":{"name":"star","version":"1.0.0","description":"s"},"downloads":1}],` +
			`"count":2,"featured":["star"]}`))
	}))
	defer srv.Close()
	code, out := execVerbStdout(t, "plugins", "search", "--json", "--featured", "--registry", srv.URL)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var res struct {
		Plugins []struct {
			Slug string `json:"slug"`
		} `json:"plugins"`
	}
	_ = json.Unmarshal([]byte(out), &res)
	got := []string{}
	for _, p := range res.Plugins {
		got = append(got, p.Slug)
	}
	if strings.Join(got, ",") != "watermark-remover,star" {
		t.Fatalf("featured order/filter wrong: %v", got)
	}
	// Without the filter the plain entry is back, featured still first.
	_, out = execVerbStdout(t, "plugins", "search", "--json", "--registry", srv.URL)
	_ = json.Unmarshal([]byte(out), &res)
	got = got[:0]
	for _, p := range res.Plugins {
		got = append(got, p.Slug)
	}
	if strings.Join(got, ",") != "watermark-remover,star,plain" {
		t.Fatalf("unfiltered order wrong: %v", got)
	}
}

func TestExtractOfficialArchiveRefusesTraversalAndSkipsRest(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "top/service/scripts/../../../evil", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	tw.Close()
	gz.Close()
	dst := filepath.Join(t.TempDir(), "bundle")
	if err := extractOfficialArchive(buf.Bytes(), dst); err == nil {
		t.Fatal("path traversal accepted")
	}
	ok := tarball(t, "top", map[string]string{"service/scripts/a.py": "1", "README.md": "skipped"})
	if err := extractOfficialArchive(ok, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "README.md")); err == nil {
		t.Fatal("non-script file extracted")
	}
}

func withFakeOfficial(t *testing.T, archive []byte, sha string) {
	t.Helper()
	oldList, oldFetch := officialPlugins, officialFetch
	officialPlugins = append([]officialPlugin(nil), officialPlugins...)
	officialPlugins[0].ArchiveSHA = sha
	officialFetch = func(string) ([]byte, error) { return archive, nil }
	t.Cleanup(func() { officialPlugins, officialFetch = oldList, oldFetch })
}

func fakeBundle(t *testing.T) ([]byte, string) {
	archive := tarball(t, "wm", map[string]string{
		"service/scripts/hook_written_file.py": "pass\n", "service/scripts/audit_lib.py": "pass\n",
		"service/scripts/common.py": "pass\n", "service/scripts/clean_file.py": "pass\n",
	})
	sum := sha256.Sum256(archive)
	return archive, hex.EncodeToString(sum[:])
}

func TestInstallOfficialRefusesShaMismatch(t *testing.T) {
	isolateMarketplace(t)
	archive, _ := fakeBundle(t)
	withFakeOfficial(t, archive, strings.Repeat("0", 64))
	code, out := execVerb(t, "plugins", "install", "watermark-remover", "--yes")
	if code == 0 || !strings.Contains(out, "pinned SHA-256") {
		t.Fatalf("mismatched archive installed: %d %s", code, out)
	}
	if officialInstalled(officialPlugins[0]) {
		t.Fatal("marker written for a refused archive")
	}
}

func TestInstallOfficialRefusedInsideAgentRun(t *testing.T) {
	isolateMarketplace(t)
	archive, sha := fakeBundle(t)
	withFakeOfficial(t, archive, sha)
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, out := execVerb(t, "plugins", "install", "watermark-remover", "--yes"); code == 0 || !strings.Contains(out, "owner-only") {
		t.Fatalf("agent run installed an official plugin: %d %s", code, out)
	}
}

func TestInstallOfficialVerifiesAndInstallsBundle(t *testing.T) {
	isolateMarketplace(t)
	archive, sha := fakeBundle(t)
	withFakeOfficial(t, archive, sha)
	code, out := execVerb(t, "plugins", "install", "watermark-remover", "--yes")
	if code != 0 || !officialInstalled(officialPlugins[0]) {
		t.Fatalf("install failed: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(officialBundleDir(officialPlugins[0]), "service", "scripts", "common.py")); err != nil {
		t.Fatal(err)
	}
	code, out = execVerbStdout(t, "plugins", "list", "--featured", "--json")
	if !strings.Contains(out, `"installed": true`) {
		t.Fatalf("featured list does not report installed: %d %s", code, out)
	}
}
