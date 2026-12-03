package support

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestSaveLoadTOMLRoundTrip writes via SavePreferences and reads back via
// LoadPreferences against a hermetic HOME, proving the TOML file round-trips.
func TestSaveLoadTOMLRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	orig := Preferences{DefaultMode: "plan", WorkerMemLimitMB: 512, Lang: "es", LaneLiveMinutes: 18}
	if err := SavePreferences(orig); err != nil {
		t.Fatalf("save: %v", err)
	}
	// The on-disk file is TOML (not JSON).
	raw, err := os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(raw), `default_mode = "plan"`) {
		t.Errorf("settings.toml is not TOML-shaped:\n%s", raw)
	}
	got, err := LoadPreferences()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	// A save stamps the current schema version (the write-back ceiling needs
	// something to compare against), so the round-tripped value carries it.
	orig.SchemaVersion = CurrentPrefsSchemaVersion
	if !reflect.DeepEqual(got, orig) {
		t.Errorf("round-trip mismatch: got %+v want %+v", got, orig)
	}
}

// TestRolesDemotionModeRoundTrip proves the new demotion-mode preference
// round-trips through settings.toml like the existing roles.* scalars, is
// validated (ask|auto|never; countdown clamped 3-30), and clears back to the
// built-in default (empty/zero) cleanly.
func TestRolesDemotionModeRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	for _, bad := range []Preferences{
		{RolesDemotionMode: "sometimes"},
		{RolesDemotionCountdownSeconds: 2},
		{RolesDemotionCountdownSeconds: 31},
	} {
		if err := SavePreferences(bad); err == nil {
			t.Errorf("expected validation error for %+v", bad)
		}
	}

	orig := Preferences{RolesDemotionMode: "ask", RolesDemotionCountdownSeconds: 15}
	if err := SavePreferences(orig); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(raw), `demotion_mode = "ask"`) ||
		!strings.Contains(string(raw), `demotion_countdown_seconds = 15`) {
		t.Errorf("settings.toml missing written demotion keys:\n%s", raw)
	}
	got, err := LoadPreferences()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.RolesDemotionMode != "ask" || got.RolesDemotionCountdownSeconds != 15 {
		t.Fatalf("round-trip mismatch: got mode=%q seconds=%d", got.RolesDemotionMode, got.RolesDemotionCountdownSeconds)
	}

	// Clearing (empty mode, zero seconds) removes the keys entirely rather
	// than writing an empty/zero line a hand-editor would find confusing.
	got.RolesDemotionMode = ""
	got.RolesDemotionCountdownSeconds = 0
	if err := SavePreferences(got); err != nil {
		t.Fatalf("clear: %v", err)
	}
	raw, err = os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatalf("read after clear: %v", err)
	}
	if strings.Contains(string(raw), "demotion_mode") || strings.Contains(string(raw), "demotion_countdown_seconds") {
		t.Errorf("cleared demotion keys still present:\n%s", raw)
	}
	cleared, err := LoadPreferences()
	if err != nil {
		t.Fatalf("load after clear: %v", err)
	}
	if cleared.RolesDemotionMode != "" || cleared.RolesDemotionCountdownSeconds != 0 {
		t.Fatalf("cleared load mismatch: %+v", cleared)
	}
}

func TestSavePreferencesRoundTripsLimitsAndPreservesUnknownTable(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte("[future]\nkeep = 7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	noNotify := false
	p := Preferences{Limits: LimitsConfig{
		OnExhausted: "failover", WaitMax: "3h", Failover: []string{"model:small"},
		Then: "queue", Notify: &noNotify, Windows: map[string]string{"seven_day": "wait"},
		Near: NearLimitsConfig{Action: "prepare", MaxSignalAge: "90s", DestinationMaxUsedPct: 75,
			Thresholds: map[string]int{"five_hour": 88, "seven_day": 93}},
		Handback: HandbackConfig{Mode: "offer", MaxSignalAge: "3m"},
	}}
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Limits, p.Limits) {
		t.Fatalf("limits mismatch: got %+v want %+v", got.Limits, p.Limits)
	}
	raw, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(string(raw), "[future]\nkeep = 7") || !strings.Contains(string(raw), "[limits.windows]") ||
		!strings.Contains(string(raw), "[limits.near.thresholds]") || !strings.Contains(string(raw), "[limits.handback]") {
		t.Fatalf("settings tables not preserved:\n%s", raw)
	}
}

