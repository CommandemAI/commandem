package verifier

import "testing"

var allBases = []Basis{BasisCheck, BasisOwner, BasisJudges, BasisClaim, BasisUnknown}

func TestHeadlineOrder(t *testing.T) {
	// all 31 non-empty subsets: the headline is the earliest member of
	// check > owner > judges > claim > unknown.
	n := 0
	for mask := 1; mask < 1<<len(allBases); mask++ {
		var set []Basis
		want := Basis("")
		for i, b := range allBases {
			if mask&(1<<i) != 0 {
				set = append(set, b)
				if want == "" {
					want = b
				}
			}
		}
		// order of the input must not matter
		for rot := 0; rot < len(set); rot++ {
			rotated := append(append([]Basis{}, set[rot:]...), set[:rot]...)
			if got := Headline(rotated); got != want {
				t.Fatalf("Headline(%v) = %s, want %s", rotated, got, want)
			}
		}
		n++
	}
	if n != 31 {
		t.Fatalf("covered %d subsets, want 31", n)
	}
	if got := Headline(nil); got != BasisUnknown {
		t.Fatalf("Headline(nil) = %s, want unknown", got)
	}
}

func TestVerifiedWordOnlyForCheck(t *testing.T) {
	for _, b := range allBases {
		if got, want := SaysVerified(b), b == BasisCheck; got != want {
			t.Fatalf("SaysVerified(%s) = %v", b, got)
		}
	}
	if SaysVerified(Basis("anything else")) {
		t.Fatal("an unrecognised basis must never say verified")
	}
	// owner and judges together can never produce it.
	if SaysVerified(Headline([]Basis{BasisOwner, BasisJudges})) {
		t.Fatal("owner plus judges produced the word verified")
	}
}
