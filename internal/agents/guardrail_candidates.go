package agents

// GuardrailCommandCandidates exposes the same bounded, best-effort lexical
// candidates used by the shared approval gate. Offline instruments must use
// this path rather than copy its shell recognition or execute corpus strings.
// This is not a full shell parser and does not attest native vendor enforcement.
func GuardrailCommandCandidates(command string) []string {
	return codexDenyCandidates(command)
}
