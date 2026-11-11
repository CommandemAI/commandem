package agents

import "testing"

func TestGooseSessionNamesAreUniqueWithinOneSecond(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		n := gooseSessionName()
		if seen[n] {
			t.Fatalf("duplicate goose session name %q", n)
		}
		seen[n] = true
	}
}
