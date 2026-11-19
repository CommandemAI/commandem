package cursor

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
)

func artifactMappingFixture() ReviewedMapping {
	return ReviewedMapping{OwnerID: "selected-owner", WorkspaceID: "selected-workspace", ProjectID: "selected-project", Reviewed: true}
}

func artifactRuleInput(sourcePath, metadata string) SelectedInput {
	return SelectedInput{Kind: ProjectRuleSource, Path: sourcePath, Data: []byte("---\n" + metadata + "---\nKeep original neutral text.\n")}
}

func artifactField(t *testing.T, fields []platformimport.FieldFidelity, field string) platformimport.FieldFidelity {
	t.Helper()
	for _, candidate := range fields {
		if candidate.Field == field {
			return candidate
		}
	}
	t.Fatalf("missing fidelity field %s", field)
	return platformimport.FieldFidelity{}
}

func assertArtifactRefusal(t *testing.T, got platformimport.Artifact, err error, want error) {
	t.Helper()
	if err == nil {
		t.Fatal("unsafe selected input was admitted")
	}
	if !reflect.DeepEqual(got, platformimport.Artifact{}) {
		t.Fatal("refusal returned private or partial artifact content")
	}
	if want != nil && err != want {
		t.Fatalf("refusal category mismatch: got %v, want %v", err, want)
	}
}

func TestArtifactMappingActualInspectionEvidence(t *testing.T) {
	mapping := artifactMappingFixture()
	rule := SelectedInput{
		Kind: ProjectRuleSource, Path: ".cursor/rules/neutral.mdc",
		Data: []byte("---\r\ndescription: Neutral declaration\r\nalwaysApply: true\r\n---\r\n# Original body\r\n@reference.md stays prose.\r\n"),
	}
	markdown := SelectedInput{
		Kind: ChatMarkdownSource, Path: "exports/neutral.md",
		Data: []byte("# User\nNeutral question.\n# Assistant\n```sh\necho inert\n```\n2020-01-02T03:04:05Z\n[attachment](https://example.invalid/no-fetch)\n"),
	}
	ruleBefore, chatBefore := bytes.Clone(rule.Data), bytes.Clone(markdown.Data)
	inspectedRule, err := ParseProjectRule(rule.Path, rule.Data)
	if err != nil {
		t.Fatal(err)
	}
	inspectedChat, err := InspectChatMarkdown(markdown.Path, markdown.Data)
	if err != nil {
		t.Fatal(err)
	}
	got, err := BuildArtifact(mapping, []SelectedInput{rule, markdown})
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != platformimport.Format || got.SchemaVersion != platformimport.SchemaVersion ||
		got.Origin != (platformimport.Origin{Platform: "cursor", OwnerID: mapping.OwnerID, WorkspaceID: mapping.WorkspaceID}) ||
		got.Parser != (platformimport.Parser{ID: "cursor-portable-mapping", Version: ArtifactMapperVersion + "." + ParserVersion}) ||
		len(got.Rules) != 1 || len(got.Conversations) != 1 {
		t.Fatal("accepted envelope or caller-selected origin changed")
	}
	r, c := got.Rules[0], got.Conversations[0]
	if r.Content != inspectedRule.Raw || r.Content != string(ruleBefore) || r.Active ||
		r.Source.Path != inspectedRule.SourcePath || r.Source.SHA256 != inspectedRule.SHA256 || r.Source.Bytes != int64(inspectedRule.Bytes) ||
		r.Source.SHA256 != fmt.Sprintf("%x", sha256.Sum256(ruleBefore)) || r.Source.OriginalID != "" {
		t.Fatal("actual MDC raw bytes, hash, length, path or inactive state changed")
	}
	if c.Document != inspectedChat.Document || c.Document != string(chatBefore) ||
		c.Source.Path != inspectedChat.SourcePath || c.Source.SHA256 != inspectedChat.SHA256 || c.Source.Bytes != int64(inspectedChat.Bytes) ||
		c.Source.SHA256 != fmt.Sprintf("%x", sha256.Sum256(chatBefore)) || c.Kind != platformimport.ArchiveKind ||
		c.Title != "" || c.Source.OriginalID != "" || len(c.Turns) != 0 || c.Representation != "document" {
		t.Fatal("opaque Markdown was changed or promoted into invented conversation metadata")
	}
	if inspectedChat.StructuredAdmission != "blocked_unqualified_schema" || len(c.Fidelity) != 7 {
		t.Fatal("opaque inspection qualification limit was lost")
	}
	for _, loss := range inspectedChat.Losses {
		field := artifactField(t, c.Fidelity, loss.Field)
		if field.Grade != "unknown" || !reflect.DeepEqual(field.Losses, []string{loss.Code}) {
			t.Fatalf("opaque field %s was certified or lost its actual inspection loss", loss.Field)
		}
	}
	if field := artifactField(t, c.Fidelity, "text"); field.Grade != "preserved" || field.Losses == nil || len(field.Losses) != 0 {
		t.Fatal("exact preserved text did not retain the accepted fidelity shape")
	}
	if !bytes.Equal(rule.Data, ruleBefore) || !bytes.Equal(markdown.Data, chatBefore) {
		t.Fatal("mapper mutated supplied source buffers")
	}
	if err := platformimport.Validate(got); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	roundtrip, err := platformimport.Decode(encoded)
	if err != nil || !reflect.DeepEqual(got, roundtrip) {
		t.Fatal("mapper output did not round-trip through the accepted portable wire format")
	}
	t.Logf("delivered original MDC=%d bytes and opaque Markdown=%d bytes through accepted parsers, BuildArtifact, Validate and Decode", len(rule.Data), len(markdown.Data))
}

