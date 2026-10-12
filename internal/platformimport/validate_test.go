package platformimport

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func healthyArtifact() Artifact {
	return Artifact{
		Format: Format, SchemaVersion: SchemaVersion,
		Origin: Origin{Platform: "cursor", OwnerID: "selected-owner", WorkspaceID: "workspace-1"},
		Parser: Parser{ID: "fixture-parser", Version: "1"},
		Conversations: []Conversation{{
			ID: "chat-1", Kind: ArchiveKind,
			Source: SourceRef{Path: "exports/chat.md", SHA256: strings.Repeat("a", 64), Bytes: 100, OriginalID: "source-chat"},
			Title:  "Synthetic chat", Representation: "turns",
			Turns:    []Turn{{Role: "user", Text: "Do not execute: rm -rf nonexistent", Timestamp: "2026-10-11T00:00:00Z", SourceID: "turn-1"}},
			Fidelity: fields("role", "order", "text", "timestamps", "source_ids", "attachments", "tool_history"),
		}},
		Rules: []Rule{{ID: "rule-1", Source: SourceRef{Path: "rules/project.mdc", SHA256: strings.Repeat("b", 64), Bytes: 20},
			Content: "Use project conventions.", Scope: Scope{Kind: "project"}, SourceActivation: "always", Active: false,
			Fidelity: fields("text", "scope", "activation")}},
	}
}

func fields(names ...string) []FieldFidelity {
	result := make([]FieldFidelity, 0, len(names))
	for _, name := range names {
		field := FieldFidelity{Field: name, Grade: "preserved", Losses: []string{}}
		if name == "attachments" || name == "tool_history" {
			field.Grade = "missing"
			field.Losses = []string{"not_exported"}
		}
		result = append(result, field)
	}
	return result
}

