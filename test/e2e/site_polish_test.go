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

// Computed-style checks complement screenshot inspection. The deliberate
// regressions must fail in Chrome, not merely match a CSS source string.
func TestSitePolishBrowser(t *testing.T) {
	t.Parallel()
	if os.Getenv("COMMANDEM_SITE_DOCS_BROWSER") != "1" {
		t.Skip("build the site and opt in with COMMANDEM_SITE_DOCS_BROWSER=1")
	}
	// Parallel-safe: the launcher is installed process-wide by TestMain.
	siteBrowserChrome(t)
	root, err := filepath.Abs(filepath.Join("..", "..", "dist"))
	if err != nil {
		t.Fatal(err)
	}
	evidence := os.Getenv("COMMANDEM_SITE_DOCS_EVIDENCE_DIR")
	if evidence == "" {
		evidence = t.TempDir()
	}
	if err := os.MkdirAll(evidence, 0o700); err != nil {
		t.Fatal(err)
	}
	static := http.FileServer(http.Dir(root))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ".html") && !strings.HasSuffix(r.URL.Path, ".css") {
			static.ServeHTTP(w, r)
			return
		}
		file := filepath.Base(r.URL.Path)
		body, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		text := string(body)
		if r.URL.Query().Get("palette") == "light" {
			text = strings.NewReplacer("(prefers-color-scheme:dark)", "not all", "(prefers-color-scheme: dark)", "not all",
				`href="./content.css"`, `href="./content.css?palette=light"`,
				`href="./content.css?`, `href="./content.css?palette=light&`).Replace(text)
		}
		if strings.HasSuffix(file, ".css") {
			w.Header().Set("Content-Type", "text/css")
		} else {
			w.Header().Set("Content-Type", "text/html")
			regression := ""
			switch r.URL.Query().Get("regression") {
			case "navigation":
				regression = `<style>.site-nav .site-links a{text-decoration:underline!important}</style>`
			case "inline":
				regression = `<style>main p a{text-decoration:none!important}</style>`
			case "focus":
				regression = `<style>a:focus-visible{outline:none!important}</style>`
			case "card":
				regression = `<style>.tile h3 a::after{display:none!important}</style>`
			}
			text = strings.Replace(text, "</body>", regression+sitePolishAssertions+"</body>", 1)
		}
		_, _ = fmt.Fprint(w, text)
	}))
	defer server.Close()
	check := func(t *testing.T, page string, width int, query, rejected string) {
		t.Helper()
		result, err := webverify.Verify(context.Background(), server.URL+"/"+page+".html"+query, webverify.Options{
			EvidenceDir: evidence, EvidencePrefix: fmt.Sprintf("polish-%s-%d-%s", page, width, rejected),
			Width: width, Height: 1100, Settle: time.Second,
		})
		if rejected != "" {
			if result.StatusCode != http.StatusOK || result.Passed || !strings.Contains(fmt.Sprint(result.Diagnostics), "polish: "+rejected) {
				t.Fatalf("regression did not fail for the intended cause: %v, %+v", err, result)
			}
			return
		}
		if err != nil || !result.Passed {
			t.Fatalf("visual hierarchy: %v; diagnostics: %+v", err, result.Diagnostics)
		}
		assertSiteScreenshotSize(t, result.Screenshot, width, 1100)
		t.Logf("screenshot: %s", result.Screenshot)
	}
	for _, page := range []string{"docs", "journal", "reference", "reference-workspaces", "index"} {
		for _, width := range []int{1280, 390, 320} {
			t.Run(fmt.Sprintf("%s-%d", page, width), func(t *testing.T) { check(t, page, width, "", "") })
		}
		for _, width := range []int{1280, 320} {
			t.Run(fmt.Sprintf("light-%s-%d", page, width), func(t *testing.T) { check(t, page, width, "?palette=light", "") })
		}
	}
	for _, regression := range []string{"navigation", "inline", "focus", "card"} {
		t.Run("reject-"+regression, func(t *testing.T) { check(t, "journal", 390, "?regression="+regression, regression) })
	}
}

const sitePolishAssertions = `<script>
window.addEventListener('load', () => setTimeout(() => {
  const fail = cause => { throw Error('polish: ' + cause); };
  const style = node => getComputedStyle(node);
  const nav = Array.from(document.querySelectorAll('.site-nav .site-links a'));
  if (nav.length !== 7 || nav.some(a => style(a).textDecorationLine !== 'none')) fail('navigation');
  if (innerWidth <= 700 && document.querySelector('.site-nav').getBoundingClientRect().height > 166) fail('oversized mobile navigation ' + JSON.stringify(nav.map(a => ({text:a.textContent,width:a.getBoundingClientRect().width,font:style(a).fontSize}))));
  for (const a of document.querySelectorAll('.toc a,.breadcrumb a,footer a,.site-explore a,.tile h2 a,.tile h3 a')) {
    if (style(a).textDecorationLine !== 'none') fail('structural link: ' + a.textContent);
  }
  const inline = Array.from(document.querySelectorAll('main p a:not(.btn)')).filter(a => !a.closest('.breadcrumb,.search-results,.reference-results'));
  if (!inline.length || inline.some(a => !style(a).textDecorationLine.includes('underline'))) fail('inline');
  const current = nav.find(a => a.hasAttribute('aria-current'));
  if (current && style(current).backgroundColor === style(nav.find(a => a !== current)).backgroundColor) fail('current page');
  nav[0].focus({preventScroll:true,focusVisible:true});
  if (!nav[0].matches(':focus-visible') || style(nav[0]).outlineStyle === 'none' || parseFloat(style(nav[0]).outlineWidth) < 2) fail('focus ' + JSON.stringify({documentFocused:document.hasFocus(),active:document.activeElement === nav[0],visible:nav[0].matches(':focus-visible'),outline:style(nav[0]).outline}));
  // Clear focus for clean screenshots only after asserting its visible state.
  nav[0].blur();
  const title = document.querySelector('.tile h2 a,.tile h3 a');
  if (title) {
    const tile = title.closest('.tile');
    tile.scrollIntoView({block:'center',behavior:'instant'});
    const box = tile.getBoundingClientRect();
    const hit = document.elementFromPoint(box.left + 12, box.top + 12);
    if (!hit || hit.closest('a') !== title) fail('card');
    window.scrollTo({top:0,left:0,behavior:'instant'});
  }
  if (document.documentElement.scrollWidth > innerWidth + 1) fail('horizontal overflow');
}, 150));
</script>`
