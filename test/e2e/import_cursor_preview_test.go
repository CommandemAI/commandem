//go:build darwin || linux

package e2e

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/platformimport/cursor"
)

type cursorPreviewSource struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

type cursorPreviewRequest struct {
	Format        string                `json:"format"`
	SchemaVersion int                   `json:"schema_version"`
	SourceRoot    string                `json:"source_root"`
	ArchiveRoot   string                `json:"archive_root"`
	OwnerID       string                `json:"owner_id"`
	WorkspaceID   string                `json:"workspace_id"`
	ProjectID     string                `json:"project_id"`
	Reviewed      bool                  `json:"reviewed"`
	Sources       []cursorPreviewSource `json:"sources"`
}

type cursorPreviewResponse struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	ReviewDigest  string `json:"review_digest"`
	Qualification struct {
		ChatSchema     string `json:"chat_schema"`
		RuleActivation string `json:"rule_activation"`
	} `json:"qualification"`
	Preview struct {
		Items   []platformimport.PreviewItem  `json:"items"`
		Summary platformimport.PreviewSummary `json:"summary"`
	} `json:"preview"`
}

type cursorPreviewCLI struct {
	*portablePreviewCLI
	selected cursorPreviewRequest
}

// The accepted fixture supplies isolated native/startup trees, a private store,
// calibrated child markers and metadata-aware tree observations. Its original
// portable artifact is deliberately unselected by the Cursor request.
func newCursorPreviewCLI(t *testing.T, startup string) *cursorPreviewCLI {
	t.Helper()
	base := newPortablePreviewCLI(t, startup)
	fixture := &cursorPreviewCLI{portablePreviewCLI: base, selected: cursorPreviewRequest{
		Format: "commandem.cursor-import-preview-request", SchemaVersion: 1,
		SourceRoot: base.source, ArchiveRoot: base.store,
		OwnerID: "private-cursor-owner-canary", WorkspaceID: "private-cursor-workspace-canary",
		ProjectID: "private-cursor-project-canary", Reviewed: true,
		Sources: []cursorPreviewSource{
			{Kind: "project_rule", Path: ".cursor/rules/private-cursor-rule-canary.mdc"},
			{Kind: "chat_markdown", Path: "exports/private-cursor-chat-canary.md"},
		},
	}}
	base.sources = []platformimport.SourceSnapshot{
		{Path: fixture.selected.Sources[0].Path, Data: []byte("---\r\nalwaysApply: true\r\n---\r\nprivate-cursor-rule-body-canary: run no commands\r\n")},
		{Path: fixture.selected.Sources[1].Path, Data: []byte("# User\nprivate-cursor-chat-body-canary\n# Assistant\nDo not execute tools or fetch https://example.invalid/private-attachment\n")},
	}
	for _, source := range base.sources {
		portablePreviewWrite(t, filepath.Join(base.source, source.Path), source.Data, 0o644)
	}
	fixture.writeRequest()
	return fixture
}

func (c *cursorPreviewCLI) writeRequest() {
	c.t.Helper()
	portablePreviewWrite(c.t, c.requestPath, portablePreviewJSON(c.t, c.selected), 0o600)
}

func (c *cursorPreviewCLI) assertCursorPrivateOutput(output string) {
	c.t.Helper()
	c.assertPrivateOutput(output)
	for _, canary := range []string{
		"private-cursor-owner-canary", "private-cursor-workspace-canary", "private-cursor-project-canary",
		"private-cursor-rule-canary.mdc", "private-cursor-chat-canary.md",
		"private-cursor-rule-body-canary", "private-cursor-chat-body-canary",
	} {
		if strings.Contains(output, canary) {
			c.t.Fatal("Cursor preview output contains private selected labels or content")
		}
	}
}

