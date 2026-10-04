package e2e

import (
	"context"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/webshot"
	"github.com/CommandemAI/commandem/internal/webverify"
)

// Opt-in browser evidence complements the dependency-free static checker.
// It serves the actual offline build, adds only local test assertions, and
// uses a fresh Chrome profile. It never installs Commandem or starts an agent.
func TestSiteDocsBrowser(t *testing.T) {
	if os.Getenv("COMMANDEM_SITE_DOCS_BROWSER") != "1" {
		t.Skip("build with make site-verify, then set COMMANDEM_SITE_DOCS_BROWSER=1")
	}
	if _, ok := webshot.ChromePath(); !ok {
		t.Fatal("opt-in browser check requires installed Chrome")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(root, "dist")
	if _, err := os.Stat(filepath.Join(dist, "docs.html")); err != nil {
		t.Fatalf("build the offline site first: %v", err)
	}
	evidence := os.Getenv("COMMANDEM_SITE_DOCS_EVIDENCE_DIR")
	if evidence == "" {
		evidence = t.TempDir()
	}
	if err := os.MkdirAll(evidence, 0o700); err != nil {
		t.Fatal(err)
	}
	static := http.FileServer(http.Dir(dist))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ".html") {
			static.ServeHTTP(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Break the derived index before its initializer only for the error
		// fixture. The category anchors and full guide text remain intact.
		if r.URL.Query().Get("search-fixture") == "error" {
			body = []byte(strings.Replace(string(body), `class="guide"`, `class="guide-fixture"`, 1))
		}
		_, _ = w.Write([]byte(strings.Replace(string(body), "</body>", siteDocsAssertions+"</body>", 1)))
	}))
	defer server.Close()
	for _, page := range []string{"docs", "index", "storefront", "playground"} {
		for _, width := range []int{1280, 390, 320} {
			t.Run(fmt.Sprintf("%s-%d", page, width), func(t *testing.T) {
				result, err := webverify.Verify(context.Background(), server.URL+"/"+page+".html", webverify.Options{
					EvidenceDir: evidence, EvidencePrefix: fmt.Sprintf("%s-%d", page, width),
					Width: width, Height: 1100, Settle: time.Second,
				})
				t.Logf("screenshot: %s", result.Screenshot)
				if err != nil || !result.Passed {
					t.Fatalf("browser check: %v; diagnostics: %+v", err, result.Diagnostics)
				}
				assertSiteScreenshotSize(t, result.Screenshot, width, 1100)
			})
		}
	}
	for _, guide := range []string{"configure", "collaborate", "recover"} {
		for _, width := range []int{1280, 320} {
			t.Run(fmt.Sprintf("guide-%s-%d", guide, width), func(t *testing.T) {
				result, err := webverify.Verify(context.Background(), server.URL+"/docs.html#"+guide, webverify.Options{
					EvidenceDir: evidence, EvidencePrefix: fmt.Sprintf("guide-%s-%d", guide, width),
					Width: width, Height: 1100, Settle: time.Second,
				})
				if err != nil || !result.Passed {
					t.Fatalf("guide browser check: %v; diagnostics: %+v", err, result.Diagnostics)
				}
				assertSiteScreenshotSize(t, result.Screenshot, width, 1100)
				t.Logf("guide screenshot: %s", result.Screenshot)
			})
		}
	}
	for _, state := range []string{"behavior", "error"} {
		t.Run("search-"+state, func(t *testing.T) {
			result, err := webverify.Verify(context.Background(), server.URL+"/docs.html?search-fixture="+state, webverify.Options{
				EvidenceDir: evidence, EvidencePrefix: "docs-search-" + state,
				Width: 390, Height: 1100, Settle: time.Second,
			})
			if err != nil || !result.Passed {
				t.Fatalf("search behavior: %v; diagnostics: %+v", err, result.Diagnostics)
			}
			assertSiteScreenshotSize(t, result.Screenshot, 390, 1100)
			t.Logf("search screenshot: %s", result.Screenshot)
		})
	}
	for _, layout := range []string{"gallery", "dist"} {
		t.Run("offline-"+layout, func(t *testing.T) {
			file := url.URL{Scheme: "file", Path: filepath.Join(root, layout, "docs.html")}
			// An existing non-empty PNG would make the older screenshot
			// helper's poll succeed before Chrome writes a new image.
			fileOut, err := os.CreateTemp(evidence, "docs-offline-"+layout+"-*.png")
			if err != nil {
				t.Fatal(err)
			}
			if err := fileOut.Close(); err != nil {
				t.Fatal(err)
			}
			shot := fileOut.Name()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			// Narrow command-line captures on this host clipped a wider
			// layout. Real mobile metrics are proved above through DevTools;
			// direct file navigation is checked at a desktop width here.
			if err := webshot.Capture(ctx, file.String(), shot, webshot.Options{Width: 1280, Height: 1100}); err != nil {
				t.Fatal(err)
			}
			assertSiteScreenshotSize(t, shot, 1280, 1100)
			t.Logf("offline screenshot: %s", shot)
		})
	}
}

