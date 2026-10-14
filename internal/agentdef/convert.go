package agentdef

import "fmt"

// Convert re-encodes a parsed definition into a different source encoding.
// It is the EXPLICIT, disclosed conversion entry point (D1 / F2): an edit
// (PatchProject, SaveProjectFormat on an existing source) must never call
// this implicitly, because section 1.1 requires a source to keep its
// encoding across an edit. Convert is for the opposite, deliberate case --
// a caller (the future `--convert --to` CLI flag) that wants a NEW file in
// a different format. It never writes anything itself; the caller decides
// where the result goes (typically SaveProjectFormat into a fresh path,
// after refuseForeignFormat or an explicit removal of the old source, since
// a converted pair is exactly the ambiguous-slug case section 1.1 refuses).
func Convert(def Definition, to Format) ([]byte, error) {
	return Encode(def, to)
}

// ParseFormatName maps a plain format name (as stored in the agent_format
// preference, or a future --format/--convert flag) to the Format this
// package's codec and store use. It is the small translation a caller needs
// to turn internal/support's AgentFormatOr("toml") string into
// agentdef.Format without internal/support importing this package (that
// would cycle: agentdef already imports support). "yml" is accepted as a
// YAML alias for symmetry with DetectFormat's file-extension handling, even
// though a fresh save always picks ".yaml" (see formatExt).
func ParseFormatName(name string) (Format, error) {
	switch name {
	case "toml":
		return FormatTOML, nil
	case "yaml", "yml":
		return FormatYAML, nil
	case "json":
		return FormatJSON, nil
	default:
		return "", fmt.Errorf("unsupported agent format name %q (want toml, yaml or json)", name)
	}
}
