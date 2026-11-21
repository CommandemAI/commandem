package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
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
	siteBrowserChrome(t)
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
		_, _ = w.Write([]byte(strings.Replace(string(body), "</body>", siteDocsAssertions+siteDocs637StarterAssertions+"</body>", 1)))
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
	for _, guide := range []string{"start", "configure", "collaborate", "recover"} {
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
	for _, width := range []int{1280, 320} {
		t.Run(fmt.Sprintf("starter-pixels-%d", width), func(t *testing.T) {
			result, err := webverify.Verify(context.Background(), server.URL+"/docs.html?search-fixture=starter-pixels", webverify.Options{
				EvidenceDir: evidence, EvidencePrefix: fmt.Sprintf("docs-starter-pixels-%d", width),
				Width: width, Height: 1100, Settle: time.Second,
			})
			if err != nil || !result.Passed {
				t.Fatalf("starter instructions browser check: %v; diagnostics: %+v", err, result.Diagnostics)
			}
			assertSiteScreenshotSize(t, result.Screenshot, width, 1100)
			t.Logf("starter instructions screenshot: %s", result.Screenshot)
		})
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

// Exercise the shipped initializer, rather than a copied search algorithm.
// The omission removes only the authored starter subtree before initialization;
// a completion witness prevents missing injected JavaScript from passing.
func TestSiteDocs637LocalStarterSearch(t *testing.T) {
	if os.Getenv("COMMANDEM_SITE_DOCS_BROWSER") != "1" {
		t.Skip("build the offline site, then set COMMANDEM_SITE_DOCS_BROWSER=1")
	}
	siteBrowserChrome(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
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
	for _, layout := range []string{"gallery", "dist"} {
		for _, fixture := range []struct {
			name  string
			width int
			omit  bool
		}{
			{"healthy-desktop", 1280, false},
			{"healthy-mobile", 320, false},
			{"omitted-mobile", 320, true},
		} {
			t.Run(layout+"-"+fixture.name, func(t *testing.T) {
				body, err := os.ReadFile(filepath.Join(root, layout, "docs.html"))
				if err != nil {
					t.Fatalf("read actual %s handbook: %v", layout, err)
				}
				if _, err := os.Stat(filepath.Join(root, layout, "guide-first-project.html")); err != nil {
					t.Fatalf("detailed Start guide is not an offline file: %v", err)
				}
				inputDigest := siteDocs637Digest(body)
				mode := "local-starters"
				if fixture.omit {
					mode = "omitted-starters"
					marker := regexp.MustCompile(`(?s)<div data-local-workspace-starters>.*?</div>`)
					matches := marker.FindAll(body, -1)
					if len(matches) != 1 || bytes.Count(matches[0], []byte("<div")) != 1 {
						t.Fatal("INVALID omission instrument: need one nonnested authored starter subtree")
					}
					body = bytes.Replace(body, matches[0], nil, 1)
				}
				if bytes.Count(body, []byte("</body>")) != 1 {
					t.Fatal("INVALID assertion injection: expected one closing body")
				}
				servedDigest := siteDocs637Digest(body)
				assertions := siteDocsAssertions + siteDocs637StarterAssertions
				if layout == "gallery" {
					assertions = "<script>window.siteDocsAuthoredFixture = true;</script>" + assertions
				}
				body = bytes.Replace(body, []byte("</body>"), []byte(assertions+"</body>"), 1)
				witnesses := make(chan siteDocs637SearchWitness, 1)
				static := http.FileServer(http.Dir(filepath.Join(root, layout)))
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/__site-docs-637-witness" {
						if r.Method != http.MethodPost {
							w.WriteHeader(http.StatusMethodNotAllowed)
							return
						}
						var witness siteDocs637SearchWitness
						if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&witness); err != nil {
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						select {
						case witnesses <- witness:
						default:
						}
						w.WriteHeader(http.StatusNoContent)
						return
					}
					if r.URL.Path == "/docs.html" {
						w.Header().Set("Content-Type", "text/html; charset=utf-8")
						_, _ = w.Write(body)
						return
					}
					static.ServeHTTP(w, r)
				}))
				defer server.Close()
				result, verifyErr := webverify.Verify(context.Background(), server.URL+"/docs.html?search-fixture="+mode, webverify.Options{
					EvidenceDir: evidence, EvidencePrefix: "docs-starters-" + layout + "-" + fixture.name,
					Width: fixture.width, Height: 1100, Settle: time.Second,
				})
				var witness siteDocs637SearchWitness
				select {
				case witness = <-witnesses:
				case <-time.After(time.Second):
					t.Fatalf("INVALID browser instrument: no completion witness; verify=%v diagnostics=%+v", verifyErr, result.Diagnostics)
				}
				t.Logf("source sha256=%s served-before-assertions sha256=%s mode=%s witness=%+v", inputDigest, servedDigest, mode, witness)
				receipt, err := os.CreateTemp(evidence, "docs-starters-"+layout+"-"+fixture.name+"-*.json")
				if err != nil {
					t.Fatal(err)
				}
				if err := json.NewEncoder(receipt).Encode(struct {
					InputSHA256  string                   `json:"input_sha256"`
					ServedSHA256 string                   `json:"served_sha256"`
					Witness      siteDocs637SearchWitness `json:"witness"`
				}{inputDigest, servedDigest, witness}); err != nil {
					_ = receipt.Close()
					t.Fatal(err)
				}
				if err := receipt.Close(); err != nil {
					t.Fatal(err)
				}
				t.Logf("witness receipt: %s; screenshot: %s", receipt.Name(), result.Screenshot)
				queries := []string{"documents", "blank", "simple workspace", "blank workspace", "BlAnK WoRkSpAcE"}
				if witness.Schema != 1 || witness.Mode != mode || !witness.Ready || !witness.Completed || witness.GuideCount != 7 || strings.Join(witness.Queries, "\n") != strings.Join(queries, "\n") || len(witness.ControlFailures) != 0 {
					t.Fatalf("INVALID browser instrument or unrelated regression: %+v", witness)
				}
				if fixture.omit {
					if strings.Join(witness.StarterFailures, "\n") != strings.Join(queries, "\n") || verifyErr == nil || result.Passed || result.DiagnosticsOmitted != 0 || len(result.Diagnostics) != len(queries) {
						t.Fatalf("omitted starter control must reject exactly five intended queries: verify=%v result=%+v witness=%+v", verifyErr, result, witness)
					}
					expected := make(map[string]bool, len(queries))
					for _, query := range queries {
						expected["site contract: local starter query missing Start: "+query] = true
					}
					for _, diagnostic := range result.Diagnostics {
						// The current verifier preserves a console argument's JSON
						// string representation. Decode that form, while accepting
						// a plain string if the helper later exposes one directly.
						message := diagnostic.Message
						var decoded string
						if err := json.Unmarshal([]byte(message), &decoded); err == nil {
							message = decoded
						}
						if diagnostic.Kind != "console_error" || !expected[message] {
							t.Fatalf("omission rejected for an unrelated reason: %+v", diagnostic)
						}
						delete(expected, message)
					}
					if len(expected) != 0 {
						t.Fatalf("omission did not report every exact intended query: missing=%v", expected)
					}
				} else if len(witness.StarterFailures) != 0 || verifyErr != nil || !result.Passed {
					t.Fatalf("local starter task finding: verify=%v diagnostics=%+v witness=%+v", verifyErr, result.Diagnostics, witness)
				}
				assertSiteScreenshotSize(t, result.Screenshot, fixture.width, 1100)
			})
		}
	}
}

