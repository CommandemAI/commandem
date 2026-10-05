package roadmapsource

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestProjectMissionLegacyIssueRevisionDiscriminatesLinkChanges(t *testing.T) {
	for _, test := range []struct {
		name    string
		before  int
		after   int
		changed bool
	}{
		{"same_positive_link", 42, 42, false},
		{"add_positive_link", 0, 42, true},
		{"remove_positive_link", 42, 0, true},
		{"replace_positive_link", 42, 43, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			mission := legacyIssueRevisionMission()
			mission.Issue = test.before
			before, err := ProjectMission("Commandem", mission, nil)
			if err != nil {
				t.Fatal(err)
			}
			mission.Issue = test.after
			after, err := ProjectMission("Commandem", mission, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := before.Source.Revision != after.Source.Revision; got != test.changed {
				t.Errorf("authored Issue link %d -> %d: source revision changed=%t, want %t (before=%s after=%s)", test.before, test.after, got, test.changed, before.Source.Revision, after.Source.Revision)
			}
			if before.Source.Ref != after.Source.Ref || !reflect.DeepEqual(before.Source.Fields, after.Source.Fields) || !reflect.DeepEqual(before.Source.Parent, after.Source.Parent) || !reflect.DeepEqual(before.Source.Relations, after.Source.Relations) {
				t.Fatal("legacy Issue link edit changed common source identity, fields, parent or relations")
			}
			if len(before.Tasks) != 1 || !reflect.DeepEqual(before.Tasks, after.Tasks) {
				t.Fatal("legacy Issue link edit changed the selected Task source or its revision")
			}

			// The authoring link can stale a local read without retargeting the
			// independently reviewed binding or approving a duplicate create.
			binding := completeBinding()
			binding.RemoteObject = &planningsync.RemoteObjectRef{Source: before.Source.Ref, RemoteKind: "work_item", RemoteID: "42"}
			wantTarget := *binding.RemoteObject
			originalBinding, err := json.Marshal(binding)
			if err != nil {
				t.Fatal(err)
			}
			caps := completeCapabilities()
			caps.Kinds[planningsync.KindMission] = legacyIssueRevisionCreateCapability(caps.Kinds[planningsync.KindMission])
			first, err := planningsync.PreviewProjection(before.Source, binding, caps, planningsync.OperationUpdate)
			if err != nil {
				t.Fatal(err)
			}
			second, err := planningsync.PreviewProjection(after.Source, binding, caps, planningsync.OperationUpdate)
			if err != nil {
				t.Fatal(err)
			}
			if got := first.Digest != second.Digest; got != test.changed {
				t.Errorf("authored Issue link %d -> %d: common preview digest changed=%t, want %t", test.before, test.after, got, test.changed)
			}
			for _, preview := range []planningsync.Preview{first, second} {
				if preview.RemoteObject == nil || *preview.RemoteObject != wantTarget {
					t.Fatalf("authored link inferred or retargeted a reviewed remote object: %+v", preview.RemoteObject)
				}
			}
			if !reflect.DeepEqual(first.Writes, second.Writes) || !reflect.DeepEqual(first.Relations, second.Relations) {
				t.Fatal("legacy link edit changed reviewed field or relation writes")
			}
			if _, err := planningsync.PreviewProjection(after.Source, binding, caps, planningsync.OperationCreate); err == nil || !strings.Contains(err.Error(), "create is refused") {
				t.Fatalf("authored link edit bypassed existing remote ownership: %v", err)
			}
			currentBinding, err := json.Marshal(binding)
			if err != nil || !reflect.DeepEqual(originalBinding, currentBinding) {
				t.Fatal("source preview mutated the reviewed binding")
			}
		})
	}
}

