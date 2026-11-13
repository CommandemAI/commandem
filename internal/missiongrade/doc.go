// Package missiongrade is the one pure rule that turns the facts about a
// roadmap Mission into a Stage (where it is in its life) and, for a Mission
// marked done, a DoneBasis (what stands behind the Done) with a label the app
// renders as given.
//
// Trigger: architecture spec 14 (grades and what Plan reads). Evidence: no
// stage, stage_reason or done_basis exists in any non-test Go file, and
// debrief.Verdict already emits the wire value "verified" for a passed outcome
// gate with no baseline, which means something weaker than this package's
// word. Mechanism: with no single rule, each surface invented its own grade.
//
// Owner decisions applied (2026-11-12): grade order is check > owner >
// judges; a Mission reads "verified" only when a check passed AND that
// check's approval is confirmed, otherwise "verified by check (check approval
// not confirmed)"; blocked stays its own stage; an owner click counts as the
// owner (Touch ID is optional); a check that already passes on the unchanged
// project is refused for unattended runs and only warned about on watched ones.
//
// Compute and DoneBasis do no I/O. The frozen debrief verdict string
// "verified" (and the receipt reason of the same name) is never read here: the
// only input that can grade is a verifier Attempt resolved by the caller.
// Nothing in this package is written to disk or put on the wire yet (that is
// slice GP6); it only defines the vocabulary the wire will carry.
package missiongrade
