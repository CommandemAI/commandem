package agentdef

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Agent Builder editor (Mission m-ad137ec2, round 2). The editor saves through
// PatchProject and validates an UNSAVED draft through PatchPreview, so these
// pin: the new keys (team role, outcome/schedule, capability list) rewrite in
// place in every encoding without touching comments/unknown fields; a preview
// writes nothing yet refuses exactly what the save would; and an invalid
// result never reaches disk.

func editorPatch() ScalarPatch {
	return ScalarPatch{
		"persona.role":             "reviewer",
		"properties.outcome.goal":  "Every finding is cited",
		"properties.outcome.gate":  ".commandem/gates/reviewer.json",
		"properties.schedule.cron": "0 9 * * 1",
		"properties.schedule.mode": "stage",
		"tools.allow":              []string{"read", "grep"},
	}
}

func checkEditorResult(t *testing.T, def Definition) {
	t.Helper()
	if def.Persona == nil || def.Persona.Role != "reviewer" {
		t.Fatalf("persona.role not applied: %+v", def.Persona)
	}
	if o := def.Properties.Outcome; o == nil || o.Goal != "Every finding is cited" || o.Gate != ".commandem/gates/reviewer.json" {
		t.Fatalf("outcome not applied: %+v", def.Properties.Outcome)
	}
	if sc := def.Properties.Schedule; sc == nil || sc.Cron != "0 9 * * 1" || sc.Mode != "stage" {
		t.Fatalf("schedule not applied: %+v", def.Properties.Schedule)
	}
	if !reflect.DeepEqual(def.Tools.Allow, []string{"read", "grep"}) {
		t.Fatalf("tools.allow not applied: %v", def.Tools.Allow)
	}
}

func TestEditorPatchTOMLKeepsCommentsAndUnknownFields(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProject("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", editorPatch()); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	checkEditorResult(t, doc.Definition)
	for _, keep := range []string{"# owner comment stays byte-for-byte", `future_root = "preserve"`, `future_model = "preserve this too"`, "list = [1, 2, 3]"} {
		if !strings.Contains(string(doc.Data), keep) {
			t.Fatalf("lost %q:\n%s", keep, doc.Data)
		}
	}
}

func TestEditorPatchYAMLKeepsComments(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProjectFormat("reviewer", []byte(yamlFixture), FormatYAML); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", editorPatch()); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	checkEditorResult(t, doc.Definition)
	for _, keep := range []string{"# owner comment stays byte-for-byte", "# inline note", "# pinned on purpose"} {
		if !strings.Contains(string(doc.Data), keep) {
			t.Fatalf("lost %q:\n%s", keep, doc.Data)
		}
	}
	if filepath.Ext(doc.Path) != ".yaml" {
		t.Fatalf("edit converted the encoding: %s", doc.Path)
	}
}

func TestEditorPatchJSON(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	src := `{"schema":"commandem.agent","version":1,"name":"Reviewer","slug":"reviewer"}`
	if err := st.SaveProjectFormat("reviewer", []byte(src), FormatJSON); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", editorPatch()); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	checkEditorResult(t, doc.Definition)
}

// Replacing an EXISTING list must work, not only creating one.
func TestEditorPatchReplacesExistingToolList(t *testing.T) {
	src := strings.Replace(coreFixture, "[permissions]", "[tools]\nallow = [\"read\", \"bash\", \"edit\"]\n\n[permissions]", 1)
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProject("reviewer", []byte(src)); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"tools.allow": []string{"grep"}}); err != nil {
		t.Fatal(err)
	}
	doc, _ := st.LoadProject("reviewer")
	if !reflect.DeepEqual(doc.Definition.Tools.Allow, []string{"grep"}) {
		t.Fatalf("list not replaced: %v", doc.Definition.Tools.Allow)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"tools.allow": []string{}}); err != nil {
		t.Fatal(err)
	}
	doc, _ = st.LoadProject("reviewer")
	if len(doc.Definition.Tools.Allow) != 0 {
		t.Fatalf("list not cleared: %v", doc.Definition.Tools.Allow)
	}
}

func TestPatchPreviewWritesNothingButRefusesLikeTheSave(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProject("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "reviewer.toml")

	def, changed, err := st.PatchPreview("reviewer", editorPatch())
	if err != nil || !changed {
		t.Fatalf("preview: changed=%v err=%v", changed, err)
	}
	checkEditorResult(t, def)
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, []byte(coreFixture)) {
		t.Fatal("preview wrote to the source")
	}

	// An unknown capability is invalid: both preview and save refuse it, and
	// the source is untouched.
	bad := ScalarPatch{"tools.allow": []string{"read", "teleport"}}
	if _, _, err := st.PatchPreview("reviewer", bad); err == nil || !strings.Contains(err.Error(), "teleport") {
		t.Fatalf("preview accepted an unknown capability: %v", err)
	}
	if err := st.PatchProject("reviewer", bad); err == nil {
		t.Fatal("save accepted an unknown capability")
	}
	// A schedule that is not stage-only is invalid.
	if _, _, err := st.PatchPreview("reviewer", ScalarPatch{"properties.schedule.cron": "* * * * *", "properties.schedule.mode": "run"}); err == nil {
		t.Fatal("preview accepted a non-stage schedule")
	}
	got, _ = os.ReadFile(path)
	if !bytes.Equal(got, []byte(coreFixture)) {
		t.Fatal("a refused edit modified the source")
	}

	// A no-op preview reports unchanged.
	if _, changed, err := st.PatchPreview("reviewer", ScalarPatch{"description": "Before"}); err != nil || changed {
		t.Fatalf("no-op preview: changed=%v err=%v", changed, err)
	}
}

func TestPatchRejectsBadlyTypedSliceValues(t *testing.T) {
	st := OpenProjectAt(t.TempDir())
	if err := st.SaveProject("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	for _, p := range []ScalarPatch{
		{"tools.allow": "read"},
		{"tools.allow": []int{1}},
		{"persona.role": true},
	} {
		if err := st.PatchProject("reviewer", p); !errors.Is(err, ErrUnsupportedEdit) {
			t.Fatalf("patch %v accepted: %v", p, err)
		}
	}
}
