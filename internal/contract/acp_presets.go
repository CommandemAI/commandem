package contract

const ACPPresetsSchemaVersion = 1

// ACPPresetsResponse lists passive launch recipes, independently of installed
// binaries and saved profiles. NativeQualification is not runtime authority.
type ACPPresetsResponse struct {
	SchemaVersion int              `json:"schema_version"`
	Presets       []ACPPresetEntry `json:"presets"`
}

type ACPPresetEntry struct {
	ID                  string   `json:"id"`
	Label               string   `json:"label"`
	Command             string   `json:"command"`
	Args                []string `json:"args"`
	DocumentationURL    string   `json:"documentation_url"`
	NativeQualification string   `json:"native_qualification"`
}
