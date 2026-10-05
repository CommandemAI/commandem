package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestPlanningLegacyIssueRevisionMissionCobraRejectsPriorSourceGuard(t *testing.T) {
	for _, remoteID := range []string{"42", "9001"} {
		t.Run("explicit_target_"+remoteID, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir, request := missionPreviewFixture(t)
			request.Binding.RemoteObject.RemoteID = remoteID
			seedPlanningLegacyIssueOperations(t)

			before, out := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-mission", request)
			if before.MissionSource == nil {
				t.Fatal("actual Cobra preview omitted its registered Mission source")
			}
			assertPlanningLegacyIssueExplicitTarget(t, before.Preview, request.Binding.RemoteObject)
			assertPlanningLegacyIssueOmissionDoesNotPublishNumber(t, before.MissionSource.Omissions)
			if strings.Contains(out, "Legacy task") {
				t.Fatal("Mission source exposed the omitted legacy task's text")
			}
			request.ExpectedSourceRevision = before.MissionSource.Source.Revision
			matching, _ := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-mission", request)
			if matching.Preview.Digest != before.Preview.Digest {
				t.Fatal("matching prior guard changed the common Mission digest")
			}

			replacePlanningLegacyIssue(t, dir)
			code, refused := planningLegacyIssueCommand(t, dir, "--preview-mission", request)
			assertPlanningLegacyIssueStaleRefusal(t, code, refused, "authored Mission source changed or expected revision is invalid")

			unguarded := request
			unguarded.ExpectedSourceRevision = ""
			changed, _ := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-mission", unguarded)
			if changed.MissionSource == nil {
				t.Fatal("fresh Cobra preview omitted its registered Mission source")
			}
			if changed.MissionSource.Source.Revision == before.MissionSource.Source.Revision || changed.Preview.Digest == before.Preview.Digest {
				t.Error("authored Issue 42->43 left the Mission revision or common digest unchanged")
			}
			assertPlanningLegacyIssueExplicitTarget(t, changed.Preview, request.Binding.RemoteObject)
			assertPlanningLegacyIssueOmissionDoesNotPublishNumber(t, changed.MissionSource.Omissions)
			unguarded.ExpectedSourceRevision = changed.MissionSource.Source.Revision
			fresh, _ := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-mission", unguarded)
			if fresh.Preview.Digest != changed.Preview.Digest || !reflect.DeepEqual(fresh.MissionSource, changed.MissionSource) {
				t.Fatal("matching fresh guard changed the authored Mission preview")
			}
			assertPlanningLegacyIssueExplicitTarget(t, fresh.Preview, request.Binding.RemoteObject)
		})
	}
}

func TestPlanningLegacyIssueRevisionTaskCobraKeepsSelectedDigestAndOptionalParentGuard(t *testing.T) {
	for _, remoteID := range []string{"42", "9001"} {
		t.Run("explicit_parent_target_"+remoteID, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir, request := typedTaskPreviewFixture(t)
			request.Binding.RemoteObject.RemoteID = remoteID
			seedPlanningLegacyIssueOperations(t)

			before, beforeText := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-task", request)
			if before.TaskSource == nil {
				t.Fatal("actual Cobra preview omitted selected Task source evidence")
			}
			assertPlanningLegacyIssueExplicitTarget(t, before.Preview, request.Binding.RemoteObject)
			assertPlanningLegacyIssueTaskPrivacy(t, beforeText)
			request.ExpectedSourceRevision = before.TaskSource.Source.Revision
			request.ExpectedMissionRevision = before.TaskSource.ParentRevision
			matching, _ := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-task", request)
			if matching.Preview.Digest != before.Preview.Digest || !reflect.DeepEqual(matching.TaskSource, before.TaskSource) {
				t.Fatal("matching selected and parent guards changed the Task preview")
			}

			replacePlanningLegacyIssue(t, dir)
			code, refused := planningLegacyIssueCommand(t, dir, "--preview-task", request)
			assertPlanningLegacyIssueStaleRefusal(t, code, refused, "authored parent Mission changed or expected revision is invalid")

			// The selected Task was not edited. Omitting only the optional parent
			// guard must retain its prior revision, digest, and explicit target.
			unguardedParent := request
			unguardedParent.ExpectedMissionRevision = ""
			changed, changedText := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-task", unguardedParent)
			if changed.TaskSource == nil {
				t.Fatal("fresh Cobra preview omitted selected Task source evidence")
			}
			if !reflect.DeepEqual(changed.TaskSource.Source, before.TaskSource.Source) || changed.Preview.Digest != before.Preview.Digest {
				t.Fatal("legacy parent Issue edit changed the selected Task source or common digest")
			}
			if changed.TaskSource.ParentRevision == before.TaskSource.ParentRevision {
				t.Error("authored parent Issue 42->43 left the separate parent revision unchanged")
			}
			if !reflect.DeepEqual(changed.TaskSource.ParentOmissions, before.TaskSource.ParentOmissions) {
				t.Fatal("legacy Issue edit changed content-free omission metadata")
			}
			assertPlanningLegacyIssueExplicitTarget(t, changed.Preview, request.Binding.RemoteObject)
			assertPlanningLegacyIssueTaskPrivacy(t, changedText)
			unguardedParent.ExpectedMissionRevision = changed.TaskSource.ParentRevision
			fresh, _ := planningLegacyIssueSuccessfulPreview(t, dir, "--preview-task", unguardedParent)
			if fresh.Preview.Digest != before.Preview.Digest || !reflect.DeepEqual(fresh.TaskSource, changed.TaskSource) {
				t.Fatal("fresh optional parent guard changed the common Task approval scope")
			}
			assertPlanningLegacyIssueExplicitTarget(t, fresh.Preview, request.Binding.RemoteObject)
		})
	}
}

