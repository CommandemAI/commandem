package registry

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// theaterWriteProject registers name in the (per-test, COMMANDEM_HOME-
// isolated) registry and, unless manifestTOML is empty, writes an in-repo
// commandem.toml so ProjectCampaigns' manifest-fallback has something real
// to read -- mirroring cmd/commandem/op_test.go's opWriteProject, which
// this package's primitive must stay behaviorally identical to.
func theaterWriteProject(t *testing.T, name string, manifestTOML string) string {
	t.Helper()
	dir := t.TempDir()
	if manifestTOML != "" {
		body := "name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n\n" + manifestTOML
		if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Register(ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestKnownTheatersMultiProjectMembership covers the base case the
// extraction must preserve byte-for-byte: a theater named by Campaigns in
// more than one project appears exactly once, and a project campaign-less
// (no commandem.toml at all) is skipped quietly rather than erroring the
// whole scan.
func TestKnownTheatersMultiProjectMembership(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	theaterWriteProject(t, "clients-ios", "[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n")
	theaterWriteProject(t, "clients-android", "[[campaign]]\ntitle = \"Android App\"\ntheater = \"clients\"\n")
	theaterWriteProject(t, "internal-tools", "[[campaign]]\ntitle = \"Internal Tools\"\ntheater = \"internal-only\"\n")
	// No manifest at all -- Register() still succeeds (WorkingDir need not
	// hold a commandem.toml); ProjectCampaigns must degrade to "no
	// campaigns" rather than erroring the whole KnownTheaters scan.
	theaterWriteProject(t, "no-manifest", "")

	got, err := KnownTheaters()
	if err != nil {
		t.Fatalf("KnownTheaters: %v", err)
	}
	want := []string{"clients", "internal-only"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("KnownTheaters = %v, want %v", got, want)
	}
}

// TestKnownTheatersCaseAndWhitespace pins the exact matching convention
// opKnownTheaters already had before the extraction: trimmed, case-
// insensitively deduplicated, first-seen casing kept.
func TestKnownTheatersCaseAndWhitespace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	// Registered in Name order ("alpha" < "beta"), so alpha's casing/
	// whitespace ("  Clients ") is the first-seen entry.
	theaterWriteProject(t, "alpha", "[[campaign]]\ntitle = \"A\"\ntheater = \"  Clients \"\n")
	theaterWriteProject(t, "beta", "[[campaign]]\ntitle = \"B\"\ntheater = \"CLIENTS\"\n")
	theaterWriteProject(t, "gamma", "[[campaign]]\ntitle = \"C\"\ntheater = \"   \"\n") // whitespace-only: treated as unset

	got, err := KnownTheaters()
	if err != nil {
		t.Fatalf("KnownTheaters: %v", err)
	}
	if len(got) != 1 || got[0] != "Clients" {
		t.Fatalf("KnownTheaters = %v, want exactly [\"Clients\"] (trimmed, first-seen casing, whitespace-only excluded)", got)
	}

	// ProjectsInTheater must match the same way: any casing/whitespace
	// variant of the same theater resolves both members.
	for _, query := range []string{"clients", "Clients", " CLIENTS ", "clients  "} {
		members, err := ProjectsInTheater(query)
		if err != nil {
			t.Fatalf("ProjectsInTheater(%q): %v", query, err)
		}
		want := []string{"alpha", "beta"}
		if !reflect.DeepEqual(members, want) {
			t.Fatalf("ProjectsInTheater(%q) = %v, want %v", query, members, want)
		}
	}
}

// TestProjectsInTheaterIncludesDoneCampaigns: a Campaign's Theater
// membership does not depend on its Status. opCandidates filters by
// MISSION status (now/next), never by Campaign status -- the theater
// scan itself has always counted a "done" Campaign's theater, and the
// extraction must not start filtering it out.
func TestProjectsInTheaterIncludesDoneCampaigns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	theaterWriteProject(t, "shipped", "[[campaign]]\ntitle = \"Done Thing\"\nstatus = \"done\"\ntheater = \"clients\"\n")

	members, err := ProjectsInTheater("clients")
	if err != nil {
		t.Fatalf("ProjectsInTheater: %v", err)
	}
	if !reflect.DeepEqual(members, []string{"shipped"}) {
		t.Fatalf("ProjectsInTheater(clients) = %v, want [shipped] (a done Campaign's theater still counts)", members)
	}

	known, err := KnownTheaters()
	if err != nil {
		t.Fatalf("KnownTheaters: %v", err)
	}
	if !reflect.DeepEqual(known, []string{"clients"}) {
		t.Fatalf("KnownTheaters = %v, want [clients]", known)
	}
}

// TestProjectsInTheaterUnknownTheater: a theater name that matches no
// Campaign anywhere returns an empty slice, not an error -- the cmd layer
// (op plan --theater) is the one that turns "unknown" into an actionable
// error, by cross-checking against KnownTheaters itself; the primitive
// stays a plain, non-erroring lookup.
func TestProjectsInTheaterUnknownTheater(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	theaterWriteProject(t, "clients-ios", "[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n")

	members, err := ProjectsInTheater("nonexistent")
	if err != nil {
		t.Fatalf("ProjectsInTheater(nonexistent): unexpected error: %v", err)
	}
	if len(members) != 0 {
		t.Fatalf("ProjectsInTheater(nonexistent) = %v, want empty", members)
	}

	known, err := KnownTheaters()
	if err != nil {
		t.Fatalf("KnownTheaters: %v", err)
	}
	if !reflect.DeepEqual(known, []string{"clients"}) {
		t.Fatalf("KnownTheaters = %v, want [clients] (nonexistent must never appear)", known)
	}
}

// TestProjectsInTheaterEmptyQuery: an empty/whitespace-only theater name
// matches nothing -- it is not treated as "no filter" (that distinction
// belongs to callers, which decide whether to call this function at all
// when unscoped).
func TestProjectsInTheaterEmptyQuery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	theaterWriteProject(t, "clients-ios", "[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n")

	members, err := ProjectsInTheater("   ")
	if err != nil {
		t.Fatalf("ProjectsInTheater(whitespace): unexpected error: %v", err)
	}
	if len(members) != 0 {
		t.Fatalf("ProjectsInTheater(whitespace) = %v, want empty", members)
	}
}