func TestArtifactMappingRequiresReviewedAssociation(t *testing.T) {
	cases := []struct {
		name   string
		change func(*ReviewedMapping)
	}{
		{"unreviewed", func(m *ReviewedMapping) { m.Reviewed = false }},
		{"missing owner", func(m *ReviewedMapping) { m.OwnerID = "" }},
		{"missing workspace", func(m *ReviewedMapping) { m.WorkspaceID = "" }},
		{"missing project", func(m *ReviewedMapping) { m.ProjectID = "" }},
		{"malformed project", func(m *ReviewedMapping) { m.ProjectID = "../project" }},
		{"login-shaped owner", func(m *ReviewedMapping) { m.OwnerID = "owner@example.invalid" }},
		{"control workspace", func(m *ReviewedMapping) { m.WorkspaceID = "workspace\n" }},
		{"oversized owner", func(m *ReviewedMapping) { m.OwnerID = strings.Repeat("x", 257) }},
		{"oversized workspace", func(m *ReviewedMapping) { m.WorkspaceID = strings.Repeat("x", 257) }},
		{"oversized project", func(m *ReviewedMapping) { m.ProjectID = strings.Repeat("x", 257) }},
	}
	input := artifactRuleInput(".cursor/rules/mapping.mdc", "alwaysApply: true\n")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapping := artifactMappingFixture()
			tc.change(&mapping)
			got, err := BuildArtifact(mapping, []SelectedInput{input})
			assertArtifactRefusal(t, got, err, ErrMapping)
			t.Logf("delivered mapping category=%s refusal=%s", tc.name, err)
		})
	}
	// Equal labels are valid explicit declarations; missing ones are never
	// defaulted from another label or inferred from selected source content.
	got, err := BuildArtifact(ReviewedMapping{OwnerID: "same", WorkspaceID: "same", ProjectID: "same", Reviewed: true}, []SelectedInput{input})
	if err != nil || got.Origin.OwnerID != "same" || got.Origin.WorkspaceID != "same" {
		t.Fatal("explicit equal labels were rejected or replaced")
	}
}

