package planningsync

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestPreviewProjectionIsDeterministicAndComplete(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-12345678"},
		Parent:   &ObjectRef{Project: "Commandem", Kind: KindCampaign, ID: "c-12345678"},
		Revision: "local:7",
		Fields: map[Field]string{
			FieldDue:         "2026-10-01",
			FieldDescription: "Make planning portable",
			FieldTitle:       "Planning Sync",
			FieldEstimate:    "XL",
			FieldLabels:      "sync,roadmap",
			FieldStatus:      "now",
		},
		Relations: []Relation{
			{Kind: RelationRelated, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-b"}},
			{Kind: RelationDependsOn, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-a"}},
		},
	}
	binding := testBinding()
	caps := testCapabilities()

	first, err := PreviewProjection(source, binding, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	// Rebuild maps in another insertion order. Stable slices and the digest must
	// not depend on Go map iteration.
	source.Fields = map[Field]string{
		FieldStatus: "now", FieldLabels: "sync,roadmap", FieldEstimate: "XL",
		FieldTitle: "Planning Sync", FieldDescription: "Make planning portable",
		FieldDue: "2026-10-01",
	}
	second, err := PreviewProjection(source, binding, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		a, _ := json.MarshalIndent(first, "", "  ")
		b, _ := json.MarshalIndent(second, "", "  ")
		t.Fatalf("preview changed with map order:\n%s\n---\n%s", a, b)
	}
	if first.Digest == "" || !strings.HasPrefix(first.Digest, "sha256:") {
		t.Fatalf("digest = %q", first.Digest)
	}
	if first.Direction != DirectionBidirectional || first.MappingVersion != "v1" {
		t.Fatalf("preview binding context = direction %q mapping %q", first.Direction, first.MappingVersion)
	}
	wantOrder := []Field{FieldTitle, FieldDescription, FieldStatus, FieldParent, FieldDue, FieldEstimate, FieldLabels}
	gotOrder := make([]Field, 0, len(first.Writes))
	for _, write := range first.Writes {
		gotOrder = append(gotOrder, write.LocalField)
	}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("write order = %v, want %v", gotOrder, wantOrder)
	}
	if len(first.Relations) != 2 || first.Relations[0].LocalRelation != RelationDependsOn || first.Relations[1].LocalRelation != RelationRelated {
		t.Fatalf("relations not stable/sorted: %+v", first.Relations)
	}
	if first.Blocked || len(first.Losses) != 0 {
		t.Fatalf("unexpected loss: blocked=%v losses=%+v", first.Blocked, first.Losses)
	}
}

func TestPreviewProjectionReportsEveryUnsupportedPopulatedField(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-12345678"},
		Revision: "local:8",
		Fields: map[Field]string{
			FieldTitle:    "Planning Sync",
			FieldEstimate: "XL",
			FieldAssignee: "owner",
		},
		Relations: []Relation{{Kind: RelationBlocks, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-other"}}},
	}
	binding := testBinding()
	delete(binding.Mapping.Kinds[KindMission].Fields, FieldAssignee)
	binding.Mapping.RequiredFields[KindMission] = []Field{FieldEstimate}
	caps := testCapabilities()
	caps.Kinds[KindMission] = KindCapability{
		RemoteKinds: []string{"issue"}, Operations: []Operation{OperationCreate},
		WritableFields: []string{"summary"}, SupportsParent: false,
	}

	preview, err := PreviewProjection(source, binding, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Blocked {
		t.Fatal("required estimate loss did not block preview")
	}
	if len(preview.Writes) != 1 || preview.Writes[0].LocalField != FieldTitle {
		t.Fatalf("writes = %+v", preview.Writes)
	}
	if len(preview.Losses) != 3 {
		t.Fatalf("losses = %+v, want estimate, assignee, and relation", preview.Losses)
	}
	assertLoss(t, preview.Losses, FieldEstimate, LossBlocking)
	assertLoss(t, preview.Losses, FieldAssignee, LossAdvisory)
	assertLoss(t, preview.Losses, FieldDependencies, LossAdvisory)
}

func TestPreviewProjectionBlocksCreateWithoutTitleMapping(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-12345678"},
		Revision: "local:9",
		Fields:   map[Field]string{FieldTitle: "Cannot disappear"},
	}
	binding := testBinding()
	delete(binding.Mapping.Kinds[KindMission].Fields, FieldTitle)

	preview, err := PreviewProjection(source, binding, testCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Blocked || len(preview.Losses) != 1 || preview.Losses[0].Severity != LossBlocking {
		t.Fatalf("preview = %+v", preview)
	}
}

func TestPreviewProjectionBlocksCreateWithoutLocalTitle(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-12345678"},
		Revision: "local:10",
		Fields:   map[Field]string{FieldStatus: "now"},
	}
	preview, err := PreviewProjection(source, testBinding(), testCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Blocked {
		t.Fatalf("missing title did not block: %+v", preview)
	}
	assertLoss(t, preview.Losses, FieldTitle, LossBlocking)
}

func TestPreviewProjectionShowsSavedValueCoercion(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-12345678"},
		Revision: "local:11",
		Fields:   map[Field]string{FieldTitle: "Mapped", FieldStatus: "now"},
	}
	binding := testBinding()
	kindMapping := binding.Mapping.Kinds[KindMission]
	kindMapping.ValueMappings = map[Field]map[string]string{FieldStatus: {"now": "In Progress"}}
	binding.Mapping.Kinds[KindMission] = kindMapping
	caps := testCapabilities()
	missionCaps := caps.Kinds[KindMission]
	missionCaps.AllowedValues = map[string][]string{"state": {"Todo", "In Progress", "Done"}}
	caps.Kinds[KindMission] = missionCaps

	preview, err := PreviewProjection(source, binding, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Blocked || len(preview.Losses) != 0 {
		t.Fatalf("unexpected losses: %+v", preview)
	}
	if len(preview.Coercions) != 1 || preview.Coercions[0] != (Coercion{Field: FieldStatus, From: "now", To: "In Progress", Reason: "saved value mapping"}) {
		t.Fatalf("coercions = %+v", preview.Coercions)
	}
	if len(preview.Writes) != 2 || preview.Writes[1].Value != "In Progress" {
		t.Fatalf("writes = %+v", preview.Writes)
	}
}

func TestPreviewProjectionReportsUnmappedOrDisallowedValues(t *testing.T) {
	baseSource := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-12345678"},
		Revision: "local:12",
		Fields:   map[Field]string{FieldTitle: "Mapped", FieldStatus: "blocked"},
	}
	binding := testBinding()
	kindMapping := binding.Mapping.Kinds[KindMission]
	kindMapping.ValueMappings = map[Field]map[string]string{FieldStatus: {"now": "In Progress"}}
	binding.Mapping.Kinds[KindMission] = kindMapping
	binding.Mapping.RequiredFields[KindMission] = []Field{FieldStatus}

	preview, err := PreviewProjection(baseSource, binding, testCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Blocked {
		t.Fatalf("unmapped required status did not block: %+v", preview)
	}
	assertLoss(t, preview.Losses, FieldStatus, LossBlocking)

	kindMapping.ValueMappings = nil
	binding.Mapping.Kinds[KindMission] = kindMapping
	caps := testCapabilities()
	missionCaps := caps.Kinds[KindMission]
	missionCaps.AllowedValues = map[string][]string{"state": {"Todo", "Done"}}
	caps.Kinds[KindMission] = missionCaps
	preview, err = PreviewProjection(baseSource, binding, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Blocked {
		t.Fatalf("disallowed required status did not block: %+v", preview)
	}
	assertLoss(t, preview.Losses, FieldStatus, LossBlocking)
}

func TestPreviewProjectionRejectsCrossProviderAndUnsupportedOperation(t *testing.T) {
	source := PlanningObject{Ref: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-1"}, Revision: "r1"}
	binding := testBinding()
	caps := testCapabilities()
	caps.Provider = "jira"
	if _, err := PreviewProjection(source, binding, caps, OperationCreate); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("cross-provider error = %v", err)
	}
	caps.Provider = "example"
	if _, err := PreviewProjection(source, binding, caps, OperationDelete); err == nil || !strings.Contains(err.Error(), "not advertised") {
		t.Fatalf("unsupported-operation error = %v", err)
	}
	binding.Direction = DirectionImport
	if _, err := PreviewProjection(source, binding, testCapabilities(), OperationCreate); err == nil || !strings.Contains(err.Error(), "import-only") {
		t.Fatalf("import-only error = %v", err)
	}
}

func TestPreviewProjectionRejectsStructuralFieldsInFieldMap(t *testing.T) {
	for _, field := range []Field{FieldParent, FieldDependencies} {
		source := PlanningObject{
			Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-1"},
			Revision: "r1",
			Fields:   map[Field]string{FieldTitle: "Title", field: "not-structural"},
		}
		if _, err := PreviewProjection(source, testBinding(), testCapabilities(), OperationCreate); err == nil || !strings.Contains(err.Error(), "must use") {
			t.Fatalf("field %s error = %v", field, err)
		}
	}
}

func TestValidateBindingRequiresDurableConnectionAndMapping(t *testing.T) {
	binding := testBinding()
	cases := []struct {
		name string
		edit func(*Binding)
		want string
	}{
		{"id", func(b *Binding) { b.ID = "" }, "binding id"},
		{"provider", func(b *Binding) { b.Connection.Provider = "" }, "provider"},
		{"account", func(b *Binding) { b.Connection.Account = "" }, "account"},
		{"project", func(b *Binding) { b.LocalProject = "" }, "local project"},
		{"container", func(b *Binding) { b.RemoteContainer = "" }, "remote container"},
		{"direction", func(b *Binding) { b.Direction = "maybe" }, "direction"},
		{"authority", func(b *Binding) { b.Authority = "shared-ish" }, "authority"},
		{"version", func(b *Binding) { b.Mapping.Version = "" }, "mapping version"},
		{"duplicate remote field", func(b *Binding) { b.Mapping.Kinds[KindMission].Fields[FieldDue] = "summary" }, "maps both"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := binding
			tc.edit(&got)
			if err := ValidateBinding(got); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestValidateCapabilitiesRefusesContradictoryDescriptors(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Capabilities)
		want string
	}{
		{"provider", func(c *Capabilities) { c.Provider = "" }, "provider"},
		{"kind", func(c *Capabilities) { c.Kinds["epic-ish"] = c.Kinds[KindMission] }, "invalid kind"},
		{"remote kind", func(c *Capabilities) {
			v := c.Kinds[KindMission]
			v.RemoteKinds = []string{"issue", "issue"}
			c.Kinds[KindMission] = v
		}, "duplicate remote kind"},
		{"operation", func(c *Capabilities) {
			v := c.Kinds[KindMission]
			v.Operations = append(v.Operations, "teleport")
			c.Kinds[KindMission] = v
		}, "invalid operation"},
		{"field", func(c *Capabilities) {
			v := c.Kinds[KindMission]
			v.WritableFields = append(v.WritableFields, "summary")
			c.Kinds[KindMission] = v
		}, "duplicate writable field"},
		{"allowed", func(c *Capabilities) {
			v := c.Kinds[KindMission]
			v.AllowedValues = map[string][]string{"not_writable": {"x"}}
			c.Kinds[KindMission] = v
		}, "non-writable field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps := testCapabilities()
			tc.edit(&caps)
			if err := ValidateCapabilities(caps); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func testBinding() Binding {
	return Binding{
		ID:           "binding-1",
		Connection:   ConnectionRef{Provider: "example", Account: "work", Profile: "default"},
		LocalProject: "Commandem", RemoteContainer: "TEAM",
		Direction: DirectionBidirectional, Authority: AuthorityLocalPrimary,
		Mapping: MappingProfile{
			Version: "v1",
			Kinds: map[ObjectKind]KindMapping{
				KindMission: {
					RemoteKind: "issue",
					Fields: map[Field]string{
						FieldTitle: "summary", FieldDescription: "description", FieldStatus: "state",
						FieldParent: "parent", FieldDue: "due", FieldEstimate: "estimate",
						FieldLabels: "labels", FieldAssignee: "assignee",
					},
					Relations: map[RelationKind]string{RelationDependsOn: "depends", RelationBlocks: "blocks", RelationRelated: "relates"},
				},
			},
			RequiredFields: map[ObjectKind][]Field{},
		},
	}
}

func testCapabilities() Capabilities {
	return Capabilities{
		Provider: "example",
		Kinds: map[ObjectKind]KindCapability{
			KindMission: {
				RemoteKinds:       []string{"issue"},
				Operations:        []Operation{OperationCreate, OperationUpdate, OperationArchive, OperationTransition},
				WritableFields:    []string{"summary", "description", "state", "parent", "due", "estimate", "labels", "assignee"},
				WritableRelations: []string{"depends", "blocks", "relates"},
				SupportsParent:    true,
			},
		},
	}
}

func assertLoss(t *testing.T, losses []Loss, field Field, severity LossSeverity) {
	t.Helper()
	for _, loss := range losses {
		if loss.Field == field {
			if loss.Severity != severity {
				t.Fatalf("loss %s severity = %s, want %s", field, loss.Severity, severity)
			}
			return
		}
	}
	t.Fatalf("no loss for %s in %+v", field, losses)
}
