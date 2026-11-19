package missiongrade

import (
	"time"

	"github.com/CommandemAI/commandem/internal/verifier"
)

const (
	labelVerified          = "Done · verified by check"
	labelVerifiedUnconf    = "Done · verified by check (check approval not confirmed)"
	labelOwner             = "Done · accepted by you"
	labelOwnerOverFailing  = "Done · accepted by you over a failing check"
	labelJudges            = "Done · reviewed by judges"
	labelUnknown           = "Done · no record"
	labelTampered          = "Done · the check was tampered with"
	labelFailedAfterDone   = "Done · the check failed after it was marked done (failed once, not yet confirmed)"
	labelNotDiscriminating = "Done · the check cannot tell done from not done"
	labelCouldNotCheck     = "Done · could not check"
	suffixUnconfirmedOwner = " · accepted (not confirmed)"
)

func labelClaimed(by string) string {
	if by == "" {
		return "Done · claimed"
	}
	return "Done · claimed by " + by
}

// newest returns the newest attempt (latest At; the later slice entry wins a tie).
func newest(attempts []Attempt) (Attempt, bool) {
	if len(attempts) == 0 {
		return Attempt{}, false
	}
	best := 0
	for i, a := range attempts {
		if !a.At.Before(attempts[best].At) {
			best = i
		}
	}
	return attempts[best], true
}

// checkStanding: the newest attempt is outcome verified, its work commit is on
// trunk, and its binding is the Mission's own (never the project default).
// passed_unapproved and every other outcome grade nothing.
func checkStanding(in Input) (Standing, bool) {
	a, ok := newest(in.Attempts)
	if !ok || a.Outcome != verifier.Verified || !a.OnTrunk {
		return Standing{}, false
	}
	if a.Binding != verifier.BindingMissionRef && a.Binding != verifier.BindingMissionID {
		return Standing{}, false
	}
	return Standing{Basis: verifier.BasisCheck, Confirmed: a.Accepted && a.AcceptanceConfirmed, At: a.At, Ref: a.ID}, true
}

// newestRunAt is the latest run finish time (zero when none finished).
func newestRunAt(runs []RunFact) time.Time {
	var t time.Time
	for _, r := range runs {
		if r.FinishedAt.After(t) {
			t = r.FinishedAt
		}
	}
	return t
}

func newestFailedAt(attempts []Attempt) time.Time {
	var t time.Time
	for _, a := range attempts {
		if a.Outcome == verifier.Failed && a.At.After(t) {
			t = a.At
		}
	}
	return t
}

// ownerStanding: a CONFIRMED acceptance naming a commit on trunk, newer than
// the newest run and the newest failed attempt. An unconfirmed acceptance is
// never basis owner (it only shows in the label).
func ownerStanding(in Input) (Standing, bool) {
	runAt, failAt := newestRunAt(in.Runs), newestFailedAt(in.Attempts)
	var best *Acceptance
	for i := range in.Acceptances {
		ac := &in.Acceptances[i]
		if !ac.Confirmed || !ac.OnTrunk || !ac.At.After(runAt) || !ac.At.After(failAt) {
			continue
		}
		if best == nil || ac.At.After(best.At) {
			best = ac
		}
	}
	if best == nil {
		return Standing{}, false
	}
	return Standing{Basis: verifier.BasisOwner, Confirmed: true, At: best.At, Ref: best.Commit}, true
}

func hasUnconfirmedAcceptance(in Input) bool {
	for _, ac := range in.Acceptances {
		if !ac.Confirmed {
			return true
		}
	}
	return false
}

// claimedBy names who set the Mission to done or ran it, "" when no record.
func claimedBy(in Input) (string, bool) {
	if in.DoneChange != nil && in.DoneChange.ActorID != "" {
		return in.DoneChange.ActorID, true
	}
	for _, r := range in.Runs {
		if r.Agent != "" && (r.Phase == "done" || r.Phase == "executed") {
			return r.Agent, true
		}
	}
	return "", false
}

