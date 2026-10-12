package platformimport

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func previewFixture() PreviewInput {
	a := healthyArtifact()
	sources := []SourceSnapshot{
		{Path: a.Conversations[0].Source.Path, Data: []byte("Synthetic selected chat export.\n")},
		{Path: a.Rules[0].Source.Path, Data: []byte("Synthetic selected rule export.\n")},
	}
	a.Conversations[0].Source.SHA256, a.Conversations[0].Source.Bytes = previewHash(sources[0].Data), int64(len(sources[0].Data))
	a.Rules[0].Source.SHA256, a.Rules[0].Source.Bytes = previewHash(sources[1].Data), int64(len(sources[1].Data))
	return PreviewInput{Artifact: a, Selection: Selection{Origin: a.Origin,
		Mappings: []ProjectMapping{{ItemID: a.Conversations[0].ID, ProjectID: "selected-project"}, {ItemID: a.Rules[0].ID, ProjectID: "selected-project"}}},
		Sources: sources, Destinations: DestinationSnapshot{Revision: "synthetic-revision-1", Entries: []DestinationState{{ItemID: a.Conversations[0].ID}, {ItemID: a.Rules[0].ID}}}}
}

func clonePreviewInput(t *testing.T, input PreviewInput) PreviewInput {
	t.Helper()
	result := input
	result.Artifact = clone(t, input.Artifact)
	result.Selection.Mappings = append([]ProjectMapping(nil), input.Selection.Mappings...)
	result.Sources = append([]SourceSnapshot(nil), input.Sources...)
	for i := range result.Sources {
		result.Sources[i].Data = append([]byte(nil), result.Sources[i].Data...)
	}
	result.Destinations.Entries = append([]DestinationState(nil), input.Destinations.Entries...)
	return result
}

func mustPreview(t *testing.T, input PreviewInput) Preview {
	t.Helper()
	p, err := BuildPreview(input)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ownPreviewDestinations(input *PreviewInput, p Preview) {
	for i, item := range p.Items() {
		input.Destinations.Entries[i].Present = true
		input.Destinations.Entries[i].Owner = ArchiveOwner
		input.Destinations.Entries[i].ArchiveID = item.ArchiveID
		input.Destinations.Entries[i].ContentSHA256 = item.ContentSHA256
	}
}

// This omission control must actually fail with only the source-hash guard
// removed. Matching declarations without delivered byte verification is unsafe.
func TestPortablePreviewHashControl(t *testing.T) {
	input := previewFixture()
	input.Sources[0].Data[0] = 'X'
	_, err := BuildPreview(input)
	expectRefusal(t, err, "snapshot_hash")
	t.Log("delivery: equal-length changed source bytes reached BuildPreview; supplied SHA-256 mismatch refused")
}

// These controls were written after independent review and before enforcement.
// The current missing-limit source refuses as surplus, after unbounded label
// hashing. Its wrong-code assertions must go red; this is not unsafe admission.
func TestPortablePreviewLabelBoundsControl(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*PreviewInput)
	}{
		{"source_path", func(v *PreviewInput) { v.Sources[0].Path = strings.Repeat("x", 4097) }},
		{"mapping_item_id", func(v *PreviewInput) { v.Selection.Mappings[0].ItemID = strings.Repeat("x", 257) }},
		{"destination_item_id", func(v *PreviewInput) { v.Destinations.Entries[0].ItemID = strings.Repeat("x", 257) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := previewFixture()
			test.mutate(&input)
			_, err := BuildPreview(input)
			expectRefusal(t, err, "preview_label_bytes")
			if test.name == "mapping_item_id" {
				_, err := ProposedTargets(input.Artifact, input.Selection)
				expectRefusal(t, err, "preview_label_bytes")
			}
			t.Log("delivery: oversized auxiliary label reached actual preview and was refused by the bound before map lookup")
		})
	}
}

func TestPortablePreviewExactLabelBounds(t *testing.T) {
	input := previewFixture()
	id, sourcePath := strings.Repeat("c", 256), strings.Repeat("p", 4096)
	input.Artifact.Conversations[0].ID = id
	input.Artifact.Conversations[0].Source.Path = sourcePath
	input.Selection.Mappings[0].ItemID = id
	input.Destinations.Entries[0].ItemID = id
	input.Sources[0].Path = sourcePath
	p := mustPreview(t, input)
	if targets, err := ProposedTargets(input.Artifact, input.Selection); err != nil || targets[0].Destination != p.Items()[0].Destination {
		t.Fatalf("exact auxiliary label bounds not admitted consistently: %v", err)
	}
	input.Sources[0].Path = strings.Repeat("x", MaxTotalBytes+1)
	_, err := BuildPreview(input)
	expectRefusal(t, err, "preview_label_bytes")
	t.Log("delivery: exact 4096-byte source path/256-byte mapping and state IDs admitted; 8MiB+1 unknown label refused by the same early guard")
}

