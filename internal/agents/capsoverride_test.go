package agents

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestCapsOverrideRoundTripAndValidation(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	want := CapsOverride{MaxTurns: 40, MaxBudgetUSD: 5, UpdatedAt: time.Now().UTC(), Actor: "owner"}
	if got, ok, err := ReadCapsOverride("missing"); err != nil || ok || got != (CapsOverride{}) {
		t.Fatalf("missing: %+v %v %v", got, ok, err)
	}
	if err := WriteCapsOverride("run-1", want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := ReadCapsOverride("run-1")
	if err != nil || !ok || got != want {
		t.Fatalf("round trip: %+v %v %v", got, ok, err)
	}
	p := filepath.Join(support.Path("caps"), "run-1.json")
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v", info.Mode())
	}
	for _, id := range []string{"", ".", "..", ".hidden", "../escape", "a/b", `a\b`, "/absolute", "a..b"} {
		if err := WriteCapsOverride(id, want); err == nil {
			t.Errorf("write accepted %q", id)
		}
		if _, _, err := ReadCapsOverride(id); err == nil {
			t.Errorf("read accepted %q", id)
		}
		if err := RemoveCapsOverride(id); err == nil {
			t.Errorf("remove accepted %q", id)
		}
	}
	for _, o := range []CapsOverride{{}, {MaxTurns: -1}, {MaxBudgetUSD: -1}, {MaxBudgetUSD: math.NaN()}, {MaxBudgetUSD: math.Inf(1)}, {MaxBudgetUSD: math.Inf(-1)}} {
		if err := WriteCapsOverride("run-1", o); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	if got, ok, err := ReadCapsOverride("run-1"); err != nil || !ok || got != want {
		t.Fatal("invalid write changed existing override")
	}
	for _, raw := range []string{"{broken", `{}`, `{"max_turns":-1}`, `{"max_budget_usd":-2}`} {
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := ReadCapsOverride("run-1"); err != nil || ok || got != (CapsOverride{}) {
			t.Fatalf("corrupt: %+v %v %v", got, ok, err)
		}
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("not quarantined: %v", err)
		}
		matches, _ := filepath.Glob(p + ".corrupt*")
		found := false
		for _, q := range matches {
			b, err := os.ReadFile(q)
			if err == nil && string(b) == raw {
				found = true
			}
		}
		if !found {
			t.Fatal("corrupt bytes not preserved")
		}
	}
	if err := WriteCapsOverride("run-1", CapsOverride{MaxTurns: 2}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveCapsOverride("run-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadCapsOverride("run-1"); ok || err != nil {
		t.Fatalf("removed: %v %v", ok, err)
	}
	if err := RemoveCapsOverride("run-1"); err != nil {
		t.Fatal(err)
	}
}