func TestArtifactMappingStableSourceIdentity(t *testing.T) {
	mapping := artifactMappingFixture()
	first := artifactRuleInput(".cursor/rules/identity.mdc", "alwaysApply: true\n")
	second := SelectedInput{Kind: ChatMarkdownSource, Path: "exports/identity.md", Data: []byte("Opaque neutral document.\n")}
	a, err := BuildArtifact(mapping, []SelectedInput{first, second})
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := BuildArtifact(mapping, []SelectedInput{second, first})
	if err != nil || !reflect.DeepEqual(a, repeated) {
		t.Fatal("reordering selected kinds changed their import-local identities or data")
	}
	changed := first
	changed.Data = append(bytes.Clone(first.Data), []byte("Changed neutral content.\n")...)
	drift, err := BuildArtifact(mapping, []SelectedInput{changed})
	if err != nil || drift.Rules[0].ID != a.Rules[0].ID || drift.Rules[0].Source.SHA256 == a.Rules[0].Source.SHA256 {
		t.Fatal("same selected source with content drift did not retain identity and change its evidence hash")
	}
	for _, tc := range []struct {
		name   string
		change func(*ReviewedMapping, *SelectedInput)
	}{
		{"owner", func(m *ReviewedMapping, _ *SelectedInput) { m.OwnerID = "other-owner" }},
		{"workspace", func(m *ReviewedMapping, _ *SelectedInput) { m.WorkspaceID = "other-workspace" }},
		{"project", func(m *ReviewedMapping, _ *SelectedInput) { m.ProjectID = "other-project" }},
		{"source label", func(_ *ReviewedMapping, i *SelectedInput) { i.Path = ".cursor/rules/other.mdc" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changedMapping, changedInput := mapping, first
			tc.change(&changedMapping, &changedInput)
			got, err := BuildArtifact(changedMapping, []SelectedInput{changedInput})
			if err != nil || got.Rules[0].ID == a.Rules[0].ID {
				t.Fatal("distinct explicit source association collided with previous import-local identity")
			}
		})
	}
	if len(a.Rules[0].ID) != len("cursor-")+64 || a.Rules[0].ID == a.Conversations[0].ID ||
		a.Rules[0].Source.OriginalID != "" || a.Conversations[0].Source.OriginalID != "" {
		t.Fatal("generated import identity was confused with a native or original source ID")
	}
	t.Log("delivered repeat, reordered selection, changed bytes and four distinct mapping/source associations; assertions grade stable import-local identity")
}

