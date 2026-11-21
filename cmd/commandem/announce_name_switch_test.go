package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
)

const (
	switchProject = "project1"
	switchOther   = "elsewhere"
)

var (
	keyCodex  = switchProject + "\x01codex-tab"
	keyClaude = switchProject + "\x01claude-tab"
	keyGemini = switchProject + "\x01gemini-tab"
	keyDocs   = switchProject + "\x01docs-tab"
	keyOther  = switchOther + "\x01claude-tab"
)

// switchFixture binds four names in one project and one in another, and
// reports all of them as live. The codex tab is the one that switches.
func switchFixture(t *testing.T) map[string]string {
	t.Helper()
	ownerEyeEligibilityFixture(t)
	names := map[string]string{}
	for label, spec := range map[string][3]string{
		"codex":  {switchProject, "codex", keyCodex},
		"claude": {switchProject, "claude", keyClaude},
		"gemini": {switchProject, "gemini", keyGemini},
		"other":  {switchOther, "claude", keyOther},
	} {
		b, err := announce.EnsureName(spec[0], spec[1], spec[2])
		if err != nil {
			t.Fatal(err)
		}
		names[label] = b.Name
	}
	old := announceLiveLanes
	announceLiveLanes = func() []liveLane {
		return []liveLane{{switchProject, keyCodex}, {switchProject, keyClaude}, {switchProject, keyGemini}, {switchOther, keyOther}}
	}
	t.Cleanup(func() { announceLiveLanes = old })
	return names
}

func noticeCounts(t *testing.T) map[string]int {
	t.Helper()
	records, err := announce.ListNamed()
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, r := range records {
		counts[r.Name]++
	}
	return counts
}

