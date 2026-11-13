package verifier

// Outcome is the closed vocabulary for one verification attempt.
type Outcome string

const (
	Tampered          Outcome = "tampered"
	CouldNotRun       Outcome = "could_not_run"
	NoCheck           Outcome = "no_check"
	Failed            Outcome = "failed"
	NotDiscriminating Outcome = "not_discriminating"
	NeedsPerson       Outcome = "needs_person"
	PassedUnapproved  Outcome = "passed_unapproved"
	Verified          Outcome = "verified"
)

// AllOutcomes lists every outcome in precedence order (first match wins).
// The order is pinned by testdata/outcomes.golden.
func AllOutcomes() []Outcome {
	return []Outcome{Tampered, CouldNotRun, NoCheck, Failed, NotDiscriminating, NeedsPerson, PassedUnapproved, Verified}
}