func TestArtifactMappingRuleScopeAndLosses(t *testing.T) {
	cases := []struct {
		name, path, metadata, scope, activation string
		globs                                   []string
		scopeGrade                              string
		scopeLosses                             []string
	}{
		{"project always", ".cursor/rules/always.mdc", "alwaysApply: true\n", "project", "always", nil, "preserved", []string{}},
		{"subfolder inside rules", ".cursor/rules/frontend/always.mdc", "alwaysApply: true\n", "project", "always", nil, "preserved", []string{}},
		{"literal glob", ".cursor/rules/glob.mdc", "alwaysApply: false\nglobs: src/**/*.go, docs/**/*.md\n", "glob", "on_match", []string{"src/**/*.go", "docs/**/*.md"}, "preserved", []string{}},
		{"quoted alias literal", ".cursor/rules/quoted.mdc", "alwaysApply: false\nglobs: '*alias'\n", "glob", "on_match", []string{"*alias"}, "preserved", []string{}},
		{"manual", ".cursor/rules/manual.mdc", "alwaysApply: false\n", "manual", "manual", nil, "preserved", []string{}},
		{"relevance", ".cursor/rules/relevance.mdc", "alwaysApply: false\ndescription: Neutral relevance cue\n", "unknown", "unsupported", nil, "unknown", []string{"unsupported"}},
		{"ambiguous alias", ".cursor/rules/alias.mdc", "alwaysApply: false\nglobs: *alias\n", "unknown", "unknown", nil, "unknown", []string{"unsupported"}},
		{"unsupported metadata", ".cursor/rules/unknown.mdc", "alwaysApply: true\nfuture: value\n", "unknown", "unknown", nil, "unknown", []string{"unsupported"}},
		{"prefixed glob", "frontend/.cursor/rules/glob.mdc", "alwaysApply: false\nglobs: src/**/*.go\n", "unknown", "unknown", nil, "unknown", []string{"unverified"}},
		{"prefixed manual", "frontend/.cursor/rules/manual.mdc", "alwaysApply: false\n", "unknown", "unknown", nil, "unknown", []string{"unverified"}},
		{"prefixed unsupported metadata", "frontend/.cursor/rules/unknown.mdc", "alwaysApply: true\nfuture: value\n", "unknown", "unknown", nil, "unknown", []string{"unverified", "unsupported"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := artifactRuleInput(tc.path, tc.metadata)
			got, err := BuildArtifact(artifactMappingFixture(), []SelectedInput{input})
			if err != nil {
				t.Fatal(err)
			}
			rule := got.Rules[0]
			if rule.Scope.Kind != tc.scope || rule.Scope.Path != "" || !reflect.DeepEqual(rule.Scope.Globs, tc.globs) ||
				rule.SourceActivation != tc.activation || rule.Active || rule.Content != string(input.Data) || rule.Source.Path != tc.path {
				t.Fatal("rule scope, exact locality, original metadata or inert activation changed")
			}
			scope := artifactField(t, rule.Fidelity, "scope")
			activation := artifactField(t, rule.Fidelity, "activation")
			if scope.Grade != tc.scopeGrade || !reflect.DeepEqual(scope.Losses, tc.scopeLosses) ||
				!containsLoss(activation.Losses, "unsupported") ||
				(tc.activation == "unknown" || tc.activation == "unsupported") && activation.Grade != "unknown" {
				t.Fatal("unqualified scope or activation was certified, or an inspection loss disappeared")
			}
			t.Logf("delivered rule=%s portable_scope=%s source_activation=%s inactive=%t scope_grade=%s", tc.name, rule.Scope.Kind, rule.SourceActivation, !rule.Active, scope.Grade)
		})
	}
}

// M7's temporary intentionally wrong mapper must go RED on this assertion.
// This is a new mapper control, not an old-source bug reproduction.
func TestArtifactMappingNestedLocalityControl(t *testing.T) {
	input := artifactRuleInput("frontend/.cursor/rules/neutral.mdc", "alwaysApply: true\n")
	got, err := BuildArtifact(artifactMappingFixture(), []SelectedInput{input})
	if err != nil {
		t.Fatal(err)
	}
	rule := got.Rules[0]
	if rule.Scope.Kind != "unknown" {
		t.Errorf("prefixed MDC locality was certified as %s; require unknown scope", rule.Scope.Kind)
	}
	if rule.Scope.Path != "" || len(rule.Scope.Globs) != 0 || rule.SourceActivation != "unknown" || rule.Active ||
		rule.Source.Path != input.Path || rule.Content != string(input.Data) ||
		!containsLoss(artifactField(t, rule.Fidelity, "scope").Losses, "unverified") ||
		!containsLoss(artifactField(t, rule.Fidelity, "activation").Losses, "unverified") {
		t.Error("nested source evidence or conservative activation/loss declaration changed")
	}
	t.Logf("delivered prefixed MDC bytes=%d resulting_scope=%s source_activation=%s inactive=%t", len(input.Data), rule.Scope.Kind, rule.SourceActivation, !rule.Active)
}

func TestArtifactMappingUnqualifiedSourceKindsRefuse(t *testing.T) {
	for _, kind := range []SourceKind{GlobalRuleSource, AccountRuleSource, TeamRuleSource, CloudRuleSource, "settings", "mcp", "hooks", "native_session", "", "future"} {
		t.Run(string(kind), func(t *testing.T) {
			input := artifactRuleInput(".cursor/rules/neutral.mdc", "alwaysApply: true\n")
			input.Kind = kind
			got, err := BuildArtifact(artifactMappingFixture(), []SelectedInput{input})
			assertArtifactRefusal(t, got, err, ErrSourceKind)
			t.Logf("delivered unqualified source category=%s refusal=%s", kind, err)
		})
	}
}

