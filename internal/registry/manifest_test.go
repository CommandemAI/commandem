package registry

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoadmapTrailingCommentDoesNotPrecedeMissionArray(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	r := Roadmap{Missions: []Mission{{Title: "research", Status: "now"}}}
	if err := WriteRoadmap(dir, r); err != nil {
		t.Fatal(err)
	}
	p := ManifestPath(dir)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n[[mission.comment]]\ntext = \"completed after marker\"\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteRoadmap(dir, Roadmap{Missions: cfg.Missions}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(string(b), "[[mission.comment]]") < strings.Index(string(b), "[[mission]]") {
		t.Fatal("orphaned comment moved ahead of phase array")
	}
	if strings.Count(string(b), "completed after marker") != 1 {
		t.Fatal("comment lost or duplicated")
	}
	if _, err := LoadManifest(dir); err != nil {
		t.Fatal(err)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     ProjectConfig
		wantErr bool
	}{
		{"ok periodic", ProjectConfig{Name: "P", WorkingDir: "/p", CheckCommand: "true"}, false},
		{"ok long-running", ProjectConfig{Name: "P", WorkingDir: "/p", ProcessPattern: "x"}, false},
		{"missing name", ProjectConfig{WorkingDir: "/p", CheckCommand: "true"}, true},
		{"missing working_dir", ProjectConfig{Name: "P", CheckCommand: "true"}, true},
		{"ok observe-only (no mode)", ProjectConfig{Name: "P", WorkingDir: "/p"}, false},
		{"both modes", ProjectConfig{Name: "P", WorkingDir: "/p", CheckCommand: "t", ProcessPattern: "x"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Errorf("Validate() err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestManifestLegacyRetired(t *testing.T) {
	write := func(dir, name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The legacy polaris.toml is RETIRED: it no longer loads, and the failure
	// must NAME the rename rather than reading as "no manifest here" -- a
	// silently unmanaged repo is the failure mode this test exists to prevent.
	t.Run("legacy polaris.toml is retired", func(t *testing.T) {
		dir := t.TempDir()
		write(dir, LegacyManifestName, "name = \"Legacy\"\n")
		if _, err := LoadManifest(dir); err == nil {
			t.Fatal("legacy manifest still loaded; it must be retired")
		} else if !strings.Contains(err.Error(), ManifestName) {
			t.Errorf("error must name the rename target %s, got: %v", ManifestName, err)
		}
		if HasManifest(dir) {
			t.Error("HasManifest must be false for a legacy-only repo")
		}
		if !LegacyManifestNotice(dir) {
			t.Error("LegacyManifestNotice must flag a legacy-only repo")
		}
	})
	// commandem.toml still wins when a stale legacy file sits beside it.
	t.Run("commandem.toml preferred", func(t *testing.T) {
		dir := t.TempDir()
		write(dir, LegacyManifestName, "name = \"Old\"\n")
		write(dir, ManifestName, "name = \"New\"\n")
		cfg, err := LoadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Name != "New" {
			t.Errorf("name = %q, want New (commandem.toml must win)", cfg.Name)
		}
		if got := ManifestPath(dir); filepath.Base(got) != ManifestName {
			t.Errorf("ManifestPath = %q, want basename %s", got, ManifestName)
		}
	})
}

func TestLoadManifest(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, ManifestName)

	t.Run("missing manifest", func(t *testing.T) {
		if _, err := LoadManifest(dir); err == nil {
			t.Error("expected error when commandem.toml absent")
		}
	})

	t.Run("working_dir defaults to repo path", func(t *testing.T) {
		if err := os.WriteFile(manifest,
			[]byte("name = \"Demo\"\ncheck_command = \"true\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadManifest(dir)
		if err != nil {
			t.Fatalf("LoadManifest: %v", err)
		}
		if cfg.Name != "Demo" {
			t.Errorf("name = %q, want Demo", cfg.Name)
		}
		// working_dir omitted -> resolved to the manifest's dir.
		abs, _ := filepath.Abs(dir)
		if cfg.WorkingDir != abs {
			t.Errorf("working_dir = %q, want %q", cfg.WorkingDir, abs)
		}
		if !cfg.IsPeriodic() {
			t.Error("expected periodic mode")
		}
	})

	t.Run("invalid manifest rejected", func(t *testing.T) {
		// Declaring BOTH modes is ambiguous -> Validate fails through
		// LoadManifest. (A no-mode manifest is now valid: observe-only.)
		if err := os.WriteFile(manifest,
			[]byte("name = \"Both\"\ncheck_command = \"true\"\nprocess_pattern = \"x\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadManifest(dir); err == nil {
			t.Error("expected validation error for manifest declaring both modes")
		}
	})

	t.Run("observe-only manifest accepted", func(t *testing.T) {
		// name + working_dir, no mode -> valid (tracked via git/gh/etc.).
		if err := os.WriteFile(manifest,
			[]byte("name = \"Watch\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadManifest(dir); err != nil {
			t.Errorf("observe-only manifest should load: %v", err)
		}
	})
}

func TestRegisterRoundTrip(t *testing.T) {
	// Register writes into Dir(). Isolate it to a temp support dir rather
	// than relying on a unique name + deferred cleanup of the REAL registry
	// -- a Fatal before the defer runs (or a kill) would otherwise leave a
	// stray polaris-spec-test-xyz.toml in the owner's actual project list.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	cfg := ProjectConfig{
		Name:         "polaris-spec-test-xyz",
		WorkingDir:   "/tmp/polaris-spec-test-xyz",
		CheckCommand: "true",
	}
	out, err := Register(cfg)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer os.Remove(out)

	if !strings.HasSuffix(out, "polaris-spec-test-xyz.toml") {
		t.Errorf("unexpected registry path %q", out)
	}
	// Re-loading the whole registry must include it, parsed back equal.
	configs, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var found *ProjectConfig
	for i := range configs {
		if configs[i].Name == cfg.Name {
			found = &configs[i]
			break
		}
	}
	if found == nil {
		t.Fatal("registered project not found on reload")
	}
	if found.WorkingDir != cfg.WorkingDir || !found.IsPeriodic() {
		t.Errorf("round-trip mismatch: %+v", found)
	}

	// Idempotent: re-Register overwrites the same slug, no error.
	if _, err := Register(cfg); err != nil {
		t.Errorf("re-Register should be idempotent, got %v", err)
	}
}

func TestRemove(t *testing.T) {
	// Same isolation as TestRegisterRoundTrip -- Register/Remove write into
	// Dir(), which must not be the owner's real registry.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	cfg := ProjectConfig{
		Name:         "polaris-remove-test-xyz",
		WorkingDir:   "/tmp/polaris-remove-test-xyz",
		CheckCommand: "true",
	}
	out, err := Register(cfg)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	// Defensive cleanup if an assertion fails before Remove runs.
	defer os.Remove(out)

	removed, err := Remove(cfg.Name)
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if removed != out {
		t.Errorf("Remove path = %q, want %q", removed, out)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Error("registry entry should be gone after Remove")
	}

	// Reload must no longer include it.
	configs, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, c := range configs {
		if c.Name == cfg.Name {
			t.Error("removed project still present on reload")
		}
	}

	// Removing a non-existent entry is a clear error, not a panic -- and it
	// must be identifiable as "already absent" (ErrNotRegistered) rather
	// than an opaque error, so a caller for whom that's an acceptable
	// outcome (land --rm re-observing after a concurrent removal) can tell
	// it apart from a real I/O failure without string-matching.
	if _, err := Remove("definitely-not-a-registered-project-123"); err == nil {
		t.Error("Remove of a missing entry should error")
	} else if !errors.Is(err, ErrNotRegistered) {
		t.Errorf("Remove of a missing entry should wrap ErrNotRegistered, got: %v", err)
	}
}

// TestRemoveDriftedFilename pins the bug the ConfigPath rewrite fixed:
// a registry filename can differ from Slug(name) (hand-edited name, or
// a file kept from before a rename). The slug-only Remove silently
// missed those; the name-match fallback must still delete them.
func TestRemoveDriftedFilename(t *testing.T) {
	// Writes a raw registry file directly (not through store.WriteAtomic, so
	// the general test-write guard can't see it) -- isolate explicitly
	// rather than relying on a unique basename + deferred cleanup of the
	// REAL registry dir.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := Dir()
	if dir == "" {
		t.Skip("no registry dir resolvable")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir registry: %v", err)
	}
	// Name slugs to "drift-test-project-zzz" but we materialize it at a
	// DIFFERENT basename, so Slug(name).toml does not exist.
	const name = "Drift Test Project ZZZ"
	driftPath := filepath.Join(dir, "drift-xyz-basename.toml")
	body := "name = \"" + name + "\"\n" +
		"working_dir = \"/tmp/drift-test-project-zzz\"\n" +
		"check_command = \"true\"\n"
	if err := os.WriteFile(driftPath, []byte(body), 0o644); err != nil {
		t.Fatalf("write drifted entry: %v", err)
	}
	defer os.Remove(driftPath) // in case an assertion fails before Remove

	if _, err := os.Stat(filepath.Join(dir, Slug(name)+".toml")); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s.toml should not exist", Slug(name))
	}

	removed, err := Remove(name)
	if err != nil {
		t.Fatalf("Remove(drifted name): %v", err)
	}
	if removed != driftPath {
		t.Errorf("Remove path = %q, want the drifted file %q", removed, driftPath)
	}
	if _, statErr := os.Stat(driftPath); !os.IsNotExist(statErr) {
		t.Error("drifted registry entry should be gone after Remove")
	}
}

// The scaffolded template ships working_dir = ".", and a manifest may use any
// relative path. All must resolve to an ABSOLUTE dir rooted at the project --
// never stored as "." (the bug that produced phantom registry entries with
// working_dir = "." that wedged the agent lock and never showed in the sidebar).
func TestLoadManifestResolvesRelativeWorkingDir(t *testing.T) {
	dir := t.TempDir()
	abs, _ := filepath.Abs(dir)
	manifest := filepath.Join(dir, ManifestName)

	cases := []struct{ body, want string }{
		{"name = \"Dot\"\nworking_dir = \".\"", abs}, // the template default
		{"name = \"Empty\"", abs},                    // omitted
		{"name = \"Sub\"\nworking_dir = \"src\"", filepath.Join(abs, "src")},
	}
	for _, c := range cases {
		if err := os.WriteFile(manifest, []byte(c.body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadManifest(dir)
		if err != nil {
			t.Fatalf("LoadManifest(%q): %v", c.body, err)
		}
		if !filepath.IsAbs(cfg.WorkingDir) {
			t.Errorf("working_dir %q must be absolute", cfg.WorkingDir)
		}
		if cfg.WorkingDir != c.want {
			t.Errorf("body %q -> working_dir %q, want %q", c.body, cfg.WorkingDir, c.want)
		}
	}
}

// TestLoadManifestChecks pins decoding the [[check]] array from a project
// manifest into ProjectConfig.Checks (the synthetic-monitoring schema).
func TestLoadManifestChecks(t *testing.T) {
	dir := t.TempDir()
	manifest := `name = "svc"
working_dir = "/svc"
check_command = "true"

[[check]]
url = "https://api.example.com/health"
expect_status = 200
expect_body = "ok"
ssl_expiry_days = 14

[[check]]
url = "https://example.com/"
`
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(cfg.Checks) != 2 {
		t.Fatalf("checks = %d, want 2", len(cfg.Checks))
	}
	c0 := cfg.Checks[0]
	if c0.URL != "https://api.example.com/health" || c0.ExpectStatus != 200 ||
		c0.ExpectBody != "ok" || c0.SSLExpiryDays != 14 {
		t.Errorf("check[0] = %+v", c0)
	}
	if cfg.Checks[1].URL != "https://example.com/" || cfg.Checks[1].ExpectStatus != 0 {
		t.Errorf("check[1] = %+v (defaults expected)", cfg.Checks[1])
	}
}

// TestLoadManifestForgeAndHooks pins mission-122 parsing: the `forge` scalar and
// the `[hooks]` per-hook *bool table decode off the manifest, and absent =
// zero (nil hooks, empty forge), which the effective-posture resolver treats as
// today's defaults.
func TestLoadManifestForgeAndHooks(t *testing.T) {
	dir := t.TempDir()
	manifest := `name = "svc"
working_dir = "/svc"
forge = "none"

[hooks]
roadmap_push_binding = false
memory_capture_hook = true
`
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if cfg.Forge != "none" {
		t.Errorf("forge = %q, want none", cfg.Forge)
	}
	if cfg.Hooks.RoadmapPushBinding == nil || *cfg.Hooks.RoadmapPushBinding {
		t.Errorf("roadmap_push_binding = %v, want a non-nil false", cfg.Hooks.RoadmapPushBinding)
	}
	if cfg.Hooks.MemoryCaptureHook == nil || !*cfg.Hooks.MemoryCaptureHook {
		t.Errorf("memory_capture_hook = %v, want a non-nil true", cfg.Hooks.MemoryCaptureHook)
	}
	// An unmentioned hook stays nil (unset -> inherit default).
	if cfg.Hooks.TicketStampHook != nil {
		t.Errorf("ticket_stamp_hook = %v, want nil (unset)", cfg.Hooks.TicketStampHook)
	}
}

// A manifest that never mentions forge/hooks decodes to the zero values, so the
// resolver applies today's defaults (github + all hooks enabled).
func TestLoadManifestForgeAbsentDefaults(t *testing.T) {
	dir := t.TempDir()
	manifest := "name = \"svc\"\nworking_dir = \"/svc\"\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if cfg.Forge != "" {
		t.Errorf("absent forge = %q, want empty", cfg.Forge)
	}
	if ForgeOrDefault(cfg.Forge) != ForgeGitHub {
		t.Errorf("ForgeOrDefault(empty) = %q, want github", ForgeOrDefault(cfg.Forge))
	}
	if cfg.Hooks.RoadmapPushBinding != nil || cfg.Hooks.MemoryCaptureHook != nil || cfg.Hooks.TicketStampHook != nil {
		t.Errorf("absent [hooks] should be all-nil, got %+v", cfg.Hooks)
	}
}

// TestRegisterPreservesChecks pins the ENCODE side: `commandem add` writes
// the [[check]] array back out and a reload reads it intact.
func TestRegisterPreservesChecks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := ProjectConfig{
		Name: "svc-checks-roundtrip-xyz", WorkingDir: "/tmp/svc", CheckCommand: "true",
		Checks: []CheckSpec{
			{URL: "https://x/health", ExpectStatus: 200, SSLExpiryDays: 7, Name: "api"},
		},
	}
	if _, err := Register(cfg); err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var found *ProjectConfig
	for i := range got {
		if got[i].Name == cfg.Name {
			found = &got[i]
		}
	}
	if found == nil {
		t.Fatal("registered project not found on reload")
	}
	if len(found.Checks) != 1 {
		t.Fatalf("checks = %d, want 1", len(found.Checks))
	}
	if c := found.Checks[0]; c.URL != "https://x/health" || c.ExpectStatus != 200 ||
		c.SSLExpiryDays != 7 || c.Name != "api" {
		t.Errorf("check round-trip = %+v", c)
	}
}

// TestRemoveByPathGuard pins the safety guard: RemoveByPath only ever
// deletes a .toml directly inside the registry dir, so a malformed or
// empty ConfigPath can never delete an arbitrary file.
func TestRemoveByPathGuard(t *testing.T) {
	dir := Dir()
	if dir == "" {
		t.Skip("no registry dir resolvable")
	}
	// A real file OUTSIDE the registry dir must be refused and survive.
	outside := filepath.Join(t.TempDir(), "not-a-registry-entry.toml")
	if err := os.WriteFile(outside, []byte("name=\"x\"\n"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if _, err := RemoveByPath(outside); err == nil {
		t.Error("RemoveByPath of a path outside the registry dir should error")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("outside file must survive a refused RemoveByPath: %v", err)
	}

	// Empty path and a non-.toml inside the dir are both refused.
	if _, err := RemoveByPath(""); err == nil {
		t.Error("RemoveByPath(\"\") should error")
	}
	if _, err := RemoveByPath(filepath.Join(dir, "not-toml.txt")); err == nil {
		t.Error("RemoveByPath of a non-.toml should error")
	}

	// A well-formed path INSIDE the registry dir that simply doesn't exist
	// is the "already absent" case, not a guard refusal -- it must wrap
	// ErrNotRegistered so a caller can tell the two apart.
	if _, err := RemoveByPath(filepath.Join(dir, "no-such-entry.toml")); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("RemoveByPath of a missing-but-well-formed path should wrap ErrNotRegistered, got: %v", err)
	}
}

func TestSlug(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Demo Bot", "demo-bot"},
		{"Polaris", "polaris"},
		{"a/b__c", "a-b-c"},
		{"  Leading/Trailing  ", "leading-trailing"},
	}
	for _, tc := range tests {
		if got := Slug(tc.in); got != tc.want {
			t.Errorf("Slug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestCampaignCommentsRoundTrip pins the [[campaign.comment]] thread added
// 2026-09-07 (owner: "where are comments for campaigns"). Until then a
// campaign's only note was Why -- a single definition-of-done string, not a
// thread -- so a GOAL could not be annotated while every mission under it could.
func TestCampaignCommentsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	r := Roadmap{
		Campaigns: []Campaign{{
			Title:  "Ship v1",
			Why:    "friends and family",
			Status: "now",
			Comments: []CampaignComment{
				{Text: "scope cut to F&F", At: "2026-09-07T00:00:00Z"},
				{Text: "second thought"},
			},
		}},
		Missions: []Mission{{Title: "a phase", Status: "now", Campaign: "Ship v1"}},
	}
	if err := WriteRoadmap(dir, r); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Campaigns) != 1 {
		t.Fatalf("want 1 milestone, got %d", len(cfg.Campaigns))
	}
	got := cfg.Campaigns[0].Comments
	if len(got) != 2 {
		t.Fatalf("comment thread lost: %+v", got)
	}
	if got[0].Text != "scope cut to F&F" || got[0].At != "2026-09-07T00:00:00Z" {
		t.Errorf("comment 1 mangled: %+v", got[0])
	}
	if got[1].Text != "second thought" || got[1].At != "" {
		t.Errorf("comment 2 mangled (omitempty At): %+v", got[1])
	}
	if len(cfg.Missions) != 1 || cfg.Missions[0].Campaign != "Ship v1" {
		t.Errorf("missions disturbed: %+v", cfg.Missions)
	}
}

// TestDedupeCampaignsKeepsDistinctThreads: two campaigns identical except for
// their comment thread are NOT duplicates. Collapsing them would silently
// destroy one thread, so the thread is part of dedupe identity.
func TestDedupeCampaignsKeepsDistinctThreads(t *testing.T) {
	in := []Campaign{
		{Title: "M", Why: "w", Status: "now", Comments: []CampaignComment{{Text: "one"}}},
		{Title: "M", Why: "w", Status: "now", Comments: []CampaignComment{{Text: "two"}}},
		{Title: "M", Why: "w", Status: "now", Comments: []CampaignComment{{Text: "one"}}},
	}
	if out := dedupeCampaigns(in); len(out) != 2 {
		t.Fatalf("want 2 (true duplicate collapsed, distinct threads kept), got %d: %+v",
			len(out), out)
	}
}

// TestCampaignWithoutCommentsEmitsNothing: the field is additive + omitempty,
// so a campaign with no thread must not grow an empty table in the manifest.
func TestCampaignWithoutCommentsEmitsNothing(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	if err := WriteRoadmap(dir, Roadmap{
		Campaigns: []Campaign{{Title: "Bare", Why: "w", Status: "next", Due: "2026-10-01"}},
	}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "milestone.comment") {
		t.Fatalf("omitempty violated -- emitted an empty comment table:\n%s", b)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Campaigns) != 1 || cfg.Campaigns[0].Comments != nil {
		t.Fatalf("absent thread should stay nil, got %+v", cfg.Campaigns[0])
	}
}

// TestCampaignTheaterRoundTrips is the minimal theater-definition surface
// for Mission 850 P4 (owner decision 5, docs/design-operation-runner.md):
// a Campaign's Theater field is a plain, additive, omitempty TOML field
// that must survive WriteRoadmap -> LoadManifest unchanged, and an unset
// Theater must emit no key at all (an existing manifest round-trips byte-
// equivalent).
func TestCampaignTheaterRoundTrips(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	if err := WriteRoadmap(dir, Roadmap{
		Campaigns: []Campaign{
			{Title: "iOS App", Why: "ship it", Status: "now", Theater: "clients"},
			{Title: "Internal Tools", Why: "keep it running", Status: "now"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Campaigns) != 2 {
		t.Fatalf("want 2 campaigns, got %d: %+v", len(cfg.Campaigns), cfg.Campaigns)
	}
	byTitle := map[string]Campaign{}
	for _, c := range cfg.Campaigns {
		byTitle[c.Title] = c
	}
	if got := byTitle["iOS App"].Theater; got != "clients" {
		t.Errorf("iOS App Theater = %q, want %q", got, "clients")
	}
	if got := byTitle["Internal Tools"].Theater; got != "" {
		t.Errorf("Internal Tools Theater = %q, want empty (unset)", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `theater = ""`) {
		t.Fatalf("omitempty violated -- wrote an empty theater key:\n%s", b)
	}
}

// TestDedupeCampaignsKeepsDistinctTheaters: two campaigns identical except
// for Theater are NOT duplicates -- added alongside the field itself, the
// same discipline TestDedupeCampaignsKeepsDistinctThreads already holds
// for comment threads.
func TestDedupeCampaignsKeepsDistinctTheaters(t *testing.T) {
	in := []Campaign{
		{Title: "M", Why: "w", Status: "now", Theater: "clients"},
		{Title: "M", Why: "w", Status: "now", Theater: "internal-only"},
		{Title: "M", Why: "w", Status: "now", Theater: "clients"},
	}
	if out := dedupeCampaigns(in); len(out) != 2 {
		t.Fatalf("want 2 (true duplicate collapsed, distinct theaters kept), got %d: %+v",
			len(out), out)
	}
}
