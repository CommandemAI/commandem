package privacygate

import "testing"

// A configured pattern carries no value digest, so its acknowledgement is the
// one-shot path. These tests pin what that one shot may admit: the same text,
// from the same owner authorship, once.
func hardAckEnv(t *testing.T) string {
	t.Helper()
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	ownerSeam(t)
	dir := writeManifest(t, "[privacy]\nsensitive_patterns = [\"projectx-[0-9]+\"]\n")
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	ResetAckMemory()
	t.Cleanup(ResetAckMemory)
	return dir
}

const (
	hardTextA = "ship projectx-1 today"
	hardTextB = "send projectx-2 to the vendor"
)

func ackHard(t *testing.T, dir, text, authorship string) {
	t.Helper()
	_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: text, Authorship: authorship})
	r := refusal(err)
	if r == nil || !r.Ackable || r.OccurrenceID == "" {
		t.Fatalf("an owner-written pattern match must refuse with an ackable occurrence: %v %+v", err, r)
	}
	if err := Acknowledge(r.OccurrenceID); err != nil {
		t.Fatal(err)
	}
}

func TestAckAdmitsOnlyTheAcknowledgedText(t *testing.T) {
	dir := hardAckEnv(t)
	ackHard(t, dir, hardTextA, "owner_composed")
	// Different text of the same decision shape must not spend the ack.
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: hardTextB, Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatal("an ack for message A admitted different text of the same shape")
	}
	// The acknowledged text is admitted once, and only once.
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: hardTextA, Authorship: "owner_composed"}); err != nil {
		t.Fatalf("the acknowledged message must be admitted: %v", err)
	}
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: hardTextA, Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatal("a second use of the same ack was admitted")
	}
}

func TestAckIsNotSpendableByAnotherAuthorship(t *testing.T) {
	dir := hardAckEnv(t)
	ackHard(t, dir, hardTextA, "owner_composed")
	for _, other := range []string{"automatic", "relayed", "unknown", "", "owner_relayed"} {
		if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: hardTextA, Authorship: other}); refusal(err) == nil {
			t.Fatalf("authorship %q spent an ack given to owner_composed text", other)
		}
	}
	// The refused attempts did not consume it.
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: hardTextA, Authorship: "owner_composed"}); err != nil {
		t.Fatalf("the owner's resend must still be admitted: %v", err)
	}
}

func TestAckIsNotSpendableWithDifferentCarriedContext(t *testing.T) {
	dir := hardAckEnv(t)
	ackHard(t, dir, hardTextA, "owner_composed")
	if _, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: hardTextA, CarriedContext: "an unrelated carried note with no finding", Authorship: "owner_composed"}); refusal(err) == nil {
		t.Fatal("an ack admitted carried context the owner never saw refused")
	}
}

// A configured pattern in text the owner did not write or send is not
// answerable over the chat protocol: a relayed note or an automatic turn
// cannot offer, and so cannot obtain, an acknowledgement for it. (Personal
// data in such text is logged by default; the opt-in "ask" for it is covered
// in log_only_test.go.)
func TestNonOwnerPatternRefusalIsNotAckable(t *testing.T) {
	dir := hardAckEnv(t)
	for _, author := range []string{"automatic", "relayed", "unknown", ""} {
		_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: hardTextA, Authorship: author})
		r := refusal(err)
		if r == nil {
			t.Fatalf("%q must refuse", author)
		}
		if r.Ackable {
			t.Fatalf("%q offered an acknowledgement", author)
		}
		if r.OccurrenceID != "" {
			if e := Acknowledge(r.OccurrenceID); e != ErrAckNotAllowed {
				t.Fatalf("%q: ack = %v", author, e)
			}
		}
	}
}