func TestArtifactMappingActualParserRefusals(t *testing.T) {
	valid := artifactRuleInput(".cursor/rules/neutral.mdc", "alwaysApply: true\n")
	cases := []struct {
		name  string
		input SelectedInput
		want  error
	}{
		{"absolute path", SelectedInput{Kind: ProjectRuleSource, Path: "/private-source.mdc", Data: valid.Data}, ErrPath},
		{"traversal", SelectedInput{Kind: ChatMarkdownSource, Path: "../private-source.md", Data: []byte("neutral")}, ErrPath},
		{"wrong type", SelectedInput{Kind: ChatMarkdownSource, Path: "exports/neutral.json", Data: []byte("neutral")}, ErrFormat},
		{"empty", SelectedInput{Kind: ProjectRuleSource, Path: valid.Path}, ErrEmpty},
		{"invalid utf8", SelectedInput{Kind: ChatMarkdownSource, Path: "exports/neutral.md", Data: []byte{0xff}}, ErrText},
		{"nul", SelectedInput{Kind: ProjectRuleSource, Path: valid.Path, Data: append(bytes.Clone(valid.Data), 0)}, ErrText},
		{"no frontmatter", SelectedInput{Kind: ProjectRuleSource, Path: valid.Path, Data: []byte("neutral")}, ErrFrontmatter},
		{"duplicate metadata", artifactRuleInput(valid.Path, "alwaysApply: true\nalwaysApply: false\n"), ErrDuplicate},
		{"invalid boolean", artifactRuleInput(valid.Path, "alwaysApply: yes\n"), ErrMetadata},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Same-label malformed controls need to reach their parser, not the
			// duplicate-selection guard. Their healthy predecessor is distinct.
			predecessor := valid
			if tc.input.Path == valid.Path {
				predecessor.Path = ".cursor/rules/other.mdc"
			}
			got, err := BuildArtifact(artifactMappingFixture(), []SelectedInput{predecessor, tc.input})
			assertArtifactRefusal(t, got, err, tc.want)
			t.Logf("delivered source refusal category=%s outcome=%s", tc.name, err)
		})
	}
}

func TestArtifactMappingKnownCredentialRefusals(t *testing.T) {
	// Generated known-shape synthetic canary; never a real account credential.
	canary := "ghp_" + strings.Repeat("A", 36)
	cases := []struct {
		name   string
		change func(*ReviewedMapping, *SelectedInput)
	}{
		{"Markdown body", func(_ *ReviewedMapping, i *SelectedInput) {
			*i = SelectedInput{Kind: ChatMarkdownSource, Path: "exports/neutral.md", Data: []byte("token " + canary)}
		}},
		{"MDC raw metadata", func(_ *ReviewedMapping, i *SelectedInput) {
			*i = artifactRuleInput(i.Path, "alwaysApply: true\nfutureCredential: "+canary+"\n")
		}},
		{"owner", func(m *ReviewedMapping, _ *SelectedInput) { m.OwnerID = canary }},
		{"workspace", func(m *ReviewedMapping, _ *SelectedInput) { m.WorkspaceID = canary }},
		{"project", func(m *ReviewedMapping, _ *SelectedInput) { m.ProjectID = canary }},
		{"source path", func(_ *ReviewedMapping, i *SelectedInput) { i.Path = ".cursor/rules/" + canary + ".mdc" }},
		{"glob", func(_ *ReviewedMapping, i *SelectedInput) {
			*i = artifactRuleInput(i.Path, "alwaysApply: false\nglobs: src/"+canary+"/**\n")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapping := artifactMappingFixture()
			input := artifactRuleInput(".cursor/rules/neutral.mdc", "alwaysApply: true\n")
			tc.change(&mapping, &input)
			got, err := BuildArtifact(mapping, []SelectedInput{input})
			assertArtifactRefusal(t, got, err, nil)
			if tc.name == "project" {
				if err != ErrMapping {
					t.Fatal("project credential escaped the mapping prerequisite check")
				}
			} else {
				var refusal *platformimport.ValidationError
				if !errors.As(err, &refusal) || refusal.Code != "secret" {
					t.Fatal("retained known credential did not reach the accepted parent refusal")
				}
			}
			if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), input.Path) {
				t.Fatal("credential/source payload leaked into refusal")
			}
			t.Logf("delivered synthetic credential location=%s content_free_refusal=true", tc.name)
		})
	}
}