// TestSaveMinimalFile checks that only the keys actually set are written --
// the omitempty(string)/omitzero(int) tag mix keeps the file clean.
func TestSaveMinimalFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, _ := os.ReadFile(SettingsPath())
	for _, unset := range []string{"worker_mem_limit_mb", "attention_decay_hours", "ntfy_topic", "lang"} {
		if strings.Contains(string(raw), unset) {
			t.Errorf("unset key %q leaked into the file:\n%s", unset, raw)
		}
	}
}

// TestLoadMigratesLegacyJSON confirms a pre-TOML preferences.json is read once
// and rewritten as settings.toml.
func TestLoadMigratesLegacyJSON(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(Dir(), "preferences.json")
	if err := os.WriteFile(legacy, []byte(`{"default_mode":"acceptEdits","lang":"es"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPreferences()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.DefaultMode != "acceptEdits" || got.Lang != "es" {
		t.Errorf("migrated values wrong: %+v", got)
	}
	if _, err := os.Stat(SettingsPath()); err != nil {
		t.Errorf("migration did not write settings.toml: %v", err)
	}
}

func TestLoadPreferences_Missing(t *testing.T) {
	// When the file doesn't exist, LoadPreferences returns zero-value.
	// We can't easily override PrefsPath, so test the behavior of
	// a fresh temp dir by writing/reading directly.
	p := Preferences{}
	if p.DefaultMode != "" {
		t.Errorf("zero Preferences.DefaultMode = %q, want empty", p.DefaultMode)
	}
}

func TestPreferencesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "preferences.json")

	orig := Preferences{DefaultMode: "plan"}
	data, err := json.MarshalIndent(orig, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Preferences
	if err := json.Unmarshal(got, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.DefaultMode != "plan" {
		t.Errorf("DefaultMode = %q, want plan", loaded.DefaultMode)
	}
}

func TestSavePreferences_InvalidMode(t *testing.T) {
	err := SavePreferences(Preferences{DefaultMode: "bogus"})
	if err == nil {
		t.Fatal("expected error for invalid mode")
	}
}

func TestSavePreferences_ValidModes(t *testing.T) {
	// Isolated: this test once saved a near-zero struct into the owner's REAL
	// settings.toml on every `go test ./...`, deleting [roles] and every other
	// key (see guardTestSettingsWrite).
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for mode := range ValidModeNames {
		if err := SavePreferences(Preferences{DefaultMode: mode}); err != nil {
			t.Errorf("valid mode %q rejected: %v", mode, err)
			continue
		}
		got, err := LoadPreferences()
		if err != nil {
			t.Fatal(err)
		}
		if got.DefaultMode != mode {
			t.Errorf("saved mode %q, read back %q", mode, got.DefaultMode)
		}
	}
}

func TestDefaultModeOr(t *testing.T) {
	tests := []struct {
		name     string
		pref     string
		fallback string
		want     string
	}{
		{"empty pref uses fallback", "", "plan", "plan"},
		{"set pref overrides fallback", "dontAsk", "plan", "dontAsk"},
		{"set pref overrides default", "acceptEdits", "default", "acceptEdits"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Preferences{DefaultMode: tt.pref}
			got := p.DefaultModeOr(tt.fallback)
			if got != tt.want {
				t.Errorf("DefaultModeOr(%q) = %q, want %q", tt.fallback, got, tt.want)
			}
		})
	}
}

func TestValidModeNames_Complete(t *testing.T) {
	// Ensure the duplicated mode set covers the expected values. This list
	// itself once drifted alongside the set it checks (both lacked "auto"
	// while --mode accepted it) -- the authoritative pin is now
	// TestPrefsModeNamesLockstep in internal/agents, which compares this
	// set against agents.ValidModes directly.
	expected := []string{"plan", "acceptEdits", "dontAsk", "auto", "bypassPermissions", "default"}
	for _, m := range expected {
		if !ValidModeNames[m] {
			t.Errorf("ValidModeNames missing %q", m)
		}
	}
	if len(ValidModeNames) != len(expected) {
		t.Errorf("ValidModeNames has %d entries, want %d", len(ValidModeNames), len(expected))
	}
}

func TestFocusWindowValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, bad := range []string{"banana", "-5m", "0s"} {
		if err := SavePreferences(Preferences{FocusWindow: bad}); err == nil {
			t.Errorf("focus_window %q: want validation error, got nil", bad)
		}
	}
	if err := SavePreferences(Preferences{FocusWindow: "45m"}); err != nil {
		t.Errorf("focus_window 45m rejected: %v", err)
	}
	p, err := LoadPreferences()
	if err != nil || p.FocusWindow != "45m" {
		t.Errorf("round-trip: got (%q, %v), want (45m, nil)", p.FocusWindow, err)
	}
}

// TestPromoteWindowDefaultValidation mirrors TestFocusWindowValidation for
// the new machine-wide `deploy --promote` window fallback (owner decision
// 2026-10-28).
func TestPromoteWindowDefaultValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, bad := range []string{"banana", "-5m", "0s"} {
		if err := SavePreferences(Preferences{PromoteWindowDefault: bad}); err == nil {
			t.Errorf("promote_window_default %q: want validation error, got nil", bad)
		}
	}
	if err := SavePreferences(Preferences{PromoteWindowDefault: "48h"}); err != nil {
		t.Errorf("promote_window_default 48h rejected: %v", err)
	}
	p, err := LoadPreferences()
	if err != nil || p.PromoteWindowDefault != "48h" {
		t.Errorf("round-trip: got (%q, %v), want (48h, nil)", p.PromoteWindowDefault, err)
	}
}

// Bool prefs had no writer: `prefs power_mode true` reported success and
// persisted NOTHING (2026-07-28 -- "power mode on but still denied").
func TestBoolPrefsPersist(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := SavePreferences(Preferences{
		PowerMode: true, A2AEnabled: true, ChatAllowOverride: true, StashGuardDisabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPreferences()
	if err != nil || !got.PowerMode || !got.A2AEnabled || !got.ChatAllowOverride || !got.StashGuardDisabled {
		t.Fatalf("bools did not round-trip: %+v (err %v)", got, err)
	}
	if err := SavePreferences(Preferences{}); err != nil {
		t.Fatal(err)
	}
	got, _ = LoadPreferences()
	if got.PowerMode || got.A2AEnabled || got.ChatAllowOverride || got.StashGuardDisabled {
		t.Errorf("clearing bools failed: %+v", got)
	}
}

// ApplyEnv is how a settings.toml pref reaches a GUI process (the menubar
// app never sees a shell export). stash_guard_disabled must seed
// COMMANDEM_NO_STASH_GUARD the same way power_mode/a2a_enabled/
// chat_allow_override seed their own env vars.
func TestApplyEnvSeedsStashGuardDisable(t *testing.T) {
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	p := Preferences{StashGuardDisabled: true}
	p.ApplyEnv()
	if got := os.Getenv("COMMANDEM_NO_STASH_GUARD"); got != "1" {
		t.Fatalf("COMMANDEM_NO_STASH_GUARD = %q, want \"1\"", got)
	}
}

func TestApplyEnvLeavesStashGuardArmedByDefault(t *testing.T) {
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	p := Preferences{}
	p.ApplyEnv()
	if got := os.Getenv("COMMANDEM_NO_STASH_GUARD"); got != "" {
		t.Fatalf("COMMANDEM_NO_STASH_GUARD = %q, want unset (guard on by default)", got)
	}
}

// forge is a validated scalar pref (github|none) that round-trips; the global
// [hooks] table parses from hand-edited settings.toml (phase 122).
func TestForgePrefRoundTripAndValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, ok := range []string{"", "github", "none"} {
		if err := SavePreferences(Preferences{Forge: ok}); err != nil {
			t.Errorf("forge=%q rejected: %v", ok, err)
		}
	}
	if err := SavePreferences(Preferences{Forge: "gitea"}); err == nil {
		t.Error("forge=gitea accepted, want a validation error")
	}
	if err := SavePreferences(Preferences{Forge: "none"}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPreferences()
	if err != nil || got.Forge != "none" {
		t.Fatalf("forge did not round-trip: %+v (err %v)", got, err)
	}
}

func TestAgentFormatPrefRoundTripAndValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, ok := range []string{"", "toml", "yaml", "json"} {
		if err := SavePreferences(Preferences{AgentFormat: ok}); err != nil {
			t.Errorf("agent_format=%q rejected: %v", ok, err)
		}
	}
	if err := SavePreferences(Preferences{AgentFormat: "xml"}); err == nil {
		t.Error("agent_format=xml accepted, want a validation error")
	}
	if err := SavePreferences(Preferences{AgentFormat: "yaml"}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPreferences()
	if err != nil || got.AgentFormat != "yaml" {
		t.Fatalf("agent_format did not round-trip: %+v (err %v)", got, err)
	}
	if got.AgentFormatOr("toml") != "yaml" {
		t.Fatalf("AgentFormatOr ignored the set preference: %q", got.AgentFormatOr("toml"))
	}
	if (Preferences{}).AgentFormatOr("toml") != "toml" {
		t.Fatal("AgentFormatOr did not fall back to the built-in default")
	}
}

// The global [hooks] table is hand-editable; a *bool false parses as non-nil
// false (an explicit disable), an absent key stays nil (inherit default).
func TestHooksPrefParse(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	settings := "[hooks]\nmemory_capture_hook = false\n"
	if err := os.MkdirAll(filepath.Dir(SettingsPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if got.Hooks.MemoryCaptureHook == nil || *got.Hooks.MemoryCaptureHook {
		t.Errorf("memory_capture_hook = %v, want non-nil false", got.Hooks.MemoryCaptureHook)
	}
	if got.Hooks.RoadmapPushBinding != nil {
		t.Errorf("roadmap_push_binding = %v, want nil (unset)", got.Hooks.RoadmapPushBinding)
	}
}

// agent_name is the display identity of the fleet orchestrator (default "Admiral").
// It round-trips, defaults via AgentNameOr, and is bounded/single-line.
func TestAgentNameRoundTripAndDefault(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Unset -> the built-in default.
	if got := (Preferences{}).AgentNameOr(); got != DefaultAgentName {
		t.Errorf("AgentNameOr() with empty = %q, want %q", got, DefaultAgentName)
	}

	if err := SavePreferences(Preferences{AgentName: "Rex"}); err != nil {
		t.Fatalf("save agent_name: %v", err)
	}
	raw, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(string(raw), `agent_name = "Rex"`) {
		t.Errorf("agent_name not TOML-shaped:\n%s", raw)
	}
	got, err := LoadPreferences()
	if err != nil || got.AgentName != "Rex" || got.AgentNameOr() != "Rex" {
		t.Fatalf("agent_name did not round-trip: %+v (err %v)", got, err)
	}

	// Clearing removes the key (built-in default applies again).
	if err := SavePreferences(Preferences{}); err != nil {
		t.Fatal(err)
	}
	got, _ = LoadPreferences()
	if got.AgentName != "" || got.AgentNameOr() != DefaultAgentName {
		t.Errorf("clearing agent_name failed: %+v", got)
	}

	// A multi-line or over-long name is rejected (it is chrome, not prose).
	if err := SavePreferences(Preferences{AgentName: "bad\nname"}); err == nil {
		t.Error("multi-line agent_name accepted, want a validation error")
	}
	if err := SavePreferences(Preferences{AgentName: strings.Repeat("x", MaxAgentNameLen+1)}); err == nil {
		t.Error("over-long agent_name accepted, want a validation error")
	}
}

// chat_resume_pick is validated because a typo would silently change WHICH
// conversation the app reopens -- a confusing failure with no error message.
func TestChatResumePickValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, ok := range []string{"", "commandem", "recent"} {
		if err := SavePreferences(Preferences{ChatResumePick: ok}); err != nil {
			t.Errorf("chat_resume_pick=%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"newest", "latest", "x"} {
		if err := SavePreferences(Preferences{ChatResumePick: bad}); err == nil {
			t.Errorf("chat_resume_pick=%q accepted, want a validation error", bad)
		}
	}
}

// TestAttentionExcludeTagsOrDefault pins the tri-state resolver's two
// documented cases, independent of any file I/O: nil (unset) resolves to the
// built-in default; a non-nil slice -- empty or not -- is honored exactly,
// never backfilled with the default even when empty.
func TestAttentionExcludeTagsOrDefault(t *testing.T) {
	if got := AttentionExcludeTagsOrDefault(nil); !reflect.DeepEqual(got, AttentionExcludeTagsDefault) {
		t.Errorf("nil -> %v, want the built-in default %v", got, AttentionExcludeTagsDefault)
	}
	if got := AttentionExcludeTagsOrDefault([]string{}); len(got) != 0 {
		t.Errorf("explicit empty -> %v, want an empty list (exclusion disabled), not the default", got)
	}
	if got := AttentionExcludeTagsOrDefault([]string{"client-a"}); !reflect.DeepEqual(got, []string{"client-a"}) {
		t.Errorf("custom list -> %v, want the configured list verbatim", got)
	}
}

// TestAttentionExcludeTagsDefaultMirrorsSidebarFixtureTag pins the one
// literal this default must never drift from without a human noticing: the
// Swift sidebar's SidebarTree.fixtureTag constant
// (menubar/Sources/CommandemMenuBar/SidebarTree.swift). This workbench is
// Go-only (no Swift edits), so there is no shared contract/vocab.json entry
// or Swift-side lockstep test here -- this assertion plus its doc comment on
// AttentionExcludeTagsDefault are the tripwire: a future rename on either
// side must update both by hand.
func TestAttentionExcludeTagsDefaultMirrorsSidebarFixtureTag(t *testing.T) {
	const swiftSidebarFixtureTag = "research-fixture" // SidebarTree.swift:85 fixtureTag
	if len(AttentionExcludeTagsDefault) != 1 || AttentionExcludeTagsDefault[0] != swiftSidebarFixtureTag {
		t.Fatalf("AttentionExcludeTagsDefault = %v, want exactly [%q] to match the Swift sidebar's fixtureTag",
			AttentionExcludeTagsDefault, swiftSidebarFixtureTag)
	}
}

// TestAttentionExcludeTagsPrefRoundTripAndValidation proves the preference
// round-trips its tri-state through settings.toml (nil absent vs. an
// explicit empty array vs. a real list), rejects a blank-entry list, and
// clears cleanly back to nil (built-in default applies again).
func TestAttentionExcludeTagsPrefRoundTripAndValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Unset: the key is absent from a fresh save with no exclude tags set.
	if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := LoadPreferences()
	if err != nil || got.AttentionExcludeTags != nil {
		t.Fatalf("expected AttentionExcludeTags nil (unset), got %#v (err %v)", got.AttentionExcludeTags, err)
	}

	// A custom list round-trips verbatim.
	if err := SavePreferences(Preferences{AttentionExcludeTags: []string{"client-a", "spike"}}); err != nil {
		t.Fatalf("save custom list: %v", err)
	}
	raw, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(string(raw), `attention_exclude_tags = ["client-a", "spike"]`) {
		t.Errorf("attention_exclude_tags not TOML-shaped:\n%s", raw)
	}
	got, err = LoadPreferences()
	if err != nil || !reflect.DeepEqual(got.AttentionExcludeTags, []string{"client-a", "spike"}) {
		t.Fatalf("custom list did not round-trip: %#v (err %v)", got.AttentionExcludeTags, err)
	}

	// An explicit EMPTY list is distinct from unset: it must persist as a
	// non-nil empty slice, not disappear back to nil.
	if err := SavePreferences(Preferences{AttentionExcludeTags: []string{}}); err != nil {
		t.Fatalf("save explicit empty: %v", err)
	}
	raw, _ = os.ReadFile(SettingsPath())
	if !strings.Contains(string(raw), "attention_exclude_tags = []") {
		t.Errorf("explicit empty list not written as []:\n%s", raw)
	}
	got, err = LoadPreferences()
	if err != nil || got.AttentionExcludeTags == nil || len(got.AttentionExcludeTags) != 0 {
		t.Fatalf("explicit empty list did not round-trip as non-nil empty: %#v (err %v)", got.AttentionExcludeTags, err)
	}

	// A blank-entry list is rejected.
	if err := SavePreferences(Preferences{AttentionExcludeTags: []string{"ok", "  "}}); err == nil {
		t.Error("attention_exclude_tags with a blank entry accepted, want a validation error")
	}

	// Clearing (nil) removes the key entirely -- back to unset/default.
	if err := SavePreferences(Preferences{AttentionExcludeTags: nil}); err != nil {
		t.Fatalf("save nil: %v", err)
	}
	got, err = LoadPreferences()
	if err != nil || got.AttentionExcludeTags != nil {
		t.Fatalf("clearing attention_exclude_tags failed: %#v (err %v)", got.AttentionExcludeTags, err)
	}
}

func TestInterruptsPreference(t *testing.T) {
	if InterruptsOrDefault("") != "approvals" || InterruptsAll("") {
		t.Fatal("default must be approvals")
	}
	if !InterruptsAll(" ALL ") {
		t.Fatal("all must resolve case/space-insensitively")
	}
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := SavePreferences(Preferences{Interrupts: "bogus"}); err == nil {
		t.Fatal("invalid interrupts must be rejected")
	}
	if err := SavePreferences(Preferences{Interrupts: "all"}); err != nil {
		t.Fatal(err)
	}
	p, _ := LoadPreferences()
	if p.Interrupts != "all" {
		t.Fatalf("round trip lost interrupts: %+v", p)
	}
}

func TestApplyEnvSeedsLookoutNudgeDisable(t *testing.T) {
	t.Setenv("COMMANDEM_NO_LOOKOUT_NUDGE", "")
	Preferences{LookoutNudgeDisabled: true}.ApplyEnv()
	if got := os.Getenv("COMMANDEM_NO_LOOKOUT_NUDGE"); got != "1" {
		t.Fatalf("COMMANDEM_NO_LOOKOUT_NUDGE = %q, want \"1\"", got)
	}
}

func TestApplyEnvLeavesLookoutNudgeOnByDefault(t *testing.T) {
	t.Setenv("COMMANDEM_NO_LOOKOUT_NUDGE", "")
	Preferences{}.ApplyEnv()
	if got := os.Getenv("COMMANDEM_NO_LOOKOUT_NUDGE"); got != "" {
		t.Fatalf("COMMANDEM_NO_LOOKOUT_NUDGE = %q, want unset (nudge on by default)", got)
	}
}

func TestLookoutNudgeDisabledRoundTrips(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := SavePreferences(Preferences{LookoutNudgeDisabled: true}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPreferences()
	if err != nil || !got.LookoutNudgeDisabled {
		t.Fatalf("lookout_nudge_disabled did not round-trip: %+v (err %v)", got, err)
	}
	if err := SavePreferences(Preferences{}); err != nil {
		t.Fatal(err)
	}
	if got, err = LoadPreferences(); err != nil || got.LookoutNudgeDisabled {
		t.Fatalf("clearing did not round-trip: %+v (err %v)", got, err)
	}
}

// Stage 6 (Mission m-004f079c): the default shown when NOTHING is saved is Admiral. A value the owner
// saved explicitly, including the old default "Commander", is never rewritten or treated as unset.
func TestAgentNameDefaultIsAdmiralAndASavedCommanderStays(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if got := (Preferences{}).AgentNameOr(); got != "Admiral" {
		t.Fatalf("unset agent_name shows %q, want Admiral", got)
	}
	if err := SavePreferences(Preferences{AgentName: "Commander"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(string(raw), `agent_name = "Commander"`) {
		t.Fatalf("a saved Commander must stay in the file:\n%s", raw)
	}
	got, err := LoadPreferences()
	if err != nil || got.AgentName != "Commander" || got.AgentNameOr() != "Commander" {
		t.Fatalf("saved Commander changed: %+v (err %v)", got, err)
	}
}