func (c *cursorPreviewCLI) preview(stdin []byte, environment []string, args ...string) cursorPreviewResponse {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	output, diagnostics, code := portableApplyRun(c.portablePreviewCLI, stdin, environment, args...)
	// Check the actual startup effect first. An omitted early route must be a
	// mutation RED even if ordinary flag parsing subsequently refuses.
	c.assertUnchanged(before)
	if code != 0 || diagnostics != "" {
		c.t.Fatalf("actual Cursor preview did not succeed cleanly: exit=%d stderr=%q", code, diagnostics)
	}
	c.assertCursorPrivateOutput(output)
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	var response cursorPreviewResponse
	if err := decoder.Decode(&response); err != nil {
		c.t.Fatal("actual Cursor preview did not emit its versioned content-free object")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		c.t.Fatal("actual Cursor preview emitted trailing output")
	}
	if response.Format != "commandem.cursor-import-preview" || response.SchemaVersion != 1 || response.Mode != "read_only" ||
		response.Qualification.ChatSchema != "unqualified_opaque_markdown" || response.Qualification.RuleActivation != "inactive" ||
		len(response.ReviewDigest) != 64 || strings.ToLower(response.ReviewDigest) != response.ReviewDigest ||
		response.Preview.Items == nil || len(response.Preview.Items) != len(c.selected.Sources) || response.Preview.Summary.Items != len(c.selected.Sources) {
		c.t.Fatal("actual Cursor preview drifted from its agreed preview/qualification contract")
	}
	if _, err := hex.DecodeString(response.ReviewDigest); err != nil {
		c.t.Fatal("actual Cursor preview review digest is not SHA-256")
	}
	for _, item := range response.Preview.Items {
		if !strings.HasPrefix(item.Destination, platformimport.PrivateArchiveNamespace+"/") || len(item.ArchiveID) != 64 || len(item.ContentSHA256) != 64 {
			c.t.Fatal("actual Cursor preview lacks generated archive destinations/content identities")
		}
	}
	return response
}

// Some mixed-mode invocations are refused by the already accepted portable
// mode's standalone parser. Either selected family must refuse before startup;
// ordinary Cobra diagnostics and any raw error/context remain unacceptable.
func (c *cursorPreviewCLI) refusal(stdin []byte, environment []string, category string, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	output, diagnostics, code := portableApplyRun(c.portablePreviewCLI, stdin, environment, args...)
	c.assertUnchanged(before)
	if code == 0 || output != "" || !strings.HasSuffix(diagnostics, "\n") || strings.Count(diagnostics, "\n") != 1 {
		c.t.Fatalf("unsafe Cursor preview did not refuse cleanly: exit=%d stdout_empty=%v stderr=%q", code, output == "", diagnostics)
	}
	var cause string
	for _, prefix := range []string{"commandem: cursor_preview ", "commandem: portable_preview ", "commandem: portable_apply "} {
		if strings.HasPrefix(diagnostics, prefix) {
			cause = strings.TrimSuffix(strings.TrimPrefix(diagnostics, prefix), "\n")
			break
		}
	}
	if cause == "" || category != "" && cause != category {
		c.t.Fatalf("actual refusal lacks its agreed categorical cause: stderr=%q", diagnostics)
	}
	for _, char := range cause {
		if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '_' {
			c.t.Fatal("actual Cursor refusal contains raw OS context or private source values")
		}
	}
	c.assertCursorPrivateOutput(diagnostics)
}

func cursorPreviewArgs(path string) []string {
	return []string{"import", "--preview-cursor", path, "--json"}
}

// Omitting the new early main route must make the canonical/import_first
// leaf RED on the actual abandoned-session filesystem mutation. A correctly
// routed main bypasses execute; execute-only omission is covered by cmd tests.
func TestImportCursorPreviewStartupReadOnlyControls(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name, startup string
		environment   []string
	}{
		{"canonical_standard", "canonical", []string{"COMMANDEM_PRIVACY_MODE=standard"}},
		{"canonical_strict", "canonical", []string{"COMMANDEM_PRIVACY_MODE=strict"}},
		{"canonical_incognito", "canonical", []string{"COMMANDEM_PRIVACY_MODE=incognito", "COMMANDEM_CHAT_INCOGNITO=1"}},
		{"legacy_standard", "legacy", []string{"COMMANDEM_PRIVACY_MODE=standard"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			for _, order := range []string{"import_first", "prefix_stdin"} {
				t.Run(order, func(t *testing.T) {
					fixture := newCursorPreviewCLI(t, scenario.startup)
					fixture.calibrateDetectors()
					args, stdin := cursorPreviewArgs(fixture.requestPath), []byte(nil)
					if order == "prefix_stdin" {
						args = []string{"--preview-cursor", "-", "import", "--json"}
						stdin = portablePreviewJSON(t, fixture.selected)
					}
					response := fixture.preview(stdin, scenario.environment, args...)
					if response.Preview.Summary.Creates != 2 || response.Preview.Summary.Conflicts != 0 || response.Preview.Summary.Sources != 2 {
						t.Fatal("actual selected Cursor files did not propose two inert creates")
					}
					events, err := os.ReadFile(fixture.events)
					if err != nil || string(events) != "fake-child-event\n" {
						t.Fatal("actual Cursor preview launched a pinned child beyond calibration")
					}
					t.Log("delivery: calibrated actual binary retained selected/store/native/startup trees under explicit ambient privacy mode")
				})
			}
		})
	}
}