func planningLegacyIssueSuccessfulPreview(t *testing.T, dir, flag string, request any) (planningSyncResponse, string) {
	t.Helper()
	code, output := planningLegacyIssueCommand(t, dir, flag, request)
	var response planningSyncResponse
	if code != 0 || json.Unmarshal([]byte(output), &response) != nil || response.Preview == nil {
		t.Fatalf("positive authored preview refused: flag=%s exit=%d output=%s", flag, code, output)
	}
	return response, output
}

func planningLegacyIssueCommand(t *testing.T, dir, flag string, request any) (int, string) {
	t.Helper()
	manifestPath := filepath.Join(dir, registry.ManifestName)
	manifestBefore, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	supportBefore := planningLegacyIssueSupportFiles(t)
	requestPath := writePlanningSyncFixture(t, "legacy-issue-preview.json", request)
	code, output := execVerb(t, "sync", "planning", flag, requestPath, "--json")
	manifestAfter, err := os.ReadFile(manifestPath)
	if err != nil || !bytes.Equal(manifestBefore, manifestAfter) {
		t.Fatal("preview changed the exact authored manifest bytes")
	}
	if !reflect.DeepEqual(supportBefore, planningLegacyIssueSupportFiles(t)) {
		t.Fatal("preview created or changed registry/operations/support bytes")
	}
	if strings.Contains(output, "operations-must-not-be-read") {
		t.Fatal("preview exposed unrelated operations contents")
	}
	return code, output
}

func seedPlanningLegacyIssueOperations(t *testing.T) {
	t.Helper()
	// Authored previews have no operations-store authority. An opaque existing
	// file must survive both successful and refused source reads untouched.
	path := filepath.Join(os.Getenv("COMMANDEM_HOME"), "collaboration-operations.json")
	if err := os.WriteFile(path, []byte("operations-must-not-be-read\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func planningLegacyIssueSupportFiles(t *testing.T) map[string]string {
	t.Helper()
	root := os.Getenv("COMMANDEM_HOME")
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[relative] = string(raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func replacePlanningLegacyIssue(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, registry.ManifestName)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(raw, []byte("issue = 42\n")) != 1 {
		t.Fatal("Issue-only treatment was not present exactly once in the real fixture")
	}
	changed := bytes.Replace(raw, []byte("issue = 42\n"), []byte("issue = 43\n"), 1)
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
}

func assertPlanningLegacyIssueStaleRefusal(t *testing.T, code int, output, diagnostic string) {
	t.Helper()
	if code != 1 || !strings.Contains(output, diagnostic) || strings.Contains(output, `"preview"`) {
		t.Errorf("stale Issue read guard accepted or misclassified: exit=%d want=%q output=%s", code, diagnostic, output)
	}
	for _, forbidden := range []string{"Authored description", "Identified task", "Legacy task", "operations-must-not-be-read"} {
		if strings.Contains(output, forbidden) {
			t.Errorf("refusal disclosed source or operations content %q", forbidden)
		}
	}
}

func assertPlanningLegacyIssueExplicitTarget(t *testing.T, preview *planningsync.Preview, expected *planningsync.RemoteObjectRef) {
	t.Helper()
	if preview == nil || preview.RemoteObject == nil || !reflect.DeepEqual(preview.RemoteObject, expected) {
		t.Fatalf("authored Issue state inferred or retargeted the explicit bound destination: preview=%+v expected=%+v", preview, expected)
	}
}

func assertPlanningLegacyIssueOmissionDoesNotPublishNumber(t *testing.T, omissions any) {
	t.Helper()
	raw, err := json.Marshal(omissions)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"42", "43", "Authored description", "Identified task", "Legacy task"} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatalf("omission metadata disclosed legacy identity or content %q: %s", forbidden, raw)
		}
	}
}

func assertPlanningLegacyIssueTaskPrivacy(t *testing.T, output string) {
	t.Helper()
	for _, forbidden := range []string{"Authored description", "Legacy task", `"mission_source"`, "operations-must-not-be-read"} {
		if strings.Contains(output, forbidden) {
			t.Fatalf("selected Task preview disclosed omitted parent/sibling content %q", forbidden)
		}
	}
}
