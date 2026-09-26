package main

import "strings"

type completionGateResult struct {
	Passed   bool
	Evidence string
	Feedback string
}

// composeCompletionGates runs gates in declaration order and stops at the
// first failure. Evidence from every attempted gate is retained; a later gate
// can never conceal an earlier failure or run after it.
func composeCompletionGates(gates ...func() completionGateResult) completionGateResult {
	var evidence []string
	for _, gate := range gates {
		result := gate()
		if result.Evidence != "" {
			evidence = append(evidence, result.Evidence)
		}
		if !result.Passed {
			result.Evidence = strings.Join(evidence, "\n\n")
			if result.Feedback == "" {
				result.Feedback = result.Evidence
			}
			return result
		}
	}
	joined := strings.Join(evidence, "\n\n")
	return completionGateResult{Passed: true, Evidence: joined, Feedback: joined}
}
