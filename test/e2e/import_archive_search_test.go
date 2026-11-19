//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
)

type archiveSearchCLIResponse struct {
	Format        string                                `json:"format"`
	SchemaVersion int                                   `json:"schema_version"`
	Mode          string                                `json:"mode"`
	Search        platformimport.ArchiveOperationSearch `json:"search"`
}

func archiveSearchCLIArgs(root, operation, query string) []string {
	return []string{"import", "--search-archive", root, "--operation-id", operation, "--query", query, "--json"}
}

func archiveSearchCLIRefusal(c *portablePreviewCLI, status int, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	out, diagnostics, code := portableApplyRun(c, []byte("private-unread-search-stdin-canary"), nil, args...)
	// S5 main omission oracle observes actual protected-tree effects before any
	// output parsing; another early import route must not mask this selector.
	c.assertUnchanged(before)
	c.assertPrivateOutput(out + diagnostics)
	if code != status || out != "" || !strings.HasPrefix(diagnostics, "commandem: archive_search ") || strings.Count(diagnostics, "\n") != 1 {
		c.t.Fatalf("archive search refusal lost categorical empty output: exit=%d stdout_empty=%v", code, out == "")
	}
	category := strings.TrimSuffix(strings.TrimPrefix(diagnostics, "commandem: archive_search "), "\n")
	if category == "" {
		c.t.Fatal("missing search refusal category")
	}
	for _, character := range category {
		if !(character >= 'a' && character <= 'z') && !(character >= '0' && character <= '9') && character != '_' {
			c.t.Fatal("search emitted a raw error or path instead of a fixed category")
		}
	}
}

func archiveSearchCLIRead(c *portablePreviewCLI, env []string, plan platformimport.Plan, owner, query string, want platformimport.ArchiveSearchSummary, indices []int, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	out, diagnostics, code := portableApplyRun(c, []byte("private-unread-search-stdin-canary"), env, args...)
	c.assertUnchanged(before)
	c.assertPrivateOutput(out + diagnostics)
	decoder := json.NewDecoder(strings.NewReader(out))
	decoder.DisallowUnknownFields()
	var response archiveSearchCLIResponse
	if code != 0 || diagnostics != "" || decoder.Decode(&response) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		response.Format != "commandem.external-archive-search" || response.SchemaVersion != 1 || response.Mode != "read_only" ||
		response.Search.OperationID != plan.Digest() || response.Search.Summary != want || response.Search.Matches == nil || len(response.Search.Matches) != len(indices) {
		c.t.Fatal("actual binary search changed exact operation, result count or strict wire envelope")
	}
	for at, index := range indices {
		data, err := os.ReadFile(filepath.Join(c.store, plan.Entries()[index].Destination))
		if err != nil {
			c.t.Fatal(err)
		}
		var expected platformimport.ExternalArchiveRecord
		if json.Unmarshal(data, &expected) != nil {
			c.t.Fatal("genuine writer bytes did not independently calibrate locator labels")
		}
		match := response.Search.Matches[at]
		var fidelity []platformimport.FieldFidelity
		representation := ""
		if expected.Conversation != nil {
			fidelity, representation = expected.Conversation.Fidelity, expected.Conversation.Representation
		} else {
			fidelity = expected.Rule.Fidelity
		}
		if match.Index != index || match.ArchiveID != expected.ID || match.OwnershipOperationID != owner ||
			match.Platform != expected.Origin.Platform || match.Parser != expected.Parser || match.Kind != expected.Kind ||
			match.Representation != representation || !reflect.DeepEqual(match.Fidelity, fidelity) {
			c.t.Fatal("real binary search changed selected locator, current creating proof or declared labels")
		}
	}
	privateLabels := []string{c.base, c.sources[0].Path, c.sources[1].Path, "private-origin-owner-canary",
		"private-workspace-canary", "private-transcript-title-canary", "https://example.invalid/attachment"}
	// Punctuation can coincidentally occur in declared labels or JSON syntax.
	// Typed envelope admission already forbids a query/snippet field; long
	// private query canaries separately witness absence of reflected text.
	if len(query) > 2 {
		privateLabels = append(privateLabels, query)
	}
	for _, private := range privateLabels {
		if strings.Contains(out+diagnostics, private) {
			c.t.Fatal("search locators disclosed query, snippet, source path or account/workspace context")
		}
	}
}

