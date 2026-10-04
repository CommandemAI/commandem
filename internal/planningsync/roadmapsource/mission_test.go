package roadmapsource

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestProjectMissionFeedsCommonPreviewWithoutHidingDeferredState(t *testing.T) {
	priority := 80
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Portable planning", Status: "now",
		Note: "Project roadmap state through one reviewed contract", Campaign: "Release",
		Due: "2026-10-05", PlannedStart: "2026-09-29", PlannedEnd: "2026-10-03",
		Priority: &priority, Estimate: "L", Design: "docs/design-planning.md",
		DependsOn: []string{"Zeta@m-22222222", "Alpha@m-11111111"},
		Tasks:     []registry.MissionTask{{Title: "Keep checklist parity"}}, Issue: 42,
	}
	projection, err := ProjectMission("Commandem", mission, []registry.Campaign{{Id: "c-87654321", Title: "Release"}})
	if err != nil {
		t.Fatal(err)
	}
	if projection.Source.Parent == nil || projection.Source.Parent.ID != "c-87654321" {
		t.Fatalf("parent = %+v", projection.Source.Parent)
	}
	if got := projection.Source.Fields; got[planningsync.FieldDescription] != mission.Note || got[planningsync.FieldPriority] != "80" || got[planningsync.FieldDesign] != mission.Design || len(got) != 9 {
		t.Fatalf("projected fields = %+v", got)
	}
	if len(projection.Source.Relations) != 2 || projection.Source.Relations[0].Target.Project != "Alpha" || projection.Source.Relations[1].Target.Project != "Zeta" {
		t.Fatalf("relations = %+v", projection.Source.Relations)
	}
	if len(projection.Omissions) != 2 || projection.Omissions[0].Kind != OmissionTaskIdentity || projection.Omissions[1].Kind != OmissionRemoteBinding {
		t.Fatalf("omissions = %+v", projection.Omissions)
	}
	if strings.Contains(projection.Omissions[0].Reason, mission.Tasks[0].Title) || strings.Contains(projection.Omissions[1].Reason, "42") {
		t.Fatalf("omission leaked authored or remote content: %+v", projection.Omissions)
	}

	preview, err := planningsync.PreviewProjection(projection.Source, completeBinding(), completeCapabilities(), planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Blocked || len(preview.Losses) != 0 || len(preview.Writes) != 10 || len(preview.Relations) != 2 {
		t.Fatalf("common preview = writes %d relations %d losses %+v", len(preview.Writes), len(preview.Relations), preview.Losses)
	}
	if preview.SourceRevision != projection.Source.Revision || preview.Source != projection.Source.Ref {
		t.Fatalf("preview lost source identity: %+v", preview)
	}
}

