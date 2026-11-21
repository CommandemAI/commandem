package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// theaterProject registers name in the (per-test, COMMANDEM_HOME-isolated)
// registry with a real in-repo commandem.toml declaring one [[campaign]]
// whose theater is theater (empty theater = no campaign at all), mirroring
// internal/registry/theater_test.go's theaterWriteProject -- the fixture
// registry.ProjectsInTheater's manifest-fallback actually reads.
func theaterProject(t *testing.T, name, theater string) string {
	t.Helper()
	dir := t.TempDir()
	body := "name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n"
	if theater != "" {
		body += "\n[[campaign]]\ntitle = \"Campaign\"\ntheater = \"" + theater + "\"\n"
	}
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestTheaterWorkspaceResolvesLiveMembers is the design doc's own test
// strategy for synergy #1 ("theater as a workspace"): a theater-scoped
// workspace's FilterProjects/MemberNames output must equal exactly
// registry.ProjectsInTheater's current set, and membership is LIVE -- a
// project that joins the theater AFTER the workspace was created is picked
// up on the next read, with no workspace re-save.
func TestTheaterWorkspaceResolvesLiveMembers(t *testing.T) {
	iso(t)
	theaterProject(t, "clients-ios", "clients")
	theaterProject(t, "clients-android", "clients")
	theaterProject(t, "internal-tools", "internal-only")
	theaterProject(t, "no-theater", "")

	if err := Create(Workspace{Name: "clients-ws", Theater: "clients"}); err != nil {
		t.Fatalf("create theater workspace: %v", err)
	}
	if err := SetActive("clients-ws"); err != nil {
		t.Fatal(err)
	}

	all := projs("clients-ios", "clients-android", "internal-tools", "no-theater")
	got := FilterProjects(all, nil)
	if len(got) != 2 || got[0].Name != "clients-ios" || got[1].Name != "clients-android" {
		t.Fatalf("theater-scoped FilterProjects = %v, want exactly [clients-ios clients-android] (input order preserved)", names(got))
	}

	// MemberNames (the cheap, facts-free broadcast-verb scope) resolves the
	// same live set.
	members := MemberNames()
	if len(members) != 2 || !members["clients-ios"] || !members["clients-android"] {
		t.Fatalf("MemberNames = %v, want exactly {clients-ios, clients-android}", members)
	}

	// MemberNamesReadOnly agrees too.
	roMembers, err := MemberNamesReadOnly()
	if err != nil {
		t.Fatalf("MemberNamesReadOnly: %v", err)
	}
	if len(roMembers) != 2 || !roMembers["clients-ios"] || !roMembers["clients-android"] {
		t.Fatalf("MemberNamesReadOnly = %v, want exactly {clients-ios, clients-android}", roMembers)
	}

	// LIVE, not snapshotted: a brand-new project joining the theater via a
	// FRESH Campaign is picked up with no workspace re-save -- resolve
	// against a project list that now includes it, with the workspace
	// object itself untouched since Create.
	theaterProject(t, "clients-web", "clients")
	all2 := projs("clients-ios", "clients-android", "internal-tools", "no-theater", "clients-web")
	got = FilterProjects(all2, nil)
	if len(got) != 3 {
		t.Fatalf("after a new project joined the theater, FilterProjects = %v, want 3 members (live resolution, no re-save)", names(got))
	}
	foundWeb := false
	for _, p := range got {
		if p.Name == "clients-web" {
			foundWeb = true
		}
	}
	if !foundWeb {
		t.Fatalf("clients-web should be picked up live, got %v", names(got))
	}
}

// TestTheaterWorkspaceUnionsWithExplicitProjects: a Theater-sourced workspace
// may still carry an explicit Projects list; the two sources OR together
// (same precedent as the existing Smartgroup+Projects union), never
// replacing one another.
func TestTheaterWorkspaceUnionsWithExplicitProjects(t *testing.T) {
	iso(t)
	theaterProject(t, "clients-ios", "clients")
	theaterProject(t, "standalone", "")

	if err := Create(Workspace{Name: "mixed", Theater: "clients", Projects: []string{"standalone"}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := SetActive("mixed"); err != nil {
		t.Fatal(err)
	}
	all := projs("clients-ios", "standalone", "unrelated")
	got := FilterProjects(all, nil)
	if len(got) != 2 {
		t.Fatalf("theater+explicit union = %v, want 2 members (clients-ios via theater, standalone explicit)", names(got))
	}
}

// TestTheaterSmartgroupMutuallyExclusive: Create refuses a workspace that
// sets both Theater and Smartgroup -- two dynamic membership sources with no
// defined precedence between them.
func TestTheaterSmartgroupMutuallyExclusive(t *testing.T) {
	iso(t)
	theaterProject(t, "clients-ios", "clients")
	err := Create(Workspace{Name: "bad", Theater: "clients", Smartgroup: "dirty"})
	if err == nil {
		t.Fatal("theater + smartgroup together should be refused")
	}
	if !strings.Contains(err.Error(), "mutually exclusive") {
		t.Errorf("error should name the mutual-exclusion reason, got %q", err.Error())
	}
}

// TestTheaterUnknownRefusedNamingKnownTheaters: Create refuses an unknown
// theater name and names the real, currently-known theaters in the error --
// the same actionable-error discipline `op plan --theater` already applies,
// so a typo is caught immediately instead of silently producing an empty
// workspace.
func TestTheaterUnknownRefusedNamingKnownTheaters(t *testing.T) {
	iso(t)
	theaterProject(t, "clients-ios", "clients")
	theaterProject(t, "internal-tools", "internal-only")

	const unknownTheater = "unknown-fixture"
	err := Create(Workspace{Name: "typo-ws", Theater: unknownTheater})
	if err == nil {
		t.Fatal("an unknown theater name should be refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, unknownTheater) {
		t.Errorf("error should name the bad value, got %q", msg)
	}
	if !strings.Contains(msg, "clients") || !strings.Contains(msg, "internal-only") {
		t.Errorf("error should name the known theaters, got %q", msg)
	}
}

// TestTheaterUnknownWithNoTheatersAtAll: a registry with no theaters declared
// anywhere gets a distinct, still-actionable message (not "known theaters: "
// with an empty, confusing list).
func TestTheaterUnknownWithNoTheatersAtAll(t *testing.T) {
	iso(t)
	err := Create(Workspace{Name: "typo-ws", Theater: "anything"})
	if err == nil {
		t.Fatal("an unknown theater with none declared anywhere should be refused")
	}
	if !strings.Contains(err.Error(), "anything") {
		t.Errorf("error should name the bad value, got %q", err.Error())
	}
}

// TestTheaterMembersDiscloses: the TheaterMembers disclosure primitive
// returns the live resolved set a caller (e.g. `workspace ls --json`) shows
// so an empty result is visible rather than indistinguishable from "nothing
// happened." (A theater can become empty after creation if every member
// project's Campaign is later edited away -- Theater itself is validated
// only at Create, never re-validated, per the live-resolution design.)
func TestTheaterMembersDiscloses(t *testing.T) {
	iso(t)
	theaterProject(t, "clients-ios", "clients")

	got, err := TheaterMembers("clients")
	if err != nil {
		t.Fatalf("TheaterMembers: %v", err)
	}
	if len(got) != 1 || got[0] != "clients-ios" {
		t.Fatalf("TheaterMembers(clients) = %v, want [clients-ios]", got)
	}

	// Empty theater name: nil, nil (not an error, not a lookup).
	got, err = TheaterMembers("")
	if err != nil || got != nil {
		t.Fatalf("TheaterMembers(\"\") = %v, %v, want nil, nil", got, err)
	}

	// A theater that matches no project at all resolves to an empty slice,
	// not an error -- disclosed as genuinely empty, same as
	// registry.ProjectsInTheater's own contract.
	got, err = TheaterMembers("nonexistent")
	if err != nil {
		t.Fatalf("TheaterMembers(nonexistent): %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("TheaterMembers(nonexistent) = %v, want empty", got)
	}
}