func assertSiteScreenshotSize(t *testing.T, path string, width, height int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	size, err := png.DecodeConfig(f)
	if err != nil || size.Width != width || size.Height != height {
		t.Fatalf("screenshot dimensions %dx%d, need %dx%d: %v", size.Width, size.Height, width, height, err)
	}
}

// Verify handbook command spellings against the actual CLI in an empty HOME.
// Dependency preflight is help-only so no installed provider auth probe runs.
func TestSiteDocsCLIExamples(t *testing.T) {
	c := newCLI(t)
	for _, args := range [][]string{
		{"version"}, {"--help"}, {"doctor", "--help"},
		{"new", "--list"},
		{"account", "--agent", "codex", "list", "--json"}, {"roles", "--json"},
		{"queue", "--json"}, {"queue", "--receipts", "--json"},
		{"sync", "collaboration", "--json"}, {"transition", "plan", "--help"},
		{"transition", "preview", "--help"}, {"transition", "review", "--help"},
		{"account", "--agent", "codex", "login", "--help"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, code := c.run(args...)
			if code != 0 {
				t.Fatalf("handbook command exited %d: %s", code, stderr)
			}
			if args[0] == "doctor" && !strings.Contains(out, "--deps") {
				t.Fatal("dependency preflight flag is not in the installed contract")
			}
		})
	}
	project := c.gitRepo("HandbookDemo")
	writeF(t, filepath.Join(project, "commandem.toml"), `name = "HandbookDemo"
[[mission]]
id = "m-12345678"
title = "Review acceptance criteria"
status = "next"
`)
	for _, args := range [][]string{
		{"account", "--agent", "codex", "add", "demo-codex"},
		{"account", "--agent", "codex", "list", "--json"},
		{"comment", "destination", "HandbookDemo", "--json"},
		{"comment", "thread", "HandbookDemo", "--json"},
		{"comment", "thread", "HandbookDemo", "--mission-id", "m-12345678", "--add", "Please review the acceptance criteria.", "--json"},
		{"comment", "thread", "HandbookDemo", "--mission-id", "m-12345678", "--json"},
		{"notes", "HandbookDemo", "--json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, code := c.run(args...)
			if code != 0 {
				t.Fatalf("handbook workflow exited %d: %s", code, stderr)
			}
			if args[0] == "comment" && args[1] == "thread" && len(args) > 4 && !strings.Contains(out, "Please review the acceptance criteria.") {
				t.Fatal("local Mission comment did not survive the write/read workflow")
			}
		})
	}
}

// Run the first-project guide's create-only examples with fictional local
// state. These must not need provider authentication or a language toolchain.
func TestSiteDocsWorkspaceExamples(t *testing.T) {
	c := newCLI(t)
	for _, example := range []struct{ name, template string }{
		{"writing", "documents"}, {"scratch", "simple"}, {"empty", "blank"},
	} {
		t.Run(example.template, func(t *testing.T) {
			dir := filepath.Join(c.home, example.name)
			out, stderr, code := c.run("new", dir, "--template", example.template)
			if code != 0 {
				t.Fatalf("workspace guide example exited %d: %s", code, stderr)
			}
			if !strings.Contains(out, "No build setup or automated agent task was started.") {
				t.Fatalf("missing create-only completion: %s", out)
			}
			for _, file := range []string{"commandem.toml", ".git"} {
				if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
					t.Fatalf("missing workspace metadata %s: %v", file, err)
				}
			}
			if example.template == "blank" {
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 2 {
					t.Fatalf("blank must contain only metadata, got %v: %v", entries, err)
				}
			} else if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
				t.Fatalf("missing shared workspace guidance: %v", err)
			}
		})
	}
}