// Matching content and ID are deliberately insufficient without import owner.
// Removing only that ownership predicate must make this assertion fail.
func TestPortablePreviewOwnershipControl(t *testing.T) {
	input := previewFixture()
	p := mustPreview(t, input)
	ownPreviewDestinations(&input, p)
	input.Destinations.Entries[0].Owner = "foreign-owner"
	foreign := mustPreview(t, input)
	if foreign.Summary().Conflicts != 1 || foreign.Items()[0].Conflict != "foreign_destination" {
		t.Fatal("foreign same-content destination admitted as owned")
	}
	_, err := AdmitPlan(foreign, foreign.Digest(), input)
	expectRefusal(t, err, "preview_conflicts")
	t.Log("delivery: foreign owner with matching content and ID reached preview and plan; conflict refused")
}

// Removing only the rebuilt digest comparison must make this assertion fail.
func TestPortablePreviewRecheckControl(t *testing.T) {
	input := previewFixture()
	p := mustPreview(t, input)
	plan, err := AdmitPlan(p, p.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	input.Selection.Mappings[0].ProjectID = "another-selected-project"
	expectRefusal(t, plan.Recheck(input), "preview_changed")
	t.Log("delivery: a changed explicit project mapping reached the actual retained plan recheck and was refused")
}

func TestPortablePreviewHealthyAndPrivatePayload(t *testing.T) {
	input := previewFixture()
	p := mustPreview(t, input)
	if p.Summary().Creates != 2 || p.Summary().Conflicts != 0 || p.Summary().SourceBytes != int64(len(input.Sources[0].Data)+len(input.Sources[1].Data)) {
		t.Fatal("healthy selected-byte preview has wrong counts")
	}
	if !hash.MatchString(p.Digest()) || p.Digest() != mustPreview(t, clonePreviewInput(t, input)).Digest() {
		t.Fatal("identical input did not produce a stable SHA-256 preview digest")
	}
	plan, err := AdmitPlan(p, p.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Recheck(clonePreviewInput(t, input)); err != nil {
		t.Fatal(err)
	}
	for i, entry := range plan.Entries() {
		if entry.Disposition != "create" || entry.ContentSHA256 != previewHash(entry.Bytes) {
			t.Fatal("private payload does not match its planned content hash")
		}
		var record archiveRecord
		if err := json.Unmarshal(entry.Bytes, &record); err != nil {
			t.Fatal(err)
		}
		if record.Owner != ArchiveOwner || record.Origin != input.Artifact.Origin || record.Parser != input.Artifact.Parser || record.ID != entry.ArchiveID {
			t.Fatal("private archive provenance or generated identity changed")
		}
		if i == 0 {
			c := input.Artifact.Conversations[0]
			c.ID = entry.ArchiveID
			if record.Conversation == nil || !reflect.DeepEqual(*record.Conversation, c) || record.Rule != nil {
				t.Fatal("conversation text, order, source, fidelity or timestamps changed")
			}
		} else {
			r := input.Artifact.Rules[0]
			r.ID = entry.ArchiveID
			if record.Rule == nil || !reflect.DeepEqual(*record.Rule, r) || record.Rule.Active || record.Conversation != nil {
				t.Fatal("inactive rule content, scope, provenance or fidelity changed")
			}
		}
	}
	t.Log("delivery: actual supplied source hashes/lengths, exact Origin/mappings/states and inert normalized payloads reached preview, admission and recheck")
}

func TestPortablePreviewRefusals(t *testing.T) {
	tests := []struct {
		name, code string
		mutate     func(*PreviewInput)
	}{
		{"origin", "selection_origin", func(v *PreviewInput) { v.Selection.Origin.OwnerID = "other-owner" }},
		{"source_missing", "snapshot_missing", func(v *PreviewInput) { v.Sources = v.Sources[:1] }},
		{"source_repeated", "snapshot_ambiguous", func(v *PreviewInput) { v.Sources = append(v.Sources, v.Sources[0]) }},
		{"source_surplus", "snapshot_surplus", func(v *PreviewInput) {
			v.Sources = append(v.Sources, SourceSnapshot{Path: "unused.md", Data: []byte("x")})
		}},
		{"source_length", "snapshot_bytes", func(v *PreviewInput) { v.Sources[0].Data = append(v.Sources[0].Data, 'x') }},
		{"mapping_missing", "mapping_missing", func(v *PreviewInput) { v.Selection.Mappings = v.Selection.Mappings[:1] }},
		{"mapping_repeated", "mapping_ambiguous", func(v *PreviewInput) { v.Selection.Mappings = append(v.Selection.Mappings, v.Selection.Mappings[0]) }},
		{"mapping_surplus", "mapping_surplus", func(v *PreviewInput) {
			v.Selection.Mappings = append(v.Selection.Mappings, ProjectMapping{ItemID: "unused", ProjectID: "project"})
		}},
		{"mapping_empty", "identity", func(v *PreviewInput) { v.Selection.Mappings[0].ProjectID = "" }},
		{"mapping_path", "identity", func(v *PreviewInput) { v.Selection.Mappings[0].ProjectID = "../outside" }},
		{"revision_missing", "identity", func(v *PreviewInput) { v.Destinations.Revision = "" }},
		{"destination_missing", "destination_missing", func(v *PreviewInput) { v.Destinations.Entries = v.Destinations.Entries[:1] }},
		{"destination_repeated", "destination_ambiguous", func(v *PreviewInput) {
			v.Destinations.Entries = append(v.Destinations.Entries, v.Destinations.Entries[0])
		}},
		{"destination_surplus", "destination_surplus", func(v *PreviewInput) {
			v.Destinations.Entries = append(v.Destinations.Entries, DestinationState{ItemID: "unused"})
		}},
		{"absent_ownership", "destination_state", func(v *PreviewInput) { v.Destinations.Entries[0].Owner = ArchiveOwner }},
		{"absent_hash", "destination_state", func(v *PreviewInput) { v.Destinations.Entries[0].ContentSHA256 = strings.Repeat("a", 64) }},
		{"present_bad_hash", "destination_state", func(v *PreviewInput) { v.Destinations.Entries[0].Present = true }},
		{"present_bad_id", "destination_state", func(v *PreviewInput) {
			v.Destinations.Entries[0] = DestinationState{ItemID: "chat-1", Present: true, ContentSHA256: strings.Repeat("a", 64), ArchiveID: "wrong"}
		}},
		{"owned_missing_id", "destination_state", func(v *PreviewInput) {
			v.Destinations.Entries[0] = DestinationState{ItemID: "chat-1", Present: true, ContentSHA256: strings.Repeat("a", 64), Owner: ArchiveOwner}
		}},
		{"snapshot_count", "preview_count", func(v *PreviewInput) { v.Sources = make([]SourceSnapshot, MaxEntries+1) }},
		{"mapping_count", "preview_count", func(v *PreviewInput) { v.Selection.Mappings = make([]ProjectMapping, MaxEntries+1) }},
		{"destination_count", "preview_count", func(v *PreviewInput) { v.Destinations.Entries = make([]DestinationState, MaxEntries+1) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := previewFixture()
			test.mutate(&input)
			_, err := BuildPreview(input)
			expectRefusal(t, err, test.code)
			t.Log("delivery: actual mutated supplied preview input refused")
		})
	}
}

func TestPortablePreviewDrift(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*PreviewInput)
	}{
		{"artifact_text", func(v *PreviewInput) { v.Artifact.Conversations[0].Turns[0].Text += " changed" }},
		{"artifact_title", func(v *PreviewInput) { v.Artifact.Conversations[0].Title += " changed" }},
		{"artifact_parser", func(v *PreviewInput) { v.Artifact.Parser.Version = "2" }},
		{"artifact_fidelity", func(v *PreviewInput) {
			v.Artifact.Conversations[0].Fidelity[0] = FieldFidelity{Field: "role", Grade: "partial", Losses: []string{"truncated"}}
		}},
		{"artifact_scope", func(v *PreviewInput) { v.Artifact.Rules[0].Scope = Scope{Kind: "nested", Path: "child"} }},
		{"source_data", func(v *PreviewInput) { v.Sources[0].Data[0] = 'X' }},
		{"rehash_changed_source", func(v *PreviewInput) {
			v.Sources[0].Data[0] = 'X'
			v.Artifact.Conversations[0].Source.SHA256 = previewHash(v.Sources[0].Data)
		}},
		{"source_length_and_descriptor", func(v *PreviewInput) {
			v.Sources[0].Data = append(v.Sources[0].Data, 'x')
			v.Artifact.Conversations[0].Source.SHA256 = previewHash(v.Sources[0].Data)
			v.Artifact.Conversations[0].Source.Bytes++
		}},
		{"origin_and_expected", func(v *PreviewInput) {
			v.Artifact.Origin.WorkspaceID = "other-workspace"
			v.Selection.Origin = v.Artifact.Origin
		}},
		{"mapping", func(v *PreviewInput) { v.Selection.Mappings[0].ProjectID = "other-project" }},
		{"selected_item_id", func(v *PreviewInput) {
			v.Artifact.Conversations[0].ID = "another-item"
			v.Selection.Mappings[0].ItemID = "another-item"
			v.Destinations.Entries[0].ItemID = "another-item"
		}},
		{"destination_revision", func(v *PreviewInput) { v.Destinations.Revision = "synthetic-revision-2" }},
		{"destination_state", func(v *PreviewInput) {
			v.Destinations.Entries[0] = DestinationState{ItemID: "chat-1", Present: true, Owner: "foreign", ContentSHA256: strings.Repeat("a", 64)}
		}},
	}
	input := previewFixture()
	p := mustPreview(t, input)
	plan, err := AdmitPlan(p, p.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed := clonePreviewInput(t, input)
			test.mutate(&changed)
			_, err := AdmitPlan(p, p.Digest(), changed)
			expectRefusal(t, err, "preview_changed")
			expectRefusal(t, plan.Recheck(changed), "preview_changed")
			t.Log("delivery: changed fresh input reached both reviewed admission and retained plan recheck")
		})
	}
	_, err = AdmitPlan(p, strings.Repeat("0", 64), input)
	expectRefusal(t, err, "review_digest")
	_, err = AdmitPlan(p, "", input)
	expectRefusal(t, err, "review_digest")
	_, err = AdmitPlan(Preview{}, p.Digest(), input)
	expectRefusal(t, err, "preview")
	expectRefusal(t, Plan{}.Recheck(input), "plan")
}