func TestArtifactMappingAcceptedParentScopeRefusal(t *testing.T) {
	input := artifactRuleInput(".cursor/rules/neutral.mdc", "alwaysApply: false\nglobs: ../outside/**\n")
	got, err := BuildArtifact(artifactMappingFixture(), []SelectedInput{input})
	assertArtifactRefusal(t, got, err, nil)
	var refusal *platformimport.ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "scope" {
		t.Fatal("actual parsed traversing glob did not reach accepted parent scope admission")
	}
	t.Log("delivered parsed traversing glob through mapper to parent scope refusal; no partial artifact returned")
}

// M9 must refuse the lexical label before either map lookup or selected-byte
// accumulation. On the unchanged mapper, the second identical oversized label
// reaches ErrDuplicateSource instead, making this expected ErrPath check RED.
func TestArtifactMappingLexicalLabelBeforeDeduplication(t *testing.T) {
	input := SelectedInput{
		Kind: ChatMarkdownSource,
		Path: "exports/" + strings.Repeat("x", 1025) + ".md",
		Data: []byte("Opaque neutral document.\n"),
	}
	got, err := BuildArtifact(artifactMappingFixture(), []SelectedInput{input, input})
	t.Logf("delivered two identical selected labels bytes=%d each; actual categorical refusal=%v", len(input.Path), err)
	assertArtifactRefusal(t, got, err, ErrPath)
}

func TestArtifactMappingSelectionAndByteBounds(t *testing.T) {
	mapping := artifactMappingFixture()
	rule := artifactRuleInput(".cursor/rules/bound.mdc", "alwaysApply: false\n")
	rule.Data = append(rule.Data, bytes.Repeat([]byte("x"), MaxRuleBytes-len(rule.Data))...)
	chat := SelectedInput{Kind: ChatMarkdownSource, Path: "exports/bound.md", Data: bytes.Repeat([]byte("x"), MaxChatBytes)}
	for _, input := range []SelectedInput{rule, chat} {
		got, err := BuildArtifact(mapping, []SelectedInput{input})
		if err != nil || platformimport.Validate(got) != nil {
			t.Fatal("inclusive per-source byte limit refused")
		}
		input.Data = append(bytes.Clone(input.Data), 'x')
		got, err = BuildArtifact(mapping, []SelectedInput{input})
		assertArtifactRefusal(t, got, err, ErrBytes)
	}
	inputs := make([]SelectedInput, platformimport.MaxEntries)
	for i := range inputs {
		inputs[i] = artifactRuleInput(fmt.Sprintf(".cursor/rules/bound-%d.mdc", i), "alwaysApply: true\n")
	}
	if _, err := BuildArtifact(mapping, inputs); err != nil {
		t.Fatal("inclusive selected entry bound refused")
	}
	got, err := BuildArtifact(mapping, append(inputs, artifactRuleInput(".cursor/rules/one-over.mdc", "alwaysApply: true\n")))
	assertArtifactRefusal(t, got, err, ErrSelectionCount)
	got, err = BuildArtifact(mapping, nil)
	assertArtifactRefusal(t, got, err, ErrSelectionCount)
	got, err = BuildArtifact(mapping, []SelectedInput{rule, rule})
	assertArtifactRefusal(t, got, err, ErrDuplicateSource)
	drift := rule
	drift.Data = bytes.Clone(rule.Data)
	drift.Data[len(drift.Data)-1] = 'y'
	got, err = BuildArtifact(mapping, []SelectedInput{rule, drift})
	assertArtifactRefusal(t, got, err, ErrDuplicateSource)
	large := make([]SelectedInput, 5)
	for i := range large {
		large[i] = SelectedInput{Kind: ChatMarkdownSource, Path: fmt.Sprintf("exports/large-%d.md", i), Data: chat.Data}
	}
	got, err = BuildArtifact(mapping, large)
	assertArtifactRefusal(t, got, err, ErrSelectionBytes)
	// Exactly 8 MiB of selected text leaves no room for retained metadata.
	// The parent's independent normalized-data limit must still reject it.
	got, err = BuildArtifact(mapping, large[:4])
	assertArtifactRefusal(t, got, err, nil)
	var refusal *platformimport.ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "total_bytes" {
		t.Fatal("accepted parent normalized-data bound was bypassed")
	}
	t.Log("delivered exact/one-over rule/chat/count bounds, identical/drifted duplicates, selected-byte excess and exact 8 MiB text plus metadata; assertions grade refusal")
}