// Assertions are injected by the loopback fixture, never shipped on the site.
// Focus checks establish DOM focusability, not a full keyboard/screen-reader
// audit. The visible Docs entry must survive every tested viewport.
const siteDocsAssertions = `<script>
window.addEventListener('load', () => setTimeout(() => {
  const fail = message => console.error('site contract: ' + message);
  if (document.documentElement.scrollWidth > innerWidth + 1)
    fail('horizontal overflow ' + document.documentElement.scrollWidth + ' > ' + innerWidth);
  const docs = document.querySelector('nav a[href="./docs.html"]');
  if (!docs || !docs.getClientRects().length) fail('Docs navigation is hidden');
  else {
    const box = docs.getBoundingClientRect();
    if (box.left < 0 || box.right > innerWidth) fail('Docs navigation is outside viewport');
    docs.focus({preventScroll:true});
    if (document.activeElement !== docs) fail('Docs navigation is not focusable');
    docs.blur();
  }
  if (location.pathname.endsWith('/docs.html')) {
    const main = document.querySelector('main#main');
    const skip = document.querySelector('a[href="#main"]');
    if (!main || !skip) fail('missing skip-link destination');
    else {
      main.focus({preventScroll:true});
      if (document.activeElement !== main) fail('skip destination is not focusable');
      main.blur();
    }
    const topics = document.querySelectorAll('.topic');
    if (topics.length !== 7) fail('expected seven task categories');
    for (const topic of topics) if (!document.querySelector(topic.getAttribute('href')))
      fail('missing topic destination');
    for (const id of ['start', 'configure', 'collaborate', 'connect', 'recover']) {
      const guide = document.getElementById(id);
      if (!guide || !guide.querySelector('ol li')) fail('missing steps for ' + id);
    }
    const mode = new URLSearchParams(location.search).get('search-fixture');
    const panel = document.getElementById('docs-search');
    const input = document.getElementById('docs-query');
    const status = document.getElementById('docs-search-status');
    const results = document.getElementById('docs-search-results');
    if (!panel || panel.hidden) fail('search is unavailable without a fallback');
    else if (mode === 'error') {
      if (!input.disabled || !status.textContent.includes('Search is unavailable')) fail('missing error fallback');
      if (!document.querySelector('#configure')) fail('error hid handbook text');
    } else if (mode === 'behavior') {
      const search = text => { input.value = text; input.dispatchEvent(new Event('input')); };
      if (!status.textContent.includes('Type to search') || results.children.length) fail('bad empty search state');
      search('accounts');
      if (!results.querySelector('a[href="#configure"]')) fail('missing account result');
      search('account model');
      if (!results.querySelector('a[href="#recover"]')) fail('multiword matching failed');
      for (const link of results.querySelectorAll('a')) if (!document.querySelector(link.getAttribute('href')))
        fail('search result has no destination');
      search('unfindable-xyz');
      if (results.children.length || !status.textContent.includes('No topics found')) fail('bad no-result state');
      search('<img src=x onerror=alert(1)>');
      if (results.querySelector('img') || results.children.length) fail('query became markup');
      search('a b c d e f g h i');
      if (!status.textContent.includes('at most eight') || results.children.length) fail('word bound missing');
      panel.querySelector('form').reset();
      if (input.value || results.children.length || document.activeElement !== input) fail('clear did not reset and focus');
      search('notifications');
      if (!results.textContent.includes('Notifications: clear/read') || results.textContent.includes('first.Notifications'))
        fail('result context lost text boundaries');
      input.blur();
    }
  }
}, 150));
</script>`
