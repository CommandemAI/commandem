// Package receiptstudy is the machinery for mission 527, the preregistered
// receipt-comprehension experiment (design: the 526 receipt comprehension experiment design note (internal),
// mission id m-448a62f5). It is a research INSTRUMENT, not a study finding.
//
// What this package provides, and what it deliberately does NOT:
//
//   - Task 1 (BUILT): the nine frozen sanitized scenarios, their closed-rubric
//     ground truth, deterministic source hashes (so a scenario cannot silently
//     drift after freezing), and the preregistered exclusion rules. See
//     seed.go + instrument.go + the committed instrument.json.
//   - Task 2 (BUILT): the three receipt-arm renderers (agent summary / current
//     receipt / evidence receipt), each rendering the SAME underlying sanitized
//     run evidence over Commandem's REAL types (agents.Receipt and
//     gatecontract.GateResult -- the phase-525 evidence receipt IS a
//     GateResult), plus a balanced Latin-square assignment generator and a
//     validator that PROVES equal arm/scenario/position counts. See render.go,
//     assign.go, validate.go.
//   - Task 5 (BUILDABLE HALF BUILT): the analysis pipeline -- deidentification,
//     deterministic ground-truth scoring, cluster-bootstrap intervals resampling
//     PARTICIPANTS, a randomization/permutation inferential check, the four
//     preregistered readiness thresholds, and a reproducible report generator.
//     It is validated against SYNTHETIC fixture data (clearly labelled synthetic;
//     never presented as a real result). See score.go, stats.go, analyze.go,
//     report.go, synthetic.go.
//
// BLOCKED, and NOT attempted here (they require REAL human participants and an
// AI agent cannot recruit, consent, or run people, nor fabricate responses):
//
//   - Task 3: the excluded three-participant pilot.
//   - Task 4: recruiting and running 18 participants.
//   - Task 5's PUBLICATION half: there is no real data, so no finding is
//     claimed. Analyze/RenderReport stamp DataSource=synthetic whenever the
//     input is fabricated, and RenderReportMarkdown prints a loud banner.
//
// The design doc is authoritative over the summary in code comments; consult it
// for anything not spelled out here.
package receiptstudy