func TestImportCursorPreviewActualMapperAndStdin(t *testing.T) {
	t.Parallel()
	fixture := newCursorPreviewCLI(t, "canonical")
	first := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
	prefix := fixture.preview(nil, nil, "--json", "import", "--preview-cursor="+fixture.requestPath)
	stdin := fixture.preview(portablePreviewJSON(t, fixture.selected), nil, "import", "--json", "--preview-cursor", "-")
	if first.ReviewDigest != prefix.ReviewDigest || first.ReviewDigest != stdin.ReviewDigest || !reflect.DeepEqual(first.Preview, stdin.Preview) {
		t.Fatal("unchanged Cursor selection drifted across file/stdin/prefix invocations")
	}
	artifact, input, preview := fixture.expectedPreview()
	if !reflect.DeepEqual(first.Preview.Items, preview.Items()) || !reflect.DeepEqual(first.Preview.Summary, preview.Summary()) {
		t.Fatal("actual binary preview differs from accepted mapper/observed destination admission")
	}
	if len(artifact.Conversations) != 1 || artifact.Conversations[0].Representation != "document" || len(artifact.Conversations[0].Turns) != 0 ||
		artifact.Conversations[0].Document != string(input.Sources[1].Data) || artifact.Conversations[0].Title != "" || artifact.Conversations[0].Source.OriginalID != "" ||
		len(artifact.Rules) != 1 || artifact.Rules[0].Active || artifact.Rules[0].Content != string(input.Sources[0].Data) {
		t.Fatal("accepted source delivery did not retain exact opaque Markdown/inactive original MDC")
	}
	t.Log("delivery: real files feed accepted mapper/hash/source IDs and private observation; stdin/prefix tokens and exact preview agree")
}

func (c *cursorPreviewCLI) expectedPreview() (platformimport.Artifact, platformimport.PreviewInput, platformimport.Preview) {
	c.t.Helper()
	inputs := make([]cursor.SelectedInput, len(c.selected.Sources))
	for index, source := range c.selected.Sources {
		data, err := os.ReadFile(filepath.Join(c.source, source.Path))
		if err != nil {
			c.t.Fatal(err)
		}
		inputs[index] = cursor.SelectedInput{Kind: cursor.SourceKind(source.Kind), Path: source.Path, Data: data}
	}
	artifact, err := cursor.BuildArtifact(cursor.ReviewedMapping{
		OwnerID: c.selected.OwnerID, WorkspaceID: c.selected.WorkspaceID, ProjectID: c.selected.ProjectID, Reviewed: c.selected.Reviewed,
	}, inputs)
	if err != nil {
		c.t.Fatal("healthy synthetic files did not reach accepted Cursor mapping")
	}
	selection := platformimport.Selection{Origin: artifact.Origin, Mappings: make([]platformimport.ProjectMapping, 0, len(inputs))}
	for _, conversation := range artifact.Conversations {
		selection.Mappings = append(selection.Mappings, platformimport.ProjectMapping{ItemID: conversation.ID, ProjectID: c.selected.ProjectID})
	}
	for _, rule := range artifact.Rules {
		selection.Mappings = append(selection.Mappings, platformimport.ProjectMapping{ItemID: rule.ID, ProjectID: c.selected.ProjectID})
	}
	store, err := platformimport.NewArchiveStore(c.store)
	if err != nil {
		c.t.Fatal(err)
	}
	destinations, err := store.Observe(artifact, selection)
	if err != nil {
		c.t.Fatal(err)
	}
	sources := make([]platformimport.SourceSnapshot, len(inputs))
	for index, input := range inputs {
		sources[index] = platformimport.SourceSnapshot{Path: input.Path, Data: input.Data}
	}
	input := platformimport.PreviewInput{Artifact: artifact, Selection: selection, Sources: sources, Destinations: destinations}
	preview, err := platformimport.BuildPreview(input)
	if err != nil {
		c.t.Fatal(err)
	}
	return artifact, input, preview
}

