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
// judges; "verified" means a check passed; blocked stays its own stage; an
// owner click counts as the owner (Touch ID is optional); a check that already
// passes on the unchanged project is refused for unattended runs and only
// warned about on watched ones.
//
// What "verified" means, here and in docs/architecture/DECISIONS.md decision
// 5 (owner decision 2026-11-13, their selected option verbatim: "Verified =
// fails on base, passes on work; approval optional"): the check was seen to
// fail on the unchanged base and pass on the work. Trust gives that the state
// verified and the label "Verified by check" whether or not the check is
// approved; the verifier's passed_unapproved outcome maps there. An approved
// check (verifier outcome verified) keeps the same state and adds the mark
// TrustResult.Approved with the label "Verified by an approved check".
// Approval never gates the word. A pass with no base arm
// (check_passed_unproven) has its own name and never reads "verified".
//
// Not yet aligned with that decision: Compute and DoneBasis below still grade
// only the verifier outcome verified (an approved check). They have no
// production caller; bring them to the rule when slice GP6 wires them.
//
// Two entry points share that meaning. Trust (trust.go) decides the trust
// word on the Mission card from the receipts and lane verdicts linked to a
// Mission; internal/missionstep calls it and is its production caller.
// Compute and DoneBasis decide the stage and the Done label from verifier
// Attempts; they have no production caller until the wire slice (GP6).
//
// Compute and DoneBasis do no I/O. The frozen debrief verdict string
// "verified" (and the receipt reason of the same name) is never read here: the
// only input that can grade is a verifier Attempt resolved by the caller.
// Nothing in this package is written to disk. On the wire today: the card's
// trust_state, trust_label, known_by and check_approved (through
// missionstep.Result), and the same trust fields on receipt rows. The
// stage and Done fields wait for slice GP6.
package missiongrade
