package main

// truncate cuts a string to at most n characters, appending "..." when it
// trims. A small shared display helper (was in llm.go, which moved to
// internal/llm; it is still used by the approvals printer).
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