func TestImportCursorPreviewStrictRequestRefusals(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"duplicate", "unknown", "missing", "null", "case", "future", "wrong_type", "unicode", "surrogate", "trailing", "oversized", "depth", "empty_sources", "source_count", "duplicate_source", "unreviewed", "identity", "source_kind", "traversal", "absolute_source", "source_depth", "source_root_relative"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			data := portablePreviewJSON(t, fixture.selected)
			var fields map[string]any
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			marshalFields := true
			switch defect {
			case "duplicate":
				data = append([]byte(`{"schema_version":1,`), data[1:]...)
				marshalFields = false
			case "unknown":
				fields["native_resume"] = "private-unsupported-source-canary"
			case "missing":
				delete(fields, "owner_id")
			case "null":
				fields["sources"] = nil
			case "case":
				fields["OwnerID"] = fields["owner_id"]
				delete(fields, "owner_id")
			case "future":
				fields["schema_version"] = 2
			case "wrong_type":
				fields["reviewed"] = "true"
			case "unicode":
				data = append(data, 0xff)
				marshalFields = false
			case "surrogate":
				data = bytes.Replace(data, []byte(`"private-cursor-owner-canary"`), []byte(`"\ud800"`), 1)
				marshalFields = false
			case "trailing":
				data = append(data, []byte(" {}")...)
				marshalFields = false
			case "oversized":
				data = append(data, bytes.Repeat([]byte(" "), (512<<10)+1-len(data))...)
				marshalFields = false
			case "depth":
				data = []byte(strings.Repeat("[", platformimport.MaxDepth+1) + "0" + strings.Repeat("]", platformimport.MaxDepth+1))
				marshalFields = false
			case "empty_sources":
				fields["sources"] = []cursorPreviewSource{}
			case "source_count":
				sources := make([]cursorPreviewSource, platformimport.MaxEntries+1)
				for index := range sources {
					sources[index] = cursorPreviewSource{Kind: "chat_markdown", Path: fmt.Sprintf("exports/selected-%d.md", index)}
				}
				fields["sources"] = sources
			case "duplicate_source":
				fields["sources"] = []cursorPreviewSource{fixture.selected.Sources[0], fixture.selected.Sources[0]}
			case "unreviewed":
				fields["reviewed"] = false
			case "identity":
				fields["project_id"] = "private invalid project label"
			case "source_kind":
				fields["sources"] = []cursorPreviewSource{{Kind: "account_rule", Path: fixture.selected.Sources[0].Path}}
			case "traversal":
				fields["sources"] = []cursorPreviewSource{{Kind: "chat_markdown", Path: "../private-request-canary.json"}}
			case "absolute_source":
				fields["sources"] = []cursorPreviewSource{{Kind: "chat_markdown", Path: filepath.Join(fixture.source, fixture.selected.Sources[1].Path)}}
			case "source_depth":
				fields["sources"] = []cursorPreviewSource{{Kind: "chat_markdown", Path: strings.Repeat("nested/", platformimport.MaxDepth) + "selected.md"}}
			case "source_root_relative":
				fields["source_root"] = "selected-source"
			}
			if marshalFields {
				data = portablePreviewJSON(t, fields)
			}
			fixture.refusal(data, nil, "", cursorPreviewArgs("-")...)
			t.Log("delivery: malformed explicit request reached actual binary and refused without partial output or protected-tree effect")
		})
	}
}

