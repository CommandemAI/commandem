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
// CLI index had omitted). 2026-10-27 (Mission m-914cd4b5, task t-43d3dfba): two
// more rows repairing the pre-existing ProjectNewsRegion initializer-index
// collision -- "showMaintenance" and "significanceFilterRaw" previously shared
// the single "reference-project.html#project-news" target, so the optional
// test_615_reference_coverage_repair.py checks could resolve only one
// preference's evidence per shared anchor. Each preference now cites its own
// unique anchor in reference-project.html's existing prose (own id, own
// <code>storage -> initializer</code> span) and gets its own reference.html
// search-index row (kind "preference", in the Feature explanations group next
// to "Project news in Roadmap", whose own count moved 33 -> 35). 2026-10-28:
// one more reviewed row -- cli "commandem release" (the new Conventional-
// Commits semver/changelog verb, inserted between "commandem pull" and
// "commandem rewind" in both reference-cli.html and this index). 2026-10-28
// (settings autosave S3, 680c79858/7295dd251): the raw settings editor's
// "Save" control row became "Retry" and one row was added for "Reload saved
// (discard edits)" (Static controls 162 -> 163). 2026-10-30 (coordinator-
// directed Missions|Campaigns-tabs reference fix): three more reviewed rows
// -- the "Default roadmap tab" Settings Picker (control) and its
// roadmapDefaultTabRaw preference (both added alongside the per-project
// Roadmap-tab memory feature), and "commandem quick" (the quick-actions
// lane's CLI verb, inserted between "commandem pull" and "commandem
// release" in both reference-cli.html and this index) -- rows 555 -> 558.
// Later reviewed rows (debrief, launch, toolbar, Overview) brought it to 562;
// 2026-11-04 (batch 3, Home redesign): four opt-in widget rows (Review queue,
// Project buckets, Usage summary, Connect your phone) -- 562 -> 566;
// 2026-11-04 (batch 4, panes): the "Ask before merging an agent branch" control
// and its skipBranchMergeConfirm default -- 566 -> 568.
// This is a
// content identity gate, not a certificate of renderer state or prose
// correctness.
// Chat-tab redesign: retain 568 released identities plus the two Icons-only chat tab declarations.
// Batch 13: 570 -> 572. The two extra rows come from the merged lanes'
// reference-cli.html and reference-context.html changes.
// Journal read/refusal CLI: add journal and the previously missing slot row only.
// 2026-11-19 (Mission 1150) 574 -> 606, every change reviewed against source: CLI
// +instructions, +squadron; Bridge and Review workspaces (+2); palette Log, Run
// signals, Runner settings replace three renamed entries and three removed ones
// (-3 net); LimitRuleEditor and new Settings controls and defaults; three new
// conversation styles; six Project news button rows that coverage already
// declared but the index lacked.
// 2026-11-20: add merge-driver; rename Log to Output and Command Center to
// Fleet Bridge with the same anchors. The built site emits clean route hrefs.
// 2026-11-24: add identity (Commit identity), one CLI row reviewed against cmd/commandem/identity.go.
// 2026-11-25: terminal adds one row in 650dc97f2. The served link uses
// the same anchor on the clean /reference-cli route.
// The per-project Design tab adds one identity on the workspace reference.
// 2026-11-25: add the owner-steps CLI row on both routes.
// Device linking adds the link CLI row on both routes.
// Admiral, profile, and the Launch squadron palette destination add three rows.
// Orders and share add two CLI rows.
// Write-window coordination adds only the commandem window identity.
// Teams client (PREVIEW) adds the commandem org identity.
// Read-only lane capacity adds only the commandem capacity identity.
// Play store assets adds only the commandem store identity.
// Refusal log adds only the commandem refusals identity.
// 2026-12-02: the palette table moved to PaletteCommandTable and gained Discover
// recipes, Import from a folder, Manage groups, New group and What's new: 629 -> 634.
// 2026-12-03: `vm lease` adds only the commandem vm CLI identity (reviewed against cmd/commandem/vm_lease.go): 635 -> 636.
// 2026-12-07: `land` adds only the commandem land CLI identity (reviewed against cmd/commandem/land.go); Manage Profiles and Profile evidence become Manage Accounts and Account evidence (SettingsWindow.swift): 639 -> 640.
// 2026-12-07: `support` adds only the commandem support CLI identity (reviewed against cmd/commandem/support_bundle.go): 640 -> 641.
// 2026-12-08: add the pane maximize palette and YOLO CLI rows; rename the Custom auto behavior control: 641 -> 643.
// 2026-12-09: lane adds only the commandem lane CLI identity (reviewed against gallery/reference-cli.json, identical to man --json): 643 -> 644.
// 2026-12-10: push adds only the commandem push CLI identity (reviewed against
// gallery/reference-cli.json and cmd/commandem/push.go; the row target is
// reference-cli.html#command-push): 644 -> 645.
const siteReferenceReviewedRowCount = "645"
const siteReferenceAuthoredIdentitySHA256 = "edca0988dc98ec561deddf10873be14074708201dfd92eb9267df23e47a6b3dc"
const siteReferenceServedIdentitySHA256 = "15177642f987ae9cf0a1e4bb75d81bd2e450e08d3aaf4fc0138c9d94dc9d79ef"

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
	if err != nil || digest != siteReferenceAuthoredIdentitySHA256 || fmt.Sprint(len(actual)) != siteReferenceReviewedRowCount {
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
			if err != nil || hash != siteReferenceServedIdentitySHA256 || fmt.Sprint(len(served)) != siteReferenceReviewedRowCount {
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
	// HTML extractor must succeed and preserve every row before SHA rejects it.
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
			if err != nil || hash == siteReferenceAuthoredIdentitySHA256 {
				t.Fatalf("parsed changed identity must differ using the same digest: sha256=%s err=%v", hash, err)
			}
		})
	}
}