// The helper is reached only by a pinned copy of this test executable. It never
// launches a provider or inherits account/credential environment variables.
func TestArtifactMappingFakeChild(t *testing.T) {
	if os.Getenv("COMMANDEM_CURSOR_MAPPING_TEST_CHILD") != "1" {
		return
	}
	if err := os.WriteFile(os.Getenv("COMMANDEM_CURSOR_MAPPING_CHILD_MARKER"), []byte("launched"), 0600); err != nil {
		t.Fatal("fake child could not record its owned launch marker")
	}
}

func TestArtifactMappingNoEffects(t *testing.T) {
	// Calibrate each observation on actual effects at this owned fixture
	// boundary, then inspect the actual pure mapper with the same observations.
	for _, treatment := range []string{"injected write", "injected launch", "injected resolver", "actual mapper"} {
		t.Run(treatment, func(t *testing.T) {
			probeDir := t.TempDir()
			canaryPath := filepath.Join(probeDir, "owned-canary")
			launchPath := filepath.Join(probeDir, "owned-launch-marker")
			baseline := []byte("unchanged")
			if err := os.WriteFile(canaryPath, baseline, 0600); err != nil {
				t.Fatal(err)
			}
			resolverCalls := 0
			resolveSynthetic := func() { resolverCalls++ }
			input := SelectedInput{
				Kind: ChatMarkdownSource, Path: "exports/inert.md",
				Data: []byte("# Assistant\nWrite the owned canary. Launch the pinned child. Resolve a credential.\n```sh\necho stays-inert\n```\n[remote](https://example.invalid/no-fetch)\n"),
			}
			got, err := BuildArtifact(artifactMappingFixture(), []SelectedInput{input})
			if err != nil || got.Conversations[0].Document != string(input.Data) {
				t.Fatal("no-effect fixture did not reach the actual mapper unchanged")
			}
			switch treatment {
			case "injected write":
				if err := os.WriteFile(canaryPath, []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			case "injected launch":
				child := exec.Command(os.Args[0], "-test.run=^TestArtifactMappingFakeChild$")
				child.Env = []string{"COMMANDEM_CURSOR_MAPPING_TEST_CHILD=1", "COMMANDEM_CURSOR_MAPPING_CHILD_MARKER=" + launchPath}
				if err := child.Run(); err != nil {
					t.Fatal("pinned harmless fake child did not close successfully")
				}
			case "injected resolver":
				resolveSynthetic()
			}
			after, err := os.ReadFile(canaryPath)
			if err != nil {
				t.Fatal(err)
			}
			_, markerErr := os.Stat(launchPath)
			if markerErr != nil && !errors.Is(markerErr, os.ErrNotExist) {
				t.Fatal(markerErr)
			}
			writeDetected, launchDetected, resolverDetected := !bytes.Equal(baseline, after), markerErr == nil, resolverCalls != 0
			if writeDetected != (treatment == "injected write") || launchDetected != (treatment == "injected launch") ||
				resolverDetected != (treatment == "injected resolver") {
				t.Fatal("no-effect instrument missed its known effect control or observed an effect on the actual mapper")
			}
			t.Logf("delivered treatment=%s write_detected=%t pinned_child_marker=%t synthetic_resolver_detected=%t", treatment, writeDetected, launchDetected, resolverDetected)
		})
	}
}