func TestNameSwitchRenamesAndNotifiesSameProjectOnly(t *testing.T) {
	names := switchFixture(t)
	code, out, diag := healthOwnerEyeCaptureCLI(t, "announce", "name", "switch", switchProject, keyCodex, "claude", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, diag)
	}
	var got struct {
		Switch struct {
			Renamed bool   `json:"renamed"`
			Old     string `json:"old"`
			New     string `json:"new"`
		} `json:"switch"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v: %s", err, out)
	}
	newName := names["claude"] + "-2"
	if !got.Switch.Renamed || got.Switch.Old != names["codex"] || got.Switch.New != newName {
		t.Fatalf("switch result %+v, want %s -> %s", got.Switch, names["codex"], newName)
	}
	// The old name still routes, as an alias of the new one.
	if b, err := announce.LookupName(names["codex"]); err != nil || b.AliasFor != newName {
		t.Fatalf("old alias must route to the new name: %+v %v", b, err)
	}
	counts := noticeCounts(t)
	if counts[newName] != 1 || counts[names["claude"]] != 1 || counts[names["gemini"]] != 1 {
		t.Fatalf("renamed tab and each other same-project lane get exactly one note: %v", counts)
	}
	if counts[names["other"]] != 0 {
		t.Fatalf("a lane in another project must get nothing: %v", counts)
	}
	records, _ := announce.ListNamed()
	for _, r := range records {
		if r.Name == newName && !strings.Contains(r.Message, "This tab is now @"+newName) {
			t.Errorf("self note text: %q", r.Message)
		}
		if r.Name == names["gemini"] && !strings.Contains(r.Message, "@"+names["codex"]+" is now @"+newName) {
			t.Errorf("other-lane note text: %q", r.Message)
		}
	}
	// Running it again for the same switch changes nothing and adds no notes.
	code, _, _ = healthOwnerEyeCaptureCLI(t, "announce", "name", "switch", switchProject, keyCodex, "claude", "--json")
	if code != 0 {
		t.Fatalf("second switch exit %d", code)
	}
	if again := noticeCounts(t); again[newName] != 1 || again[names["gemini"]] != 1 {
		t.Fatalf("a repeat must not post again: %v", again)
	}
}

func TestNameSwitchACPPresetsKeepOldAliases(t *testing.T) {
	for _, preset := range []string{"copilot", "opencode", "cursor"} {
		t.Run(preset, func(t *testing.T) {
			switchFixture(t)
			occupied, err := announce.EnsureName(switchProject, "acp:"+preset, switchProject+"\x01occupied")
			if err != nil || occupied.Name != switchProject+"-"+preset {
				t.Fatalf("preset allocation: %+v, %v", occupied, err)
			}
			old, err := announce.EnsureName(switchProject, "local", switchProject+"\x01switching")
			if err != nil {
				t.Fatal(err)
			}
			code, out, diag := healthOwnerEyeCaptureCLI(t, "announce", "name", "switch", old.Project, old.PreferenceKey, "acp:"+preset, "--json")
			want := occupied.Name + "-2"
			alias, err := announce.LookupName(old.Name)
			if code != 0 || err != nil || alias.AliasFor != want || alias.PreferenceKey != old.PreferenceKey {
				t.Fatalf("want old name to route to %s: exit=%d, alias=%+v, err=%v, output=%s %s", want, code, alias, err, out, diag)
			}
		})
	}
}

func TestNameSwitchLeavesNamesWithoutAProviderWord(t *testing.T) {
	ownerEyeEligibilityFixture(t)
	b, err := announce.EnsureName(switchProject, "docs", keyDocs)
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ := healthOwnerEyeCaptureCLI(t, "announce", "name", "switch", switchProject, keyDocs, "claude", "--json")
	if code != 0 || !strings.Contains(out, `"renamed": false`) {
		t.Fatalf("no provider word must be a no-op: %d %s", code, out)
	}
	if now, _ := announce.ListNames(); len(now) != 1 || now[0].Name != b.Name {
		t.Fatalf("names changed: %+v", now)
	}
	if len(noticeCounts(t)) != 0 {
		t.Fatal("no notes may be posted")
	}
}

func TestNameSwitchToTheSameProviderIsANoOp(t *testing.T) {
	names := switchFixture(t)
	code, out, _ := healthOwnerEyeCaptureCLI(t, "announce", "name", "switch", switchProject, keyClaude, "claude", "--json")
	if code != 0 || !strings.Contains(out, `"renamed": false`) {
		t.Fatalf("same provider: %d %s", code, out)
	}
	if b, _ := announce.LookupName(names["claude"]); b.AliasFor != "" || len(noticeCounts(t)) != 0 {
		t.Fatalf("nothing may change: %+v %v", b, noticeCounts(t))
	}
}

func TestNameSwitchDryRunWritesNothing(t *testing.T) {
	names := switchFixture(t)
	code, out, _ := healthOwnerEyeCaptureCLI(t, "announce", "name", "switch", switchProject, keyCodex, "claude", "--dry-run", "--json")
	if code != 0 || !strings.Contains(out, `"dry_run": true`) || !strings.Contains(out, names["claude"]+"-2") {
		t.Fatalf("dry run must show the plan: %d %s", code, out)
	}
	if b, _ := announce.LookupName(names["codex"]); b.AliasFor != "" || len(noticeCounts(t)) != 0 {
		t.Fatal("dry run wrote something")
	}
}

func TestNameSwitchIsRefusedInsideAnAgentRunOrPlugin(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			names := switchFixture(t)
			t.Setenv(marker, "1")
			code, _, diag := healthOwnerEyeCaptureCLI(t, "announce", "name", "switch", switchProject, keyCodex, "claude")
			if code == 0 || !strings.Contains(diag, "refused") {
				t.Fatalf("must be refused: %d %q", code, diag)
			}
			if b, _ := announce.LookupName(names["codex"]); b.AliasFor != "" || len(noticeCounts(t)) != 0 {
				t.Fatal("a refused switch changed state")
			}
		})
	}
}