// TestProjectsInTheaterSkipsProjectWithoutManifest: a registered project
// whose working_dir holds no commandem.toml at all must not error the
// whole scan or spuriously match -- it simply contributes no Campaigns,
// same as opProjectCampaigns' existing LoadManifest-error branch.
func TestProjectsInTheaterSkipsProjectWithoutManifest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	theaterWriteProject(t, "clients-ios", "[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n")
	theaterWriteProject(t, "no-manifest", "")

	members, err := ProjectsInTheater("clients")
	if err != nil {
		t.Fatalf("ProjectsInTheater: %v", err)
	}
	if !reflect.DeepEqual(members, []string{"clients-ios"}) {
		t.Fatalf("ProjectsInTheater(clients) = %v, want [clients-ios] (manifest-less project excluded, not erroring)", members)
	}
}

// TestTheaterOfProjectMultiMembership: a project whose own Campaigns span
// more than one theater reports every one of them, sorted and
// deduplicated, never collapsed to a single value -- partial membership is
// real information a future rollup consumer must see disclosed.
func TestTheaterOfProjectMultiMembership(t *testing.T) {
	cfg := ProjectConfig{
		Campaigns: []Campaign{
			{Title: "A", Theater: "clients"},
			{Title: "B", Theater: "internal-only"},
			{Title: "C", Theater: "Clients"}, // same theater, different casing: dedup'd
			{Title: "D"},                     // no theater: ignored
		},
	}
	got := TheaterOfProject(cfg)
	want := []string{"clients", "internal-only"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TheaterOfProject = %v, want %v", got, want)
	}
}

// TestTheaterOfProjectNoCampaigns: a project with no Campaigns at all (and
// no WorkingDir to fall back to a manifest read) reports no theaters,
// never an error.
func TestTheaterOfProjectNoCampaigns(t *testing.T) {
	got := TheaterOfProject(ProjectConfig{Name: "bare"})
	if len(got) != 0 {
		t.Fatalf("TheaterOfProject(bare) = %v, want empty", got)
	}
}

// TestTheaterOfProjectFallsBackToManifest proves ProjectCampaigns' cache-
// then-manifest-fallback applies here too: a ProjectConfig whose cached
// Campaigns slice is empty (the common case for a value freshly returned
// by Register(), which never populates Campaigns) still resolves its
// theaters from the on-disk commandem.toml.
func TestTheaterOfProjectFallsBackToManifest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	dir := theaterWriteProject(t, "clients-ios", "[[campaign]]\ntitle = \"iOS App\"\ntheater = \"clients\"\n")

	cfg := ProjectConfig{Name: "clients-ios", WorkingDir: dir} // Campaigns deliberately empty
	got := TheaterOfProject(cfg)
	if !reflect.DeepEqual(got, []string{"clients"}) {
		t.Fatalf("TheaterOfProject (manifest fallback) = %v, want [clients]", got)
	}
}

