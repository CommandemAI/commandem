package cursor

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestDocumentedProjectRuleMetadata(t *testing.T) {
	// These are synthetic inputs using documented fields, not actual exports.
	cases := []struct {
		name, metadata, activation, description, globs string
		patterns                                       []string
	}{
		{"always", "alwaysApply: true\n", "always", "", "", nil},
		{"glob", "globs: src/**/*.tsx, docs/**/*.md\nalwaysApply: false\n", "on_match", "", "src/**/*.tsx, docs/**/*.md", []string{"src/**/*.tsx", "docs/**/*.md"}},
		{"quoted glob", "globs: '*.ts'\nalwaysApply: false\n", "on_match", "", "*.ts", []string{"*.ts"}},
		{"relevance", "description: \"Use for server modules\"\nalwaysApply: false\n", "relevance", "Use for server modules", "", nil},
		{"manual", "description:\nglobs:\nalwaysApply: false\n", "manual", "", "", nil},
		{"always ignores matching fields", "description: Server modules\nglobs: src/**\nalwaysApply: true\n", "always", "Server modules", "src/**", []string{"src/**"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := "# Neutral rule\nKeep the original instruction text.\n"
			data := []byte("---\n" + tc.metadata + "---\n" + body)
			before := bytes.Clone(data)
			got, err := ParseProjectRule(".cursor/rules/example.mdc", data)
			if err != nil {
				t.Fatal(err)
			}
			if got.Raw != string(data) || got.Frontmatter != tc.metadata || got.Body != body || got.Active ||
				got.Activation != tc.activation || got.Description != tc.description || got.GlobsOriginal != tc.globs ||
				!reflect.DeepEqual(got.Globs, tc.patterns) || got.SourcePath != ".cursor/rules/example.mdc" ||
				got.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) || got.Bytes != len(data) || got.Parser != ParserVersion {
				t.Fatalf("inspection mismatched expected preservation or declaration: %#v", got)
			}
			if !bytes.Equal(before, data) {
				t.Fatal("input bytes mutated")
			}
			t.Logf("delivered metadata=%s activation=%s inactive=%t exact_bytes=%d", tc.name, got.Activation, !got.Active, got.Bytes)
		})
	}
}

func TestProjectRuleLocationAndCRLFPreservation(t *testing.T) {
	data := []byte("---\r\nalwaysApply: true\r\n---\r\n# Original\r\n@reference.md remains prose.\r\n")
	for _, tc := range []struct{ sourcePath, rootPrefix string }{
		{".cursor/rules/frontend/example.mdc", ""},
		{"frontend/.cursor/rules/example.mdc", "frontend"},
	} {
		got, err := ParseProjectRule(tc.sourcePath, data)
		if err != nil {
			t.Fatal(err)
		}
		if got.Raw != string(data) || got.Frontmatter != "alwaysApply: true\r\n" ||
			got.Body != "# Original\r\n@reference.md remains prose.\r\n" || got.RootPrefix != tc.rootPrefix || got.Active {
			t.Fatal("source location, CRLF or inactive state changed")
		}
		if tc.rootPrefix != "" && !hasLoss(got.Losses, "scope", "unverified") {
			t.Fatal("nested source prefix was certified without vendor qualification")
		}
	}
}

func TestUnsupportedProjectRuleMetadataRemainsInactive(t *testing.T) {
	for _, metadata := range []string{
		"alwaysApply: true\nfutureMode: all\n",
		"alwaysApply: true\ndescription: |\n  multiline description\n",
		"alwaysApply: true\nglobs: [src/**, docs/**]\n",
		"alwaysApply: true\ndescription: *alias\n",
		"alwaysApply: true\ndescription: \"escaped\\ntext\"\n",
		"alwaysApply: true\n alwaysApply: false\n",
		"description: A rule without activation\n",
	} {
		data := []byte("---\n" + metadata + "---\nRetain as inert text.\n")
		got, err := ParseProjectRule(".cursor/rules/unsupported.mdc", data)
		if err != nil {
			t.Fatal(err)
		}
		if got.Active || got.Activation != "unknown" || got.Raw != string(data) || !hasLoss(got.Losses, "metadata", "unsupported") {
			t.Fatal("unsupported metadata was discarded, activated or inferred")
		}
	}
}

