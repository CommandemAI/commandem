package e2e

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// Explicit reviewed publication identities, not a dist/server-discovered allowlist.
// Keep released Journal articles and handbook pages in the same launch gate.
// journal-five-weeks (13608be02) is published through the Journal catalog.
// known-issues (2887f847f) is a public handbook page linked from Docs and Releases.
func siteLaunchReviewedHTMLFiles() []string {
	return []string{
		"404.html",
		"capabilities.html",
		"contribute.html",
		"docs.html",
		"gallery.html",
		"guide-accounts.html",
		"guide-collaboration.html",
		"guide-conversations.html",
		"guide-first-project.html",
		"guide-handoff.html",
		"guide-modes.html",
		"guide-saved-views.html",
		"guide-verified-run.html",
		"index.html",
		"journal-architecture.html",
		"journal-continuity.html",
		"journal-experiments.html",
		"journal-five-weeks.html",
		"journal-verification.html",
		"journal.html",
		"known-issues.html",
		"playground.html",
		"privacy.html",
		"reference-cli.html",
		"reference-collaboration.html",
		"reference-context.html",
		"reference-navigation.html",
		"reference-planning.html",
		"reference-preferences.html",
		"reference-profiles.html",
		"reference-project.html",
		"reference-settings.html",
		"reference-workspaces.html",
		"reference.html",
		"release-notes.html",
		"releases.html",
		"research-codex-pilot.html",
		"research-completion-integrity.html",
		"research-scoring-audit.html",
		"research.html",
		"security.html",
		"storefront.html",
		"support.html",
		"terms.html",
		"troubleshooting.html",
	}
}

type siteLaunchHTMLInventoryError struct {
	Missing   []string
	Extra     []string
	Duplicate []string
}

func (e *siteLaunchHTMLInventoryError) Error() string {
	return fmt.Sprintf("reviewed site HTML inventory mismatch: missing=%v extra=%v duplicate=%v", e.Missing, e.Extra, e.Duplicate)
}

// names are basenames from the caller's actual dist/*.html Glob. No filesystem
// reads, basename normalization, expected-count inference or browser actions here.
func validateSiteLaunchHTMLInventory(names []string) error {
	expected := make(map[string]bool)
	for _, name := range siteLaunchReviewedHTMLFiles() {
		expected[name] = true
	}
	seen := make(map[string]bool)
	duplicates := make(map[string]bool)
	for _, name := range names {
		if seen[name] {
			duplicates[name] = true
		}
		seen[name] = true
	}
	mismatch := &siteLaunchHTMLInventoryError{}
	for name := range expected {
		if !seen[name] {
			mismatch.Missing = append(mismatch.Missing, name)
		}
	}
	for name := range seen {
		if !expected[name] {
			mismatch.Extra = append(mismatch.Extra, name)
		}
	}
	for name := range duplicates {
		mismatch.Duplicate = append(mismatch.Duplicate, name)
	}
	sort.Strings(mismatch.Missing)
	sort.Strings(mismatch.Extra)
	sort.Strings(mismatch.Duplicate)
	if len(mismatch.Missing)+len(mismatch.Extra)+len(mismatch.Duplicate) != 0 {
		return mismatch
	}
	return nil
}

// Reviewed root-dist snapshot including Terms, compared with the authored
// publication inputs. TestSiteLaunchBrowser checks the current built inventory.
const siteLaunchObserved45HTML = `404.html
capabilities.html
contribute.html
docs.html
gallery.html
guide-accounts.html
guide-collaboration.html
guide-conversations.html
guide-first-project.html
guide-handoff.html
guide-modes.html
guide-saved-views.html
guide-verified-run.html
index.html
journal-architecture.html
journal-continuity.html
journal-experiments.html
journal-five-weeks.html
journal-verification.html
journal.html
known-issues.html
playground.html
privacy.html
reference-cli.html
reference-collaboration.html
reference-context.html
reference-navigation.html
reference-planning.html
reference-preferences.html
reference-profiles.html
reference-project.html
reference-settings.html
reference-workspaces.html
reference.html
release-notes.html
releases.html
research-codex-pilot.html
research-completion-integrity.html
research-scoring-audit.html
research.html
security.html
storefront.html
support.html
terms.html
troubleshooting.html`

func TestSiteLaunchHTMLInventoryValidation(t *testing.T) {
	t.Parallel()
	actual := strings.Fields(siteLaunchObserved45HTML)
	if len(actual) != 45 {
		t.Fatal("INVALID: recorded actual dist fixture is not 45 filenames")
	}
	target := -1
	for i, name := range actual {
		if name == "guide-conversations.html" {
			target = i
		}
	}
	if target < 0 {
		t.Fatal("INVALID: missing-page control target absent from actual fixture")
	}
	missing := append([]string(nil), actual[:target]...)
	missing = append(missing, actual[target+1:]...)
	extra := append(append([]string(nil), actual...), "unrelated.html")
	duplicate := append(append([]string(nil), actual...), "guide-conversations.html")
	substitution := append([]string(nil), actual...)
	substitution[target] = "unrelated.html"
	if len(substitution) != len(actual) {
		t.Fatal("INVALID: substitution must preserve the actual 45 count")
	}
	cases := []struct {
		name      string
		input     []string
		missing   string
		extra     string
		duplicate string
	}{
		{name: "actual45", input: actual},
		{name: "missing-conversation-guide", input: missing, missing: "guide-conversations.html"},
		{name: "extra-page", input: extra, extra: "unrelated.html"},
		{name: "duplicate-page", input: duplicate, duplicate: "guide-conversations.html"},
		{name: "same-count-substitution", input: substitution, missing: "guide-conversations.html", extra: "unrelated.html"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSiteLaunchHTMLInventory(tc.input)
			if tc.missing == "" && tc.extra == "" && tc.duplicate == "" {
				if err != nil {
					t.Fatalf("actual reviewed 45 must pass: %v", err)
				}
				return
			}
			mismatch, ok := err.(*siteLaunchHTMLInventoryError)
			if !ok {
				t.Fatalf("expected discriminating inventory mismatch, got %v", err)
			}
			if strings.Join(mismatch.Missing, ",") != tc.missing || strings.Join(mismatch.Extra, ",") != tc.extra || strings.Join(mismatch.Duplicate, ",") != tc.duplicate {
				t.Fatalf("wrong failure identity/category: %v", err)
			}
		})
	}
}
