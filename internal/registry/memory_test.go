package registry

// Tests for the `[memory] share` per-project opt-out (D10, 2026-10-15): a
// project controls whether its OWN lessons are eligible to be recalled by
// OTHER projects. MemorySharedOrDefault is the single resolution point, so
// every surface (CLI recall, buildMemorySeed, the MCP recall tool) agrees on
// the same answer for the same project.

import (
	"os"
	"strings"
	"testing"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
)

func boolPtr(b bool) *bool { return &b }

// TestMemorySharedOrDefaultExplicitShareWins pins that an explicit [memory]
// share ALWAYS wins over the derived classification default, in both
// directions (an internal/public project can still opt out; a
// confidential/restricted project can still explicitly opt back in).
func TestMemorySharedOrDefaultExplicitShareWins(t *testing.T) {
	cases := []struct {
		name  string
		cfg   ProjectConfig
		share bool
	}{
		{
			name:  "explicit false on an otherwise-shared (internal) project",
			cfg:   ProjectConfig{Memory: MemoryConfig{Share: boolPtr(false)}},
			share: false,
		},
		{
			name: "explicit true on a confidential project overrides the sensitive default",
			cfg: ProjectConfig{
				Memory:  MemoryConfig{Share: boolPtr(true)},
				Privacy: privacydata.ProjectPolicy{Classification: privacydata.ClassificationConfidential},
			},
			share: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MemorySharedOrDefault(c.cfg); got != c.share {
				t.Errorf("MemorySharedOrDefault = %v, want %v", got, c.share)
			}
		})
	}
}

// TestMemorySharedOrDefaultPrivacySensitiveDefaultsToFalse is the adversarial
// privacy guard the owner's instruction specifically asked for: a project
// whose privacy classification is confidential or restricted -- i.e. marked
// privacy-sensitive via `commandem privacy` -- must default to NOT being
// recalled by other projects when [memory] share is never mentioned at all.
// This is the fail-SAFE direction: silence must mean "hidden", not "shared".
func TestMemorySharedOrDefaultPrivacySensitiveDefaultsToFalse(t *testing.T) {
	sensitive := []privacydata.Classification{
		privacydata.ClassificationConfidential,
		privacydata.ClassificationRestricted,
	}
	for _, c := range sensitive {
		cfg := ProjectConfig{Privacy: privacydata.ProjectPolicy{Classification: c}}
		if got := MemorySharedOrDefault(cfg); got {
			t.Errorf("classification=%s with no explicit share: MemorySharedOrDefault = true, want false (privacy-sensitive must default to NOT shared)", c)
		}
	}
}

// TestMemorySharedOrDefaultOrdinaryProjectDefaultsToTrue is the companion
// case: a project with no privacy table at all, or an explicitly
// public/internal classification, keeps today's behavior -- shared by
// default -- so recall_scope's fleet-wide default (D10) is not silently
// gutted for the overwhelming majority of projects that never touch privacy
// or memory settings.
func TestMemorySharedOrDefaultOrdinaryProjectDefaultsToTrue(t *testing.T) {
	ordinary := []privacydata.Classification{
		"", // no [privacy] table at all
		privacydata.ClassificationPublic,
		privacydata.ClassificationInternal,
	}
	for _, c := range ordinary {
		cfg := ProjectConfig{Privacy: privacydata.ProjectPolicy{Classification: c}}
		if got := MemorySharedOrDefault(cfg); !got {
			t.Errorf("classification=%q with no explicit share: MemorySharedOrDefault = false, want true", c)
		}
	}
}

// TestMemoryManifestFieldsRoundTripPreservesUnknownTables pins that
// `[memory] share` round-trips through the comment-preserving manifest
// writer (ReadManifestFields/WriteManifestFields) the same way `[privacy]`
// does, without disturbing an unrelated table.
func TestMemoryManifestFieldsRoundTripPreservesUnknownTables(t *testing.T) {
	dir := writeManifest(t, `name = "Demo"
working_dir = "."

[attention]
stale_branch_days = 9
`)
	f, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.Memory.Share != nil {
		t.Fatalf("Memory.Share = %v, want nil (absent table)", *f.Memory.Share)
	}
	f.Memory.Share = boolPtr(false)
	if err := WriteManifestFields(dir, f); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Share == nil || *got.Memory.Share != false {
		t.Fatalf("memory.share did not round-trip: %+v", got.Memory)
	}
	raw, _ := os.ReadFile(ManifestPath(dir))
	if !strings.Contains(string(raw), "stale_branch_days = 9") {
		t.Fatalf("unmodeled table was changed:\n%s", raw)
	}

	// Clearing the field removes the line (reverts to the derived default).
	got.Memory.Share = nil
	if err := WriteManifestFields(dir, got); err != nil {
		t.Fatal(err)
	}
	cleared, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Memory.Share != nil {
		t.Fatalf("Memory.Share = %v after clear, want nil", *cleared.Memory.Share)
	}
}
