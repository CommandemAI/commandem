package launcher

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func discFloor(mode string) *Floor {
	return &Floor{
		Mode:        mode,
		Roots:       []string{"/w", "/t"},
		Protected:   []string{"/w/.claude"},
		ReadDenials: []string{"/h/.ssh", "/h/.aws", "/h/.gnupg"},
		Network:     NetworkPin{Mode: "allowlist"},
	}
}

func TestDisclosureGoldenPerMode(t *testing.T) {
	a := claudeFor(t)
	for _, mode := range []string{"plan", "ask", "auto", "custom-auto", "yolo"} {
		lines := Disclose(a, discFloor(mode), agents.ChatOpts{})
		if len(lines) != 2 {
			t.Fatalf("%s: want 2 lines, got %v", mode, lines)
		}
		want := "sandbox: seatbelt (Commandem), claude native sandbox off inside it | mode: " + mode +
			" | writes: 2 roots | network: allowlist | denied reads: 3 | protected: 1"
		if lines[0] != want {
			t.Errorf("%s:\n got %q\nwant %q", mode, lines[0], want)
		}
		if !strings.Contains(lines[1], "claude native sandbox off") {
			t.Errorf("%s: engine fragment missing: %q", mode, lines[1])
		}
	}
}

func TestDisclosureLiftedSaysOff(t *testing.T) {
	f := discFloor("auto")
	f.Lifted = true
	f.Setting = SandboxSetting{Mode: "off", Source: "policy.toml"}
	lines := Disclose(claudeFor(t), f, agents.ChatOpts{})
	if got, want := lines[0], "sandbox: OFF (owner setting policy.toml)"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if strings.Contains(lines[0], "seatbelt") {
		t.Errorf("lifted line claims a wall: %q", lines[0])
	}
}

func TestDisclosureNilFloorAndNoDash(t *testing.T) {
	lines := Disclose(claudeFor(t), nil, agents.ChatOpts{})
	if len(lines) == 0 || !strings.Contains(lines[0], "sandbox:") {
		t.Fatalf("nil floor: %v", lines)
	}
	for _, l := range lines {
		if strings.ContainsAny(l, "\u2014\u2013") {
			t.Errorf("dash in %q", l)
		}
	}
}

// The segment words are wire vocabulary; Swift asserts the same list.
func TestDisclosureVocabMatchesContract(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Segments []string `json:"launcher_disclosure_segments"`
		Nets     []string `json:"launcher_network_modes"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if strings.Join(v.Segments, ",") != strings.Join(DisclosureSegments(), ",") {
		t.Errorf("segments: vocab %v, go %v", v.Segments, DisclosureSegments())
	}
	if strings.Join(v.Nets, ",") != strings.Join(NetworkModes(), ",") {
		t.Errorf("network modes: vocab %v, go %v", v.Nets, NetworkModes())
	}
}
