//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestArchiveSearchModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"import", "--json"}, false},
		{"selected", []string{"import", "--search-archive=/synthetic-root"}, true},
		{"query_only", []string{"import", "--query=literal"}, true},
		{"operation_only", []string{"import", "--operation-id=bad"}, false},
		{"missing_root", []string{"import", "--search-archive"}, true},
		{"missing_query", []string{"import", "--query"}, true},
		{"blank_root", []string{"import", "--search-archive="}, true},
		{"blank_query", []string{"import", "--query="}, true},
		{"query_delimiter_operand", []string{"--query", "--", "--json", "import"}, true},
		{"query_command_operand", []string{"--query", "import", "--json", "import"}, true},
		{"root_delimiter_operand", []string{"--search-archive", "--", "--json", "import"}, true},
		{"mode_only_prefix", []string{"--query", "-", "--json"}, true},
		{"mixed_native", []string{"import", "--apply", "--search-archive=/synthetic-root"}, true},
		{"literal", []string{"import", "--", "--search-archive=/synthetic-root", "--query=x"}, false},
		{"other_verb", []string{"status", "--search-archive=/synthetic-root"}, false},
		{"message_text", []string{"tell", "fixture-project", "--query"}, false},
		{"near_spelling", []string{"import", "--search-archive-extra=/synthetic-root"}, false},
		{"root_as_privacy_operand", []string{"--privacy", "--search-archive", "--json", "import"}, false},
		{"query_as_review_operand", []string{"--review-digest", "--query", "--json", "import"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if archiveSearchRequested(test.args) != test.want {
				t.Fatal("search classifier selected an unrelated verb or failed to consume a string operand")
			}
		})
	}
}

func TestArchiveSearchImportFamilyOperands(t *testing.T) {
	for _, family := range []struct {
		name string
		mode func([]string) bool
	}{
		{archiveReadFlag, archiveReadRequested}, {archiveInspectFlag, archiveInspectionRequested},
		{archiveSetupFlag, archiveSetupRequested}, {portableImportPreviewFlag, portableImportPreviewRequested},
		{portableImportApplyFlag, portableImportApplyRequested}, {cursorImportPreviewFlag, cursorImportPreviewRequested},
		{cursorImportApplyFlag, cursorImportApplyRequested},
	} {
		t.Run(family.name, func(t *testing.T) {
			for _, selector := range []string{archiveSearchFlag, archiveQueryFlag} {
				for _, operand := range []string{"-", "--", "import"} {
					args := []string{"--" + selector, operand, "--" + family.name, "-", "--json", "import"}
					if !family.mode(args) || !archiveSearchRequested(args) {
						t.Fatal("an import-family scanner mistook a search operand for a command or delimiter")
					}
				}
				if family.mode([]string{"--" + selector, "--" + family.name, "--json", "import"}) ||
					archiveSearchRequested([]string{"--" + family.name, "--" + selector, "--json", "import"}) {
					t.Fatal("a consumed operand selected another import mode")
				}
			}
		})
	}
	for _, name := range []string{archiveOperationFlag, archiveItemIndexFlag, portableImportReviewFlag, "privacy"} {
		for _, selector := range []string{archiveSearchFlag, archiveQueryFlag} {
			if archiveSearchRequested([]string{"--" + name, "--" + selector, "--json", "import"}) {
				t.Fatal("existing selector consumed search text as a real mode")
			}
		}
	}
}

// S5 execute omission selector: no operation flag can mask the omitted search
// route through the pre-existing standalone inspection route.
func TestArchiveSearchStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"import", "--search-archive=", "--query=private-query-canary", "--json"})
}

func archiveSearchTestArgs(root, operation, query string) []string {
	return []string{"import", "--search-archive=" + root, "--operation-id=" + operation, "--query=" + query, "--json"}
}