func TestImportArchiveSearchExactLiteralLocators(t *testing.T) {
	t.Parallel()
	c := newPortablePreviewCLI(t, "canonical")
	c.calibrateDetectors()
	_, plan, receipt := archiveInspectCLIApply(c)
	for _, source := range c.sources {
		path := filepath.Join(c.source, source.Path)
		if err := os.Rename(path, path+".preserved"); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		query   string
		indices []int
	}{
		{"private-transcript-body-canary", []int{0}}, {"private-inactive-rule-body-canary", []int{1}},
		{"body-canary", []int{0, 1}}, {"BODY-CANARY", nil}, {"not in the stored bodies", nil},
		{"private-transcript-title-canary", nil}, {"private-origin-owner-canary", nil},
	} {
		want := platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 2, MatchedItems: len(test.indices)}
		archiveSearchCLIRead(c, nil, plan, receipt.OperationID, test.query, want, test.indices, archiveSearchCLIArgs(c.store, receipt.OperationID, test.query)...)
	}
	for _, mode := range []string{"standard", "strict", "incognito"} {
		query := "body-canary"
		want := platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 2, MatchedItems: 2}
		archiveSearchCLIRead(c, []string{"COMMANDEM_PRIVACY_MODE=" + mode}, plan, receipt.OperationID, query, want, []int{0, 1}, archiveSearchCLIArgs(c.store, receipt.OperationID, query)...)
	}
	// Every string operand has a real successful invocation, including a
	// query that looks like a command or delimiter. These literals do not hit.
	for _, query := range []string{"-", "--", "import"} {
		want := platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 2}
		var indices []int
		if query == "-" {
			want.MatchedItems, indices = 2, []int{0, 1}
		}
		args := []string{"--query", query, "--search-archive", c.store, "--operation-id", receipt.OperationID, "--json", "import"}
		archiveSearchCLIRead(c, nil, plan, receipt.OperationID, query, want, indices, args...)
	}
}

// S5 qualifying main omission selector: malformed search with no operation ID
// cannot fall into the pre-existing early inspector. Tree checks occur first.
func TestImportArchiveSearchStartupBoundaryControls(t *testing.T) {
	t.Parallel()
	for _, startup := range []string{"canonical", "legacy"} {
		t.Run(startup, func(t *testing.T) {
			c := newPortablePreviewCLI(t, startup)
			c.calibrateDetectors()
			archiveSearchCLIRefusal(c, 2, "import", "--search-archive=", "--query=private-query-canary", "--json")
			archiveSearchCLIRefusal(c, 2, "--query", "--", "--search-archive=", "--json", "import")
			_, plan, receipt := archiveInspectCLIApply(c)
			query := "body-canary"
			want := platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 2, MatchedItems: 2}
			archiveSearchCLIRead(c, nil, plan, receipt.OperationID, query, want, []int{0, 1}, archiveSearchCLIArgs(c.store, receipt.OperationID, query)...)
		})
	}
}

func TestImportArchiveSearchCurrentOwnershipSkips(t *testing.T) {
	t.Parallel()
	c := newPortablePreviewCLI(t, "canonical")
	_, plan, receipt := archiveInspectCLIApply(c)
	query := "body-canary"
	archiveSearchCLIRead(c, nil, plan, receipt.OperationID, query,
		platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 2, MatchedItems: 2}, []int{0, 1}, archiveSearchCLIArgs(c.store, receipt.OperationID, query)...)
	path := filepath.Join(c.store, plan.Entries()[0].Destination)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := os.Rename(path, path+".preserved"); err != nil {
		t.Fatal(err)
	}
	portablePreviewWrite(t, path, data, 0o600)
	archiveSearchCLIRead(c, nil, plan, receipt.OperationID, query,
		platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 1, SkippedUnverified: 1, MatchedItems: 1}, []int{1}, archiveSearchCLIArgs(c.store, receipt.OperationID, query)...)
	if err := os.Rename(path, path+".unverified-preserved"); err != nil {
		t.Fatal(err)
	}
	archiveSearchCLIRead(c, nil, plan, receipt.OperationID, query,
		platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 1, SkippedAbsent: 1, MatchedItems: 1}, []int{1}, archiveSearchCLIArgs(c.store, receipt.OperationID, query)...)
	t.Log("delivery: genuine complete operation still historical; equal bytes at a retained distinct inode excluded, then physically absent target counted separately")
}

func TestImportArchiveSearchRefusals(t *testing.T) {
	t.Parallel()
	c := newPortablePreviewCLI(t, "canonical")
	review, _, receipt := archiveInspectCLIApply(c)
	for _, query := range []string{"", strings.Repeat("x", 513)} {
		archiveSearchCLIRefusal(c, 2, archiveSearchCLIArgs(c.store, receipt.OperationID, query)...)
	}
	archiveSearchCLIRefusal(c, 1, archiveSearchCLIArgs(c.store, review.ReviewDigest, "body-canary")...)
	for _, suffix := range []string{"--privacy=standard", "--apply", "--item-index=0", "--read-archive=" + c.store,
		"--inspect-archive=" + c.store, "--setup-archive=" + c.store, "--preview-portable=-", "--apply-portable=-",
		"--preview-cursor=-", "--apply-cursor=-", "--review-digest=" + review.ReviewDigest} {
		args := append(archiveSearchCLIArgs(c.store, receipt.OperationID, "body-canary"), suffix)
		archiveSearchCLIRefusal(c, 2, args...)
	}
}

func TestImportArchiveSearchFamilyStringOperands(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"search-archive", "query", "read-archive", "item-index", "inspect-archive", "operation-id",
		"setup-archive", "preview-portable", "apply-portable", "preview-cursor", "apply-cursor", "review-digest", "privacy"} {
		t.Run(name, func(t *testing.T) {
			c := newPortablePreviewCLI(t, "canonical")
			for _, value := range []string{"-", "--", "import"} {
				args := []string{"--" + name, value, "--search-archive=", "--query=literal", "--json", "import"}
				archiveSearchCLIRefusal(c, 2, args...)
			}
		})
	}
}
