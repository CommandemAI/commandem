package roadmap

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"testing"
)

func TestParseRef(t *testing.T) {
	cases := []struct {
		in   string
		want MissionRef
		ok   bool
	}{
		{"commandem#175", MissionRef{Project: "commandem", N: 175}, true},
		{"climber#1", MissionRef{Project: "climber", N: 1}, true},
		{"my-proj#42", MissionRef{Project: "my-proj", N: 42}, true},
		{"a#b#3", MissionRef{Project: "a#b", N: 3}, true}, // split on the LAST '#'
		{"commandem", MissionRef{}, false},                // no '#'
		{"commandem#", MissionRef{}, false},               // no index
		{"#5", MissionRef{}, false},                       // empty project
		{"commandem#0", MissionRef{}, false},              // 1-based: 0 is invalid
		{"commandem#-2", MissionRef{}, false},             // negative
		{"commandem#x", MissionRef{}, false},              // non-numeric
		{"commandem#1x", MissionRef{}, false},             // trailing junk
	}
	for _, c := range cases {
		got, ok := ParseRef(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ParseRef(%q) = (%+v, %v), want (%+v, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestMissionRefStringAndDeepLink(t *testing.T) {
	r := MissionRef{Project: "commandem", N: 175}
	if r.String() != "commandem#175" {
		t.Errorf("String = %q", r.String())
	}
	if r.DeepLink() != "commandem://roadmap/commandem/175" {
		t.Errorf("DeepLink = %q", r.DeepLink())
	}
	// Round-trips through ParseRef.
	back, ok := ParseRef(r.String())
	if !ok || back != r {
		t.Errorf("round trip failed: %+v %v", back, ok)
	}
}

func TestParseRefIDForm(t *testing.T) {
	for _, input := range []string{"demo@m-12abcdef", "a@b@m-01234567", "a#b@m-01234567"} {
		ref, ok := ParseRef(input)
		if !ok || ref.String() != input || ref.ID == "" {
			t.Fatalf("ParseRef(%q) = %+v, %v", input, ref, ok)
		}
		if got := ref.DeepLink(); got != "commandem://roadmap/"+ref.Project+"/"+ref.ID {
			t.Fatalf("DeepLink = %q", got)
		}
	}
	for _, input := range []string{"@m-12345678", "demo@m-ABCDEF12", "demo@m-1234567", "demo@m-123456789", "demo@m-1234567g", "demo@"} {
		if _, ok := ParseRef(input); ok {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestResolveByIDSurvivesInsert(t *testing.T) {
	missions := []registry.Mission{{Id: "m-12345678", Title: "Original"}}
	ref := MissionRef{Project: "demo", ID: missions[0].Id}
	for _, want := range []int{0, 1} {
		i, ok := ref.Resolve(missions)
		if !ok || i != want || missions[i].Title != "Original" {
			t.Fatalf("Resolve = %d, %v", i, ok)
		}
		missions = append([]registry.Mission{{Id: "m-abcdef12", Title: "Inserted"}}, missions...)
	}
	if i, ok := (MissionRef{N: 1}).Resolve(missions); !ok || i != 0 {
		t.Fatal("legacy position failed")
	}
	for _, bad := range []MissionRef{{}, {N: -1}, {N: 99}, {ID: "m-00000000", N: 1}} {
		if _, ok := bad.Resolve(missions); ok {
			t.Errorf("resolved missing ref %+v", bad)
		}
	}
}

func TestCanonicalizeRefAlwaysReturnsDurableForm(t *testing.T) {
	missions := []registry.Mission{
		{Id: "m-12345678", Title: "One"},
		{Id: "m-abcdef12", Title: "Two"},
	}
	for _, input := range []string{"demo#2", "demo@m-abcdef12"} {
		got, ok := CanonicalizeRef("demo", input, missions)
		if !ok || got.String() != "demo@m-abcdef12" || got.N != 0 {
			t.Fatalf("CanonicalizeRef(%q) = %+v, %v", input, got, ok)
		}
	}
	for _, input := range []string{"other#2", "demo#3", "demo@m-00000000"} {
		if got, ok := CanonicalizeRef("demo", input, missions); ok {
			t.Errorf("CanonicalizeRef(%q) unexpectedly returned %+v", input, got)
		}
	}
}
