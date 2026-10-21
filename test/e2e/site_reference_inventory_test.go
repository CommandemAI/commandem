package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Reviewed authored reference tuples, independently compared with main527's
// 544 rows and its one added Project-news feature row. 2026-10-21: two more
// reviewed rows from 97613660 -- workspace "Fleet" (reference-workspaces.html
// #fleet, the S13 Fleet area) and cli "commandem deployment" (a shipped verb the
// CLI index had omitted). This is a content identity gate, not a certificate of
// renderer state or prose correctness.
const siteReferenceReviewedRowCount = "547"
const siteReferenceReviewedIdentitySHA256 = "4b7a7d2cf02e9097a29d46331d1bc548824eef4db09161559db935d463354a7c"

type siteReferenceIdentity [4]string // kind, explicit key or empty, exact href, normalized label

var siteReferenceRowPattern = regexp.MustCompile(`(?s)<li\b([^>]*\bdata-reference-row\b[^>]*)>(.*?)</li>`)

// Deliberately narrow to the current authored shape: an li with a first,
// plain-text primary anchor and double-quoted identity attributes. Fail closed
// when markup changes; do not treat this as a general HTML parser.
func siteReferenceIdentities(body []byte) ([]siteReferenceIdentity, error) {
	rows := siteReferenceRowPattern.FindAllSubmatch(body, -1)
	markers := regexp.MustCompile(`\bdata-reference-row\b`).FindAll(body, -1)
	if len(rows) == 0 || len(rows) != len(markers) {
		return nil, fmt.Errorf("unsupported or missing reference row shape: markers=%d parsed=%d", len(markers), len(rows))
	}
	attr := func(attrs, name string, required bool) (string, error) {
		mentioned := regexp.MustCompile(`(?:^|\s)`+regexp.QuoteMeta(name)+`(?:\s|=|$)`).FindAllString(attrs, -1)
		values := regexp.MustCompile(`(?:^|\s)`+regexp.QuoteMeta(name)+`="([^"]*)"`).FindAllStringSubmatch(attrs, -1)
		if len(mentioned) != len(values) || len(values) > 1 || required && len(values) != 1 {
			return "", fmt.Errorf("unsupported or duplicate identity attribute: %s", name)
		}
		if len(values) == 0 {
			return "", nil
		}
		return html.UnescapeString(values[0][1]), nil
	}
	var result []siteReferenceIdentity
	anchor := regexp.MustCompile(`(?s)^\s*<a\b([^>]*)>([^<]*)</a>`)
	for i, row := range rows {
		link := anchor.FindSubmatch(row[2])
		if link == nil {
			return nil, fmt.Errorf("unsupported primary anchor at reference row %d", i)
		}
		kind, err := attr(string(row[1]), "data-kind", true)
		if err != nil {
			return nil, err
		}
		key, err := attr(string(row[1]), "data-reference-key", false)
		if err != nil {
			return nil, err
		}
		href, err := attr(string(link[1]), "href", true)
		if err != nil {
			return nil, err
		}
		label := strings.Join(strings.Fields(html.UnescapeString(string(link[2]))), " ")
		if kind == "" || href == "" || label == "" {
			return nil, fmt.Errorf("empty identity field at reference row %d", i)
		}
		result = append(result, siteReferenceIdentity{kind, key, href, label})
	}
	return result, nil
}

// Canonical form is standard Go JSON for each exact tuple, sorted by encoded
// bytes, joined with newline and followed by a final newline. Reject duplicate
// identities before hashing so repeated rows cannot hide behind set equality.
func siteReferenceIdentityDigest(rows []siteReferenceIdentity) (string, error) {
	keys := make([]string, 0, len(rows))
	seen := make(map[string]bool)
	for _, row := range rows {
		encoded, err := json.Marshal(row)
		if err != nil {
			return "", err
		}
		key := string(encoded)
		if seen[key] {
			return "", fmt.Errorf("duplicate reference identity: %s", key)
		}
		seen[key] = true
		keys = append(keys, key)
	}
	sort.Strings(keys)
	digest := sha256.Sum256([]byte(strings.Join(keys, "\n") + "\n"))
	return hex.EncodeToString(digest[:]), nil
}

