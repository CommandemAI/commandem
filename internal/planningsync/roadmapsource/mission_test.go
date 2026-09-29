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

func TestProjectMissionDistinguishesTaskIdentityFromTaskMapping(t *testing.T) {
	mission := registry.Mission{
		Id: "m-1234abcd", Title: "Stable", Status: "next",
		Tasks: []registry.MissionTask{{Id: "t-11111111", Title: "Ready"}, {Title: "Legacy"}},
	}
	projection, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Omissions) != 2 || projection.Omissions[0].Kind != OmissionTaskIdentity || projection.Omissions[0].Count != 1 || projection.Omissions[1].Kind != OmissionTaskMapping || projection.Omissions[1].Count != 1 {
		t.Fatalf("task omissions = %+v", projection.Omissions)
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