type siteDocs637SearchWitness struct {
	Schema          int      `json:"schema"`
	Mode            string   `json:"mode"`
	Ready           bool     `json:"ready"`
	Completed       bool     `json:"completed"`
	GuideCount      int      `json:"guide_count"`
	Queries         []string `json:"queries"`
	StarterFailures []string `json:"starter_failures"`
	ControlFailures []string `json:"control_failures"`
}

func siteDocs637Digest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// The owner's 2026-10-21 finding: the visible notice printed the FULL 40-hex
// reviewed commit next to a <meta> tag that already carries the identical
// value -- redundant and unreadable to a visitor. The commit now stays
// machine-readable ONLY (the meta tag); the visible notice states just the
// reviewed date plus, where one remains, one plain-English limitation
// sentence. These sentinels name each way that contract can break.
var errSiteDocs637NoticeShape = errors.New("reviewed-source metadata and primary header notice must be unique and complete")
var errSiteDocs637NoticeSourceDrift = errors.New("primary notice source metadata differs from the retained review baseline")
var errSiteDocs637NoticeVisibleSHA = errors.New("reviewed source must stay machine-readable only (the meta tag); it must not reappear as visible notice text")
var errSiteDocs637NoticeDateMissing = errors.New("primary header notice must state the reviewed date recorded in the review baseline")