func TestSiteReferenceIdentityInventory(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, layout string) []byte {
		t.Helper()
		body, err := os.ReadFile(filepath.Join("..", "..", layout, "reference.html"))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	parse := func(t *testing.T, body []byte) []siteReferenceIdentity {
		t.Helper()
		rows, err := siteReferenceIdentities(body)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	body := read(t, "gallery")
	actual := parse(t, body)
	digest, err := siteReferenceIdentityDigest(actual)
	if err != nil || digest != siteReferenceReviewedIdentitySHA256 || fmt.Sprint(len(actual)) != siteReferenceReviewedRowCount {
		t.Fatalf("reviewed authored reference identity changed: rows=%d sha256=%s err=%v", len(actual), digest, err)
	}
	target := -1
	for i, row := range actual {
		if row == (siteReferenceIdentity{"feature", "", "./reference-project.html#project-news", "Project news in Roadmap"}) {
			target = i
		}
	}
	rawRows := siteReferenceRowPattern.FindAll(body, -1)
	if target < 0 || len(rawRows) != len(actual) {
		t.Fatal("INVALID: physical mutation target absent from healthy authored input")
	}
	t.Run("actual-authored-and-served", func(t *testing.T) {
		// Default tests qualify authored bytes. Opt-in browser release also
		// requires the actual served dist file; no build or discovery occurs here.
		if os.Getenv("COMMANDEM_SITE_DOCS_BROWSER") == "1" {
			served := parse(t, read(t, "dist"))
			hash, err := siteReferenceIdentityDigest(served)
			if err != nil || hash != siteReferenceReviewedIdentitySHA256 || fmt.Sprint(len(served)) != siteReferenceReviewedRowCount {
				t.Fatalf("reviewed served reference identity changed: rows=%d sha256=%s err=%v", len(served), hash, err)
			}
		}
	})
	raw := rawRows[target]
	unrelated := []byte(`<li data-reference-row data-kind="feature"><a href="./reference-project.html#unrelated-fixture">Unrelated fixture</a></li>`)
	missing := bytes.Replace(body, raw, nil, 1)
	extra := bytes.Replace(body, raw, append(append([]byte(nil), raw...), unrelated...), 1)
	duplicate := bytes.Replace(body, raw, append(append([]byte(nil), raw...), raw...), 1)
	// Change only a valid primary href in the existing physical row. The same
	// HTML extractor must succeed and preserve all 545 rows before SHA rejects it.
	substituteRow := bytes.Replace(raw, []byte(`href="./reference-project.html#project-news"`), []byte(`href="./reference-project.html#unrelated-fixture"`), 1)
	if bytes.Equal(substituteRow, raw) {
		t.Fatal("INVALID: href substitution was not physically delivered")
	}
	substitution := bytes.Replace(body, raw, substituteRow, 1)
	for _, control := range []struct {
		name      string
		body      []byte
		delta     int
		duplicate bool
	}{
		{"missing-project-news", missing, -1, false},
		{"extra-row", extra, 1, false},
		{"duplicate-row", duplicate, 1, true},
		{"same-count-substitution", substitution, 0, false},
	} {
		t.Run(control.name, func(t *testing.T) {
			changed := parse(t, control.body)
			if len(changed) != len(actual)+control.delta {
				t.Fatalf("INVALID: physical row mutation count=%d want=%d", len(changed), len(actual)+control.delta)
			}
			hash, err := siteReferenceIdentityDigest(changed)
			if control.duplicate {
				if err == nil || !strings.HasPrefix(err.Error(), "duplicate reference identity:") {
					t.Fatalf("duplicate must be rejected by identity, got sha256=%s err=%v", hash, err)
				}
				return
			}
			if err != nil || hash == siteReferenceReviewedIdentitySHA256 {
				t.Fatalf("parsed changed identity must differ using the same digest: sha256=%s err=%v", hash, err)
			}
		})
	}
}
