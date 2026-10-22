package support

// InspectProjectPrivacyOverride returns the exact inspection path used by its
// single admitted read. Capture callers retain this origin rather than resolving
// settings a second time after reading. No caller-selected path or migration is
// introduced; ReadProjectPrivacyOverride's existing API remains unchanged.
func InspectProjectPrivacyOverride(projectName, canonicalRoot string) (ProjectPrivacyOverride, string, error) {
	path := InspectionPath("settings.toml")
	selection, err := readProjectPrivacyOverrideAt(path, projectName, canonicalRoot, privacyOverrideDefaultOps())
	return selection, path, err
}