// siteDocs637FortyHex matches a full-length commit SHA. The primary notice
// must never contain one: that is the entire shape of the owner's finding.
var siteDocs637FortyHex = regexp.MustCompile(`[0-9a-fA-F]{40}`)

type siteDocs637Review struct {
	Source   string            `json:"source"`
	Reviewed string            `json:"reviewed"`
	SHA256   map[string]string `json:"sha256"`
}

// siteDocs637ReviewDateText renders the review manifest's ISO date the way a
// visitor reads it on the page ("October 18, 2026"), so the contract can
// require the date in visible text without requiring the commit alongside it.
func siteDocs637ReviewDateText(reviewed string) (string, error) {
	parsed, err := time.Parse("2006-01-02", reviewed)
	if err != nil {
		return "", err
	}
	return parsed.Format("January 2, 2006"), nil
}

func siteDocs637NoticeContract(body []byte, review siteDocs637Review) error {
	if siteDocs637Digest(body) != review.SHA256["gallery/docs.html"] {
		return errors.New("handbook content differs from its target review pin")
	}
	metaTags := regexp.MustCompile(`<meta\b[^>]*\bname="commandem-docs-source"[^>]*>`).FindAll(body, -1)
	headers := regexp.MustCompile(`(?s)<header>.*?</header>`).FindAll(body, -1)
	headerOpen := regexp.MustCompile(`<header\b[^>]*>`).FindAll(body, -1)
	if len(metaTags) != 1 || len(headers) != 1 || len(headerOpen) != 1 || bytes.Count(body, []byte("</header>")) != 1 || review.Source == "" {
		return errSiteDocs637NoticeShape
	}
	meta := regexp.MustCompile(`\bcontent="([^"]+)"`).FindSubmatch(metaTags[0])
	noticeOpen := regexp.MustCompile(`<p\b[^>]*\bclass="notice"[^>]*>`)
	notices := regexp.MustCompile(`(?s)<p\b[^>]*\bclass="notice"[^>]*>.*?</p>`).FindAll(headers[0], -1)
	if len(meta) != 2 || len(notices) != 1 || len(noticeOpen.FindAll(headers[0], -1)) != 1 {
		return errSiteDocs637NoticeShape
	}
	// The meta tag is the sole machine-readable pin and must still match the
	// retained baseline exactly.
	if string(meta[1]) != review.Source {
		return errSiteDocs637NoticeSourceDrift
	}
	// The reviewed commit must never reappear as visible text, meta tag or not.
	if siteDocs637FortyHex.Match(notices[0]) {
		return errSiteDocs637NoticeVisibleSHA
	}
	dateText, err := siteDocs637ReviewDateText(review.Reviewed)
	if err != nil || !bytes.Contains(notices[0], []byte(dateText)) {
		return errSiteDocs637NoticeDateMissing
	}
	return nil
}

// Only the primary notice and the affected HTML content pin are in scope.
// This deliberately does not restamp inherited code-contract freshness drift.
func TestSiteDocs637PrimarySourceNotice(t *testing.T) {
	t.Parallel()
	body, review := siteDocs637NoticeFixture(t)
	if err := siteDocs637NoticeContract(body, review); err != nil {
		t.Fatal(err)
	}
}