func TestPortablePreviewOrderAndDestinationNamespace(t *testing.T) {
	input := previewFixture()
	p := mustPreview(t, input)
	permuted := clonePreviewInput(t, input)
	permuted.Sources[0], permuted.Sources[1] = permuted.Sources[1], permuted.Sources[0]
	permuted.Selection.Mappings[0], permuted.Selection.Mappings[1] = permuted.Selection.Mappings[1], permuted.Selection.Mappings[0]
	permuted.Destinations.Entries[0], permuted.Destinations.Entries[1] = permuted.Destinations.Entries[1], permuted.Destinations.Entries[0]
	if got := mustPreview(t, permuted); got.Digest() != p.Digest() || !reflect.DeepEqual(got.Items(), p.Items()) {
		t.Fatal("assertion-list order fabricated a changed preview")
	}
	for _, item := range p.Items() {
		parts := strings.Split(item.Destination, "/")
		if len(parts) != 5 || strings.Join(parts[:3], "/") != PrivateArchiveNamespace || !hash.MatchString(parts[3]) || parts[4] != item.ArchiveID+".json" || !relative(item.Destination, false) {
			t.Fatal("destination is not fixed private namespace plus generated hashes")
		}
		for _, text := range []string{input.Artifact.Origin.OwnerID, input.Selection.Mappings[0].ProjectID, input.Sources[0].Path, input.Artifact.Conversations[0].Title} {
			if strings.Contains(item.Destination, text) {
				t.Fatal("caller label or path became a destination")
			}
		}
	}
	t.Log("delivery: reordered snapshot/mapping/state assertions kept exact generated private destinations and digest")
}