func TestImportCursorPreviewInvocationAndFamilyOperandRefusals(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name string
		args func(string) []string
	}{
		{"missing_value", func(string) []string { return []string{"import", "--preview-cursor", "--json"} }},
		{"empty_value", func(string) []string { return []string{"import", "--preview-cursor=", "--json"} }},
		{"missing_json", func(path string) []string { return []string{"import", "--preview-cursor", path} }},
		{"native_apply", func(path string) []string { return append(cursorPreviewArgs(path), "--apply") }},
		{"portable_preview", func(path string) []string { return append(cursorPreviewArgs(path), "--preview-portable", path) }},
		{"portable_apply", func(path string) []string { return append(cursorPreviewArgs(path), "--apply-portable", path) }},
		{"irrelevant_flag", func(path string) []string { return append(cursorPreviewArgs(path), "--agent", "cursor") }},
		{"extra_positional", func(path string) []string { return append(cursorPreviewArgs(path), "private-extra-argument-canary") }},
		{"cursor_delimiter_filename", func(string) []string { return []string{"--preview-cursor", "--", "--json", "import"} }},
		{"review_digest_delimiter", func(string) []string {
			return []string{"--review-digest", "--", "--preview-cursor", "-", "import", "--json"}
		}},
		{"privacy_delimiter", func(string) []string { return []string{"--privacy", "--", "--preview-cursor", "-", "import", "--json"} }},
		{"portable_preview_delimiter", func(string) []string {
			return []string{"--preview-portable", "--", "--preview-cursor", "-", "import", "--json"}
		}},
		{"portable_apply_delimiter", func(string) []string {
			return []string{"--apply-portable", "--", "--preview-cursor", "-", "import", "--json"}
		}},
		{"cursor_mode_operand", func(string) []string { return []string{"--preview-cursor", "--preview-portable", "import", "--json"} }},
		{"cursor_apply_operand", func(string) []string { return []string{"--preview-cursor", "--apply-portable", "import", "--json"} }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			fixture.calibrateDetectors()
			fixture.refusal(nil, nil, "", scenario.args(fixture.requestPath)...)
			t.Log("delivery: known family string operand consumed literally or mixed mode refused before normal startup")
		})
	}
}

func TestImportCursorPreviewSelectedFileRefusals(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"missing_store", "store_mode", "source_root_alias", "request_alias", "file_alias", "parent_alias", "directory", "fifo", "missing_source", "oversized_rule", "oversized_chat", "aggregate", "invalid_rule", "invalid_chat", "known_credential"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			path := filepath.Join(fixture.source, fixture.selected.Sources[1].Path)
			category := ""
			switch defect {
			case "missing_store":
				fixture.selected.ArchiveRoot = filepath.Join(fixture.base, "missing-private-archive")
				category = "archive_setup_required"
			case "store_mode":
				if err := os.Chmod(fixture.store, 0o755); err != nil {
					t.Fatal(err)
				}
			case "source_root_alias":
				alias := filepath.Join(fixture.base, "cursor-source-alias")
				if err := os.Symlink(fixture.source, alias); err != nil {
					t.Fatal(err)
				}
				fixture.selected.SourceRoot = alias
			case "request_alias":
				alias := filepath.Join(fixture.base, "cursor-request-alias.json")
				if err := os.Symlink(fixture.requestPath, alias); err != nil {
					t.Fatal(err)
				}
				fixture.requestPath = alias
			case "file_alias", "directory", "fifo", "missing_source":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				var err error
				if defect == "file_alias" {
					err = os.Symlink(filepath.Join(fixture.source, fixture.selected.Sources[0].Path), path)
				} else if defect == "directory" {
					err = os.Mkdir(path, 0o700)
				} else if defect == "fifo" {
					err = syscall.Mkfifo(path, 0o600)
				}
				if err != nil {
					t.Fatal(err)
				}
			case "parent_alias":
				alias := filepath.Join(fixture.source, "aliased-exports")
				if err := os.Symlink(filepath.Join(fixture.source, "exports"), alias); err != nil {
					t.Fatal(err)
				}
				fixture.selected.Sources[1].Path = "aliased-exports/" + filepath.Base(path)
			case "oversized_rule":
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.selected.Sources[0].Path), bytes.Repeat([]byte("x"), cursor.MaxRuleBytes+1), 0o644)
			case "oversized_chat":
				portablePreviewWrite(t, path, bytes.Repeat([]byte("x"), cursor.MaxChatBytes+1), 0o644)
			case "aggregate":
				fixture.selected.Sources = fixture.selected.Sources[:1]
				for index := range 4 {
					name := fmt.Sprintf("exports/aggregate-%d.md", index)
					portablePreviewWrite(t, filepath.Join(fixture.source, name), bytes.Repeat([]byte("x"), cursor.MaxChatBytes), 0o644)
					fixture.selected.Sources = append(fixture.selected.Sources, cursorPreviewSource{Kind: "chat_markdown", Path: name})
				}
			case "invalid_rule":
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.selected.Sources[0].Path), []byte("private malformed MDC canary"), 0o644)
			case "invalid_chat":
				portablePreviewWrite(t, path, []byte{0xff}, 0o644)
			case "known_credential":
				secret := "sk-ant-" + strings.Repeat("q", 32)
				portablePreviewWrite(t, path, []byte("synthetic known-credential canary: "+secret), 0o644)
				category = "secret"
			}
			if defect != "request_alias" {
				fixture.writeRequest()
			}
			fixture.refusal(nil, nil, category, cursorPreviewArgs(fixture.requestPath)...)
			t.Log("delivery: real unsafe selected path/type/bytes refused without source/store/native/startup writes or partial content")
		})
	}
}

