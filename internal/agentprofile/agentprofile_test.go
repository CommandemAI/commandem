package agentprofile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// testStore isolates the support directory (the write guard refuses the real
// one) and roots the store inside it.
func testStore(t *testing.T) *Store {
	t.Helper()
	d := t.TempDir()
	t.Setenv("COMMANDEM_HOME", d)
	return OpenAt(d)
}

func TestAutoNameIsStableAndUnique(t *testing.T) {
	s := testStore(t)
	a, err := s.Ensure("claude-4", "codex-1", "claude-1")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for id, p := range a {
		if p.Name == "" || p.Name == id {
			t.Fatalf("%s got no auto name: %+v", id, p)
		}
		if names[strings.ToLower(p.Name)] {
			t.Fatalf("duplicate auto name %q", p.Name)
		}
		names[strings.ToLower(p.Name)] = true
		if p.Picture.Kind != PictureRobot {
			t.Fatalf("%s picture %+v", id, p.Picture)
		}
	}
	// A second sight, even with more ids and a fresh store handle, keeps names.
	b, err := OpenAt(s.dir).Ensure("claude-4", "gemini-2")
	if err != nil {
		t.Fatal(err)
	}
	if b["claude-4"].Name != a["claude-4"].Name || !b["claude-4"].CreatedAt.Equal(a["claude-4"].CreatedAt) {
		t.Fatalf("name or created_at changed: %+v vs %+v", b["claude-4"], a["claude-4"])
	}
}

func TestAutoNameUsesTheEditableList(t *testing.T) {
	s := testStore(t)
	if _, err := s.SetNames("# crew\nAlpha\nBeta\n\nAlpha\n"); err != nil {
		t.Fatal(err)
	}
	m, _ := s.Ensure("a-1", "a-2", "a-3")
	got := map[string]bool{}
	for _, p := range m {
		got[p.Name] = true
	}
	if !got["Alpha"] || !got["Beta"] || len(got) != 3 {
		t.Fatalf("expected Alpha, Beta and a numbered overflow, got %v", got)
	}
	if err := s.ResetNames(); err != nil {
		t.Fatal(err)
	}
	if _, custom := s.Names(); custom {
		t.Fatal("reset left a custom list")
	}
	if _, err := s.SetNames("# nothing\n\n"); err == nil {
		t.Fatal("an empty list was accepted")
	}
}

func TestRenamePersistsAndRefusesDuplicates(t *testing.T) {
	s := testStore(t)
	m, _ := s.Ensure("claude-4", "codex-1")
	if _, err := s.Rename("claude-4", "Skipper"); err != nil {
		t.Fatal(err)
	}
	p, _ := OpenAt(s.dir).Get("claude-4")
	if p.Name != "Skipper" {
		t.Fatalf("rename did not persist: %+v", p)
	}
	if _, err := s.Rename("codex-1", "skipper"); err == nil {
		t.Fatal("a duplicate name was accepted")
	}
	if _, err := s.Rename("codex-1", " "); err == nil {
		t.Fatal("a blank name was accepted")
	}
	if got, _ := s.Get("codex-1"); got.Name != m["codex-1"].Name {
		t.Fatal("a refused rename changed the name")
	}
}