func TestPortablePreviewProposedTargets(t *testing.T) {
	input := previewFixture()
	targets, err := ProposedTargets(input.Artifact, input.Selection)
	if err != nil {
		t.Fatal(err)
	}
	p := mustPreview(t, input)
	for i, target := range targets {
		item := p.Items()[i]
		if target.Index != item.Index || target.Kind != item.Kind || target.ArchiveID != item.ArchiveID || target.Destination != item.Destination {
			t.Fatal("declaration-only target helper differs from byte-verified preview")
		}
	}
	baseline := append([]PreviewTarget(nil), targets...)
	targets[0].Destination = "changed"
	if got, err := ProposedTargets(input.Artifact, input.Selection); err != nil || got[0].Destination != baseline[0].Destination {
		t.Fatal("returned target mutation changed derivation or caller input")
	}
	input.Selection.Mappings[0].ProjectID = "changed"
	if baseline[0].Destination != p.Items()[0].Destination {
		t.Fatal("target helper aliased caller mapping or retained preview state")
	}
	input = previewFixture()
	input.Selection.Origin.OwnerID = "other-owner"
	_, err = ProposedTargets(input.Artifact, input.Selection)
	expectRefusal(t, err, "selection_origin")
	input = previewFixture()
	input.Selection.Mappings = input.Selection.Mappings[:1]
	_, err = ProposedTargets(input.Artifact, input.Selection)
	expectRefusal(t, err, "mapping_missing")
	input = previewFixture()
	input.Artifact.Rules = []Rule{}
	c := input.Artifact.Conversations[0]
	input.Artifact.Conversations = make([]Conversation, MaxEntries)
	input.Selection.Mappings = nil
	for i := range input.Artifact.Conversations {
		entry := c
		entry.ID = "chat-" + strconv.Itoa(i)
		entry.Source.OriginalID = "original-" + strconv.Itoa(i)
		input.Artifact.Conversations[i] = entry
		input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: entry.ID, ProjectID: "project"})
	}
	if got, err := ProposedTargets(input.Artifact, input.Selection); err != nil || len(got) != MaxEntries {
		t.Fatalf("exact target count failed: %v", err)
	}
	input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: "surplus", ProjectID: "project"})
	_, err = ProposedTargets(input.Artifact, input.Selection)
	expectRefusal(t, err, "preview_count")
	input.Selection.Mappings = input.Selection.Mappings[:MaxEntries]
	input.Artifact.Conversations = append(input.Artifact.Conversations, c)
	_, err = ProposedTargets(input.Artifact, input.Selection)
	expectRefusal(t, err, "entry_count")
	t.Log("delivery: declaration-only target keys exactly matched verified preview; returned mutation and exact/one-over count controls discriminated")
}