func TestSiteDocs637PrimarySourceNoticeControl(t *testing.T) {
	t.Parallel()
	body, review := siteDocs637NoticeFixture(t)

	header := regexp.MustCompile(`(?s)<header>.*?</header>`).Find(body)
	if header == nil {
		t.Fatal("INVALID source-notice instrument: no unique primary header")
	}
	notice := regexp.MustCompile(`(?s)<p\b[^>]*\bclass="notice"[^>]*>.*?</p>`).Find(header)
	if notice == nil {
		t.Fatal("INVALID source-notice instrument: no unique primary notice")
	}
	meta := regexp.MustCompile(`<meta\b[^>]*\bname="commandem-docs-source"[^>]*>`).Find(body)
	if meta == nil || !bytes.Contains(meta, []byte(review.Source)) {
		t.Fatal("INVALID source-notice instrument: no matching source meta tag")
	}

	// withPin deep-copies the SHA256 map per mutation so one subtest's pin
	// can never leak into another's (the map is otherwise shared by reference).
	withPin := func(changed []byte) ([]byte, siteDocs637Review) {
		r := review
		r.SHA256 = make(map[string]string, len(review.SHA256))
		for k, v := range review.SHA256 {
			r.SHA256[k] = v
		}
		r.SHA256["gallery/docs.html"] = siteDocs637Digest(changed)
		return changed, r
	}

	// The real, current page is the healthy baseline: calibrating against an
	// identity copy means a failure here convicts the fix, not the instrument.
	healthy, healthyReview := withPin(append([]byte(nil), body...))
	if err := siteDocs637NoticeContract(healthy, healthyReview); err != nil {
		t.Fatalf("healthy source-notice control: %v", err)
	}

	// RED CONTROL: the meta tag drifting off the recorded baseline must fail
	// even though the visible notice is untouched.
	driftedSHA := []byte("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef")
	driftedMeta := bytes.Replace(meta, []byte(review.Source), driftedSHA, 1)
	drifted, driftedReview := withPin(bytes.Replace(healthy, meta, driftedMeta, 1))
	if err := siteDocs637NoticeContract(drifted, driftedReview); !errors.Is(err, errSiteDocs637NoticeSourceDrift) {
		t.Fatalf("a drifted meta source with an otherwise-healthy notice must fail the source-drift check, got %v", err)
	}

	// RED CONTROL: the owner's exact finding -- the reviewed commit
	// reappearing as visible text -- must fail even though the meta tag
	// still pins the correct baseline.
	leaked := bytes.Replace(notice, []byte("</p>"), []byte(" ("+review.Source+")</p>"), 1)
	leakedBody, leakedReview := withPin(bytes.Replace(healthy, notice, leaked, 1))
	if err := siteDocs637NoticeContract(leakedBody, leakedReview); !errors.Is(err, errSiteDocs637NoticeVisibleSHA) {
		t.Fatalf("a reviewed commit reappearing in visible text must fail the visible-SHA check, got %v", err)
	}

	// RED CONTROL: the visible notice must still name the reviewed date.
	dateText, err := siteDocs637ReviewDateText(review.Reviewed)
	if err != nil {
		t.Fatalf("INVALID source-notice instrument: unparseable reviewed date %q: %v", review.Reviewed, err)
	}
	if !bytes.Contains(notice, []byte(dateText)) {
		t.Fatalf("INVALID source-notice instrument: primary notice does not contain the reviewed date %q", dateText)
	}
	undated := bytes.Replace(notice, []byte(dateText), []byte("an earlier pass"), 1)
	undatedBody, undatedReview := withPin(bytes.Replace(healthy, notice, undated, 1))
	if err := siteDocs637NoticeContract(undatedBody, undatedReview); !errors.Is(err, errSiteDocs637NoticeDateMissing) {
		t.Fatalf("a notice missing the reviewed date must fail the date check, got %v", err)
	}

	for _, control := range []struct {
		name string
		tag  []byte
	}{
		{"meta", meta}, {"primary-header", header}, {"primary-notice", notice},
	} {
		for _, duplicate := range []bool{false, true} {
			mode := "missing"
			var replacement []byte
			if duplicate {
				mode = "duplicate"
				replacement = append(append([]byte(nil), control.tag...), control.tag...)
			}
			t.Run(mode+"-"+control.name, func(t *testing.T) {
				changed := bytes.Replace(healthy, control.tag, replacement, 1)
				changedBody, changedReview := withPin(changed)
				if err := siteDocs637NoticeContract(changedBody, changedReview); !errors.Is(err, errSiteDocs637NoticeShape) {
					t.Fatalf("%s %s with a valid content pin must fail the shape check, got %v", mode, control.name, err)
				}
			})
		}
	}
	// Other section notes may qualify a separate review. They cannot
	// substitute for the one primary header notice, and their own identifier
	// (not a full commit SHA here) need not share its baseline.
	sectionNote := []byte(`<p class="notice">Separate section review at <code>section-only-review</code>.</p></main>`)
	qualifiedBody, qualifiedReview := withPin(bytes.Replace(healthy, []byte("</main>"), sectionNote, 1))
	if err := siteDocs637NoticeContract(qualifiedBody, qualifiedReview); err != nil {
		t.Fatalf("independent section qualification must preserve primary notice contract: %v", err)
	}
}

func siteDocs637NoticeFixture(t *testing.T) ([]byte, siteDocs637Review) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "gallery", "docs.html"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "gallery", "docs-review.json"))
	if err != nil {
		t.Fatal(err)
	}
	var review siteDocs637Review
	if err := json.Unmarshal(raw, &review); err != nil {
		t.Fatal(err)
	}
	return body, review
}