// override returns the first matching override (spec 14 section 1.3).
func override(in Input) string {
	a, ok := newest(in.Attempts)
	if !ok {
		return ""
	}
	switch a.Outcome {
	case verifier.Tampered:
		return OverrideCheckTampered
	case verifier.Failed:
		if a.OnTrunk && !(in.DoneChange != nil && a.At.Before(in.DoneChange.At)) {
			return OverrideCheckFailedAfterDone
		}
	case verifier.NotDiscriminating:
		return OverrideCheckNotDiscriminating
	case verifier.CouldNotRun:
		for _, other := range in.Attempts {
			if other.Outcome == verifier.Verified && other.WorkCommit == a.WorkCommit && other.At.Before(a.At) {
				return ""
			}
		}
		return OverrideCouldNotCheck
	}
	return ""
}

func overrideStage(o string) (Stage, string) {
	if o == OverrideCouldNotCheck {
		return StageDoneUnverified, ReasonCouldNotCheck
	}
	return StageNeedsReview, o
}

// DoneBasis says what stands behind a Done. Pure.
//
// Grade order is verifier.Headline (check > owner > judges > claim > unknown).
// A check standing that is not confirmed keeps basis check but reads
// "verified by check (check approval not confirmed)"; an unconfirmed owner
// acceptance never changes the basis, it only appends to the label and never
// clears an override. judges is never produced.
func DoneBasis(in Input) Done {
	var standing []Standing
	var bases []verifier.Basis
	add := func(s Standing, ok bool) {
		if ok {
			standing = append(standing, s)
			bases = append(bases, s.Basis)
		}
	}
	chk, chkOK := checkStanding(in)
	add(chk, chkOK)
	own, ownOK := ownerStanding(in)
	add(own, ownOK)
	by, claimed := claimedBy(in)
	if claimed {
		standing = append(standing, Standing{Basis: verifier.BasisClaim, Confirmed: true})
		bases = append(bases, verifier.BasisClaim)
	}
	basis := verifier.Headline(bases)

	d := Done{Basis: basis, Confirmation: NotApplicable, ClaimedBy: by, Standing: standing}
	if o := override(in); o != "" {
		d.Overrides = []string{o}
	}

	// An owner acceptance with a verified proof, newer than the failing attempt,
	// clears an override and says so.
	if len(d.Overrides) > 0 && ownOK {
		if a, ok := newest(in.Attempts); ok && own.At.After(a.At) {
			d.Notes = append(d.Notes, "accepted over "+d.Overrides[0])
			d.Overrides = nil
			d.Basis, d.Confirmation = verifier.BasisOwner, Confirmed
			d.Label = labelOwnerOverFailing
			return d
		}
	}

	switch basis {
	case verifier.BasisCheck:
		if chk.Confirmed {
			d.Confirmation, d.Label = Confirmed, labelVerified
		} else {
			d.Confirmation, d.Label = NotConfirmed, labelVerifiedUnconf
			d.Notes = append(d.Notes, "the check passed but its approval has no verified proof")
		}
	case verifier.BasisOwner:
		d.Confirmation, d.Label = Confirmed, labelOwner
	case verifier.BasisClaim:
		d.Label = labelClaimed(by)
	default:
		d.Basis, d.Label = verifier.BasisUnknown, labelUnknown
	}
	if len(d.Overrides) > 0 {
		switch d.Overrides[0] {
		case OverrideCheckTampered:
			d.Label = labelTampered
		case OverrideCheckFailedAfterDone:
			d.Label = labelFailedAfterDone
		case OverrideCheckNotDiscriminating:
			d.Label = labelNotDiscriminating
		case OverrideCouldNotCheck:
			d.Label = labelCouldNotCheck
		}
		d.Confirmation = NotApplicable
	} else if hasUnconfirmedAcceptance(in) && basis != verifier.BasisOwner {
		d.Label += suffixUnconfirmedOwner
	}
	return d
}