func TestPortablePreviewIdempotencyAndConflicts(t *testing.T) {
	input := previewFixture()
	p := mustPreview(t, input)
	ownPreviewDestinations(&input, p)
	owned := mustPreview(t, input)
	if owned.Summary().AlreadyPresent != 2 || owned.Summary().Creates != 0 || owned.Summary().Conflicts != 0 {
		t.Fatal("exact owned import did not become a no-op")
	}
	plan, err := AdmitPlan(owned, owned.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range plan.Entries() {
		if len(entry.Bytes) != 0 || entry.Disposition != "already_present" {
			t.Fatal("no-op exposed a write payload")
		}
	}
	changed := clonePreviewInput(t, input)
	changed.Artifact.Conversations[0].Turns[0].Text += " changed"
	conflict := mustPreview(t, changed)
	if conflict.Items()[0].ArchiveID != p.Items()[0].ArchiveID || conflict.Summary().Conflicts != 1 || conflict.Items()[0].Conflict != "identity_content" {
		t.Fatal("changed content under stable source identity escaped conflict")
	}
	_, err = AdmitPlan(conflict, conflict.Digest(), changed)
	expectRefusal(t, err, "preview_conflicts")
	changed.Destinations.Entries[0].Owner = ArchiveOwner
	changed.Destinations.Entries[0].ArchiveID = strings.Repeat("0", 64)
	if mustPreview(t, changed).Items()[0].Conflict != "foreign_destination" {
		t.Fatal("wrong stored identity admitted as owned")
	}
	t.Log("delivery: exact import ownership/ID/content became no-op; stable identity with changed content refused before any write")
}

func TestPortablePreviewRepeatedIdentity(t *testing.T) {
	input := previewFixture()
	duplicate := clone(t, input.Artifact).Conversations[0]
	duplicate.ID = "alias-chat"
	input.Artifact.Conversations = append(input.Artifact.Conversations, duplicate)
	input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: duplicate.ID, ProjectID: "selected-project"})
	input.Destinations.Entries = append(input.Destinations.Entries, DestinationState{ItemID: duplicate.ID})
	// Destination assertions can arrive in any order, independently of Artifact.
	p := mustPreview(t, input)
	if p.Summary().Creates != 2 || p.Summary().Duplicates != 1 || p.Summary().Sources != 2 || p.Items()[0].ArchiveID != p.Items()[1].ArchiveID {
		t.Fatal("identical original identity did not deduplicate or shared source counted twice")
	}
	plan, err := AdmitPlan(p, p.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries()[1].Bytes) != 0 || plan.Entries()[1].Disposition != "duplicate" {
		t.Fatal("duplicate planned another write")
	}
	conflicting := clonePreviewInput(t, input)
	conflicting.Artifact.Conversations[1].Turns[0].Text += " changed"
	if got := mustPreview(t, conflicting); got.Summary().Conflicts != 2 || got.Items()[0].Conflict != "identity_content" || got.Items()[1].Conflict != "identity_content" {
		t.Fatal("conflicting repeated original identity was silently overwritten")
	}
	// A later conflicting alias must also invalidate an earlier duplicate.
	third := clone(t, input.Artifact).Conversations[0]
	third.ID, third.Turns[0].Text = "third-alias", "Changed third alias"
	conflicting = clonePreviewInput(t, input)
	conflicting.Artifact.Conversations = append(conflicting.Artifact.Conversations, third)
	conflicting.Selection.Mappings = append(conflicting.Selection.Mappings, ProjectMapping{ItemID: third.ID, ProjectID: "selected-project"})
	conflicting.Destinations.Entries = append(conflicting.Destinations.Entries, DestinationState{ItemID: third.ID})
	if got := mustPreview(t, conflicting); got.Summary().Conflicts != 3 || got.Summary().Duplicates != 0 || got.Items()[1].Disposition != "conflict" {
		t.Fatal("later identity disagreement left an earlier alias actionable")
	}
	conflicting = clonePreviewInput(t, input)
	conflicting.Selection.Mappings[2].ProjectID = "another-project"
	_, err = BuildPreview(conflicting)
	expectRefusal(t, err, "mapping_conflict")
	conflicting = clonePreviewInput(t, input)
	conflicting.Destinations.Entries[2] = DestinationState{ItemID: duplicate.ID, Present: true, ContentSHA256: strings.Repeat("a", 64)}
	_, err = BuildPreview(conflicting)
	expectRefusal(t, err, "destination_conflict")
	t.Log("delivery: shared physical source and identical original session deduplicated; conflicting content/targets/state assertions refused")
}