func TestUnquotedGlobAliasIsNotCertifiedAsLiteral(t *testing.T) {
	cases := []struct {
		name, scalar, activation string
		metadataUnsupported      bool
	}{
		{"unquoted alias", "*alias", "unknown", true},
		{"unquoted leading wildcard", "**/*.go", "unknown", true},
		{"quoted alias literal", "'*alias'", "on_match", false},
		{"quoted leading wildcard", "\"**/*.go\"", "on_match", false},
		{"prefixed plain wildcard", "src/**/*.go", "on_match", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("---\nalwaysApply: false\nglobs: " + tc.scalar + "\n---\nNeutral body.\n")
			got, err := ParseProjectRule(".cursor/rules/scalar.mdc", data)
			if err != nil {
				t.Fatal(err)
			}
			if got.Activation != tc.activation || got.Active || got.Raw != string(data) ||
				hasLoss(got.Losses, "metadata", "unsupported") != tc.metadataUnsupported {
				t.Errorf("delivered %s: declared=%s inactive=%t metadata_unsupported=%t; wanted declared=%s metadata_unsupported=%t",
					tc.name, got.Activation, !got.Active, hasLoss(got.Losses, "metadata", "unsupported"), tc.activation, tc.metadataUnsupported)
			}
			if !tc.metadataUnsupported && got.GlobsOriginal != strings.Trim(tc.scalar, "\"'") {
				t.Fatal("unambiguous literal glob content changed")
			}
			t.Logf("delivered scalar category=%s declared=%s inactive=%t metadata_unsupported=%t", tc.name,
				got.Activation, !got.Active, hasLoss(got.Losses, "metadata", "unsupported"))
		})
	}
}

func TestProjectRuleRefusalsAreTypedAndEmpty(t *testing.T) {
	valid := []byte("---\nalwaysApply: false\n---\nNeutral body.\n")
	cases := []struct {
		name, sourcePath string
		data             []byte
		want             Refusal
	}{
		{"absolute", "/.cursor/rules/sample.mdc", valid, ErrPath},
		{"traversal", "../.cursor/rules/sample.mdc", valid, ErrPath},
		{"inner traversal", ".cursor/rules/../sample.mdc", valid, ErrPath},
		{"windows", "C:\\rules\\sample.mdc", valid, ErrPath},
		{"path control", ".cursor/rules/\nsample.mdc", valid, ErrPath},
		{"repeated root", ".cursor/rules/.cursor/rules/sample.mdc", valid, ErrPath},
		{"wrong extension", ".cursor/rules/sample.md", valid, ErrFormat},
		{"not project rule", "sample.mdc", valid, ErrFormat},
		{"empty", ".cursor/rules/sample.mdc", nil, ErrEmpty},
		{"invalid utf8", ".cursor/rules/sample.mdc", []byte{0xff}, ErrText},
		{"nul", ".cursor/rules/sample.mdc", append(bytes.Clone(valid), 0), ErrText},
		{"no metadata", ".cursor/rules/sample.mdc", []byte("Neutral text"), ErrFrontmatter},
		{"unclosed", ".cursor/rules/sample.mdc", []byte("---\nalwaysApply: true\n"), ErrFrontmatter},
		{"duplicate", ".cursor/rules/sample.mdc", []byte("---\nalwaysApply: true\nalwaysApply: false\n---\n"), ErrDuplicate},
		{"unknown duplicate", ".cursor/rules/sample.mdc", []byte("---\nfuture: one\nfuture: two\n---\n"), ErrDuplicate},
		{"boolean", ".cursor/rules/sample.mdc", []byte("---\nalwaysApply: yes\n---\n"), ErrMetadata},
		{"empty glob", ".cursor/rules/sample.mdc", []byte("---\nalwaysApply: false\nglobs: src/**, , docs/**\n---\n"), ErrMetadata},
		{"many globs", ".cursor/rules/sample.mdc", []byte("---\nalwaysApply: false\nglobs: " + strings.Repeat("src/**,", MaxGlobPatterns) + "docs/**\n---\n"), ErrGlobCount},
		{"many metadata lines", ".cursor/rules/sample.mdc", []byte("---\n" + strings.Repeat("# neutral\n", MaxMetadataLines+1) + "---\n"), ErrMetadata},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseProjectRule(tc.sourcePath, tc.data)
			if err != tc.want || !reflect.DeepEqual(got, RuleInspection{}) {
				t.Fatalf("want refusal %s and zero result, got err=%v", tc.want, err)
			}
			t.Logf("delivered refusal=%s outcome=%s", tc.name, err)
		})
	}
}

