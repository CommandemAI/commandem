package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/webverify"
)

// Exercises actual built pages, not a second rendering implementation. This
// opt-in gate never contacts a model, modifies a study or installs a binary.
func TestSiteLaunchBrowser(t *testing.T) {
	if os.Getenv("COMMANDEM_SITE_DOCS_BROWSER") != "1" {
		t.Skip("build with make site-verify, then set COMMANDEM_SITE_DOCS_BROWSER=1")
	}
	siteBrowserChrome(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(root, "dist")
	evidence := os.Getenv("COMMANDEM_SITE_DOCS_EVIDENCE_DIR")
	if evidence == "" {
		evidence = t.TempDir()
	}
	if err := os.MkdirAll(evidence, 0o700); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dist, "*.html"))
	if err != nil {
		t.Fatalf("read built HTML inventory: %v", err)
	}
	pageNames := make([]string, len(files))
	for i, file := range files {
		pageNames[i] = filepath.Base(file)
	}
	if err := validateSiteLaunchHTMLInventory(pageNames); err != nil {
		t.Fatal(err)
	}
	static := http.FileServer(http.Dir(dist))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/registry/v1/") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"recipes":[],"plugins":[],"skills":[]}`)
			return
		}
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
		_, _ = w.Write([]byte(strings.Replace(string(body), "</body>", siteLaunchAssertions+"</body>", 1)))
	}))
	defer server.Close()
	for _, file := range files {
		page := filepath.Base(file)
		widths := []int{320}
		if strings.HasPrefix(page, "guide-") || strings.HasPrefix(page, "reference") || page == "capabilities.html" || page == "journal.html" || page == "research.html" || page == "releases.html" {
			widths = append(widths, 1280)
		}
		for _, width := range widths {
			t.Run(fmt.Sprintf("%s-%d", page, width), func(t *testing.T) {
				result, err := webverify.Verify(context.Background(), server.URL+"/"+page, webverify.Options{
					EvidenceDir: evidence, EvidencePrefix: fmt.Sprintf("launch-%s-%d", strings.TrimSuffix(page, ".html"), width),
					Width: width, Height: 1100, Settle: time.Second,
				})
				t.Logf("screenshot: %s", result.Screenshot)
				if err != nil || !result.Passed {
					t.Fatalf("launch browser: %v; diagnostics: %+v", err, result.Diagnostics)
				}
				assertSiteScreenshotSize(t, result.Screenshot, width, 1100)
			})
		}
	}
}

func TestSiteLaunchVerificationExampleFlags(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("autopilot", "--help")
	if code != 0 {
		t.Fatalf("help: %s", stderr)
	}
	for _, flag := range []string{"--agent", "--account", "--worktree", "--max-turns", "--verify", "--verify-url"} {
		if !strings.Contains(out, flag) {
			t.Errorf("documented verified-run flag missing: %s", flag)
		}
	}
}

const siteLaunchAssertions = `<script>
window.addEventListener('load', () => setTimeout(() => {
  const page = location.pathname.split('/').pop();
  const fail = message => console.error('launch contract: ' + message);
  if (document.documentElement.scrollWidth > innerWidth + 1) fail('horizontal overflow');
  if (!document.querySelector('meta[name="description"]') || !document.querySelector('link[rel="canonical"]')) fail('missing SEO metadata');
  const nav = document.querySelector('nav.home-nav[aria-label="Primary navigation"]');
  if (!nav) fail('missing shared navigation');
  else {
    const expected = [['/docs', 0], ['/releases', 640], ['/research', 640], ['https://github.com/CommandemAI', 420]];
    const links = Array.from(nav.querySelectorAll('.links a'));
    if (links.length !== expected.length) fail('navigation link count ' + links.length);
    expected.forEach(([href, hideAt], i) => {
      const link = links[i];
      if (!link || link.getAttribute('href') !== href) { fail('navigation order: ' + href); return; }
      if (innerWidth > hideAt && !link.getClientRects().length) { fail('navigation hidden: ' + href); return; }
      if (!link.getClientRects().length) return;
      const box = link.getBoundingClientRect();
      if (box.left < 0 || box.right > innerWidth + 1) fail('navigation outside viewport: ' + href);
      link.focus(); if (document.activeElement !== link) fail('navigation not focusable: ' + href);
    });
    const action = nav.querySelectorAll(':scope > .wrap > a.btn.small');
    if (action.length !== 1 || !['Join the Discord', 'Download'].includes(action[0].textContent.trim())) fail('navigation action button');
    else {
      const box = action[0].getBoundingClientRect();
      if (!action[0].getClientRects().length || box.left < 0 || box.right > innerWidth + 1) fail('navigation action outside viewport');
    }
  }
  const footer = document.querySelector('footer');
  if (page !== 'gallery.html') {
    for (const href of ['/support', './feed.xml', '/privacy', '/security', '/docs']) {
      if (!footer || !footer.querySelector('a[href="' + href + '"]')) fail('footer link missing: ' + href);
    }
  }
  if (document.querySelector('meta[name="commandem-content-source"]')) {
    if (!document.querySelector('main#main') || !document.querySelector('.skip')) fail('missing main/skip');
    if (document.querySelectorAll('h1').length !== 1) fail('ambiguous heading');
    for (const anchor of document.querySelectorAll('.toc a')) if (!document.getElementById(anchor.hash.slice(1))) fail('missing TOC target');
    const toc = document.querySelector('.toc details');
    if (!toc || toc.open !== (innerWidth > 850)) fail('incorrect initial TOC state');
    if (toc && innerWidth <= 850) {
      toc.open = true;
      if (!toc.querySelector('a').getClientRects().length) fail('TOC cannot expand');
      toc.open = false;
    }
  }
  if (location.pathname.endsWith('/releases.html') && document.querySelector('a[download]')) fail('unapproved download');
  if (location.pathname.endsWith('/reference.html')) {
    const query = document.getElementById('reference-query');
    const kind = document.getElementById('reference-kind');
    const clear = document.getElementById('reference-clear');
    const rows = Array.from(document.querySelectorAll('[data-reference-row]'));
    const visible = () => rows.filter(row => !row.hidden);
    // Extent is coupled to TestSiteReferenceIdentityInventory's exact authored+served tuple digest.
    if (query.disabled || rows.length !== ` + siteReferenceReviewedRowCount + `) fail('search not initialized or coverage changed without browser review');
    query.value = 'account'; query.dispatchEvent(new Event('input'));
    if (!visible().length || visible().length === rows.length || visible().some(row => !row.textContent.toLowerCase().includes('account'))) fail('account search does not filter');
    kind.value = 'cli'; kind.dispatchEvent(new Event('change'));
    if (!visible().length || visible().some(row => row.dataset.kind !== 'cli')) fail('type filter');
    query.value = 'unfindable-reference-negative-control'; query.dispatchEvent(new Event('input'));
    if (visible().length || document.getElementById('reference-empty').hidden) fail('empty search not reported');
    clear.click();
    if (visible().length !== rows.length || query.value || kind.value || document.activeElement !== query) fail('clear does not restore search');
    const group = document.querySelector('[data-reference-group]'); group.open = true;
    if (!group.querySelector('a').getClientRects().length) fail('browse group cannot expand');
    group.open = false;
  }
},300));
</script>`
