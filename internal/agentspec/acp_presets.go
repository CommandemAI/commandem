package agentspec

// ACPPreset is a passive launch recipe for an operator-declared ACP profile.
// It does not add a built-in engine, authenticate a vendor, or certify native
// permission authority. No sandbox posture or egress hosts are inferred here.
type ACPPreset struct {
	Name                string
	Label               string
	Command             string
	Args                []string
	DocumentationURL    string
	NativeQualification string
}

var acpPresets = []ACPPreset{
	{Name: "cursor", Label: "Cursor", Command: "cursor-agent", Args: []string{"acp"}, DocumentationURL: "https://cursor.com/docs/cli/acp", NativeQualification: "unverified"},
	{Name: "copilot", Label: "GitHub Copilot", Command: "copilot", Args: []string{"--acp"}, DocumentationURL: "https://docs.github.com/en/copilot/reference/copilot-cli-reference/acp-server", NativeQualification: "unverified"},
	{Name: "opencode", Label: "OpenCode", Command: "opencode", Args: []string{"acp"}, DocumentationURL: "https://opencode.ai/docs/acp/", NativeQualification: "unverified"},
}

// ACPPresets returns independent recipes in stable presentation order. Cursor's
// documented compatibility alias avoids the ambiguous bare executable "agent".
// Copilot's ACP support is public preview; all native behavior remains unverified.
func ACPPresets() []ACPPreset {
	out := make([]ACPPreset, len(acpPresets))
	for i, preset := range acpPresets {
		out[i] = cloneACPPreset(preset)
	}
	return out
}

func LookupACPPreset(name string) (ACPPreset, bool) {
	for _, preset := range acpPresets {
		if preset.Name == name {
			return cloneACPPreset(preset), true
		}
	}
	return ACPPreset{}, false
}

func cloneACPPreset(preset ACPPreset) ACPPreset {
	preset.Args = append([]string{}, preset.Args...)
	return preset
}