// Verify handbook command spellings against the actual CLI in an empty HOME.
// Dependency preflight is help-only so no installed provider auth probe runs.
func TestSiteDocsCLIExamples(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	counter := newCLI(t)
	marker, fake := siteDocs637WorkspaceCalibrateCounter(t, counter)
	for _, example := range []struct{ name, template string }{
		{"writing", "documents"}, {"scratch", "simple"}, {"empty", "blank"},
	} {
		t.Run(example.template, func(t *testing.T) {
			c := newCLI(t)
			support := filepath.Join(c.home, "support")
			cwd := filepath.Join(c.home, "commands")
			for _, path := range []string{support, cwd} {
				if err := os.MkdirAll(path, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			// Darwin's /var alias is canonicalized by the child's Getwd.
			// Compare the durable registration against that same owned cwd,
			// while still delivering the literal relative handbook arguments.
			var err error
			cwd, err = filepath.EvalSymlinks(cwd)
			if err != nil {
				t.Fatal(err)
			}
			extra := siteDocs637WorkspaceEnv(t, support, marker, fake)
			if err := os.WriteFile(marker, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			// These are the literal relative handbook arguments; do not chdir
			// the Go process or substitute an absolute project-name argument.
			out, stderr, code := siteDocs637WorkspaceRun(c, cwd, extra,
				"new", example.name, "--template", example.template)
			if code != 0 {
				t.Fatalf("workspace guide example exited %d: %s", code, stderr)
			}
			if !strings.Contains(out, "No build setup or automated agent task was started.") {
				t.Fatalf("missing create-only completion: %s", out)
			}
			dir := filepath.Join(cwd, example.name)
			siteDocs637WorkspaceFootprint(t, dir, example.template)
			siteDocs637WorkspaceManifest(t, filepath.Join(dir, "commandem.toml"), map[string]any{"name": example.name})
			siteDocs637WorkspaceManifest(t, filepath.Join(support, "projects", example.name+".toml"),
				map[string]any{"name": example.name, "working_dir": dir})
			if got := siteDocs637WorkspaceCounter(t, marker); got != 0 {
				t.Fatalf("workspace creation invoked the calibrated fake %d times", got)
			}
			// Ordinary local Git metadata and disabled *.sample hooks are
			// allowed; no commit, remote, active hook or hooksPath is allowed.
			if _, _, code := siteDocs637WorkspaceGit(c, dir, "rev-parse", "--verify", "HEAD"); code == 0 {
				t.Fatal("workspace creation made a Git commit")
			}
			remote, gitErr, code := siteDocs637WorkspaceGit(c, dir, "remote")
			if code != 0 || strings.TrimSpace(remote) != "" {
				t.Fatalf("workspace remote: %s %s", remote, gitErr)
			}
			_, gitErr, code = siteDocs637WorkspaceGit(c, dir, "config", "--local", "--get", "core.hooksPath")
			if code != 1 {
				t.Fatalf("workspace configured hooksPath (exit %d): %s", code, gitErr)
			}
			hooks, err := os.ReadDir(filepath.Join(dir, ".git", "hooks"))
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			for _, hook := range hooks {
				info, err := hook.Info()
				if err != nil {
					t.Fatal(err)
				}
				if !strings.HasSuffix(hook.Name(), ".sample") && (info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 || info.Mode()&os.ModeSymlink != 0) {
					t.Fatalf("workspace created an active hook: %s", hook.Name())
				}
			}
			for _, args := range [][]string{{"queue", "--json"}, {"queue", "--receipts", "--json"}} {
				out, stderr, code := siteDocs637WorkspaceRun(c, cwd, extra, args...)
				if code != 0 {
					t.Fatalf("workspace queue inspection exited %d: %s", code, stderr)
				}
				var state struct {
					Runs     []json.RawMessage `json:"runs"`
					Receipts []json.RawMessage `json:"receipts"`
				}
				if err := json.Unmarshal([]byte(out), &state); err != nil {
					t.Fatalf("workspace queue JSON: %v", err)
				}
				if len(state.Runs) != 0 || len(state.Receipts) != 0 {
					t.Fatalf("workspace queued a run or receipt: %s", out)
				}
			}
			if got := siteDocs637WorkspaceCounter(t, marker); got != 0 {
				t.Fatalf("workspace workflow invoked the calibrated fake %d times", got)
			}
		})
	}
}

// Use the real offline autopilot route, not direct script invocation, to prove
// the counter observes delivery. Its Git fixture, HOME and support are separate
// from all three workspace cases. A pre-marker exit is an invalid calibration.
func siteDocs637WorkspaceCalibrateCounter(t *testing.T, c *cli) (string, string) {
	t.Helper()
	support := filepath.Join(c.home, "calibration-support")
	dir := filepath.Join(c.home, "calibration-project")
	for _, path := range []string{support, dir} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \"WorkspaceCalibration\"\n")
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "fixture@users.noreply.github.com"},
		{"config", "user.name", "Fixture"}, {"add", "-A"},
		{"-c", "core.hooksPath=/dev/null", "commit", "-q", "-m", "local calibration fixture"},
	} {
		out, stderr, code := siteDocs637WorkspaceGit(c, dir, args...)
		if code != 0 {
			t.Fatalf("calibration Git fixture: %s %s", out, stderr)
		}
	}
	line, err := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "result": "AUTOPILOT_DONE",
		"session_id": "synthetic-workspace-calibration", "total_cost_usd": 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	fake := c.fakeClaude(string(line))
	marker := filepath.Join(c.home, "startup-counter")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(fake)
	if err != nil {
		t.Fatal(err)
	}
	quotedMarker := "'" + strings.ReplaceAll(marker, "'", "'\\''") + "'"
	if !strings.HasPrefix(string(script), "#!/bin/sh\n") {
		t.Fatal("unexpected fake script header")
	}
	instrumented := "#!/bin/sh\nprintf '%s\\n' invoked >> " + quotedMarker + "\n" + strings.TrimPrefix(string(script), "#!/bin/sh\n")
	if err := os.WriteFile(fake, []byte(instrumented), 0o700); err != nil {
		t.Fatal(err)
	}
	extra := siteDocs637WorkspaceEnv(t, support, marker, fake)
	// Registration and execution must receive exactly the same support override.
	if out, stderr, code := siteDocs637WorkspaceRun(c, dir, extra, "add", dir); code != 0 {
		t.Fatalf("calibration registration: %s %s", out, stderr)
	}
	goal := "Synthetic offline workspace counter calibration"
	out, stderr, code := siteDocs637WorkspaceRun(c, dir, extra,
		"autopilot", "WorkspaceCalibration", goal, "--agent", "claude", "--yes", "--force",
		"--max-turns", "1", "--verify", "test -f main.go", "--seed=false", "--on-limit", "stop", "--failover=")
	if code != 0 {
		t.Fatalf("invalid fake calibration, exit %d: %s %s", code, out, stderr)
	}
	count := siteDocs637WorkspaceCounter(t, marker)
	if count == 0 {
		t.Fatal("invalid calibration: real CLI never reached the fake counter")
	}
	out, stderr, code = siteDocs637WorkspaceRun(c, dir, extra, "queue", "--receipts", "--json")
	if code != 0 {
		t.Fatalf("calibration receipt: %s", stderr)
	}
	var receipts struct {
		Receipts []struct {
			Project string  `json:"project"`
			Task    string  `json:"task"`
			Reason  string  `json:"reason"`
			Turns   int     `json:"turns"`
			CostUSD float64 `json:"cost_usd"`
			RunID   string  `json:"run_id"`
		} `json:"receipts"`
	}
	if err := json.Unmarshal([]byte(out), &receipts); err != nil {
		t.Fatal(err)
	}
	if len(receipts.Receipts) != 1 {
		t.Fatalf("invalid calibration receipt count: %s", out)
	}
	r := receipts.Receipts[0]
	if r.Project != "WorkspaceCalibration" || r.Task != goal || r.Reason != "verified" || r.Turns != 1 || r.CostUSD != 0 || r.RunID == "" {
		t.Fatalf("invalid calibration: marker without exact one-turn synthetic receipt: %s", out)
	}
	t.Logf("local fake calibration reached %d invocations and one verified zero-cost turn; no real provider", count)
	return marker, fake
}

