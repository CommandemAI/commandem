package roadmap

import "testing"

func TestParseRef(t *testing.T) {
	cases := []struct {
		in   string
		want PhaseRef
		ok   bool
	}{
		{"commandem#175", PhaseRef{"commandem", 175}, true},
		{"claimer#1", PhaseRef{"claimer", 1}, true},
		{"my-proj#42", PhaseRef{"my-proj", 42}, true},
		{"a#b#3", PhaseRef{"a#b", 3}, true}, // split on the LAST '#'
		{"commandem", PhaseRef{}, false},    // no '#'
		{"commandem#", PhaseRef{}, false},   // no index
		{"#5", PhaseRef{}, false},           // empty project
		{"commandem#0", PhaseRef{}, false},  // 1-based: 0 is invalid
		{"commandem#-2", PhaseRef{}, false}, // negative
		{"commandem#x", PhaseRef{}, false},  // non-numeric
		{"commandem#1x", PhaseRef{}, false}, // trailing junk
	}
	for _, c := range cases {
		got, ok := ParseRef(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ParseRef(%q) = (%+v, %v), want (%+v, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPhaseRefStringAndDeepLink(t *testing.T) {
	r := PhaseRef{Project: "commandem", N: 175}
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