func TestImportCursorPreviewExactSourceBoundsAndUnselectedPoison(t *testing.T) {
	fixture := newCursorPreviewCLI(t, "canonical")
	ruleHeader := []byte("---\nalwaysApply: true\n---\n")
	rule := append(ruleHeader, bytes.Repeat([]byte("r"), cursor.MaxRuleBytes-len(ruleHeader))...)
	chat := bytes.Repeat([]byte("c"), cursor.MaxChatBytes)
	portablePreviewWrite(t, filepath.Join(fixture.source, fixture.selected.Sources[0].Path), rule, 0o644)
	portablePreviewWrite(t, filepath.Join(fixture.source, fixture.selected.Sources[1].Path), chat, 0o644)
	portablePreviewWrite(t, filepath.Join(fixture.source, ".cursor/rules/unselected-poison.mdc"), []byte("sk-ant-"+strings.Repeat("q", 32)), 0o644)
	portablePreviewWrite(t, filepath.Join(fixture.source, "exports/unselected-poison.md"), []byte{0xff}, 0o644)
	if err := os.Symlink(fixture.requestPath, filepath.Join(fixture.source, "exports/unselected-alias.md")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(fixture.source, "exports/unselected-fifo.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture.calibrateDetectors()
	response := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
	if response.Preview.Summary.Sources != 2 || response.Preview.Summary.SourceBytes != int64(len(rule)+len(chat)) || response.Preview.Summary.Creates != 2 {
		t.Fatal("actual Cursor preview lost exact source bounds or scanned unselected poison")
	}
	t.Log("delivery: exact 64KiB rule/2MiB Markdown admitted; unrelated credential/invalid-text/symlink/FIFO files remain unselected and unchanged")
}

func TestImportCursorPreviewDigestBindsSelectionAndDestination(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"source_bytes", "mapping", "physical_inode", "foreign_destination"} {
		t.Run(change, func(t *testing.T) {
			fixture := newCursorPreviewCLI(t, "canonical")
			first := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
			switch change {
			case "source_bytes":
				path := filepath.Join(fixture.source, fixture.selected.Sources[1].Path)
				portablePreviewWrite(t, path, append(append([]byte(nil), fixture.sources[1].Data...), []byte("changed selected bytes\n")...), 0o644)
			case "mapping":
				fixture.selected.ProjectID = "another-reviewed-cursor-project"
				fixture.writeRequest()
			case "physical_inode":
				path := filepath.Join(fixture.source, fixture.selected.Sources[1].Path)
				old, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				before, err := old.Stat()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				portablePreviewWrite(t, path, fixture.sources[1].Data, 0o644)
				if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
					t.Fatal(err)
				}
				after, err := os.Lstat(path)
				if err != nil || os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
					t.Fatal("physical-identity treatment did not deliver a distinct held inode with equal bytes/mtime")
				}
			case "foreign_destination":
				_, input, preview := fixture.expectedPreview()
				plan, err := platformimport.AdmitPlan(preview, preview.Digest(), input)
				if err != nil {
					t.Fatal(err)
				}
				entry := plan.Entries()[0]
				portablePreviewWrite(t, filepath.Join(fixture.store, entry.Destination), entry.Bytes, 0o600)
			}
			second := fixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
			if first.ReviewDigest == second.ReviewDigest {
				t.Fatal("changed selected Cursor evidence retained its previous review token")
			}
			if change == "foreign_destination" && (second.Preview.Summary.Conflicts != 1 || second.Preview.Items[0].Conflict != "foreign_destination" || second.Preview.Summary.AlreadyPresent != 0) {
				t.Fatal("actual equal foreign destination was incorrectly reported as owned")
			}
			t.Log("delivery: source byte/project mapping/held inode/actual foreign occupancy drift requires a new content-free preview token")
		})
	}
}