func TestArchiveSearchInvocationRefusesBeforeRootAdmission(t *testing.T) {
	base, _, root := archiveSetupTestFixture(t, 0o700)
	operation := strings.Repeat("a", 64)
	before := cursorPreviewTestTree(t, base)
	input, err := os.Open(filepath.Join(base, "synthetic-source", "private-input-canary.md"))
	if err != nil {
		t.Fatal(err)
	}
	oldInput := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = oldInput; _ = input.Close() })
	valid := archiveSearchTestArgs(root, operation, "private-query-canary")
	for _, test := range []struct {
		name string
		args []string
	}{
		{"missing_root", []string{"import", "--query=x", "--operation-id=" + operation, "--json"}},
		{"missing_root_value", []string{"import", "--search-archive"}},
		{"blank_root", archiveSearchTestArgs("", operation, "x")},
		{"relative_root", archiveSearchTestArgs("private-root-canary", operation, "x")},
		{"unclean_root", archiveSearchTestArgs(root+"/.", operation, "x")},
		{"control_root", archiveSearchTestArgs(root+"\t", operation, "x")},
		{"credential_root", archiveSearchTestArgs(filepath.Join(base, "sk-"+strings.Repeat("a", 48)), operation, "x")},
		{"missing_operation", []string{"import", "--search-archive=" + root, "--query=x", "--json"}},
		{"bad_operation", archiveSearchTestArgs(root, "private-operation-canary", "x")},
		{"uppercase_operation", archiveSearchTestArgs(root, strings.Repeat("A", 64), "x")},
		{"missing_query", []string{"import", "--search-archive=" + root, "--operation-id=" + operation, "--json"}},
		{"blank_query", archiveSearchTestArgs(root, operation, "")},
		{"large_query", archiveSearchTestArgs(root, operation, strings.Repeat("x", 513))},
		{"invalid_utf8", archiveSearchTestArgs(root, operation, string([]byte{0xff}))},
		{"missing_json", valid[:len(valid)-1]},
		{"json_false", append(append([]string{}, valid...), "--json=false")},
		{"privacy", append(append([]string{}, valid...), "--privacy=standard")},
		{"native_apply", append(append([]string{}, valid...), "--apply=false")},
		{"reader", append(append([]string{}, valid...), "--read-archive="+root)},
		{"inspector", append(append([]string{}, valid...), "--inspect-archive="+root)},
		{"setup", append(append([]string{}, valid...), "--setup-archive="+root)},
		{"portable_preview", append(append([]string{}, valid...), "--preview-portable=-")},
		{"portable_apply", append(append([]string{}, valid...), "--apply-portable=-")},
		{"cursor_preview", append(append([]string{}, valid...), "--preview-cursor=-")},
		{"cursor_apply", append(append([]string{}, valid...), "--apply-cursor=-")},
		{"item_index", append(append([]string{}, valid...), "--item-index=0")},
		{"review_digest", append(append([]string{}, valid...), "--review-digest="+operation)},
		{"unknown", append(append([]string{}, valid...), "--private-flag-canary")},
		{"extra_position", append(append([]string{}, valid...), "private-position-canary")},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output, diagnostics bytes.Buffer
			if runArchiveSearch(test.args, &output, &diagnostics) != 2 || output.Len() != 0 || diagnostics.String() != "commandem: archive_search invalid_invocation\n" {
				t.Fatal("invalid search reached missing root, emitted locators or exposed a raw operand")
			}
			cursorPreviewTestTreeUnchanged(t, before, base)
			if position, err := input.Seek(0, io.SeekCurrent); err != nil || position != 0 {
				t.Fatal("archive search consumed stdin")
			}
		})
	}
	var output, diagnostics bytes.Buffer
	if runArchiveSearch(valid, &output, &diagnostics) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_search storage_root\n" {
		t.Fatal("valid query/selectors did not calibrate missing-root admission")
	}
	cursorPreviewTestTreeUnchanged(t, before, base)
}

func TestArchiveSearchHelpIsContentFree(t *testing.T) {
	var output, diagnostics bytes.Buffer
	if runArchiveSearch([]string{"import", "--search-archive=private-root-canary", "--query=private-query-canary", "-h"}, &output, &diagnostics) != 0 ||
		diagnostics.Len() != 0 || !strings.Contains(output.String(), "--query TEXT --json") || strings.Contains(output.String(), "canary") {
		t.Fatal("search help inspected a root or echoed private selectors")
	}
}

func archiveSearchTestDecode(t *testing.T, output, diagnostics string, status int) archiveSearchResponse {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	var result archiveSearchResponse
	if status != 0 || diagnostics != "" || decoder.Decode(&result) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		result.Format != "commandem.external-archive-search" || result.SchemaVersion != 1 || result.Mode != "read_only" {
		t.Fatal("search result is not one exact private read-only envelope")
	}
	return result
}

