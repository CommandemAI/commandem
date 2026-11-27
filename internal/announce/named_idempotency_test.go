package announce

import (
	"strings"
	"testing"
)

// TestNamedMailboxIdempotencyKeyDeduplicatesARetriedSend is the third
// required piece of Mission m-9ed06925: "a retried send must not create two
// notes." The store previously had no idempotency key at all (every ID was
// random per CLI invocation, so a retried command could never recognize a
// prior attempt); this pins the additive field and its dedup behavior.
func TestNamedMailboxIdempotencyKeyDeduplicatesARetriedSend(t *testing.T) {
	_ = namedFixture(t)
	bindFixture(t, "planner")

	first, err := StageNamed("planner", Record{
		ID: "attempt-1", Project: "Fixture", To: "@planner", Message: "please rebase",
		From: "codex@11111111-1111-4111-8111-111111111111", Options: []string{"ok"},
		IdempotencyKey: "retry-key-1",
	}, namedNow())
	if err != nil {
		t.Fatalf("first send refused: %v", err)
	}

	// A human re-running the IDENTICAL command mints a brand-new random ID
	// (newAnnounceID in the real CLI) but reuses the SAME idempotency key --
	// this must resolve to the FIRST record, not create a second one.
	second, err := StageNamed("planner", Record{
		ID: "attempt-2", Project: "Fixture", To: "@planner", Message: "please rebase",
		From: "codex@11111111-1111-4111-8111-111111111111", Options: []string{"ok"},
		IdempotencyKey: "retry-key-1",
	}, namedNow())
	if err != nil {
		t.Fatalf("retried send refused: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("NAMED_IDEMPOTENCY_KEY_DID_NOT_DEDUPLICATE: first id %q, retried id %q (expected identical)", first.ID, second.ID)
	}

	records, err := ListNamed()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("NAMED_MAILBOX_DOUBLE_STAGED: expected exactly 1 stored note after a retried send, got %d", len(records))
	}
}

// TestNamedMailboxIdempotencyKeyReuseWithDifferentContentIsRefused proves the
// dedup is not a blind "same key, anything goes" cache: reusing a key for a
// DIFFERENT message is a caller bug and must be surfaced loudly, never
// silently resolved to either the old or the new content.
func TestNamedMailboxIdempotencyKeyReuseWithDifferentContentIsRefused(t *testing.T) {
	_ = namedFixture(t)
	bindFixture(t, "planner")

	if _, err := StageNamed("planner", Record{
		ID: "attempt-1", Project: "Fixture", To: "@planner", Message: "please rebase",
		IdempotencyKey: "reused-key",
	}, namedNow()); err != nil {
		t.Fatalf("first send refused: %v", err)
	}

	_, err := StageNamed("planner", Record{
		ID: "attempt-2", Project: "Fixture", To: "@planner", Message: "please force-push instead",
		IdempotencyKey: "reused-key",
	}, namedNow())
	if err == nil {
		t.Fatal("NAMED_IDEMPOTENCY_KEY_SILENTLY_ACCEPTED_DIFFERENT_CONTENT")
	}
	if !strings.Contains(err.Error(), "idempotency key") {
		t.Fatalf("expected an idempotency-key-reuse error, got: %v", err)
	}
	records, err := ListNamed()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("a refused reuse must not stage a second note either: got %d records", len(records))
	}
}

func TestNamedMailboxIdempotencyIncludesKind(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	record := Record{ID: "kind-attempt-1", Project: "Fixture", To: "@planner",
		Message: "Fixture note", Kind: KindStatus, IdempotencyKey: "kind-retry"}
	first, err := StageNamed("planner", record, namedNow())
	if err != nil || first.Kind != KindStatus {
		t.Fatalf("first send did not preserve its kind: %+v/%v", first, err)
	}
	record.ID = "kind-attempt-2"
	replayed, err := StageNamed("planner", record, namedNow())
	if err != nil || replayed.ID != first.ID {
		t.Fatalf("same-kind retry did not resolve to original note: %+v/%v", replayed, err)
	}
	record.Kind = KindFailure
	if _, err := StageNamed("planner", record, namedNow()); err == nil || !strings.Contains(err.Error(), "idempotency key") {
		t.Fatalf("retry with changed kind must be refused, got %v", err)
	}
	notes, err := ListNamed()
	if err != nil || len(notes) != 1 || notes[0].Kind != KindStatus {
		t.Fatalf("retry changed the original note: %+v/%v", notes, err)
	}
}

// TestNamedMailboxIdempotencyKeyIgnoredWhenAbsent proves the field is purely
// additive: a plain send with no key behaves byte-for-byte as before and
// two sends with the same content but no key stage two independent notes
// (the unchanged legacy contract -- idempotency is opt-in).
func TestNamedMailboxIdempotencyKeyIgnoredWhenAbsent(t *testing.T) {
	_ = namedFixture(t)
	bindFixture(t, "planner")

	a, err := StageNamed("planner", Record{ID: "a", Project: "Fixture", To: "@planner", Message: "ping"}, namedNow())
	if err != nil {
		t.Fatal(err)
	}
	b, err := StageNamed("planner", Record{ID: "b", Project: "Fixture", To: "@planner", Message: "ping"}, namedNow())
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID {
		t.Fatal("distinct ids collapsed without an idempotency key")
	}
	records, err := ListNamed()
	if err != nil || len(records) != 2 {
		t.Fatalf("expected 2 independent notes with no idempotency key, got %d/%v", len(records), err)
	}
}

// TestNamedMailboxIdempotencyKeyMustBeBoundedToken reuses the same bounded-
// token validation every other identifier in this store already uses, so an
// oversized or control-character key cannot bypass size/charset limits via
// this new field.
func TestNamedMailboxIdempotencyKeyMustBeBoundedToken(t *testing.T) {
	_ = namedFixture(t)
	bindFixture(t, "planner")

	for _, key := range []string{strings.Repeat("x", maxReceiptIDBytes+1), "bad\nkey", "bad key"} {
		_, err := StageNamed("planner", Record{ID: "n", Project: "Fixture", To: "@planner", Message: "note", IdempotencyKey: key}, namedNow())
		if err == nil {
			t.Errorf("invalid idempotency key %q admitted", key)
		}
	}
	records, err := ListNamed()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("a rejected idempotency key must not stage anything: got %d records", len(records))
	}
}
