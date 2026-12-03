package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

type missionMediaFixtureResponse struct {
	MissionEvidence struct {
		Mission string                        `json:"mission"`
		Files   []missionMediaFixtureArtifact `json:"files"`
	} `json:"mission_evidence"`
}

type missionMediaFixtureArtifact struct {
	Link   string `json:"link"`
	Kind   string `json:"kind"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func TestMissionEvidenceImportsAndListsPrivateScreenshot(t *testing.T) {
	c := newCLI(t)
	const project, mission = "EvidenceDemo", "m-1234abcd"
	dir := c.gitRepo(project)
	foreign := c.gitRepo("OtherEvidenceDemo")
	writeManifest := func(root, name, id string) {
		t.Helper()
		manifest := "name = \"" + name + "\"\n[[mission]]\nid = \"" + id + "\"\ntitle = \"Capture evidence\"\nstatus = \"now\"\n"
		if err := os.WriteFile(filepath.Join(root, registry.ManifestName), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(dir, project, mission)
	writeManifest(foreign, "OtherEvidenceDemo", "m-8765abcd")

	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{B: 255, A: 255})
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, img); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "fixture-private-desktop-name.png")
	if err := os.WriteFile(source, pngBytes.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(pngBytes.Bytes())
	digestHex := hex.EncodeToString(digest[:])
	want := missionMediaFixtureArtifact{
		Link: path.Join("missions", mission, "evidence", "capture-"+digestHex+".png"),
		Kind: "screenshot", Bytes: pngBytes.Len(), SHA256: digestHex,
	}
	run := func(id string, tail ...string) (string, string, int) {
		t.Helper()
		return c.runInDir(dir, append([]string{"evidence", "--mission", id, project, "--json"}, tail...)...)
	}
	assertResult := func(tail ...string) {
		t.Helper()
		out, stderr, code := run(mission, tail...)
		if code != 0 {
			t.Fatalf("Mission evidence import/list exit = %d, want 0: %s", code, stderr)
		}
		if strings.Contains(out+stderr, filepath.Base(source)) {
			t.Fatal("Mission artifact response leaked the original filename")
		}
		var got missionMediaFixtureResponse
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("decode Mission evidence: %v", err)
		}
		if got.MissionEvidence.Mission != mission || len(got.MissionEvidence.Files) != 1 || got.MissionEvidence.Files[0] != want {
			t.Fatalf("Mission evidence = %+v, want one artifact %+v", got.MissionEvidence, want)
		}
	}

	assertResult("--attach", source)
	assertResult("--attach", source) // identical screenshot is listed once
	if stdout, stderr, code := run("m-8765abcd", "--attach", source); code == 0 || stdout != "" || !strings.Contains(stderr, "m-8765abcd") {
		t.Fatalf("foreign Mission attachment: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	wrongType := filepath.Join(t.TempDir(), "wrong-type.png")
	if err := os.WriteFile(wrongType, []byte("plain text is not a PNG"), 0600); err != nil {
		t.Fatal(err)
	}
	if stdout, stderr, code := run(mission, "--attach", wrongType); code == 0 || stdout != "" || stderr == "" {
		t.Fatalf("mismatched input: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	assertResult()
	artifact := supportPath(c.home, filepath.FromSlash(want.Link))
	saved, err := os.ReadFile(artifact)
	if err != nil || !bytes.Equal(saved, pngBytes.Bytes()) {
		t.Fatalf("private stored bytes differ from input or could not be read: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(artifact)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("artifact mode = %o, want 0600", perm)
		}
	}
}
