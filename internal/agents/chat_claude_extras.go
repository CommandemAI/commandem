package agents

// claudeSessionExtras is every optional Claude chat flag beyond the base argv,
// with the spawn notices that disclose each. One function serves the argv
// builder and the disclosure, so what is passed is exactly what is shown.
func claudeSessionExtras(opts ChatOpts) (args, notices []string) {
	args, notices = claudeFallbackExtras(opts)
	dirArgs, dirNotices := claudeAddDirExtras(opts)
	return append(args, dirArgs...), append(notices, dirNotices...)
}