func TestCursorByteBounds(t *testing.T) {
	rule := []byte("---\nalwaysApply: false\n---\n")
	rule = append(rule, bytes.Repeat([]byte("x"), MaxRuleBytes-len(rule))...)
	if got, err := ParseProjectRule(".cursor/rules/bound.mdc", rule); err != nil || got.Bytes != MaxRuleBytes {
		t.Fatal("exact rule limit refused")
	}
	if got, err := ParseProjectRule(".cursor/rules/bound.mdc", append(rule, 'x')); err != ErrBytes || !reflect.DeepEqual(got, RuleInspection{}) {
		t.Error("oversized rule admitted")
	}
	chat := bytes.Repeat([]byte("x"), MaxChatBytes)
	if got, err := InspectChatMarkdown("selected-chat.md", chat); err != nil || got.Bytes != MaxChatBytes {
		t.Fatal("exact chat limit refused")
	}
	if got, err := InspectChatMarkdown("selected-chat.md", append(chat, 'x')); err != ErrBytes || !reflect.DeepEqual(got, MarkdownInspection{}) {
		t.Error("oversized chat admitted")
	}
	t.Log("delivered inclusive rule/chat limit and one-byte-over inputs; assertions grade admission")
}

func TestOpaqueMarkdownDoesNotInventConversationMetadata(t *testing.T) {
	// Delimiter-like lines are ordinary text, not invented turns or tools.
	data := []byte("# User\nNeutral question.\n# Assistant\n```sh\necho inert\n```\n\n[attachment](https://example.invalid/no-fetch)\n2020-01-02T03:04:05Z\n")
	before := bytes.Clone(data)
	got, err := InspectChatMarkdown("selected/chat.md", data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Document != string(data) || got.SourcePath != "selected/chat.md" || got.Bytes != len(data) ||
		got.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) || got.Parser != ParserVersion ||
		got.StructuredAdmission != "blocked_unqualified_schema" || !bytes.Equal(before, data) {
		t.Fatal("opaque text or qualification grade changed")
	}
	for _, field := range []string{"role", "order", "timestamps", "source_ids", "tool_history", "attachments"} {
		if !hasLoss(got.Losses, field, "unverified") {
			t.Fatalf("opaque field %s certified without a schema", field)
		}
	}
	t.Logf("delivered opaque headings/code/link input bytes=%d structured_admission=%s", got.Bytes, got.StructuredAdmission)
}

func TestMarkdownRefusalsDoNotExposeInputs(t *testing.T) {
	canary := "private-input-canary"
	for _, tc := range []struct {
		path string
		data []byte
		want Refusal
	}{
		{"../" + canary + ".md", []byte(canary), ErrPath},
		{canary + ".json", []byte(canary), ErrFormat},
		{canary + ".md", nil, ErrEmpty},
		{canary + ".md", append([]byte(canary), 0), ErrText},
		{canary + ".md", []byte{0xff}, ErrText},
	} {
		got, err := InspectChatMarkdown(tc.path, tc.data)
		if err != tc.want || !reflect.DeepEqual(got, MarkdownInspection{}) || strings.Contains(err.Error(), canary) {
			t.Fatal("refusal missing, nonempty or leaking input")
		}
	}
}

func hasLoss(losses []Loss, field, code string) bool {
	for _, loss := range losses {
		if loss.Field == field && loss.Code == code {
			return true
		}
	}
	return false
}