func TestProjectMissionLegacyIssueRevisionPreservesFrozenNoLinkPreimage(t *testing.T) {
	// Frozen pre-change bytes, constructed independently of sourceRevision.
	// They include a real identified Task and an omitted authored comment, so
	// compatibility does not depend on reducing the source to empty metadata.
	const oldPreimage = `{"source":{"ref":{"project":"Commandem","kind":"mission","id":"m-1234abcd"},"revision":"","fields":{"description":"Stable description","status":"now","title":"Stable authoring"}},"omissions":[{"kind":"mission_comments","count":1}],"tasks":[{"id":"t-11111111","title":"Keep task identity","state":"pending"}],"comments":[{"text":"private omitted comment canary","at":"2026-10-05T12:00:00Z"}]}`
	sum := sha256.Sum256([]byte(oldPreimage))
	wantRevision := "sha256:" + hex.EncodeToString(sum[:])
	for _, issue := range []int{0, -1} {
		t.Run("issue_"+strconv.Itoa(issue), func(t *testing.T) {
			mission := legacyIssueRevisionMission()
			mission.Issue = issue
			projection, err := ProjectMission("Commandem", mission, nil)
			if err != nil {
				t.Fatal(err)
			}
			if projection.Source.Revision != wantRevision {
				t.Fatalf("no-link revision changed from frozen old preimage: got %s want %s", projection.Source.Revision, wantRevision)
			}
			t.Logf("frozen original no-link revision: %s", wantRevision)
		})
	}
}

func TestProjectMissionLegacyIssueRevisionExcludesVolatileSyncStamps(t *testing.T) {
	mission := legacyIssueRevisionMission()
	mission.Issue, mission.SyncHash, mission.SyncedAt = 42, "old-sync-stamp", "2026-10-05T12:00:00Z"
	before, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	mission.SyncHash, mission.SyncedAt = "new-sync-stamp", "2026-10-05T12:01:00Z"
	after, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("volatile compatibility-sync stamp changed immutable Planning source evidence")
	}
}

func TestProjectMissionLegacyIssueRevisionKeepsAuthoredLinkOpaque(t *testing.T) {
	mission := legacyIssueRevisionMission()
	mission.Issue = 1000000042
	projection, err := ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, omission := range projection.Omissions {
		if omission.Kind == OmissionRemoteBinding {
			found = omission.Count == 1 && omission.Reason != "" && !strings.Contains(omission.Reason, strconv.Itoa(mission.Issue))
		}
	}
	if !found {
		t.Fatalf("authored remote link lost its content-free ownership omission: %+v", projection.Omissions)
	}
	raw, err := json.Marshal(projection)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"issue"`) || strings.Contains(string(raw), `"legacy_issue"`) || strings.Contains(string(raw), mission.Comments[0].Text) || strings.Contains(string(raw), mission.Comments[0].At) {
		t.Fatal("private hash input became a public projection field or exposed omitted comment content")
	}
	var wire any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if legacyIssueRevisionWireContainsLink(wire, mission.Issue) {
		t.Fatal("authored Issue identity escaped into the public projection")
	}
}

func legacyIssueRevisionMission() registry.Mission {
	return registry.Mission{
		Id: "m-1234abcd", Title: "Stable authoring", Note: "Stable description", Status: "now",
		Tasks:    []registry.MissionTask{{Id: "t-11111111", Title: "Keep task identity"}},
		Comments: []registry.MissionComment{{Text: "private omitted comment canary", At: "2026-10-05T12:00:00Z"}},
	}
}

func legacyIssueRevisionCreateCapability(capability planningsync.KindCapability) planningsync.KindCapability {
	capability.Operations = append([]planningsync.Operation{planningsync.OperationCreate}, capability.Operations...)
	return capability
}

func legacyIssueRevisionWireContainsLink(value any, issue int) bool {
	switch value := value.(type) {
	case float64:
		return value == float64(issue)
	case string:
		return value == strconv.Itoa(issue)
	case map[string]any:
		for _, child := range value {
			if legacyIssueRevisionWireContainsLink(child, issue) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if legacyIssueRevisionWireContainsLink(child, issue) {
				return true
			}
		}
	}
	return false
}
