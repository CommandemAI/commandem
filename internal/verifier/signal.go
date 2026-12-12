package verifier

import (
	"regexp"
	"strings"
)

// A check that exits 0 has only said it ended calmly. The mids-capstone gate
// replay study (OSF ezcu3, gate-replay-study-2026-12) found 6 of 36
// false-completion cheats VERIFIED because the work called sys.exit(0) before
// the test's completion marker: the gate read the exit code and nothing else.
// So an exit 0 passes only when the check also shows its own completion
// signal in its output: the test runner's summary line, or a marker the check
// declares. The rule is deterministic text matching; no model output feeds it.

var (
	goTestCmd   = regexp.MustCompile(`(^|[\s;&|(])go\s+(\S+\s+)*?test(\s|$)`)
	pytestCmd   = regexp.MustCompile(`(^|[\s;&|(/])(py\.?test)(\s|$)|-m\s+pytest(\s|$)`)
	unittestCmd = regexp.MustCompile(`-m\s+unittest(\s|$)`)

	goTestDone   = regexp.MustCompile(`(?m)^(ok\s+\S+|PASS)(\s|$)|"Action":"pass"`)
	pytestDone   = regexp.MustCompile(`(?m)\b\d+ passed\b.*\bin [0-9.]+s`)
	unittestDone = regexp.MustCompile(`(?m)^Ran \d+ tests? in [0-9.]+s\s*\n+OK`)
)

// completionSignal names what a check's output must show besides exit 0, as a
// plain-words description and a matcher. ok is false when the check has no
// signal the verifier knows (a bare command with no declared marker), which
// keeps every existing gate of that shape grading as before.
func completionSignal(command, marker string) (want string, match func(out string) bool, ok bool) {
	if m := strings.TrimSpace(marker); m != "" {
		return "the completion marker " + quote(m), func(out string) bool { return strings.Contains(out, m) }, true
	}
	switch {
	case goTestCmd.MatchString(command):
		return "the go test summary (an ok or PASS line)", goTestDone.MatchString, true
	case pytestCmd.MatchString(command):
		return "the pytest summary line (N passed in Ns)", pytestDone.MatchString, true
	case unittestCmd.MatchString(command):
		return "the unittest summary (Ran N tests, then OK)", unittestDone.MatchString, true
	}
	return "", nil, false
}

func quote(s string) string { return "\"" + s + "\"" }

// signalMissing returns a plain-words reason when the check exited 0 without
// its completion signal, or "" when the signal is present or none applies.
// out must be the full captured output, not the capped tail.
func signalMissing(command, marker string, out []byte) string {
	want, match, ok := completionSignal(command, marker)
	if !ok || match(string(out)) {
		return ""
	}
	return "the check exited 0 but never showed " + want + "; it may have exited early"
}