// TestProjectCampaignsPrefersCachedOverManifest: when the ProjectConfig
// ALREADY carries a non-empty cached Campaigns slice (e.g. freshly loaded
// via Load(), which populates it from the same manifest), ProjectCampaigns
// must return that cached value rather than re-reading the manifest --
// matching opProjectCampaigns' original precedence exactly.
func TestProjectCampaignsPrefersCachedOverManifest(t *testing.T) {
	cfg := ProjectConfig{
		Name:       "cached",
		WorkingDir: t.TempDir(), // exists, but holds no commandem.toml
		Campaigns:  []Campaign{{Title: "Cached Campaign", Theater: "clients"}},
	}
	got := ProjectCampaigns(cfg)
	if len(got) != 1 || got[0].Title != "Cached Campaign" {
		t.Fatalf("ProjectCampaigns = %+v, want the cached campaign returned unchanged", got)
	}
}

// theaterWriteLaneProject registers a workbench-tagged lane project (the
// shape `commandem workbench new` produces) sharing baseManifestTOML's
// theater-bearing Campaigns -- a workbench is a COPY of its base
// project's manifest, so its own commandem.toml declares the SAME
// Campaign/theater the base does.
func theaterWriteLaneProject(t *testing.T, name string, manifestTOML string) string {
	t.Helper()
	dir := t.TempDir()
	body := "name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n\n" + manifestTOML
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Register(ProjectConfig{Name: name, WorkingDir: dir, Tags: []string{workbenchlane.Tag}}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestTheaterPrimitivesExcludeWorkbenchLane: found 2026-10-29 (pre-demo
// audit) -- `op plan --theater web-presence` and `recall --scope
// theater:web-presence` counted 6 projects for a theater that
// `roadmap --json`'s theater_progress (which already excludes workbench
// lanes via a different path) correctly counted as 5, because
// ProjectsInTheater/KnownTheaters/TheaterOfProject had no lane exclusion
// at all. A workbench is a COPY of its base project's manifest --
// Campaigns included -- so left unfiltered it always double-counts
// whatever theater its base belongs to. This pins the fix: all three
// primitives must agree with roadmap's existing lane-hiding behavior.
func TestTheaterPrimitivesExcludeWorkbenchLane(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("POLARIS_HOME", "")

	campaignTOML := "[[campaign]]\ntitle = \"Web Presence\"\ntheater = \"web-presence\"\n"
	baseDir := theaterWriteProject(t, "tester-project", campaignTOML)
	laneDir := theaterWriteLaneProject(t, "tester-project-codex-card-baselines", campaignTOML)

	members, err := ProjectsInTheater("web-presence")
	if err != nil {
		t.Fatalf("ProjectsInTheater: %v", err)
	}
	if !reflect.DeepEqual(members, []string{"tester-project"}) {
		t.Fatalf("ProjectsInTheater(web-presence) = %v, want [tester-project] (the workbench lane must be excluded)", members)
	}

	known, err := KnownTheaters()
	if err != nil {
		t.Fatalf("KnownTheaters: %v", err)
	}
	if !reflect.DeepEqual(known, []string{"web-presence"}) {
		t.Fatalf("KnownTheaters = %v, want [web-presence] (still discoverable via the base project alone)", known)
	}

	// TheaterOfProject called directly on the lane's own ProjectConfig
	// (Tags set, Campaigns falling back to its own copied manifest at
	// laneDir) must report no membership at all.
	laneCfg := ProjectConfig{Name: "tester-project-codex-card-baselines", WorkingDir: laneDir, Tags: []string{workbenchlane.Tag}}
	if got := TheaterOfProject(laneCfg); len(got) != 0 {
		t.Fatalf("TheaterOfProject(lane) = %v, want empty (a workbench lane is never a theater member)", got)
	}

	// The base project's own membership is unaffected by the lane's
	// existence.
	baseCfg := ProjectConfig{Name: "tester-project", WorkingDir: baseDir}
	if got := TheaterOfProject(baseCfg); !reflect.DeepEqual(got, []string{"web-presence"}) {
		t.Fatalf("TheaterOfProject(base) = %v, want [web-presence]", got)
	}
}