func TestSetPicture(t *testing.T) {
	s := testStore(t)
	dir := s.dir
	img := filepath.Join(dir, "me.png")
	if err := os.WriteFile(img, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	pic, err := ParsePicture(img)
	if err != nil || pic.Kind != PictureImage {
		t.Fatalf("image spec: %+v %v", pic, err)
	}
	if _, err := ParsePicture("relative.png"); err == nil {
		t.Fatal("relative path accepted")
	}
	if _, err := ParsePicture(filepath.Join(dir, "nope.png")); err == nil {
		t.Fatal("missing file accepted")
	}
	if p, _ := ParsePicture("robot:seed7"); p.Seed != "seed7" {
		t.Fatalf("robot seed: %+v", p)
	}
	s.Ensure("claude-4")
	got, err := s.SetPicture("claude-4", pic)
	if err != nil || got.Picture.Path != img {
		t.Fatalf("set picture: %+v %v", got, err)
	}
}

func TestCorruptFileIsQuarantined(t *testing.T) {
	s := testStore(t)
	if err := os.WriteFile(s.ProfilesPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := s.Ensure("claude-4")
	if err != nil || m["claude-4"].Name == "" {
		t.Fatalf("corrupt file should read as empty: %v %+v", err, m)
	}
	b, err := os.ReadFile(s.ProfilesPath() + ".corrupt")
	if err != nil || string(b) != "{not json" {
		t.Fatalf("corrupt bytes not preserved: %v %q", err, b)
	}
}

func TestNewerSchemaIsReadButNeverRewritten(t *testing.T) {
	s := testStore(t)
	future := `{"schema_version": 9, "future": true, "profiles": {"claude-4": {"id":"claude-4","name":"Kept","picture":{"kind":"robot"},"created_at":"2026-01-01T00:00:00Z"}}}`
	if err := os.WriteFile(s.ProfilesPath(), []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := s.Ensure("claude-4", "codex-1")
	if !errors.Is(err, ErrNewerSchema) || m["claude-4"].Name != "Kept" || m["codex-1"].Name != "codex-1" {
		t.Fatalf("newer schema read: %v %+v", err, m)
	}
	if _, err := s.Rename("claude-4", "Other"); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("rename on newer schema: %v", err)
	}
	if b, _ := os.ReadFile(s.ProfilesPath()); string(b) != future {
		t.Fatal("newer-schema file was rewritten")
	}
}

func TestTagLineFullAndRing(t *testing.T) {
	left := time.Now()
	sq := []*squadron.Squadron{{
		ID: "sq-0827e9d4", Handle: "night-shift", Project: "Harbor", MissionRef: "m-1",
		Members: []squadron.Member{
			{ID: "claude-4", Role: "builder", Agent: "claude", Model: "sonnet", Loadout: "builder-sonnet",
				Account: "work", WorkbenchDir: "/w/commandem-claude-4", Status: squadron.StatusRunning},
			{ID: "codex-1", Agent: "codex", Status: squadron.StatusWaitingOwner},
			{ID: "gemini-1", Status: squadron.StatusDone, LeftAt: &left, LeaveReason: "failed: crash"},
			{ID: "claude-1", Status: squadron.StatusDone},
		},
		PlannedTasks: []squadron.PlannedTask{
			{Ref: "1", ClaimedBy: "claude-4", State: squadron.TaskDone, Check: "go test"},
			{Ref: "2", ClaimedBy: "claude-4", State: squadron.TaskFailed},
		},
	}}
	s := testStore(t)
	profiles, _ := s.Ensure(MemberIDs(sq)...)
	vs := Collect(sq, profiles)
	by := map[string]View{}
	for _, v := range vs {
		by[v.ID] = v
	}
	c := by["claude-4"]
	if c.TagLine != "claude · builder · sonnet · night-shift · builder-sonnet" {
		t.Fatalf("tag line %q", c.TagLine)
	}
	if !strings.Contains(c.Tags.Full(), "Account: work") || !strings.Contains(c.Tags.Full(), "Workbench: commandem-claude-4") {
		t.Fatalf("full tags %q", c.Tags.Full())
	}
	if c.Record.TasksDone != 1 || c.Record.TasksFailed != 1 || c.Record.ChecksReported != 1 || c.Record.Missions[0] != "m-1" {
		t.Fatalf("record %+v", c.Record)
	}
	for id, want := range map[string]string{"claude-4": RingBusy, "codex-1": RingWaiting, "gemini-1": RingFailed, "claude-1": RingIdle} {
		if by[id].Ring != want {
			t.Fatalf("%s ring %q want %q", id, by[id].Ring, want)
		}
	}
	if !c.Matches("agent:claude role:build") || c.Matches("role:reviewer") || !c.Matches("night-shift") || c.Matches("codex") {
		t.Fatal("search by tag misbehaves")
	}
	if _, err := Resolve(vs, "claude"); err == nil {
		t.Fatal("ambiguous pattern resolved")
	}
	if v, err := Resolve(vs, "claude-4"); err != nil || v.ID != "claude-4" {
		t.Fatalf("exact id: %v", err)
	}
	if v, err := Resolve(vs, strings.ToUpper(c.Name)); err != nil || v.ID != "claude-4" {
		t.Fatalf("by name: %v", err)
	}
}

func TestChatLaneIDStableAcrossResumeAndDistinctPerTab(t *testing.T) {
	a := ChatLane{Agent: "claude", Project: "Harbor", PreferenceKey: "Harbor\x01tab:2"}
	resumed := a
	resumed.State = "busy" // a new process and session change nothing that is part of the key
	switched := ChatLane{Agent: "codex", Project: "Harbor", PreferenceKey: "Harbor\x01tab:2"}
	other := ChatLane{Agent: "claude", Project: "Harbor", PreferenceKey: "Harbor\x01tab:3"}
	elsewhere := ChatLane{Agent: "claude", Project: "Docs", PreferenceKey: "Harbor\x01tab:2"}
	if a.ID() != resumed.ID() || a.ID() != switched.ID() {
		t.Fatalf("a tab keeps one id across resume and agent switch: %s %s %s", a.ID(), resumed.ID(), switched.ID())
	}
	if a.ID() == other.ID() || a.ID() == elsewhere.ID() {
		t.Fatal("different tabs or projects must not share an id")
	}
	if !IsAgentID(a.ID()) {
		t.Fatalf("lane id %q is not a valid profile key", a.ID())
	}
	legacy := ChatLane{Agent: "claude", Project: "Harbor"}
	if legacy.ID() == (ChatLane{Agent: "codex", Project: "Harbor"}).ID() {
		t.Fatal("legacy rows without a tab key fall back to project and agent")
	}
}

func TestCollectWithNamesChatLanesOnFirstSight(t *testing.T) {
	s := testStore(t)
	lanes := []ChatLane{{Agent: "claude", Project: "Harbor", PreferenceKey: "k1", State: "awaiting-approval", Account: "work"}}
	profiles, err := s.Ensure(MemberIDsWith(nil, lanes)...)
	if err != nil {
		t.Fatal(err)
	}
	vs := CollectWith(nil, lanes, profiles)
	if len(vs) != 1 || vs[0].Kind != "chat_lane" || vs[0].Name == "" || vs[0].Name == vs[0].ID ||
		vs[0].Ring != RingWaiting || vs[0].Tags.Agent != "claude" || vs[0].Tags.Account != "work" ||
		vs[0].PreferenceKey != "k1" || vs[0].Project != "Harbor" {
		t.Fatalf("chat lane view: %+v", vs)
	}
	again, _ := OpenAt(s.dir).Ensure(MemberIDsWith(nil, lanes)...)
	if again[vs[0].ID].Name != vs[0].Name {
		t.Fatal("the lane's name changed on the second read")
	}
}
