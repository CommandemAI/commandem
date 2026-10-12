package platformimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func cursorPreviewRequestFixture() CursorPreviewRequest {
	return CursorPreviewRequest{Format: CursorPreviewRequestFormat, SchemaVersion: 1,
		SourceRoot: "/selected-source", ArchiveRoot: "/private-archive",
		OwnerID: "selected-owner", WorkspaceID: "selected-workspace", ProjectID: "selected-project", Reviewed: true,
		Sources: []CursorPreviewSource{{Kind: "project_rule", Path: ".cursor/rules/project.mdc"}, {Kind: "chat_markdown", Path: "exports/chat.md"}}}
}

func cursorPreviewRequestJSON(t *testing.T, request CursorPreviewRequest) []byte {
	t.Helper()
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func expectCursorPreviewRequestError(t *testing.T, err error, code string) {
	t.Helper()
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "cursor_request_"+code || refusal.Field != "/request" {
		t.Fatalf("expected cursor_request_%s at /request, got %v", code, err)
	}
}

func TestCursorPreviewRequestHealthyPureAdmission(t *testing.T) {
	for _, rulePath := range []string{".cursor/rules/project.mdc", ".cursor/rules/group/project.mdc", "nested/.cursor/rules/project.mdc"} {
		request := cursorPreviewRequestFixture()
		request.Sources[0].Path = rulePath
		actual, err := DecodeCursorPreviewRequest(cursorPreviewRequestJSON(t, request))
		if err != nil || !reflect.DeepEqual(actual, request) {
			t.Fatalf("exact selected two-kind request failed: %v", err)
		}
	}
	t.Log("delivery: nonexistent lexical roots and exact opaque reviewed mapping admitted; root/project-rule subfolders and prefixed locality preserved without filesystem admission")
}

func TestCursorPreviewRequestStrictWireControls(t *testing.T) {
	valid := cursorPreviewRequestJSON(t, cursorPreviewRequestFixture())
	for _, test := range []struct {
		name, code string
		data       []byte
	}{
		{"duplicate_root", "duplicate_field", bytes.Replace(valid, []byte(`"schema_version":1`), []byte(`"schema_version":1,"schema_version":1`), 1)},
		{"duplicate_source_field", "duplicate_field", bytes.Replace(valid, []byte(`"kind":"project_rule"`), []byte(`"kind":"project_rule","kind":"project_rule"`), 1)},
		{"unknown_root", "unknown_field", append([]byte(`{"unknown-canary":"private-canary",`), valid[1:]...)},
		{"unknown_source", "unknown_field", bytes.Replace(valid, []byte(`"kind":"project_rule"`), []byte(`"private-canary":"value","kind":"project_rule"`), 1)},
		{"case_alias", "unknown_field", bytes.Replace(valid, []byte(`"owner_id"`), []byte(`"Owner_ID"`), 1)},
		{"missing_format", "missing_field", bytes.Replace(valid, []byte(`"format":"`+CursorPreviewRequestFormat+`",`), nil, 1)},
		{"missing_review", "missing_field", bytes.Replace(valid, []byte(`"reviewed":true,`), nil, 1)},
		{"missing_source_path", "missing_field", bytes.Replace(valid, []byte(`,"path":".cursor/rules/project.mdc"`), nil, 1)},
		{"null_root", "null_field", bytes.Replace(valid, []byte(`"source_root":"/selected-source"`), []byte(`"source_root":null`), 1)},
		{"null_review", "null_field", bytes.Replace(valid, []byte(`"reviewed":true`), []byte(`"reviewed":null`), 1)},
		{"null_sources", "null_field", bytes.Replace(valid, []byte(`"sources":[{"kind":"project_rule","path":".cursor/rules/project.mdc"},{"kind":"chat_markdown","path":"exports/chat.md"}]`), []byte(`"sources":null`), 1)},
		{"null_source", "null_field", bytes.Replace(valid, []byte(`{"kind":"project_rule","path":".cursor/rules/project.mdc"}`), []byte(`null`), 1)},
		{"wrong_version_type", "type", bytes.Replace(valid, []byte(`"schema_version":1`), []byte(`"schema_version":"1"`), 1)},
		{"wrong_review_type", "type", bytes.Replace(valid, []byte(`"reviewed":true`), []byte(`"reviewed":"true"`), 1)},
		{"trailing", "json", append(append([]byte{}, valid...), []byte(` {}`)...)},
		{"invalid_unicode_escape", "unicode", bytes.Replace(valid, []byte(`"owner_id":"selected-owner"`), []byte(`"owner_id":"\ud800"`), 1)},
		{"invalid_unicode_bytes", "unicode", []byte{'{', '"', 0xff, '"', ':', '0', '}'}},
		{"too_deep", "depth", []byte(`{"unknown":` + strings.Repeat("[", MaxDepth) + "0" + strings.Repeat("]", MaxDepth) + "}")},
	} {
		t.Run(test.name, func(t *testing.T) {
			actual, err := DecodeCursorPreviewRequest(test.data)
			expectCursorPreviewRequestError(t, err, test.code)
			if !reflect.DeepEqual(actual, CursorPreviewRequest{}) || strings.Contains(err.Error(), "canary") {
				t.Fatal("wire refusal exposed partial labels or source-derived diagnostics")
			}
		})
	}
	t.Log("delivery: actual strict decoder received duplicated/missing/unknown/aliased/null/type/Unicode/trailing/depth controls; no source reader participates")
}

func TestCursorPreviewRequestSemanticControls(t *testing.T) {
	for _, test := range []struct {
		name, code string
		mutate     func(*CursorPreviewRequest)
	}{
		{"wrong_format", "format", func(r *CursorPreviewRequest) { r.Format = "foreign" }},
		{"future_schema", "format", func(r *CursorPreviewRequest) { r.SchemaVersion++ }},
		{"unreviewed", "review", func(r *CursorPreviewRequest) { r.Reviewed = false }},
		{"relative_root", "path", func(r *CursorPreviewRequest) { r.SourceRoot = "relative" }},
		{"unclean_archive", "path", func(r *CursorPreviewRequest) { r.ArchiveRoot += "/." }},
		{"long_root", "path", func(r *CursorPreviewRequest) { r.SourceRoot = "/" + strings.Repeat("x", 4096) }},
		{"empty_owner", "identity", func(r *CursorPreviewRequest) { r.OwnerID = "" }},
		{"malformed_workspace", "identity", func(r *CursorPreviewRequest) { r.WorkspaceID = "bad/workspace" }},
		{"long_project", "identity", func(r *CursorPreviewRequest) { r.ProjectID = strings.Repeat("x", 257) }},
		{"empty_sources", "count", func(r *CursorPreviewRequest) { r.Sources = []CursorPreviewSource{} }},
		{"duplicate_source", "duplicate_source", func(r *CursorPreviewRequest) { r.Sources = append(r.Sources, r.Sources[0]) }},
		{"unsupported_global", "kind", func(r *CursorPreviewRequest) { r.Sources[0].Kind = "global_rule" }},
		{"unsupported_account", "kind", func(r *CursorPreviewRequest) { r.Sources[0].Kind = "account_rule" }},
		{"unsupported_team", "kind", func(r *CursorPreviewRequest) { r.Sources[0].Kind = "team_rule" }},
		{"unsupported_cloud", "kind", func(r *CursorPreviewRequest) { r.Sources[0].Kind = "cloud_rule" }},
		{"traversal", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = "../outside.md" }},
		{"absolute", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = "/outside.md" }},
		{"glob", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = "exports/*.md" }},
		{"control", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = "exports/chat\t.md" }},
		{"url", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = "https://example.invalid/chat.md" }},
		{"backslash", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = "exports\\chat.md" }},
		{"deep", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = strings.Repeat("nested/", MaxDepth) + "chat.md" }},
		{"long_path", "path", func(r *CursorPreviewRequest) { r.Sources[1].Path = strings.Repeat("x", 1022) + ".md" }},
		{"wrong_chat_extension", "source_type", func(r *CursorPreviewRequest) { r.Sources[1].Path = "exports/chat.json" }},
		{"wrong_rule_extension", "source_type", func(r *CursorPreviewRequest) { r.Sources[0].Path = ".cursor/rules/project.md" }},
		{"missing_rules_root", "source_type", func(r *CursorPreviewRequest) { r.Sources[0].Path = "rules/project.mdc" }},
		{"repeated_rules_root", "source_type", func(r *CursorPreviewRequest) { r.Sources[0].Path = ".cursor/rules/nested/.cursor/rules/project.mdc" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := cursorPreviewRequestFixture()
			test.mutate(&request)
			actual, err := DecodeCursorPreviewRequest(cursorPreviewRequestJSON(t, request))
			expectCursorPreviewRequestError(t, err, test.code)
			if !reflect.DeepEqual(actual, CursorPreviewRequest{}) {
				t.Fatal("semantic refusal returned partial request")
			}
		})
	}
}

