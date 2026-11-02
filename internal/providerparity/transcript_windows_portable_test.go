package providerparity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranscriptWindowsPortableFixtureDeclaration(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "fixtures", "transcript_presentation", "v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	const wantSHA = "d9070db232ec40a6d474277eb276383fd94a3cdf9122798aa6790f0c84e49e8d"
	if len(corpus.Cases) != 16 || hex.EncodeToString(digest[:]) != wantSHA {
		t.Fatal("existing shared16 corpus changed")
	}
	got, err := ResolveTranscriptClientCoverage(TranscriptCondensing, "codex", TranscriptWindowsPreview)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != TranscriptFixtureDeclared || got.CorpusCases != 16 || got.CorpusSHA256 != wantSHA {
		t.Fatalf("WINDOWS_PORTABLE_FIXTURE_MISSING: need only shared16 portable-managed declaration, got %+v", got)
	}
	if got.RuntimeVerified {
		t.Fatal("portable-managed fixture must not verify native/runtime")
	}
	for _, required := range []string{"contract/fixtures/transcript_presentation/v1.json", "windows/Commandem.Client/ChatActivity.cs", "windows/Commandem.Client/Presentation.cs", "windows/Commandem.Tests/ChatActivityGroupingTests.cs"} {
		found := false
		for _, evidence := range got.Evidence {
			found = found || evidence == required
		}
		if !found {
			t.Errorf("portable fixture evidence missing %s", required)
		}
	}
	scope := strings.ToLower(got.Reason + " " + strings.Join(got.Limitations, " "))
	for _, required := range []string{"portable", ".net 10", "macos", "46", "winui", ".net 9", "arm64", "x64", "credential locker", "ui", "provider canary", "unverified"} {
		if !strings.Contains(scope, required) {
			t.Errorf("portable-only scope disclosure missing %q", required)
		}
	}
}

func TestTranscriptWindowsOtherCellsRemainUnverified(t *testing.T) {
	for _, agent := range []string{"claude", "gemini", "local", "antigravity", "grok"} {
		got, err := ResolveTranscriptClientCoverage(TranscriptCondensing, agent, TranscriptWindowsPreview)
		if err != nil || got.Status != TranscriptCoverageUnknown || got.CorpusCases != 0 || got.CorpusSHA256 != "" || got.RuntimeVerified {
			t.Errorf("other agent borrowed Windows portable coverage: %+v, %v", got, err)
		}
	}
	entries := TranscriptClientCoverageMatrix()
	if len(entries) != 42 {
		t.Fatalf("coverage universe changed: %d", len(entries))
	}
	other := make([]TranscriptClientCoverage, 0, 41)
	for _, entry := range entries {
		if entry.RuntimeVerified {
			t.Errorf("fixture metadata claimed runtime: %+v", entry)
		}
		if entry.Agent != "codex" || entry.Client != TranscriptWindowsPreview {
			other = append(other, entry)
		}
	}
	if len(other) != 41 {
		t.Fatal("exactly one target cell must be excluded")
	}
	raw, err := json.Marshal(other)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("WINDOWS_PARITY_OTHER_CELLS_JSON:%s", raw)
}
