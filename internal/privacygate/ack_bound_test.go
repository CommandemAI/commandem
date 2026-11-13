package privacygate

import (
	"fmt"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// Ack memory is bounded in size and in age.
func TestAckMemoryIsBoundedInSizeAndAge(t *testing.T) {
	ResetAckMemory()
	t.Cleanup(ResetAckMemory)
	base := time.Now()
	now := base
	ackNow = func() time.Time { return now }
	t.Cleanup(func() { ackNow = time.Now })

	acks.mu.Lock()
	for i := 0; i < maxCovered+500; i++ {
		now = base.Add(time.Duration(i) * time.Millisecond)
		cover("chat", fmt.Sprintf("digest-%d", i))
	}
	size := len(acks.covered)
	oldest, newest := isCovered("chat", "digest-0"), isCovered("chat", fmt.Sprintf("digest-%d", maxCovered+499))
	acks.mu.Unlock()
	if size > maxCovered {
		t.Fatalf("covered values grew to %d, bound is %d", size, maxCovered)
	}
	if oldest || !newest {
		t.Fatalf("the oldest value must be evicted first (oldest kept=%v newest kept=%v)", oldest, newest)
	}

	// Age: a covered value stops covering after coveredTTL.
	covered := []privacy.Finding{{Category: "personal_data", Kind: "email_address", Path: "prompt", MatchDigest: fmt.Sprintf("digest-%d", maxCovered+499)}}
	if !coveredFindings("chat", covered) {
		t.Fatal("a fresh covered value must cover")
	}
	if coveredFindings("other-chat", covered) {
		t.Fatal("a covered value crossed into another chat")
	}
	now = now.Add(coveredTTL + time.Second)
	if coveredFindings("chat", covered) {
		t.Fatal("a covered value outlived its age bound")
	}
	acks.mu.Lock()
	_, still := acks.covered[coveredKey("chat", covered[0].MatchDigest)]
	acks.mu.Unlock()
	if still {
		t.Fatal("an expired value must be dropped when it is next looked at")
	}

	// Refusals: no more than maxOccurrences are remembered at once, and
	// expired ones make room.
	now = base
	ResetAckMemory()
	issued := 0
	for i := 0; i < maxOccurrences+50; i++ {
		if registerOccurrence(Request{Prompt: fmt.Sprintf("text %d", i), Authorship: "owner_composed"}, Result{}, true) != "" {
			issued++
		}
	}
	acks.mu.Lock()
	held := len(acks.occ)
	acks.mu.Unlock()
	if issued != maxOccurrences || held != maxOccurrences {
		t.Fatalf("issued %d and held %d occurrences, bound is %d", issued, held, maxOccurrences)
	}
	now = base.Add(ackTTL + time.Second)
	if registerOccurrence(Request{Prompt: "after expiry", Authorship: "owner_composed"}, Result{}, true) == "" {
		t.Fatal("expired occurrences must make room")
	}
	acks.mu.Lock()
	held = len(acks.occ)
	acks.mu.Unlock()
	if held != 1 {
		t.Fatalf("expired occurrences were not dropped: %d held", held)
	}
}
