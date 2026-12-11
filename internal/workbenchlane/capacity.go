package workbenchlane

// ProviderCap is the maximum size of a numbered workbench pool.
func ProviderCap(provider string) int {
	// Owner 2026-12-10: Claude pools grow to eight like Codex.
	if provider == "codex" || provider == "claude" {
		return 8
	}
	return 4
}

// PoolSize lets a configured preference lower a provider's cap. A zero
// preference leaves the provider's full pool available.
func PoolSize(provider string, configured int) int {
	capacity := ProviderCap(provider)
	if configured > 0 {
		return min(capacity, configured)
	}
	return capacity
}
