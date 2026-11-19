package main

import (
	"os/exec"
	"strings"
	"testing"
)

// TestGoInstallExcludesWebBuildTooling fails if cmd/commandem's import graph
// ever pulls in the esbuild Go API (github.com/evanw/esbuild/pkg/api),
// which web/gen/main.go uses to build web/dist/ at `go generate` time.
// cmd/commandem must only ever import web.FS (the embedded, already-built
// bytes) -- never the generator -- so `go install
// github.com/CommandemAI/commandem/cmd/commandem@latest` stays Node-free and
// esbuild-free by construction, not by convention (docs/design-web-client.md
// section 1.3). Mirrors the same proof internal/agentdef/gen already
// established for go.yaml.in/yaml/v3 + the schema generator.
func TestGoInstallExcludesWebBuildTooling(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	if strings.Contains(string(out), "evanw/esbuild") {
		t.Fatal("cmd/commandem imports the esbuild Go API; " +
			"move the import behind web/gen, which go install must never build")
	}
}

// TestWebClientAssetsEmbedded is a cheap sanity check that web.FS actually
// carries a built bundle (catches an accidental `web/dist/` wipe or an
// assets.go embed-pattern typo before it reaches TestWebRootReferencesBuiltBundle's
// behavioral assertion).
func TestWebClientAssetsEmbedded(t *testing.T) {
	s := newTestWebServer(t)
	for _, path := range []string{"/app.js", "/app.css"} {
		w := webReq(t, s, "GET", path, "", "")
		if w.Code != 200 {
			t.Errorf("%s: status = %d, want 200 (web.FS should carry a built dist/)", path, w.Code)
		}
		if w.Body.Len() < 10 {
			t.Errorf("%s: body is suspiciously small (%d bytes) -- is web/dist/ actually built?", path, w.Body.Len())
		}
	}
}