// Each child gets only owned HOME, system tool PATH and explicit safe settings.
// A missing/invalid override can fall back to installed discovery; validate it
// before every command and never deliberately exercise an invalid override.
func siteDocs637WorkspaceEnv(t *testing.T, support, marker, fake string) []string {
	t.Helper()
	info, err := os.Lstat(fake)
	if err != nil || !filepath.IsAbs(fake) || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Fatal("fake provider override must remain an existing executable regular file")
	}
	return []string{
		"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "COMMANDEM_AGENT_MEM_MB=0",
		"COMMANDEM_CLAUDE_BIN=" + fake, "COMMANDEM_CODEX_BIN=" + fake, "COMMANDEM_GEMINI_BIN=" + fake,
		"COMMANDEM_SITE_DOCS_637_MARKER=" + marker,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
	}
}

func siteDocs637WorkspaceRun(c *cli, dir string, extra []string, args ...string) (string, string, int) {
	c.t.Helper()
	for _, entry := range extra {
		if strings.HasPrefix(entry, "COMMANDEM_CLAUDE_BIN=") {
			fake := strings.TrimPrefix(entry, "COMMANDEM_CLAUDE_BIN=")
			info, err := os.Lstat(fake)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
				c.t.Fatal("fake override disappeared before child launch")
			}
		}
	}
	return siteDocs637WorkspaceCommand(c, dir, extra, binPath, args...)
}

