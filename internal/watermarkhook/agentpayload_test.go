package watermarkhook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fixtures below are documentation-derived, not a captured payload: they
// follow each vendor's published hook reference, and no real agent produced
// them. Enabling an adapter needs a real-payload test (see agentpayload.go).

func admitFixture(t *testing.T) (root, file string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(dir, "a.txt")
	if os.WriteFile(file, []byte("x\n"), 0600) != nil {
		t.Fatal("fixture")
	}
	return dir, file
}

func TestAdmitAntigravityWriteToFile(t *testing.T) {
	root, file := admitFixture(t)
	raw := `{"toolCall":{"name":"write_to_file","args":{"TargetFile":"` + file + `","CodeContent":"x"}}}`
	adm, err := admitPayload(root, []byte(raw))
	if err != nil || adm.shape != shapeAntigravity || len(adm.targets) != 1 || adm.targets[0] != file {
		t.Fatalf("antigravity not admitted: %+v %v", adm, err)
	}
}

func TestAdmitGeminiAfterTool(t *testing.T) {
	root, file := admitFixture(t)
	raw := `{"hook_event_name":"AfterTool","tool_name":"write_file","tool_input":{"file_path":"` + file + `","content":"x"},"tool_response":{"llmContent":"ok"}}`
	adm, err := admitPayload(root, []byte(raw))
	if err != nil || adm.shape != shapeGemini || adm.targets[0] != file || adm.event != "AfterTool" {
		t.Fatalf("gemini not admitted: %+v %v", adm, err)
	}
	// A failed response is not scanned.
	bad := strings.Replace(raw, `{"llmContent":"ok"}`, `{"error":{"message":"denied"}}`, 1)
	if _, err := admitPayload(root, []byte(bad)); err == nil {
		t.Fatal("gemini error response admitted")
	}
}

func TestAdmitCodexApplyPatchExtractsEveryAddAndUpdatePath(t *testing.T) {
	root, file := admitFixture(t)
	second := filepath.Join(root, "b.txt")
	if os.WriteFile(second, []byte("y\n"), 0600) != nil {
		t.Fatal("fixture")
	}
	patch := "*** Begin Patch\n*** Add File: b.txt\n+y\n*** Update File: " + file + "\n@@\n-x\n+x\n*** Delete File: gone.txt\n*** End Patch"
	raw := `{"hook_event_name":"PostToolUse","tool_name":"apply_patch","tool_input":{"command":` + jsonString(patch) + `},"tool_response":"Success"}`
	adm, err := admitPayload(root, []byte(raw))
	if err != nil || adm.shape != shapeCodex || len(adm.targets) != 2 || adm.targets[0] != second || adm.targets[1] != file {
		t.Fatalf("codex patch paths wrong: %+v %v", adm, err)
	}
}

func TestAdmitKeepsPathSecurityForEveryShape(t *testing.T) {
	root, file := admitFixture(t)
	outside := filepath.Join(filepath.Dir(root), "outside.txt")
	_ = os.WriteFile(outside, []byte("z"), 0600)
	link := filepath.Join(root, "link.txt")
	_ = os.Symlink(file, link)
	for _, bad := range []string{outside, "../outside.txt", "~/x", link, filepath.Join(root, "missing.txt"), "a\x00b"} {
		bp := jsonString(bad)
		for name, raw := range map[string]string{
			"antigravity": `{"toolCall":{"name":"write_to_file","args":{"TargetFile":` + bp + `}}}`,
			"gemini":      `{"hook_event_name":"AfterTool","tool_name":"write_file","tool_input":{"file_path":` + bp + `}}`,
			"codex":       `{"hook_event_name":"PostToolUse","tool_name":"apply_patch","tool_input":{"command":` + jsonString("*** Update File: "+bad+"\n") + `}}`,
		} {
			if _, err := admitPayload(root, []byte(raw)); err == nil {
				t.Errorf("%s admitted unsafe path %q", name, bad)
			}
		}
	}
	// One unsafe path poisons a multi-file patch.
	mixed := `{"hook_event_name":"PostToolUse","tool_name":"apply_patch","tool_input":{"command":` + jsonString("*** Update File: "+file+"\n*** Add File: ../outside.txt\n") + `}}`
	if _, err := admitPayload(root, []byte(mixed)); err == nil {
		t.Error("patch with one unsafe path was partly admitted")
	}
}

func TestAdmitUnknownShapesAreIgnoredSafely(t *testing.T) {
	root, file := admitFixture(t)
	for name, raw := range map[string]string{
		"empty":            `{}`,
		"array":            `[]`,
		"null toolcall":    `{"toolCall":null}`,
		"antigravity read": `{"toolCall":{"name":"view_file","args":{"TargetFile":"` + file + `"}}}`,
		"gemini read":      `{"hook_event_name":"AfterTool","tool_name":"read_file","tool_input":{"file_path":"` + file + `"}}`,
		"codex shell":      `{"hook_event_name":"PostToolUse","tool_name":"shell","tool_input":{"command":"*** Update File: ` + file + `"}}`,
		"codex no paths":   `{"hook_event_name":"PostToolUse","tool_name":"apply_patch","tool_input":{"command":"nothing"}}`,
		"wrong types":      `{"toolCall":{"name":5,"args":[]}}`,
		"future agent":     `{"event":"after_write","path":"` + file + `"}`,
	} {
		if adm, err := admitPayload(root, []byte(raw)); err == nil || len(adm.targets) != 0 {
			t.Errorf("%s: unknown shape produced targets %+v", name, adm)
		}
	}
}

func TestRejectAmbiguousAntigravityTarget(t *testing.T) {
	raw := `{"toolCall":{"name":"write_to_file","args":{"TargetFile":"/a","TargetFile":"/b"}}}`
	if rejectAmbiguousPayloadSecurity([]byte(raw)) == nil {
		t.Fatal("duplicate TargetFile accepted")
	}
	if rejectAmbiguousPayloadSecurity([]byte(`{"toolCall":{"name":"write_to_file","Name":"x","args":{}}}`)) == nil {
		t.Fatal("case-aliased name accepted")
	}
}