func TestProjectMissionIsDeterministicAndJSONRoundTrips(t *testing.T) {
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Stable", Status: "next",
		DependsOn: []string{"Zeta@m-22222222", "Alpha@m-11111111"},
	}
	first, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	mission.DependsOn[0], mission.DependsOn[1] = mission.DependsOn[1], mission.DependsOn[0]
	second, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("dependency order changed projection:\n%+v\n%+v", first, second)
	}
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"tasks":[]`) || !strings.Contains(string(raw), `"omissions":[]`) {
		t.Fatalf("projection arrays are not explicit empty lists: %s", raw)
	}
	var decoded MissionProjection
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, first) {
		t.Fatalf("JSON round trip changed projection:\n%+v\n%+v", first, decoded)
	}
	if !strings.HasPrefix(first.Source.Revision, "sha256:") {
		t.Fatalf("revision = %q", first.Source.Revision)
	}
}

func TestProjectMissionRevisionBindsDeferredTaskContent(t *testing.T) {
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Stable", Status: "next",
		Tasks: []registry.MissionTask{{Title: "Review projection"}},
	}
	first, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	mission.Tasks[0].Done = true
	second, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Source.Revision == second.Source.Revision {
		t.Fatal("task state changed without changing the immutable source revision")
	}
	if first.Omissions[0] != second.Omissions[0] {
		t.Fatalf("content-free omission changed with task content: %+v vs %+v", first.Omissions, second.Omissions)
	}
}

func TestProjectMissionExposesContentFreeCommentOmission(t *testing.T) {
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Reviewed source", Status: "now", Note: "Description only",
		Comments: []registry.MissionComment{{Text: "thread-only-content", At: "2026-10-03T21:00:00Z"}},
	}
	projection, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Omissions) != 1 || projection.Omissions[0].Kind != "mission_comments" || projection.Omissions[0].Count != 1 || projection.Omissions[0].Reason == "" {
		t.Fatalf("Mission comment omission missing: %+v", projection.Omissions)
	}
	raw, err := json.Marshal(projection)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), mission.Comments[0].Text) || strings.Contains(string(raw), mission.Comments[0].At) || projection.Source.Fields[planningsync.FieldDescription] != mission.Note {
		t.Fatal("Mission thread content escaped its collaboration boundary")
	}
}

func TestProjectMissionRevisionBindsOmittedCommentEdits(t *testing.T) {
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Reviewed source", Status: "now",
		Comments: []registry.MissionComment{
			{Text: "First", At: "2026-10-03T21:00:00Z"},
			{Text: "Second", At: "2026-10-03T21:01:00Z"},
		},
	}
	first, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := planningsync.PreviewProjection(first.Source, completeBinding(), completeCapabilities(), planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*registry.Mission)
	}{
		{"text", func(m *registry.Mission) { m.Comments[0].Text += " amended" }},
		{"timestamp", func(m *registry.Mission) { m.Comments[0].At = "2026-10-03T21:02:00Z" }},
		{"order", func(m *registry.Mission) { m.Comments[0], m.Comments[1] = m.Comments[1], m.Comments[0] }},
		{"addition", func(m *registry.Mission) { m.Comments = append(m.Comments, registry.MissionComment{Text: "Third"}) }},
		{"removal", func(m *registry.Mission) { m.Comments = m.Comments[:1] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := mission
			changed.Comments = append([]registry.MissionComment(nil), mission.Comments...)
			tc.edit(&changed)
			projection, err := ProjectMission("Commandem", changed, nil)
			if err != nil {
				t.Fatal(err)
			}
			review, err := planningsync.PreviewProjection(projection.Source, completeBinding(), completeCapabilities(), planningsync.OperationUpdate)
			if err != nil {
				t.Fatal(err)
			}
			if projection.Source.Revision == first.Source.Revision || review.Digest == preview.Digest {
				t.Fatal("omitted comment edit did not invalidate source revision and common review digest")
			}
			if !reflect.DeepEqual(projection.Source.Fields, first.Source.Fields) || !reflect.DeepEqual(review.Writes, preview.Writes) {
				t.Fatal("comment edit changed Planning fields or writes")
			}
		})
	}
}

func TestProjectMissionProjectsIdentifiedTasksAndOmitsOnlyLegacyIdentity(t *testing.T) {
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Stable", Status: "next",
		Tasks: []registry.MissionTask{{Id: "t-11111111", Title: "Ready"}, {Title: "Legacy"}},
	}
	projection, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Omissions) != 1 || projection.Omissions[0].Kind != OmissionTaskIdentity || projection.Omissions[0].Count != 1 {
		t.Fatalf("task omissions = %+v", projection.Omissions)
	}
	if len(projection.Tasks) != 1 || projection.Tasks[0].Ref.ID != "t-11111111" {
		t.Fatalf("identified task sources = %+v", projection.Tasks)
	}
}

func TestIdentifiedTasksProjectThroughReviewedManagedBlockOrChildObject(t *testing.T) {
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Stable", Status: "next",
		Tasks: []registry.MissionTask{
			{Id: "t-11111111", Title: "Review mapping"},
			{Id: "t-22222222", Title: "Preserve state", State: registry.TaskStateAsk},
		},
	}
	projection, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Tasks) != 2 || len(projection.Omissions) != 0 {
		t.Fatalf("projected tasks=%+v omissions=%+v", projection.Tasks, projection.Omissions)
	}
	first := projection.Tasks[0]
	if first.Parent == nil || first.Parent.ID != mission.Id || first.Fields[planningsync.FieldTitle] != mission.Tasks[0].Title || first.Fields[planningsync.FieldStatus] != registry.TaskStatePending || first.Fields[planningsync.FieldOrder] != "1" || !strings.HasPrefix(first.Revision, "sha256:") {
		t.Fatalf("first task source = %+v", first)
	}
	if projection.Tasks[1].Fields[planningsync.FieldStatus] != registry.TaskStateAsk || projection.Tasks[1].Fields[planningsync.FieldOrder] != "2" {
		t.Fatalf("second task source = %+v", projection.Tasks[1])
	}

	managedBinding, managedCaps := taskProjectionFixture(planningsync.ProjectionManagedBlock)
	managed, err := planningsync.PreviewProjection(first, managedBinding, managedCaps, planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if managed.ProjectionMode != planningsync.ProjectionManagedBlock || managed.Container == nil || managed.Container.ID != mission.Id || managed.ContainerField != "body" || len(managed.Writes) != 3 || managed.Blocked {
		t.Fatalf("managed-block review = %+v", managed)
	}

	childBinding, childCaps := taskProjectionFixture(planningsync.ProjectionObject)
	child, err := planningsync.PreviewProjection(first, childBinding, childCaps, planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if child.ProjectionMode != planningsync.ProjectionObject || child.Container != nil || child.ContainerField != "" || len(child.Writes) != 4 || child.Blocked {
		t.Fatalf("child-object review = %+v", child)
	}
	foundParent := false
	for _, write := range child.Writes {
		if write.LocalField == planningsync.FieldParent && write.Value == mission.Id {
			foundParent = true
		}
	}
	if !foundParent {
		t.Fatalf("child parent write = %+v", child.Writes)
	}
	if child.Digest == managed.Digest {
		t.Fatal("managed-block and child-object choices shared an approval digest")
	}

	changed := mission
	changed.Tasks = append([]registry.MissionTask(nil), mission.Tasks...)
	changed.Tasks[0].Done = true
	changedProjection, err := ProjectMission("Commandem", changed, nil)
	if err != nil {
		t.Fatal(err)
	}
	changedPreview, err := planningsync.PreviewProjection(changedProjection.Tasks[0], managedBinding, managedCaps, planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if changedPreview.SourceRevision == managed.SourceRevision || changedPreview.Digest == managed.Digest {
		t.Fatal("task state change did not stale its reviewed projection")
	}
}

func TestProjectMissionRefusesOrdinalOrMissingIdentity(t *testing.T) {
	cases := []struct {
		name     string
		mission  registry.Mission
		campaign []registry.Campaign
		want     string
	}{
		{name: "Mission ordinal is not identity", mission: registry.Mission{Title: "Index 617", Status: "now"}, want: "durable m-xxxxxxxx"},
		{name: "dependency ordinal is not identity", mission: registry.Mission{Id: "m-1234abcd", Title: "Ordinal dependency", DependsOn: []string{"Commandem#616"}}, want: "durable Project@m-xxxxxxxx"},
		{name: "Campaign title without durable parent", mission: registry.Mission{Id: "m-1234abcd", Title: "Child", Campaign: "Release"}, campaign: []registry.Campaign{{Title: "Release"}}, want: "durable c-xxxxxxxx"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ProjectMission("Commandem", tc.mission, tc.campaign); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func completeBinding() planningsync.Binding {
	fields := map[planningsync.Field]string{}
	for _, field := range []planningsync.Field{
		planningsync.FieldTitle, planningsync.FieldDescription, planningsync.FieldStatus,
		planningsync.FieldParent, planningsync.FieldDue, planningsync.FieldPlannedStart,
		planningsync.FieldPlannedEnd, planningsync.FieldPriority, planningsync.FieldEstimate,
		planningsync.FieldDesign,
	} {
		fields[field] = string(field)
	}
	return planningsync.Binding{
		ID: "binding-1", Connection: planningsync.ConnectionRef{Provider: "fake", Account: "account", Profile: "Profile"},
		LocalProject: "Commandem", RemoteContainer: "workspace", Direction: planningsync.DirectionBidirectional,
		Authority: planningsync.AuthorityLocalPrimary,
		Mapping: planningsync.MappingProfile{Version: "v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {
				RemoteKind: "work_item", ProjectionMode: planningsync.ProjectionObject, Fields: fields,
				Relations: map[planningsync.RelationKind]string{planningsync.RelationDependsOn: "depends_on"},
			},
		}},
	}
}

func completeCapabilities() planningsync.Capabilities {
	fields := []string{
		string(planningsync.FieldTitle), string(planningsync.FieldDescription), string(planningsync.FieldStatus),
		string(planningsync.FieldParent), string(planningsync.FieldDue), string(planningsync.FieldPlannedStart),
		string(planningsync.FieldPlannedEnd), string(planningsync.FieldPriority), string(planningsync.FieldEstimate),
		string(planningsync.FieldDesign),
	}
	return planningsync.Capabilities{Provider: "fake", EvidenceRevision: "fixture-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindMission: {
			RemoteKinds: []string{"work_item"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject},
			Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: fields,
			WritableRelations: []string{"depends_on"}, SupportsParent: true,
			PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported},
		},
	}}
}

func taskProjectionFixture(mode planningsync.ProjectionMode) (planningsync.Binding, planningsync.Capabilities) {
	containerField := ""
	remoteKind := "sub_issue"
	fields := map[planningsync.Field]string{
		planningsync.FieldTitle: "title", planningsync.FieldStatus: "state", planningsync.FieldOrder: "position",
	}
	writable := []string{"title", "state", "position", "parent_issue"}
	supportsParent := true
	if mode == planningsync.ProjectionManagedBlock {
		containerField = "body"
		remoteKind = "issue"
		fields = map[planningsync.Field]string{
			planningsync.FieldTitle: "checklist_label", planningsync.FieldStatus: "checked", planningsync.FieldOrder: "checklist_order",
		}
		writable = []string{"body", "checklist_label", "checked", "checklist_order"}
		supportsParent = false
	} else {
		fields[planningsync.FieldParent] = "parent_issue"
	}
	binding := planningsync.Binding{
		ID: "github-task-review", Connection: planningsync.ConnectionRef{Provider: "github", Account: "account", Profile: "profile"},
		LocalProject: "Commandem", RemoteContainer: "owner/repo", Direction: planningsync.DirectionBidirectional,
		Authority: planningsync.AuthorityLocalPrimary,
		Mapping: planningsync.MappingProfile{Version: "github-task-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindTask: {RemoteKind: remoteKind, ProjectionMode: mode, ContainerField: containerField, Fields: fields},
		}},
	}
	caps := planningsync.Capabilities{Provider: "github", EvidenceRevision: "reviewed-fixture", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindTask: {
			RemoteKinds: []string{remoteKind}, ProjectionModes: []planningsync.ProjectionMode{mode}, Operations: []planningsync.Operation{planningsync.OperationUpdate},
			WritableFields: writable, SupportsParent: supportsParent, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported},
		},
	}}
	return binding, caps
}