func siteDocs637WorkspaceGit(c *cli, dir string, args ...string) (string, string, int) {
	c.t.Helper()
	// exec.Command resolves a bare name from the parent PATH before cmd.Env.
	// Match the actual CLI child's fixed system PATH instead of that parent.
	for _, systemDir := range []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		git := filepath.Join(systemDir, "git")
		info, err := os.Stat(git)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return siteDocs637WorkspaceCommand(c, dir, []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}, git, args...)
		}
	}
	c.t.Fatal("workspace fixture requires Git in the same fixed system PATH as its CLI child")
	return "", "", 1
}

func siteDocs637WorkspaceCommand(c *cli, dir string, extra []string, executable string, args ...string) (string, string, int) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = dir
	cmd.Env = append([]string{"HOME=" + c.home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}, extra...)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		c.t.Fatalf("owned workspace child timed out: %v", ctx.Err())
	}
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		c.t.Fatalf("owned workspace child failed: %v", err)
	}
	return out.String(), stderr.String(), code
}

func siteDocs637WorkspaceCounter(t *testing.T, marker string) int {
	t.Helper()
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 {
		return 0
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "invoked" {
			t.Fatalf("malformed fake-counter evidence: %q", line)
		}
	}
	return len(strings.Split(strings.TrimSpace(string(raw)), "\n"))
}

func siteDocs637WorkspaceManifest(t *testing.T, path string, want map[string]any) {
	t.Helper()
	var got map[string]any
	if _, err := toml.DecodeFile(path, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("workspace manifest/registration gained configuration: got %#v, want %#v", got, want)
	}
}

func siteDocs637WorkspaceFootprint(t *testing.T, dir, template string) {
	t.Helper()
	want := []string{".git/", "commandem.toml"}
	if template != "blank" {
		want = append(want, "AGENTS.md", "CLAUDE.md", "GEMINI.md", "README.md", "notes/", "notes/README.md")
	}
	if template == "documents" {
		want = append(want, "documents/", "documents/README.md", "references/", "references/README.md")
	}
	var got []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			rel += "/"
		}
		got = append(got, rel)
		if rel == ".git/" {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s workspace footprint: got %v, want %v", template, got, want)
	}
}

