package collabsync

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSourceConstructorsKeepNotesAndCommentsDistinct(t *testing.T) {
	created := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	author := AuthorRef{Kind: AuthorHuman, ID: "owner"}
	target := TargetRef{Kind: TargetMission, ProjectID: "project-commandem", ObjectID: "m-db5d3c91", DisplayPath: "Commandem / Mission 609"}

	note, err := SourceFromNote(NoteDocument{
		ID: "note-1", Target: target, Title: "Adapter findings", CurrentRevision: "nr-2",
		Visibility: VisibilityPrivate, CreatedBy: author, CreatedAt: created,
	}, NoteRevision{
		ID: "nr-2", DocumentID: "note-1", ParentRevision: "nr-1", Body: "Long-lived reference",
		BodyHash: "sha256:note", Author: author, CreatedAt: created, Provenance: Provenance{Origin: OriginLocal},
	})
	if err != nil {
		t.Fatal(err)
	}
	if note.Kind != ArtifactNote || note.Title != "Adapter findings" || note.ParentID != "" || len(note.Reactions) != 0 {
		t.Fatalf("note source crossed semantics: %+v", note)
	}

	comment, err := SourceFromComment(CommentThread{
		ID: "thread-1", Target: target, Visibility: VisibilityProject,
	}, CommentEntry{
		ID: "comment-1", ThreadID: "thread-1", ParentID: "comment-0", Revision: "cr-1",
		Body: "A reply", Author: author, CreatedAt: created, Provenance: Provenance{Origin: OriginLocal},
		Reactions: []ReactionRef{{Key: "+1", Actor: author}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if comment.Kind != ArtifactComment || comment.Title != "" || comment.ParentID != "comment-0" || len(comment.Reactions) != 1 {
		t.Fatalf("comment source crossed semantics: %+v", comment)
	}

	bad := comment
	bad.Kind = "board_message"
	if _, err := PreviewProjection(bad, testBinding(ArtifactComment), testCapabilities(), OperationReply); err == nil || !strings.Contains(err.Error(), "Board Messages or Agent Chat") {
		t.Fatalf("board/chat rejection = %v", err)
	}
	bad = comment
	bad.Target.Kind = "agent_chat"
	if _, err := PreviewProjection(bad, testBinding(ArtifactComment), testCapabilities(), OperationReply); err == nil || !strings.Contains(err.Error(), "projects, Campaigns, or Missions") {
		t.Fatalf("target rejection = %v", err)
	}
}

func TestPreviewProjectionIsDeterministicAcrossPortableReferenceOrder(t *testing.T) {
	author := AuthorRef{Kind: AuthorHuman, ID: "owner"}
	providerUser := AuthorRef{Kind: AuthorProviderUser, ID: "u-2", Provider: "example", Account: "work"}
	source := Source{
		Kind: ArtifactComment, ID: "comment-2",
		Target:   TargetRef{Kind: TargetMission, ProjectID: "project-commandem", ObjectID: "m-db5d3c91"},
		Revision: "rev-7", Body: "Please review @two and @one.", Visibility: VisibilityShared, ParentID: "comment-1",
		Mentions: []MentionRef{
			{ID: "mention-2", Label: "two", Author: providerUser},
			{ID: "mention-1", Label: "one", Author: author},
		},
		Attachments: []AttachmentRef{
			{ID: "file-2", Name: "two.txt", SizeBytes: 20, Digest: "sha256:2"},
			{ID: "file-1", Name: "one.txt", SizeBytes: 10, Digest: "sha256:1"},
		},
		Reactions:  []ReactionRef{{Key: "eyes", Actor: providerUser}, {Key: "+1", Actor: author}},
		Provenance: Provenance{Origin: OriginLocal},
	}
	binding := testBinding(ArtifactComment)
	caps := testCapabilities()

	first, err := PreviewProjection(source, binding, caps, OperationReply)
	if err != nil {
		t.Fatal(err)
	}
	reverseMentions(source.Mentions)
	reverseAttachments(source.Attachments)
	reverseReactions(source.Reactions)
	second, err := PreviewProjection(source, binding, caps, OperationReply)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		a, _ := json.MarshalIndent(first, "", "  ")
		b, _ := json.MarshalIndent(second, "", "  ")
		t.Fatalf("preview changed with source order:\n%s\n---\n%s", a, b)
	}
	if first.Digest == "" || !strings.HasPrefix(first.Digest, "sha256:") {
		t.Fatalf("digest = %q", first.Digest)
	}
	wantFields := []Field{FieldBody, FieldVisibility, FieldParent, FieldMentions, FieldAttachments}
	gotFields := make([]Field, 0, len(first.Writes))
	for _, write := range first.Writes {
		gotFields = append(gotFields, write.LocalField)
	}
	if !reflect.DeepEqual(gotFields, wantFields) {
		t.Fatalf("write order = %v, want %v", gotFields, wantFields)
	}
	if first.Blocked || len(first.Losses) != 0 {
		t.Fatalf("unexpected loss: %+v", first)
	}
	if err := ValidatePreviewForPush(first); err != nil {
		t.Fatalf("valid preview rejected: %v", err)
	}
	if first.Egress.Provider != "example" || first.Egress.Account != "work" || first.Egress.Profile != "focused" || !first.Egress.HasAttachments || !first.Egress.HasMentions {
		t.Fatalf("egress context = %+v", first.Egress)
	}
	egressJSON, _ := json.Marshal(first.Egress)
	if strings.Contains(string(egressJSON), source.Body) || strings.Contains(string(egressJSON), "one.txt") || strings.Contains(string(egressJSON), "mention-1") {
		t.Fatalf("egress context contains content: %s", egressJSON)
	}
}

func TestReactionAndResolutionUseOperationSpecificWrites(t *testing.T) {
	source := testCommentSource()
	source.Reactions = []ReactionRef{{Key: "eyes", Actor: AuthorRef{Kind: AuthorHuman, ID: "owner"}}}
	binding := testBinding(ArtifactComment)
	caps := testCapabilities()

	reaction, err := PreviewProjection(source, binding, caps, OperationReact)
	if err != nil {
		t.Fatal(err)
	}
	if len(reaction.Writes) != 1 || reaction.Writes[0].LocalField != FieldReactions {
		t.Fatalf("reaction writes unrelated content: %+v", reaction.Writes)
	}
	if strings.Contains(reaction.Writes[0].Value, source.Body) {
		t.Fatalf("reaction write contains comment body: %+v", reaction.Writes[0])
	}

	source.Resolved = true
	resolution, err := PreviewProjection(source, binding, caps, OperationResolve)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolution.Writes) != 1 || resolution.Writes[0] != (FieldWrite{LocalField: FieldResolved, RemoteField: "resolved", Value: "true"}) {
		t.Fatalf("resolution writes = %+v", resolution.Writes)
	}

	note := source
	note.Kind = ArtifactNote
	note.ParentID = ""
	note.Reactions = nil
	note.Resolved = false
	if _, err := PreviewProjection(note, testBinding(ArtifactNote), caps, OperationReact); err == nil || !strings.Contains(err.Error(), "invalid for note") {
		t.Fatalf("note reaction error = %v", err)
	}
}

func TestValidatePreviewForPushDetectsTamperingAndBlocking(t *testing.T) {
	preview, err := PreviewProjection(testCommentSource(), testBinding(ArtifactComment), testCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	preview.Writes[0].Value = "tampered"
	if err := ValidatePreviewForPush(preview); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("tamper error = %v", err)
	}

	blockedSource := testCommentSource()
	blockedBinding := testBinding(ArtifactComment)
	mapping := blockedBinding.Mapping.Kinds[ArtifactComment]
	delete(mapping.Fields, FieldBody)
	blockedBinding.Mapping.Kinds[ArtifactComment] = mapping
	blocked, err := PreviewProjection(blockedSource, blockedBinding, testCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if !blocked.Blocked {
		t.Fatalf("fixture did not block: %+v", blocked)
	}
	if err := ValidatePreviewForPush(blocked); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("blocked preview error = %v", err)
	}
}

func TestPreviewProjectionReportsBlockingAndAdvisoryLoss(t *testing.T) {
	source := Source{
		Kind: ArtifactNote, ID: "note-1",
		Target:   TargetRef{Kind: TargetCampaign, ProjectID: "project-commandem", ObjectID: "campaign-collaboration"},
		Revision: "nr-3", Title: "Provider matrix", Body: "Current findings", Visibility: VisibilityPrivate,
		Mentions:    []MentionRef{{ID: "m-1", Author: AuthorRef{Kind: AuthorHuman, ID: "owner"}}},
		Attachments: []AttachmentRef{{ID: "a-1", Name: "matrix.csv", Digest: "sha256:a"}},
		Provenance:  Provenance{Origin: OriginLocal},
	}
	binding := testBinding(ArtifactNote)
	mapping := binding.Mapping.Kinds[ArtifactNote]
	delete(mapping.Fields, FieldBody)
	mapping.Required = []Field{FieldAttachments}
	binding.Mapping.Kinds[ArtifactNote] = mapping
	caps := testCapabilities()
	noteCaps := caps.Resources[ArtifactNote]
	noteCaps.Fields["mentions"] = FieldCapability{Capability: Capability{Support: SupportPartial, Reason: "plain-text mentions only"}}
	noteCaps.Fields["files"] = FieldCapability{Capability: Capability{Support: SupportReadOnly, Reason: "attachments can be read but not created"}}
	caps.Resources[ArtifactNote] = noteCaps

	preview, err := PreviewProjection(source, binding, caps, OperationEdit)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Blocked {
		t.Fatalf("blocking losses did not block: %+v", preview.Losses)
	}
	assertLoss(t, preview.Losses, FieldBody, LossBlocking, "unmapped_field")
	assertLoss(t, preview.Losses, FieldMentions, LossAdvisory, "partial_field")
	assertLoss(t, preview.Losses, FieldAttachments, LossBlocking, "unsupported_field")
	if len(preview.Writes) != 3 { // title, visibility, mentions
		t.Fatalf("writes = %+v", preview.Writes)
	}
}

func TestPreviewProjectionShowsValueCoercionAndPartialOperation(t *testing.T) {
	source := Source{
		Kind: ArtifactNote, ID: "note-1",
		Target:   TargetRef{Kind: TargetProject, ProjectID: "project-commandem", ObjectID: "project-commandem"},
		Revision: "nr-1", Body: "Body", Visibility: VisibilityProject, Provenance: Provenance{Origin: OriginLocal},
	}
	binding := testBinding(ArtifactNote)
	mapping := binding.Mapping.Kinds[ArtifactNote]
	mapping.ValueMappings = map[Field]map[string]string{FieldVisibility: {"project": "workspace"}}
	binding.Mapping.Kinds[ArtifactNote] = mapping
	caps := testCapabilities()
	noteCaps := caps.Resources[ArtifactNote]
	noteCaps.Operations[OperationEdit] = Capability{Support: SupportPartial, Reason: "provider revisions are last-write-wins"}
	noteCaps.Fields["audience"] = FieldCapability{
		Capability: Capability{Support: SupportSupported}, AllowedValues: []string{"private", "workspace", "shared"},
	}
	caps.Resources[ArtifactNote] = noteCaps

	preview, err := PreviewProjection(source, binding, caps, OperationEdit)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Blocked || len(preview.Coercions) != 1 || preview.Coercions[0].To != "workspace" {
		t.Fatalf("preview = %+v", preview)
	}
	assertOperationLoss(t, preview.Losses, OperationEdit, LossAdvisory, "partial_capability")
}

func TestPreviewProjectionRefusesUnsupportedOperationAndPullOnly(t *testing.T) {
	source := testCommentSource()
	binding := testBinding(ArtifactComment)
	caps := testCapabilities()
	commentCaps := caps.Resources[ArtifactComment]
	commentCaps.Operations[OperationDelete] = Capability{Support: SupportReadOnly, Reason: "remote deletes are not writable"}
	caps.Resources[ArtifactComment] = commentCaps

	if _, err := PreviewProjection(source, binding, caps, OperationDelete); err == nil || !strings.Contains(err.Error(), "read_only") {
		t.Fatalf("unsupported operation error = %v", err)
	}
	if _, err := PreviewProjection(source, binding, caps, OperationRead); err == nil || !strings.Contains(err.Error(), "not an outbound mapping operation") {
		t.Fatalf("read preview error = %v", err)
	}
	binding.Direction = DirectionPull
	if _, err := PreviewProjection(source, binding, caps, OperationCreate); err == nil || !strings.Contains(err.Error(), "pull-only") {
		t.Fatalf("pull-only error = %v", err)
	}
}

func TestValidateBindingRequiresProfileAndRejectsImpossibleAuthorityDirection(t *testing.T) {
	binding := testBinding(ArtifactNote)
	binding.Connection.Profile = ""
	if err := ValidateBinding(binding); err == nil || !strings.Contains(err.Error(), "Profile") {
		t.Fatalf("missing Profile error = %v", err)
	}
	binding = testBinding(ArtifactNote)
	binding.Authority = AuthorityExternalPrimary
	binding.Direction = DirectionPush
	if err := ValidateBinding(binding); err == nil || !strings.Contains(err.Error(), "cannot be push-only") {
		t.Fatalf("authority/direction error = %v", err)
	}
}

func TestValidateCapabilitiesRequiresEvidenceAndReasons(t *testing.T) {
	caps := testCapabilities()
	caps.SchemaVersion = SchemaVersion + 1
	if err := ValidateCapabilities(caps); err == nil || !strings.Contains(err.Error(), "schema version") {
		t.Fatalf("future schema error = %v", err)
	}
	caps = testCapabilities()
	caps.EvidenceRevision = ""
	if err := ValidateCapabilities(caps); err == nil || !strings.Contains(err.Error(), "evidence revision") {
		t.Fatalf("evidence error = %v", err)
	}
	caps = testCapabilities()
	noteCaps := caps.Resources[ArtifactNote]
	noteCaps.Fields["files"] = FieldCapability{Capability: Capability{Support: SupportPartial}}
	caps.Resources[ArtifactNote] = noteCaps
	if err := ValidateCapabilities(caps); err == nil || !strings.Contains(err.Error(), "requires a reason") {
		t.Fatalf("partial reason error = %v", err)
	}
	caps = testCapabilities()
	noteCaps = caps.Resources[ArtifactNote]
	noteCaps.Features[FeatureWebhooks] = Capability{Support: SupportUnsupported}
	caps.Resources[ArtifactNote] = noteCaps
	if err := ValidateCapabilities(caps); err == nil || !strings.Contains(err.Error(), "requires a reason") {
		t.Fatalf("feature reason error = %v", err)
	}
	caps = testCapabilities()
	caps.Resources["agent_chat"] = caps.Resources[ArtifactComment]
	if err := ValidateCapabilities(caps); err == nil || !strings.Contains(err.Error(), "Board Messages and Agent Chat") {
		t.Fatalf("foreign resource error = %v", err)
	}
}

func TestValidateCanonicalRecordsPreservesIdentityAndProvenance(t *testing.T) {
	created := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	providerAuthor := AuthorRef{Kind: AuthorProviderUser, ID: "remote-user", Provider: "example", Account: "work"}
	target := TargetRef{Kind: TargetMission, ProjectID: "project-commandem", ObjectID: "m-db5d3c91"}
	doc := NoteDocument{ID: "note-1", Target: target, CurrentRevision: "nr-2", Visibility: VisibilityPrivate, CreatedBy: providerAuthor, CreatedAt: created}
	revision := NoteRevision{
		ID: "nr-1", DocumentID: "note-1", BodyHash: "sha256:x", Author: providerAuthor, CreatedAt: created,
		Provenance: Provenance{Origin: OriginProvider, Provider: "example", Account: "work", RemoteID: "remote-note-1"},
	}
	if err := ValidateNote(doc, revision); err == nil || !strings.Contains(err.Error(), "not current") {
		t.Fatalf("stale revision error = %v", err)
	}
	revision.ID = "nr-2"
	revision.Provenance.RemoteID = ""
	if err := ValidateNote(doc, revision); err == nil || !strings.Contains(err.Error(), "remote id") {
		t.Fatalf("provider provenance error = %v", err)
	}
}

func testBinding(kind ArtifactKind) Binding {
	mappings := map[ArtifactKind]KindMapping{
		ArtifactNote: {
			RemoteKind: "document",
			Fields: map[Field]string{
				FieldTitle: "title", FieldBody: "body", FieldVisibility: "audience",
				FieldMentions: "mentions", FieldAttachments: "files",
			},
		},
		ArtifactComment: {
			RemoteKind: "comment",
			Fields: map[Field]string{
				FieldBody: "body", FieldVisibility: "audience", FieldParent: "reply_to",
				FieldMentions: "mentions", FieldAttachments: "files", FieldReactions: "reactions", FieldResolved: "resolved",
			},
		},
	}
	return Binding{
		ID: "binding-1", Connection: ConnectionRef{Provider: "example", Account: "work", Profile: "focused"},
		LocalProjectID: "project-commandem", RemoteContainer: "workspace-1",
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
		Mapping: MappingProfile{Version: "v1", Kinds: map[ArtifactKind]KindMapping{kind: mappings[kind]}},
	}
}

func testCapabilities() Capabilities {
	fields := func(names ...string) map[string]FieldCapability {
		out := make(map[string]FieldCapability, len(names))
		for _, name := range names {
			out[name] = FieldCapability{Capability: Capability{Support: SupportSupported}}
		}
		return out
	}
	operations := func(ops ...Operation) map[Operation]Capability {
		out := make(map[Operation]Capability, len(ops))
		for _, operation := range ops {
			out[operation] = Capability{Support: SupportSupported}
		}
		return out
	}
	return Capabilities{
		SchemaVersion: SchemaVersion, Provider: "example", EvidenceRevision: "api:2026-09-27",
		Resources: map[ArtifactKind]ResourceCapability{
			ArtifactNote: {
				RemoteKinds: []string{"document"},
				Operations:  operations(OperationRead, OperationCreate, OperationEdit, OperationDelete),
				Fields:      fields("title", "body", "audience", "mentions", "files"),
				Features: map[Feature]Capability{
					FeatureRevisionHistory:  {Support: SupportSupported},
					FeaturePreconditions:    {Support: SupportSupported},
					FeatureAttachments:      {Support: SupportSupported},
					FeatureMentions:         {Support: SupportSupported},
					FeaturePermissions:      {Support: SupportSupported},
					FeatureWebhooks:         {Support: SupportSupported},
					FeatureCursors:          {Support: SupportSupported},
					FeatureOfflineWrites:    {Support: SupportSupported},
					FeaturePrivateResources: {Support: SupportSupported},
					FeatureIdempotency:      {Support: SupportSupported},
					FeatureTombstones:       {Support: SupportSupported},
				},
			},
			ArtifactComment: {
				RemoteKinds: []string{"comment"},
				Operations:  operations(OperationRead, OperationCreate, OperationEdit, OperationDelete, OperationReply, OperationReact, OperationResolve),
				Fields:      fields("body", "audience", "reply_to", "mentions", "files", "reactions", "resolved"),
				Features: map[Feature]Capability{
					FeatureReactions:        {Support: SupportSupported},
					FeatureMentions:         {Support: SupportSupported},
					FeatureAttachments:      {Support: SupportSupported},
					FeaturePermissions:      {Support: SupportSupported},
					FeatureWatchers:         {Support: SupportSupported},
					FeaturePrivateResources: {Support: SupportSupported},
					FeatureIdempotency:      {Support: SupportSupported},
				},
			},
		},
	}
}

func testCommentSource() Source {
	return Source{
		Kind: ArtifactComment, ID: "comment-1",
		Target:   TargetRef{Kind: TargetMission, ProjectID: "project-commandem", ObjectID: "m-db5d3c91"},
		Revision: "rev-1", Body: "Comment", Visibility: VisibilityProject,
		Provenance: Provenance{Origin: OriginLocal},
	}
}

func assertLoss(t *testing.T, losses []Loss, field Field, severity LossSeverity, class string) {
	t.Helper()
	for _, loss := range losses {
		if loss.Field == field && loss.LossClass == class {
			if loss.Severity != severity {
				t.Fatalf("loss %s/%s severity = %s, want %s", field, class, loss.Severity, severity)
			}
			return
		}
	}
	t.Fatalf("no %s loss for %s in %+v", class, field, losses)
}

func assertOperationLoss(t *testing.T, losses []Loss, operation Operation, severity LossSeverity, class string) {
	t.Helper()
	for _, loss := range losses {
		if loss.Operation == operation && loss.LossClass == class {
			if loss.Severity != severity {
				t.Fatalf("operation loss %s severity = %s, want %s", class, loss.Severity, severity)
			}
			return
		}
	}
	t.Fatalf("no %s loss for %s in %+v", class, operation, losses)
}

func reverseMentions(values []MentionRef) {
	for i, j := 0, len(values)-1; i < j; i, j = i+1, j-1 {
		values[i], values[j] = values[j], values[i]
	}
}

func reverseAttachments(values []AttachmentRef) {
	for i, j := 0, len(values)-1; i < j; i, j = i+1, j-1 {
		values[i], values[j] = values[j], values[i]
	}
}

func reverseReactions(values []ReactionRef) {
	for i, j := 0, len(values)-1; i < j; i, j = i+1, j-1 {
		values[i], values[j] = values[j], values[i]
	}
}