func TestCursorPreviewRequestKnownCredentialLabelsRefuse(t *testing.T) {
	credential := "sk-" + strings.Repeat("a", 48)
	for _, field := range []string{"owner", "workspace", "project", "source_root", "archive_root", "source_path"} {
		t.Run(field, func(t *testing.T) {
			request := cursorPreviewRequestFixture()
			code := "identity"
			switch field {
			case "owner":
				request.OwnerID = credential
			case "workspace":
				request.WorkspaceID = credential
			case "project":
				request.ProjectID = credential
			case "source_root":
				request.SourceRoot, code = "/"+credential, "path"
			case "archive_root":
				request.ArchiveRoot, code = "/"+credential, "path"
			case "source_path":
				request.Sources[1].Path, code = credential+".md", "path"
			}
			actual, err := DecodeCursorPreviewRequest(cursorPreviewRequestJSON(t, request))
			expectCursorPreviewRequestError(t, err, code)
			if !reflect.DeepEqual(actual, CursorPreviewRequest{}) || strings.Contains(err.Error(), credential) {
				t.Fatal("known-credential rejection exposed labels")
			}
		})
	}
	t.Log("delivery: known synthetic credential canary reached all retained identity/path labels including ProjectID; detector coverage is inherited, not exhaustive")
}

