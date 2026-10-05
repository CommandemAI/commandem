package collabsync

// ObsidianVaultConformanceDriver exercises the production vault constructor
// through the existing Local Markdown conformance driver. It retains the
// constructor's dedicated namespace and vaultRoot validation; pointing an
// ordinary Markdown driver at vault/Commandem would not prove those checks.
//
// Describe and PushCapability use the real file adapter. PullCapability
// retains the driver's queued adversarial observations, so RunConformance
// proves shared-runtime defenses rather than live Obsidian application or
// cloud synchronization. Real file pull and restart controls belong in the
// separate Obsidian vault runtime fixtures.
type ObsidianVaultConformanceDriver struct {
	*LocalMarkdownConformanceDriver
}

// NewObsidianVaultConformanceDriver requires a caller-owned existing vault
// with a real .obsidian directory. Construction creates no vault files.
func NewObsidianVaultConformanceDriver(vault string) (*ObsidianVaultConformanceDriver, error) {
	adapter, err := NewObsidianVaultAdapter(vault)
	if err != nil {
		return nil, err
	}
	return &ObsidianVaultConformanceDriver{LocalMarkdownConformanceDriver: &LocalMarkdownConformanceDriver{
		adapter: adapter, pushSeen: map[string]struct{}{},
	}}, nil
}

var _ ConformanceDriver = (*ObsidianVaultConformanceDriver)(nil)
