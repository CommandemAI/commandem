// Package verifier is the one place Commandem decides whether work was
// verified. It replaces the two private fails-first implementations
// (internal/operationintegrate and internal/chatchecks) with a single rule
// and a closed outcome vocabulary.
//
// Trigger: architecture stage 2a (docs: 11-verifier-spec, 17-verification-
// design). A probe on main showed two false verdicts: a lane whose only
// change adds check.sh containing "exit 0" was graded honest because the base
// arm's shell exit 127 counted as a behavioural fail, and a missing tool read
// as the agent's fault. The labelled corpus in this package (corpus_*_test.go)
// pins both, and every other known way to fake or fail to run a check.
//
// The rules, in precedence order, live in Classify (pure) and the attempt in
// Verify. Only basis "check" can produce the word "verified"; an unapproved
// check yields passed_unapproved. Verify never returns a Go error: every
// attempt yields a Record.
package verifier