func TestArchiveSearchResultIsAllOrError(t *testing.T) {
	const canary = "private-error-canary"
	search := platformimport.ArchiveOperationSearch{OperationID: strings.Repeat("a", 64), Matches: []platformimport.ArchiveSearchMatch{{Index: 0, ArchiveID: strings.Repeat("b", 64), Platform: "cursor"}},
		Summary: platformimport.ArchiveSearchSummary{TotalItems: 1, SearchedItems: 1, MatchedItems: 1}}
	var output, diagnostics bytes.Buffer
	status := writeArchiveSearchResult(&output, &diagnostics, search, nil)
	if result := archiveSearchTestDecode(t, output.String(), diagnostics.String(), status); !reflect.DeepEqual(result.Search, search) {
		t.Fatal("successful conversion changed locators or counts")
	}
	for _, test := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("%s: %w", canary, &platformimport.ValidationError{Code: "storage_record", Field: "/" + canary}), "storage_record"},
		{errors.New(canary), "search_failed"},
		{&platformimport.ValidationError{Code: "/" + canary, Field: canary}, "search_failed"},
	} {
		output.Reset()
		diagnostics.Reset()
		if writeArchiveSearchResult(&output, &diagnostics, search, test.err) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_search "+test.code+"\n" {
			t.Fatal("core search refusal emitted populated caller locators or raw errors")
		}
		failed := &cursorPreviewTestFailWriter{}
		diagnostics.Reset()
		if writeArchiveSearchResult(failed, &diagnostics, search, test.err) != 1 || failed.writes != 0 {
			t.Fatal("failed observation attempted partial JSON output")
		}
	}
	failed := &cursorPreviewTestFailWriter{}
	diagnostics.Reset()
	if writeArchiveSearchResult(failed, &diagnostics, search, nil) != 1 || failed.writes != 1 || diagnostics.String() != "commandem: archive_search output_failed\n" {
		t.Fatal("output transport failure was misreported or exposed raw diagnostics")
	}
}

func TestArchiveSearchActualApplyAndAmbientPrivacy(t *testing.T) {
	fixture := newCursorPreviewTestFixture(t)
	review, _ := cursorPreviewTestRun(t, fixture)
	_, core, input := cursorPreviewTestCore(t, fixture)
	plan, err := platformimport.AdmitPlan(core, core.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	store, err := platformimport.NewArchiveStore(fixture.request.ArchiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
	if err != nil || !applied.Complete || len(applied.Items) != 2 || applied.OperationID == review.ReviewDigest {
		t.Fatal("search fixture did not deliver actual retained archives and a distinct operation ID")
	}
	if err := os.WriteFile(fixture.requestPath, []byte("poisoned-original-request-canary"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, selected := range fixture.request.Sources {
		if err := os.Rename(filepath.Join(fixture.request.SourceRoot, selected.Path), filepath.Join(fixture.request.SourceRoot, selected.Path)+".preserved"); err != nil {
			t.Fatal(err)
		}
	}
	before := cursorPreviewTestTree(t, fixture.base)
	for _, mode := range []string{"standard", "strict", "incognito"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COMMANDEM_PRIVACY_MODE", mode)
			for _, query := range []string{"synthetic-private-chat-body", "synthetic-private-rule-body", "not present"} {
				var output, diagnostics bytes.Buffer
				status := runArchiveSearch(archiveSearchTestArgs(fixture.request.ArchiveRoot, applied.OperationID, query), &output, &diagnostics)
				result := archiveSearchTestDecode(t, output.String(), diagnostics.String(), status)
				wantMatches := 1
				if query == "not present" {
					wantMatches = 0
				}
				if result.Search.OperationID != applied.OperationID || result.Search.Matches == nil || len(result.Search.Matches) != wantMatches ||
					result.Search.Summary != (platformimport.ArchiveSearchSummary{TotalItems: 2, SearchedItems: 2, MatchedItems: wantMatches}) {
					t.Fatal("real handler changed the selected operation or literal result")
				}
				for _, match := range result.Search.Matches {
					if match.ArchiveID != applied.Items[match.Index].ArchiveID || match.OwnershipOperationID != applied.OperationID || match.Platform != "cursor" {
						t.Fatal("real handler lost current ownership or declared source labels")
					}
				}
				for _, private := range []string{query, fixture.base, "selected-owner-canary", "selected-workspace-canary", "selected-chat-canary.md", "poisoned-original", "@unselected", "no-fetch-canary"} {
					if strings.Contains(output.String()+diagnostics.String(), private) {
						t.Fatal("locator output exposed query, source references or private context")
					}
				}
				cursorPreviewTestTreeUnchanged(t, before, fixture.base)
			}
			if os.Getenv("COMMANDEM_PRIVACY_MODE") != mode {
				t.Fatal("read-only search changed inherited privacy mode")
			}
		})
	}
	var output, diagnostics bytes.Buffer
	if runArchiveSearch(archiveSearchTestArgs(fixture.request.ArchiveRoot, review.ReviewDigest, "synthetic-private"), &output, &diagnostics) != 1 || output.Len() != 0 || diagnostics.String() != "commandem: archive_search storage_journal\n" {
		t.Fatal("outer review token was mistaken for an operation")
	}
	cursorPreviewTestTreeUnchanged(t, before, fixture.base)
}
