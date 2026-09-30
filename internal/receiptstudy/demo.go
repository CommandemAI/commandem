package receiptstudy

import "time"

// demo.go backs the reproducible-report command. Because there is NO real data
// yet (tasks 3-4 are blocked), the "one command regenerates the report"
// requirement is demonstrated over a SYNTHETIC dataset. Every rendering is
// stamped synthetic and leads with a loud banner, so the demonstration report
// can never be read as a finding.
//
// The one command is:
//
//	COMMANDEM_RECEIPTSTUDY_DEMO=1 go test ./internal/receiptstudy/ -run Demo
//
// which regenerates internal/receiptstudy/testdata/synthetic_demo_report.md.
// When real deidentified data exists, the same Analyze + RenderReproReport path
// produces the study report -- this is the pipeline, exercised on fixtures.

// demoGeneratedAt is a fixed timestamp so the committed demonstration report is
// byte-stable across regenerations (real reports stamp time.Now()).
var demoGeneratedAt = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

// SyntheticDemoMarkdown regenerates the synthetic demonstration report
// deterministically from the frozen instrument. It is the reproducible artifact
// the "one command" writes; identical inputs (fixed seeds + fixed timestamp)
// yield identical bytes.
func SyntheticDemoMarkdown() (string, error) {
	inst, err := FrozenInstrument()
	if err != nil {
		return "", err
	}
	sch, err := GenerateSchedule(inst)
	if err != nil {
		return "", err
	}
	responses := SyntheticResponses(sch, inst, DefaultSyntheticParams(20260102))
	obs, err := Deidentify(responses, inst)
	if err != nil {
		return "", err
	}
	rep := Analyze(obs, inst)
	rep.GeneratedAt = demoGeneratedAt // fixed for a byte-stable committed artifact
	return RenderReproReport(inst, sch, rep), nil
}
