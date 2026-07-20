package persona

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
)

func TestBuiltinsWellFormed(t *testing.T) {
	b := Builtins()
	if len(b) < 4 {
		t.Fatalf("expected >=4 personas, got %d", len(b))
	}
	seen := map[string]bool{}
	validAutonomy := map[string]bool{"standard": true, "guarded": true, "guarded-web": true, "full": true}
	for _, p := range b {
		if p.ID == "" || p.Title == "" || p.Description == "" {
			t.Errorf("persona %q missing id/title/description", p.ID)
		}
		if seen[p.ID] {
			t.Errorf("duplicate persona id %q", p.ID)
		}
		seen[p.ID] = true
		if !validAutonomy[p.Autonomy] {
			t.Errorf("persona %q has invalid autonomy %q", p.ID, p.Autonomy)
		}
		// No built-in lifts the floor -- that must stay a deliberate user action.
		if p.FloorLifted {
			t.Errorf("built-in persona %q lifts the floor; presets must keep it intact", p.ID)
		}
	}
}

func TestFindAndBalancedMatchesDefault(t *testing.T) {
	if _, ok := Find("nope"); ok {
		t.Errorf("Find should fail on an unknown id")
	}
	bal, ok := Find("balanced")
	if !ok {
		t.Fatal("balanced persona missing")
	}
	// Balanced == the shipped defaults, floor intact, standard autonomy.
	if !bal.Matches(brief.DefaultModuleConfig(), false, "standard") {
		t.Errorf("balanced should match the default posture")
	}
	// Empty autonomy is treated as standard (the resolution default).
	if !bal.Matches(brief.DefaultModuleConfig(), false, "") {
		t.Errorf("balanced should match when autonomy is unset (==standard)")
	}
	// A different autonomy no longer matches balanced.
	if bal.Matches(brief.DefaultModuleConfig(), false, "full") {
		t.Errorf("balanced must not match a full-autonomy posture")
	}
}

func TestPersonasAreDistinct(t *testing.T) {
	// Each persona must differ from every other on at least one surface, else
	// two presets would both "match" the same posture ambiguously.
	b := Builtins()
	for i := 0; i < len(b); i++ {
		for j := i + 1; j < len(b); j++ {
			a, c := b[i], b[j]
			same := a.Modules == c.Modules && a.FloorLifted == c.FloorLifted && a.Autonomy == c.Autonomy
			if same {
				t.Errorf("personas %q and %q are identical across all surfaces", a.ID, c.ID)
			}
		}
	}
}