func TestPortablePreviewDefensiveOwnership(t *testing.T) {
	input := previewFixture()
	input.Artifact.Conversations[0].Turns[0].Attachments = []AttachmentRef{{Label: "fixture", Reference: "fixture/image.png"}}
	input.Artifact.Conversations[0].Fidelity[5] = FieldFidelity{Field: "attachments", Grade: "partial", Losses: []string{"not_exported"}}
	input.Artifact.Rules[0].Scope = Scope{Kind: "glob", Globs: []string{"*.go"}}
	fresh := clonePreviewInput(t, input)
	p := mustPreview(t, input)
	baselineItems, baselineSummary := p.Items(), p.Summary()
	plan, err := AdmitPlan(p, p.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	baselineEntries := plan.Entries()
	input.Sources[0].Data[0] = 'X'
	input.Selection.Mappings[0].ProjectID = "changed"
	input.Destinations.Entries[0].Owner = "changed"
	input.Artifact.Conversations[0].Turns[0].Text = "changed"
	input.Artifact.Conversations[0].Turns[0].Attachments[0].Reference = "changed.png"
	input.Artifact.Conversations[0].Fidelity[5].Losses[0] = "unverified"
	input.Artifact.Rules[0].Scope.Globs[0] = "*.md"
	returned := p.Items()
	returned[0].Destination = "changed"
	returned[0].Losses[0].Code = "changed"
	summary := p.Summary()
	summary.Losses[0].Code = "changed"
	entries := plan.Entries()
	entries[0].Destination = "changed"
	entries[0].Bytes[0] = 'X'
	planSummary := plan.Summary()
	planSummary.Losses[0].Code = "changed"
	if !reflect.DeepEqual(p.Items(), baselineItems) || !reflect.DeepEqual(p.Summary(), baselineSummary) || !reflect.DeepEqual(plan.Entries(), baselineEntries) || !reflect.DeepEqual(plan.Summary(), baselineSummary) {
		t.Fatal("caller or getter mutation rewrote retained preview/plan state")
	}
	if err := plan.Recheck(fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := AdmitPlan(p, p.Digest(), fresh); err != nil {
		t.Fatal(err)
	}
	expectRefusal(t, plan.Recheck(input), "preview_changed")
	t.Log("delivery: nested caller/getter mutation left retained summary, destinations, payload bytes and digest unchanged; fresh drift refused")
}

func TestPortablePreviewContentFreeSummaryAndErrors(t *testing.T) {
	input := previewFixture()
	input.Artifact.Origin.OwnerID = "owner-canary"
	input.Selection.Origin = input.Artifact.Origin
	input.Selection.Mappings[0].ProjectID = "target-canary"
	input.Artifact.Conversations[0].Title = "title-canary"
	input.Artifact.Conversations[0].Turns[0].Text = "body-canary with inert command and https://example.invalid/data"
	input.Artifact.Conversations[0].Source.OriginalID = "original-canary"
	input.Artifact.Conversations[0].Source.Path = "filename-canary.md"
	input.Sources[0].Path = "filename-canary.md"
	p := mustPreview(t, input)
	ownPreviewDestinations(&input, p)
	input.Destinations.Entries[0].Owner = "foreign-canary"
	p = mustPreview(t, input)
	data, err := json.Marshal(struct {
		Summary PreviewSummary
		Items   []PreviewItem
	}{p.Summary(), p.Items()})
	if err != nil {
		t.Fatal(err)
	}
	_, refusal := AdmitPlan(p, p.Digest(), input)
	expectRefusal(t, refusal, "preview_conflicts")
	for _, canary := range []string{"owner-canary", "target-canary", "title-canary", "body-canary", "original-canary", "filename-canary", "foreign-canary", "https://example.invalid/data"} {
		if strings.Contains(string(data), canary) || strings.Contains(refusal.Error(), canary) {
			t.Fatal("preview summary/items/error exposed private caller content")
		}
	}
	canary := "sk-ant-" + strings.Repeat("q", 32)
	for _, mutate := range []func(*PreviewInput){
		func(v *PreviewInput) { v.Selection.Mappings[0].ProjectID = canary },
		func(v *PreviewInput) { v.Destinations.Revision = canary },
		func(v *PreviewInput) {
			v.Destinations.Entries[0] = DestinationState{ItemID: "chat-1", Present: true, Owner: canary, ContentSHA256: strings.Repeat("a", 64)}
		},
	} {
		value := previewFixture()
		mutate(&value)
		_, err := BuildPreview(value)
		expectRefusal(t, err, "secret")
		if strings.Contains(err.Error(), canary) {
			t.Fatal("preview assertion secret leaked in error")
		}
	}
	t.Log("delivery: synthetic private canaries and known credential shapes reached actual summary/refusal paths without payload in output")
}

func TestPortablePreviewByteAndPayloadBounds(t *testing.T) {
	input := previewFixture()
	input.Sources[0].Data = []byte(strings.Repeat("x", MaxChatBytes))
	input.Sources[1].Data = []byte(strings.Repeat("x", MaxRuleBytes))
	input.Artifact.Conversations[0].Source.SHA256 = previewHash(input.Sources[0].Data)
	input.Artifact.Conversations[0].Source.Bytes = int64(len(input.Sources[0].Data))
	input.Artifact.Rules[0].Source.SHA256 = previewHash(input.Sources[1].Data)
	input.Artifact.Rules[0].Source.Bytes = int64(len(input.Sources[1].Data))
	if got := mustPreview(t, input).Summary(); got.SourceBytes != MaxChatBytes+MaxRuleBytes {
		t.Fatal("exact source caps not admitted")
	}
	input.Sources[0].Data = append(input.Sources[0].Data, 'x')
	_, err := BuildPreview(input)
	expectRefusal(t, err, "snapshot_bytes")
	input = previewFixture()
	input.Artifact.Rules = []Rule{}
	input.Sources = input.Sources[:1]
	input.Sources[0].Data = []byte(strings.Repeat("x", MaxChatBytes))
	input.Artifact.Conversations[0].Source.SHA256 = previewHash(input.Sources[0].Data)
	input.Artifact.Conversations[0].Source.Bytes = MaxChatBytes
	c := input.Artifact.Conversations[0]
	input.Artifact.Conversations = make([]Conversation, 4)
	input.Selection.Mappings = nil
	input.Destinations.Entries = nil
	input.Sources = nil
	for i := 0; i < 4; i++ {
		copy := c
		copy.ID = "chat-" + strconv.Itoa(i)
		copy.Source.Path = "fixture/chat-" + strconv.Itoa(i) + ".md"
		copy.Source.OriginalID = "original-" + strconv.Itoa(i)
		input.Artifact.Conversations[i] = copy
		input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: copy.ID, ProjectID: "project"})
		input.Destinations.Entries = append(input.Destinations.Entries, DestinationState{ItemID: copy.ID})
		input.Sources = append(input.Sources, SourceSnapshot{Path: copy.Source.Path, Data: []byte(strings.Repeat("x", MaxChatBytes))})
	}
	if got := mustPreview(t, input).Summary(); got.SourceBytes != MaxTotalBytes {
		t.Fatal("exact aggregate source cap not admitted")
	}
	fifth := c
	fifth.ID, fifth.Source.Path, fifth.Source.OriginalID = "fifth", "fixture/fifth.md", "original-fifth"
	fifth.Source.Bytes, fifth.Source.SHA256 = 1, previewHash([]byte("x"))
	input.Artifact.Conversations = append(input.Artifact.Conversations, fifth)
	input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: fifth.ID, ProjectID: "project"})
	input.Destinations.Entries = append(input.Destinations.Entries, DestinationState{ItemID: fifth.ID})
	input.Sources = append(input.Sources, SourceSnapshot{Path: fifth.Source.Path, Data: []byte("x")})
	_, err = BuildPreview(input)
	expectRefusal(t, err, "total_bytes")
	// Direct Artifact callers do not get to evade Decode's encoded cap through
	// JSON escaping. This stays within the accepted normalized-string budget.
	input = previewFixture()
	input.Artifact.Conversations[0].Title = ""
	input.Artifact.Conversations[0].Turns[0].Text = strings.Repeat("\x01", MaxChatBytes)
	_, err = BuildPreview(input)
	expectRefusal(t, err, "total_bytes")
	t.Log("delivery: actual exact/one-over selected source caps, aggregate source total and direct-caller encoded cap discriminated")
}

