package roadmap

import "testing"

func TestParseRef(t *testing.T) {
	cases := []struct {
		in   string
		want MissionRef
		ok   bool
	}{
		{"commandem#175", MissionRef{"commandem", 175}, true},
		{"claimer#1", MissionRef{"claimer", 1}, true},
		{"my-proj#42", MissionRef{"my-proj", 42}, true},
		{"a#b#3", MissionRef{"a#b", 3}, true}, // split on the LAST '#'
		{"commandem", MissionRef{}, false},    // no '#'
		{"commandem#", MissionRef{}, false},   // no index
		{"#5", MissionRef{}, false},           // empty project
		{"commandem#0", MissionRef{}, false},  // 1-based: 0 is invalid
		{"commandem#-2", MissionRef{}, false}, // negative
		{"commandem#x", MissionRef{}, false},  // non-numeric
		{"commandem#1x", MissionRef{}, false}, // trailing junk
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