func TestCursorPreviewRequestExactBounds(t *testing.T) {
	request := cursorPreviewRequestFixture()
	request.SourceRoot = "/" + strings.Repeat("x", 4095)
	request.ProjectID = strings.Repeat("p", 256)
	request.Sources = make([]CursorPreviewSource, MaxEntries)
	for index := range request.Sources {
		request.Sources[index] = CursorPreviewSource{Kind: "chat_markdown", Path: "chat-" + strconv.Itoa(index) + ".md"}
	}
	request.Sources[0].Path = strings.Repeat("x", 1021) + ".md"
	request.Sources[1].Path = strings.Repeat("n/", MaxDepth-1) + "chat.md"
	raw := cursorPreviewRequestJSON(t, request)
	exact := append(append([]byte{}, raw...), bytes.Repeat([]byte{' '}, CursorPreviewRequestLimit-len(raw))...)
	if _, err := DecodeCursorPreviewRequest(exact); err != nil {
		t.Fatalf("exact wire/root/identity/count/path/depth bounds refused: %v", err)
	}
	_, err := DecodeCursorPreviewRequest(append(exact, ' '))
	expectCursorPreviewRequestError(t, err, "bytes")
	request.Sources = append(request.Sources, CursorPreviewSource{Kind: "chat_markdown", Path: "one-over.md"})
	_, err = DecodeCursorPreviewRequest(cursorPreviewRequestJSON(t, request))
	expectCursorPreviewRequestError(t, err, "count")
	t.Log("delivery: inclusive 512KiB request, 4096-byte root, 256-byte project, 256 selections, 1024-byte relative source and depth32 admitted; one-over wire/count refused")
}