func TestPortablePreviewExactPayloadBound(t *testing.T) {
	input := previewFixture()
	input.Artifact.Rules = []Rule{}
	c := input.Artifact.Conversations[0]
	c.Title, c.Representation, c.Turns = "", "document", nil
	c.Source.SHA256, c.Source.Bytes = previewHash([]byte("x")), 1
	for i := range c.Fidelity {
		if c.Fidelity[i].Field != "text" {
			c.Fidelity[i].Grade, c.Fidelity[i].Losses = "unknown", []string{"unverified"}
		}
	}
	input.Artifact.Conversations = make([]Conversation, 4)
	input.Selection.Mappings, input.Sources, input.Destinations.Entries = nil, nil, nil
	for i := 0; i < 4; i++ {
		entry := c
		entry.ID = "chat-" + strconv.Itoa(i)
		entry.Source.Path, entry.Source.OriginalID = "fixture/chat-"+strconv.Itoa(i)+".md", "original-"+strconv.Itoa(i)
		entry.Document = "x"
		if i < 3 {
			entry.Document = strings.Repeat("x", MaxChatBytes-512)
		}
		input.Artifact.Conversations[i] = entry
		input.Selection.Mappings = append(input.Selection.Mappings, ProjectMapping{ItemID: entry.ID, ProjectID: "project"})
		input.Sources = append(input.Sources, SourceSnapshot{Path: entry.Source.Path, Data: []byte("x")})
		input.Destinations.Entries = append(input.Destinations.Entries, DestinationState{ItemID: entry.ID})
	}
	baseline := mustPreview(t, input)
	plan, err := AdmitPlan(baseline, baseline.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, entry := range plan.Entries() {
		total += len(entry.Bytes)
	}
	remaining := MaxTotalBytes - total
	if remaining <= 0 || 1+remaining >= MaxChatBytes {
		t.Fatal("payload boundary fixture design broken: final document cannot reach the aggregate cap within its own cap")
	}
	input.Artifact.Conversations[3].Document += strings.Repeat("x", remaining)
	exact := mustPreview(t, input)
	exactPlan, err := AdmitPlan(exact, exact.Digest(), input)
	if err != nil {
		t.Fatal(err)
	}
	total = 0
	for _, entry := range exactPlan.Entries() {
		total += len(entry.Bytes)
	}
	if total != MaxTotalBytes {
		t.Fatal("actual aggregate encoded payload did not reach exact preregistered cap")
	}
	// Keep the encoded Artifact below its own cap. This isolates the newly
	// added payload budget rather than passing via an earlier refusal.
	input.Artifact.Conversations[3].Document += "x"
	if len(encoded(t, input.Artifact)) >= MaxTotalBytes {
		t.Fatal("payload boundary fixture design broken: encoded Artifact masked the treatment")
	}
	_, err = BuildPreview(input)
	expectRefusal(t, err, "total_bytes")
	if err.(*ValidationError).Field != "/preview/payloads" {
		t.Fatal("one-over payload control did not reach the intended aggregate payload guard")
	}
	t.Log("delivery: exactly 8MiB of actual encoded payload admitted; one extra byte hit /preview/payloads while encoded Artifact remained below its cap")
}
