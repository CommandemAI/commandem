package verifier

// gradeOrder is the precedence of the bases a "done" can stand on (design 17
// decision 5): a check that ran beats the owner's say-so, which beats judges,
// which beat a bare claim, which beats nothing.
var gradeOrder = []Basis{BasisCheck, BasisOwner, BasisJudges, BasisClaim, BasisUnknown}

// Headline returns the strongest standing basis, or unknown for none.
// Unrecognised bases are ignored, never promoted.
func Headline(standing []Basis) Basis {
	for _, want := range gradeOrder {
		for _, have := range standing {
			if have == want {
				return want
			}
		}
	}
	return BasisUnknown
}

// SaysVerified is true only for basis check. Owner acceptance and judges can
// never produce the word.
func SaysVerified(b Basis) bool { return b == BasisCheck }
