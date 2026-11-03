package announce

import "testing"

func TestNameForPreferenceKeyResolvesBoundTabsOnly(t *testing.T) {
	namedFixture(t)
	if got := NameForPreferenceKey("Fixture\x01tab:work"); got != "" {
		t.Fatalf("no registry yet, want empty, got %q", got)
	}
	bindFixture(t, "zeta")
	bindFixture(t, "alpha")
	if got := NameForPreferenceKey("Fixture\x01tab:work"); got != "alpha" {
		t.Fatalf("want the alphabetically first name on the tab, got %q", got)
	}
	if got := NameForPreferenceKey("Fixture\x01tab:other"); got != "" {
		t.Fatalf("unbound tab must not resolve, got %q", got)
	}
	if got := NameForPreferenceKey(""); got != "" {
		t.Fatalf("empty key must not resolve, got %q", got)
	}
}

func TestStageNamedCarriesSenderNameAndValidatesIt(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "target")
	rec := Record{ID: "1-name", Project: "Fixture", Message: "hello", From: "codex@11111111-1111-4111-8111-111111111111", FromName: "sender-tab"}
	n, err := StageNamed("target", rec, namedNow())
	if err != nil || n.FromName != "sender-tab" {
		t.Fatalf("sender name must be stamped on the stored record: %+v err=%v", n, err)
	}
	rec.ID, rec.FromName = "2-name", "Not A Name"
	if _, err := StageNamed("target", rec, namedNow()); err == nil {
		t.Fatal("an invalid sender name must be refused, not stored")
	}
}
