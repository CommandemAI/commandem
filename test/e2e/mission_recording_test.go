package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestMissionEvidenceImportsFinalizedMP4(t *testing.T) {
	const project, mission = "RecordingEvidenceDemo", "m-7634abce"
	c := newCLI(t)
	dir := c.gitRepo(project)
	manifest := `name = "RecordingEvidenceDemo"
[[mission]]
id = "m-7634abce"
title = "Capture evidence"
status = "now"
`
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(tail ...string) (string, string, int) {
		t.Helper()
		return c.runInDir(dir, append([]string{"evidence", "--mission", mission, project, "--json"}, tail...)...)
	}
	fixture := t.TempDir()
	source := filepath.Join(fixture, "private-recording-path.mp4")
	valid := syntheticMissionMP4()
	if err := os.WriteFile(source, valid, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(valid)
	digestHex := hex.EncodeToString(digest[:])
	want := missionMediaFixtureArtifact{
		Link: path.Join("missions", mission, "evidence", "capture-"+digestHex+".mp4"),
		Kind: "recording", Bytes: len(valid), SHA256: digestHex,
	}
	assertResult := func(tail ...string) {
		t.Helper()
		out, stderr, code := run(tail...)
		if code != 0 {
			t.Fatalf("Mission recording import/list exit = %d, want 0: %s", code, stderr)
		}
		var got missionMediaFixtureResponse
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("decode Mission evidence: %v", err)
		}
		if strings.Contains(out+stderr, filepath.Base(source)) {
			t.Fatal("Mission artifact response leaked the original filename")
		}
		if got.MissionEvidence.Mission != mission || len(got.MissionEvidence.Files) != 1 || got.MissionEvidence.Files[0] != want {
			t.Fatalf("Mission evidence = %+v, want one artifact %+v", got.MissionEvidence, want)
		}
	}
	assertResult("--attach", source)
	assertResult("--attach", source)

	truncated := filepath.Join(fixture, "truncated.mp4")
	if err := os.WriteFile(truncated, valid[:len(valid)-1], 0600); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(fixture, "oversized.mp4")
	if err := os.WriteFile(oversized, valid, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(oversized, (128<<20)+1); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct{ filename, reason string }{
		{truncated, "complete supported MP4"},
		{oversized, "128 MiB"},
	} {
		if stdout, stderr, code := run("--attach", bad.filename); code == 0 || stdout != "" || !strings.Contains(stderr, bad.reason) {
			t.Fatalf("invalid recording: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	}

	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	assertResult()
	artifact := supportPath(c.home, filepath.FromSlash(want.Link))
	saved, err := os.ReadFile(artifact)
	if err != nil || !bytes.Equal(saved, valid) {
		t.Fatalf("private stored bytes differ from input or could not be read: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(artifact), ".recording-*.stage"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("abandoned stages = %v, error = %v", matches, err)
	}
}

// This is a synthetic MP4 box structure, not playable footage. The fixture
// validates import and finalization mechanics without decoding an image.
func syntheticMissionMP4() []byte {
	box := func(kind string, payload []byte) []byte {
		data := make([]byte, 8+len(payload))
		binary.BigEndian.PutUint32(data[:4], uint32(len(data)))
		copy(data[4:8], kind)
		copy(data[8:], payload)
		return data
	}
	ftyp := box("ftyp", []byte("isom\x00\x00\x00\x00isom"))
	handler := make([]byte, 24)
	copy(handler[8:12], "vide")
	moov := box("moov", box("trak", box("mdia", box("hdlr", handler))))
	mdat := box("mdat", []byte{1, 2, 3, 4})
	return append(append(ftyp, moov...), mdat...)
}