// This script only observes and drives the authored UI. It does not rebuild
// its index or matching logic. Only the dedicated loopback cases emit a witness.
const siteDocs637StarterAssertions = `<script>
window.siteDocs637CheckStarterQueries = fail => {
  const input = document.getElementById('docs-query');
  const results = document.getElementById('docs-search-results');
  const queries = ['documents', 'blank', 'simple workspace', 'blank workspace', 'BlAnK WoRkSpAcE'];
  const failures = [];
  if (!input || !results) { fail('starter search controls missing'); return {queries:[], failures}; }
  for (const text of queries) {
    input.value = text;
    input.dispatchEvent(new Event('input'));
    const link = results.querySelector('a[href="#start"]');
    if (!link) {
      failures.push(text);
      fail('local starter query missing Start: ' + text);
      continue;
    }
    if (!link.getClientRects().length || !document.querySelector('section.guide#start'))
      fail('starter result is hidden or has no guide destination');
    const summary = link.parentElement.querySelector('p');
    if (!summary || !summary.textContent.toLocaleLowerCase('en').includes(text.split(' ')[0].toLocaleLowerCase('en')))
      fail('starter result lost matching visible context');
  }
  const last = results.querySelector('a[href="#start"]');
  if (last) {
    const original = location.href;
    last.click();
    if (location.hash !== '#start') fail('starter result does not navigate to Start');
    history.replaceState(null, '', original);
    scrollTo(0, 0);
  }
  input.blur();
  return {queries, failures};
};
window.addEventListener('load', () => setTimeout(async () => {
  const mode = new URLSearchParams(location.search).get('search-fixture');
  if (mode === 'starter-pixels') {
    const starter = document.querySelector('[data-local-workspace-starters]');
    if (!starter) console.error('site contract: starter instructions missing for pixel capture');
    else {
      starter.scrollIntoView({block:'start'});
      if (!starter.getClientRects().length || starter.getBoundingClientRect().top < -1 || starter.getBoundingClientRect().top > 1)
        console.error('site contract: starter instructions not positioned for pixel capture');
    }
    return;
  }
  if (mode !== 'local-starters' && mode !== 'omitted-starters') return;
  const witness = {schema:1, mode, ready:false, completed:false,
    guide_count:document.querySelectorAll('section.guide').length,
    queries:[], starter_failures:[], control_failures:[]};
  const fail = message => {
    if (!message.startsWith('local starter query missing Start: ')) witness.control_failures.push(message);
    console.error('site contract: ' + message);
  };
  const panel = document.getElementById('docs-search');
  const input = document.getElementById('docs-query');
  const status = document.getElementById('docs-search-status');
  const results = document.getElementById('docs-search-results');
  const start = document.querySelector('section.guide#start');
  if (witness.guide_count !== 7) fail('starter fixture changed the seven guides');
  const starterHref = window.siteDocsAuthoredFixture ? './guide-first-project.html' : '/guide-first-project';
  if (!start || !start.querySelector('a[href="' + starterHref + '"]')) fail('Start lost its detailed guide link');
  if (!panel || panel.hidden || !input || input.disabled || !status || !results) fail('shipped search initializer is not ready');
  else {
    witness.ready = true;
    const search = text => { input.value = text; input.dispatchEvent(new Event('input')); };
    if (results.children.length || !status.textContent.includes('Type to search')) fail('starter fixture bad initial state');
    search('accounts');
    if (!results.querySelector('a[href="#configure"]')) fail('starter fixture lost account positive');
    search('account model');
    if (!results.querySelector('a[href="#recover"]')) fail('starter fixture lost multiword account positive');
    for (const link of results.querySelectorAll('a')) if (!document.querySelector(link.getAttribute('href')))
      fail('starter fixture unrelated result has no destination');
    search('unfindable-xyz');
    if (results.children.length || !status.textContent.includes('No topics found')) fail('starter fixture lost no-result behavior');
    search('<img src=x onerror=alert(1)>');
    if (results.querySelector('img') || results.children.length) fail('starter fixture query became markup');
    search('a b c d e f g h i');
    if (!status.textContent.includes('at most eight') || results.children.length) fail('starter fixture lost word bound');
    search('accounts' + ' '.repeat(80 - 'accounts'.length) + 'unfindable-xyz');
    if (!results.querySelector('a[href="#configure"]')) fail('starter fixture lost character bound');
    panel.querySelector('form').reset();
    if (input.value || results.children.length || document.activeElement !== input) fail('starter fixture lost reset/focus');
    const checked = window.siteDocs637CheckStarterQueries(fail);
    witness.queries = checked.queries;
    witness.starter_failures = checked.failures;
    // A real fragment click can schedule its anchor scroll after the helper's
    // synchronous reset. Let that navigation settle before aligning the actual
    // search panel for the separate result screenshot and completion witness.
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    panel.scrollIntoView({block:'start'});
    await new Promise(resolve => requestAnimationFrame(resolve));
    const searchBox = panel.getBoundingClientRect();
    if (searchBox.top < -1 || searchBox.top > 1) fail('starter search panel not positioned for result capture');
    witness.completed = true;
  }
  try {
    const response = await fetch('/__site-docs-637-witness', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(witness)});
    if (!response.ok) console.error('site contract: starter completion witness refused');
  } catch (_) { console.error('site contract: starter completion witness failed'); }
}, 150));
</script>`

// Assertions are injected by the loopback fixture, never shipped on the site.
// Focus checks establish DOM focusability, not a full keyboard/screen-reader
// audit. The visible Docs entry must survive every tested viewport.
const siteDocsAssertions = `<script>
window.addEventListener('load', () => setTimeout(() => {
  const fail = message => console.error('site contract: ' + message);
  if (document.documentElement.scrollWidth > innerWidth + 1)
    fail('horizontal overflow ' + document.documentElement.scrollWidth + ' > ' + innerWidth);
  const docsHref = window.siteDocsAuthoredFixture ? './docs.html' : '/docs';
  const docs = document.querySelector('nav.home-nav .links a[href="' + docsHref + '"]');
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
      window.siteDocs637CheckStarterQueries(fail);
      input.blur();
    }
  }
}, 150));
</script>`