func encoded(t *testing.T, artifact Artifact) []byte {
	t.Helper()
	data, err := json.Marshal(artifact)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func clone(t *testing.T, artifact Artifact) Artifact {
	t.Helper()
	var result Artifact
	if err := json.Unmarshal(encoded(t, artifact), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func expectRefusal(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("unsafe artifact admitted; want %s refusal", code)
	}
	var refusal *ValidationError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is not content-free ValidationError: %T", err)
	}
	if refusal.Code != code {
		t.Fatalf("refusal code %s, want %s at %s", refusal.Code, code, refusal.Field)
	}
	if !strings.HasPrefix(refusal.Field, "/") {
		t.Fatalf("no schema pointer: %q", refusal.Field)
	}
}

// This exact control is run before enforcement. A permissive scaffold must go
// red here; tests that only prove a healthy fixture decodes cannot replace it.
func TestPortableContractUnsafeControl(t *testing.T) {
	artifact := healthyArtifact()
	artifact.Conversations[0].Kind = "claude_native_session"
	expectRefusal(t, Validate(artifact), "archive_kind")
	t.Log("delivery: native-session kind reached Validate and was refused")
}

func TestPortableContractHealthy(t *testing.T) {
	artifact := healthyArtifact()
	got, err := Decode(encoded(t, artifact))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(got); err != nil {
		t.Fatal(err)
	}
	if string(encoded(t, got)) != string(encoded(t, artifact)) {
		t.Fatal("admission changed content or order")
	}
	t.Log("delivery: exact source/owner/text/order reached Decode and Validate unchanged")
}

func TestPortableContractSemanticRefusals(t *testing.T) {
	tests := []struct {
		name, code string
		mutate     func(*Artifact)
	}{
		{"future_version", "schema_version", func(a *Artifact) { a.SchemaVersion++ }},
		{"foreign_format", "format", func(a *Artifact) { a.Format = "native" }},
		{"missing_owner", "identity", func(a *Artifact) { a.Origin.OwnerID = "" }},
		{"email_owner", "identity", func(a *Artifact) { a.Origin.OwnerID = "owner@example.invalid" }},
		{"missing_parser", "identity", func(a *Artifact) { a.Parser.ID = "" }},
		{"absolute_source", "source_path", func(a *Artifact) { a.Conversations[0].Source.Path = "/selected/chat.md" }},
		{"traversal_source", "source_path", func(a *Artifact) { a.Conversations[0].Source.Path = "exports/../chat.md" }},
		{"backslash_source", "source_path", func(a *Artifact) { a.Conversations[0].Source.Path = "exports\\chat.md" }},
		{"bad_hash", "source_hash", func(a *Artifact) { a.Conversations[0].Source.SHA256 = "no-hash" }},
		{"negative_bytes", "source_bytes", func(a *Artifact) { a.Conversations[0].Source.Bytes = -1 }},
		{"duplicate_id", "duplicate_id", func(a *Artifact) { a.Rules[0].ID = a.Conversations[0].ID }},
		{"conflicting_source", "source_conflict", func(a *Artifact) { a.Rules[0].Source.Path = a.Conversations[0].Source.Path }},
		{"unknown_role", "role", func(a *Artifact) { a.Conversations[0].Turns[0].Role = "executor" }},
		{"bad_timestamp", "timestamp", func(a *Artifact) { a.Conversations[0].Turns[0].Timestamp = "yesterday" }},
		{"missing_timestamp_claim", "fidelity_inconsistent", func(a *Artifact) { a.Conversations[0].Turns[0].Timestamp = "" }},
		{"missing_source_id_claim", "fidelity_inconsistent", func(a *Artifact) { a.Conversations[0].Source.OriginalID = "" }},
		{"tool_execution_claim", "tool_fidelity", func(a *Artifact) {
			a.Conversations[0].Fidelity[6] = FieldFidelity{Field: "tool_history", Grade: "preserved", Losses: []string{}}
		}},
		{"active_rule", "rule_active", func(a *Artifact) { a.Rules[0].Active = true }},
		{"nested_missing_path", "scope", func(a *Artifact) { a.Rules[0].Scope.Kind = "nested" }},
		{"glob_missing_pattern", "scope", func(a *Artifact) { a.Rules[0].Scope.Kind = "glob" }},
		{"scope_traversal", "scope", func(a *Artifact) { a.Rules[0].Scope = Scope{Kind: "nested", Path: "../parent"} }},
		{"global_with_glob", "scope", func(a *Artifact) { a.Rules[0].Scope = Scope{Kind: "global", Globs: []string{"*.go"}} }},
		{"unsupported_activation_without_loss", "fidelity_inconsistent", func(a *Artifact) { a.Rules[0].SourceActivation = "unsupported" }},
		{"missing_fidelity", "fidelity", func(a *Artifact) { a.Conversations[0].Fidelity = a.Conversations[0].Fidelity[:6] }},
		{"duplicate_fidelity", "fidelity", func(a *Artifact) { a.Conversations[0].Fidelity[1].Field = "role" }},
		{"foreign_fidelity", "fidelity", func(a *Artifact) { a.Conversations[0].Fidelity[1].Field = "native_resume" }},
		{"loss_free_degradation", "fidelity", func(a *Artifact) { a.Conversations[0].Fidelity[1].Grade = "partial" }},
		{"unknown_loss", "fidelity", func(a *Artifact) { a.Conversations[0].Fidelity[6].Losses = []string{"everything-safe"} }},
		{"document_and_turns", "representation", func(a *Artifact) { a.Conversations[0].Document = "opaque" }},
		{"empty_turns", "representation", func(a *Artifact) { a.Conversations[0].Turns = nil }},
		{"bad_attachment", "attachment_reference", func(a *Artifact) {
			a.Conversations[0].Turns[0].Attachments = []AttachmentRef{{Label: "image", Reference: "../image.png"}}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a := clone(t, healthyArtifact())
			test.mutate(&a)
			expectRefusal(t, Validate(a), test.code)
			_, err := Decode(encoded(t, a))
			expectRefusal(t, err, test.code)
			t.Log("delivery: mutated artifact reached both admission paths")
		})
	}
}

func TestPortableContractJSONRefusals(t *testing.T) {
	good := string(encoded(t, healthyArtifact()))
	tests := []struct{ name, data, code string }{
		{"duplicate", strings.Replace(good, `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1), "duplicate_field"},
		{"escaped_duplicate", strings.Replace(good, `"schema_version":1`, `"schema_version":1,"schema_\u0076ersion":1`, 1), "duplicate_field"},
		{"case_shifted", strings.Replace(good, `"schema_version":1`, `"Schema_version":1`, 1), "unknown_field"},
		{"native_resume", strings.Replace(good, `"schema_version":1`, `"schema_version":1,"native_resume":true`, 1), "unknown_field"},
		{"credentials", strings.Replace(good, `"schema_version":1`, `"schema_version":1,"credentials":{"value":"synthetic"}`, 1), "unknown_field"},
		{"missing_active", strings.Replace(good, `,"active":false`, ``, 1), "missing_field"},
		{"null_active", strings.Replace(good, `"active":false`, `"active":null`, 1), "null_field"},
		{"missing_losses", strings.Replace(good, `,"losses":[]`, ``, 1), "missing_field"},
		{"null_rules", strings.Replace(good, `"rules":[`, `"rules":null,"removed":[`, 1), "unknown_field"},
		{"trailing", good + ` {}`, "json"},
		{"float_version", strings.Replace(good, `"schema_version":1`, `"schema_version":1.0`, 1), "json"},
		{"lone_surrogate", strings.Replace(good, `Synthetic chat`, `\ud800`, 1), "unicode"},
		{"invalid_utf8", strings.Replace(good, `Synthetic chat`, string([]byte{0xff}), 1), "unicode"},
		{"malformed", `{"format":`, "json"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Decode([]byte(test.data))
			expectRefusal(t, err, test.code)
			t.Log("delivery: exact raw JSON mutant reached Decode")
		})
	}
}

func TestPortableContractBounds(t *testing.T) {
	base := healthyArtifact()
	tests := []struct {
		name, code string
		prepare    func(*Artifact, bool)
	}{
		{"chat_source", "source_bytes", func(a *Artifact, over bool) {
			a.Conversations[0].Source.Bytes = MaxChatBytes
			if over {
				a.Conversations[0].Source.Bytes++
			}
		}},
		{"rule_source", "source_bytes", func(a *Artifact, over bool) {
			a.Rules[0].Source.Bytes = MaxRuleBytes
			if over {
				a.Rules[0].Source.Bytes++
			}
		}},
		{"chat_content", "entry_bytes", func(a *Artifact, over bool) {
			n := MaxChatBytes
			if over {
				n++
			}
			a.Conversations[0].Turns[0].Text = strings.Repeat("x", n)
			a.Conversations[0].Title = ""
			a.Conversations[0].Turns[0].Timestamp = ""
			a.Conversations[0].Turns[0].SourceID = ""
			a.Conversations[0].Fidelity[3] = FieldFidelity{Field: "timestamps", Grade: "missing", Losses: []string{"not_exported"}}
			a.Conversations[0].Fidelity[4] = FieldFidelity{Field: "source_ids", Grade: "partial", Losses: []string{"not_exported"}}
		}},
		{"rule_content", "entry_bytes", func(a *Artifact, over bool) {
			n := MaxRuleBytes
			if over {
				n++
			}
			a.Rules[0].Content = strings.Repeat("x", n)
		}},
		{"turns", "turn_count", func(a *Artifact, over bool) {
			n := MaxTurns
			if over {
				n++
			}
			a.Conversations[0].Turns = make([]Turn, n)
			for i := range a.Conversations[0].Turns {
				a.Conversations[0].Turns[i] = Turn{Role: "user", Text: "x", Timestamp: "2026-10-11T00:00:00Z", SourceID: "turn"}
			}
		}},
		{"entries", "entry_count", func(a *Artifact, over bool) {
			n := MaxEntries
			if over {
				n++
			}
			a.Rules = []Rule{}
			a.Conversations = make([]Conversation, n)
			for i := range a.Conversations {
				a.Conversations[i] = clone(t, base).Conversations[0]
				a.Conversations[i].ID = "chat-" + strconv.Itoa(i)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a := clone(t, base)
			test.prepare(&a, false)
			if err := Validate(a); err != nil {
				t.Fatalf("at bound: %v", err)
			}
			b := clone(t, base)
			test.prepare(&b, true)
			expectRefusal(t, Validate(b), test.code)
		})
	}
	if _, err := Decode(make([]byte, MaxTotalBytes+1)); err == nil {
		t.Fatal("oversized JSON admitted")
	} else {
		expectRefusal(t, err, "total_bytes")
	}
	deep := strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth)
	if err := checkJSON([]byte(deep)); err != nil {
		t.Fatalf("at depth: %v", err)
	}
	expectRefusal(t, checkJSON([]byte("["+deep+"]")), "depth")
}

func TestPortableContractOpaqueDocumentAndScopes(t *testing.T) {
	a := healthyArtifact()
	c := &a.Conversations[0]
	c.Representation = "document"
	c.Document = "# Opaque export\n\nPreserved text, roles unknown."
	c.Turns = nil
	for i := range c.Fidelity {
		if c.Fidelity[i].Field != "text" {
			c.Fidelity[i].Grade = "unknown"
			c.Fidelity[i].Losses = []string{"unverified"}
		}
	}
	if err := Validate(a); err != nil {
		t.Fatal(err)
	}
	c.Fidelity[0].Grade = "preserved"
	c.Fidelity[0].Losses = []string{}
	expectRefusal(t, Validate(a), "fidelity_inconsistent")
	for _, scope := range []Scope{{Kind: "global"}, {Kind: "project"}, {Kind: "nested", Path: "packages/child"}, {Kind: "glob", Globs: []string{"src/**/*.go", "*.md"}}, {Kind: "manual"}, {Kind: "unknown"}} {
		a := healthyArtifact()
		a.Rules[0].Scope = scope
		if scope.Kind == "unknown" {
			a.Rules[0].Fidelity[1] = FieldFidelity{Field: "scope", Grade: "unknown", Losses: []string{"unsupported"}}
		}
		if err := Validate(a); err != nil {
			t.Fatalf("scope %s: %v", scope.Kind, err)
		}
		if a.Rules[0].Active {
			t.Fatal("validator activated rule")
		}
	}
}

func TestPortableContractSecretRefusalHasNoContent(t *testing.T) {
	a := healthyArtifact()
	canary := "sk-ant-" + strings.Repeat("q", 32)
	a.Conversations[0].Turns[0].Text = "synthetic credential " + canary
	err := Validate(a)
	expectRefusal(t, err, "secret")
	if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), "synthetic credential") || strings.Contains(err.Error(), a.Conversations[0].Title) {
		t.Fatal("error exposed content")
	}
	t.Log("delivery: synthetic token reached real detector; only content-free refusal returned")
}

func TestPortableContractSharedPhysicalExport(t *testing.T) {
	a := healthyArtifact()
	a.Rules = []Rule{}
	c := a.Conversations[0]
	c.Source.Bytes = MaxChatBytes
	a.Conversations = make([]Conversation, 5)
	for i := range a.Conversations {
		a.Conversations[i] = clone(t, Artifact{Format: Format, SchemaVersion: SchemaVersion, Origin: a.Origin, Parser: a.Parser, Conversations: []Conversation{c}, Rules: []Rule{}}).Conversations[0]
		a.Conversations[i].ID = "conversation-" + strconv.Itoa(i)
		a.Conversations[i].Source.OriginalID = "source-session-" + strconv.Itoa(i)
	}
	if err := Validate(a); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(encoded(t, a)); err != nil {
		t.Fatal(err)
	}
	t.Log("delivery: five original session IDs share one exact 2MiB source descriptor; counted once")
	a.Conversations[4].Source.Bytes--
	expectRefusal(t, Validate(a), "source_conflict")
}

func TestPortableContractTotalBounds(t *testing.T) {
	a := healthyArtifact()
	a.Rules = []Rule{}
	c := a.Conversations[0]
	c.Source.Bytes = MaxChatBytes
	a.Conversations = make([]Conversation, 4)
	for i := range a.Conversations {
		a.Conversations[i] = clone(t, Artifact{Format: Format, SchemaVersion: SchemaVersion, Origin: a.Origin, Parser: a.Parser, Conversations: []Conversation{c}, Rules: []Rule{}}).Conversations[0]
		a.Conversations[i].ID = "chat-" + strconv.Itoa(i)
		a.Conversations[i].Source.Path = "export/chat-" + strconv.Itoa(i) + ".md"
	}
	if err := Validate(a); err != nil {
		t.Fatalf("8MiB distinct source total: %v", err)
	}
	b := clone(t, a)
	fifth := b.Conversations[0]
	fifth.ID = "fifth"
	fifth.Source.Path = "export/fifth.md"
	fifth.Source.Bytes = 1
	b.Conversations = append(b.Conversations, fifth)
	expectRefusal(t, Validate(b), "total_bytes")
	for i := range a.Conversations {
		c := &a.Conversations[i]
		c.Representation = "document"
		c.Turns = nil
		c.Title = ""
		c.Document = ""
		for j := range c.Fidelity {
			if c.Fidelity[j].Field != "text" {
				c.Fidelity[j].Grade = "unknown"
				c.Fidelity[j].Losses = []string{"unverified"}
			}
		}
		if i < 3 {
			c.Document = strings.Repeat("x", MaxChatBytes)
		}
	}
	remaining, ok := stringBudget(reflect.ValueOf(a), MaxTotalBytes)
	if !ok || remaining < 1 {
		t.Fatal("invalid fixture budget")
	}
	a.Conversations[3].Document = strings.Repeat("x", remaining)
	if err := Validate(a); err != nil {
		t.Fatalf("exact normalized string total: %v", err)
	}
	a.Conversations[3].Document += "x"
	expectRefusal(t, Validate(a), "total_bytes")
	data := encoded(t, healthyArtifact())
	data = append(data, []byte(strings.Repeat(" ", MaxTotalBytes-len(data)))...)
	if _, err := Decode(data); err != nil {
		t.Fatalf("exact encoded 8MiB: %v", err)
	}
	_, err := Decode(append(data, ' '))
	expectRefusal(t, err, "total_bytes")
	t.Log("delivery: exact/one-over source, normalized-string and encoded-JSON totals discriminated")
}

func TestPortableContractMetadataBoundsAndSecrets(t *testing.T) {
	a := healthyArtifact()
	a.Conversations = []Conversation{}
	a.Rules = make([]Rule, 9)
	for i := range a.Rules {
		a.Rules[i] = healthyArtifact().Rules[0]
		a.Rules[i].ID = "rule-" + strconv.Itoa(i)
		a.Rules[i].Scope = Scope{Kind: "glob", Globs: make([]string, MaxEntries)}
		for j := range a.Rules[i].Scope.Globs {
			a.Rules[i].Scope.Globs[j] = strings.Repeat("x", 4096)
		}
	}
	expectRefusal(t, Validate(a), "total_bytes")
	canary := "sk-ant-" + strings.Repeat("q", 32)
	for _, mutate := range []func(*Artifact){
		func(a *Artifact) { a.Origin.Platform = canary },
		func(a *Artifact) { a.Origin.OwnerID = canary },
		func(a *Artifact) { a.Origin.WorkspaceID = canary },
		func(a *Artifact) { a.Parser.ID = canary },
		func(a *Artifact) { a.Parser.Version = canary },
		func(a *Artifact) { a.Conversations[0].ID = canary },
		func(a *Artifact) { a.Rules[0].ID = canary },
		func(a *Artifact) { a.Conversations[0].Source.OriginalID = canary },
		func(a *Artifact) { a.Rules[0].Source.OriginalID = canary },
		func(a *Artifact) { a.Conversations[0].Turns[0].SourceID = canary },
		func(a *Artifact) { a.Rules[0].Scope = Scope{Kind: "nested", Path: canary} },
		func(a *Artifact) { a.Rules[0].Scope = Scope{Kind: "glob", Globs: []string{canary}} },
		func(a *Artifact) { a.Conversations[0].Source.Path = canary },
	} {
		a := healthyArtifact()
		mutate(&a)
		err := Validate(a)
		expectRefusal(t, err, "secret")
		if strings.Contains(err.Error(), canary) {
			t.Fatal("metadata value leaked in refusal")
		}
	}
	t.Log("delivery: scope metadata cannot bypass total cap or token detection")
}

func TestPortableContractOwnerSecretControl(t *testing.T) {
	a := healthyArtifact()
	a.Origin.OwnerID = "sk-ant-" + strings.Repeat("q", 32)
	expectRefusal(t, Validate(a), "secret")
	t.Log("delivery: a syntactically valid identity token was refused as a known secret")
}

func TestPortableContractOpaqueMissingIdentityControl(t *testing.T) {
	a := healthyArtifact()
	c := &a.Conversations[0]
	c.Representation = "document"
	c.Document = "Opaque source text"
	c.Turns = nil
	for i := range c.Fidelity {
		if c.Fidelity[i].Field != "text" {
			c.Fidelity[i].Grade = "unknown"
			c.Fidelity[i].Losses = []string{"unverified"}
		}
	}
	c.Fidelity[4] = FieldFidelity{Field: "source_ids", Grade: "missing", Losses: []string{"not_exported"}}
	expectRefusal(t, Validate(a), "fidelity_inconsistent")
	t.Log("delivery: retained original ID cannot be declared entirely missing in opaque document")
}

func TestPortableContractExactUnicodeAndOrder(t *testing.T) {
	a := healthyArtifact()
	a.Conversations[0].Turns[0].Timestamp = "2026-10-11T00:00:00+01:00"
	a.Conversations[0].Turns = append(a.Conversations[0].Turns, Turn{Role: "assistant", Text: "Second turn", Timestamp: "2026-10-10T00:00:00Z", SourceID: "turn-2"})
	data := strings.Replace(string(encoded(t, a)), "Synthetic chat", `\ud83d\ude00`, 1)
	got, err := Decode([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.Conversations[0].Title != "😀" || got.Conversations[0].Turns[0].Role != "user" || got.Conversations[0].Turns[1].Text != "Second turn" || got.Conversations[0].Turns[0].Timestamp != "2026-10-11T00:00:00+01:00" {
		t.Fatal("unicode/order modified")
	}
	_, err = Decode([]byte(strings.Replace(data, `\ud83d\ude00`, `\udc00`, 1)))
	expectRefusal(t, err, "unicode")
	_, err = Decode([]byte(strings.Replace(data, `\ud83d\ude00`, `\ud83d\u0041`, 1)))
	expectRefusal(t, err, "unicode")
	_, err = Decode([]byte(strings.Replace(data, `\ud83d\ude00`, `\ud83d`, 1)))
	expectRefusal(t, err, "unicode")
	t.Log("delivery: valid pair and source array order retained; malformed escaped Unicode refused")
}

func TestPortableContractStrictTimestampControl(t *testing.T) {
	for _, test := range []struct{ name, value string }{
		{"offset_hour_24", "2026-10-11T00:00:00+24:00"},
		{"offset_minute_60", "2026-10-11T00:00:00+00:60"},
		{"single_digit_hour", "2026-10-11T1:00:00Z"},
		{"comma_fraction", "2026-10-11T00:00:00,123Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := healthyArtifact()
			a.Conversations[0].Turns[0].Timestamp = test.value
			expectRefusal(t, Validate(a), "timestamp")
			_, err := Decode(encoded(t, a))
			expectRefusal(t, err, "timestamp")
			t.Log("delivery: malformed timestamp reached lexical and calendar admission")
		})
	}
}
