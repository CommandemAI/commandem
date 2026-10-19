package main

import "strings"

// Only abandoned-session cleanup is suppressed here. The existing execution
// path still owns syntax, privacy/policy, preferences and adapter validation.
// Required operands consume even a mode spelling or '--'; unrelated verbs and
// flags after the real terminator retain normal cleanup.
func adapterPreviewStartupRequested(args []string) bool {
	requested, command := false, ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			if command == "" {
				command = arg
			}
			continue
		}
		name, _, inline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		switch name {
		case "preview-git-delivery", "preview-webdav-delivery", "preview-local-markdown-setup":
			requested = true
		}
		if _, valued := adapterPreviewSyncOperands[name]; valued && !inline && i+1 < len(args) {
			i++
		}
	}
	return requested && command == "sync"
}

// Kept finite so startup classification does not construct the root command
// (which reads preferences). The declaration comparison test admits new flags.
var adapterPreviewSyncOperands = map[string]struct{}{
	"preview-mission-poll":                 {},
	"observe-mission-poll-health":          {},
	"api-key-file":                         {},
	"preview":                              {},
	"preview-mission":                      {},
	"preview-mission-plan":                 {},
	"preview-campaign":                     {},
	"preview-task":                         {},
	"prepare-apply":                        {},
	"prepare-pull":                         {},
	"save-binding":                         {},
	"prepare-github-campaign":              {},
	"save-review":                          {},
	"enqueue-review":                       {},
	"preview-local-markdown":               {},
	"preview-saved-local-markdown-comment": {},
	"preview-saved-local-markdown-comment-delivery":  {},
	"preview-native-local-markdown-comment-delivery": {},
	"apply-saved-local-markdown-comment-delivery":    {},
	"preview-local-markdown-setup":                   {},
	"apply-local-markdown-setup":                     {},
	"preview-binding-removal":                        {},
	"apply-binding-removal":                          {},
	"inspect-obsidian-vault":                         {},
	"inspect-git-workspace":                          {},
	"preview-git-delivery":                           {},
	"apply-git-delivery":                             {},
	"pull-git-binding":                               {},
	"preview-webdav-delivery":                        {},
	"apply-webdav-delivery":                          {},
	"pull-webdav-binding":                            {},
	"retry-webdav-delivery":                          {},
	"inspect-native-source":                          {},
	"inspect-native-note-inventory":                  {},
	"inspect-native-catalog":                         {},
	"inspect-native-comment-inventory":               {},
	"preview-note-resolution":                        {},
	"apply-note-resolution":                          {},
	"preview-delivery-retry":                         {},
	"preview-recovery-retries":                       {},
	"apply-delivery-retry":                           {},
	"apply-local-markdown":                           {},
	"preview-forge-comment":                          {},
	"preview-mission-comment":                        {},
	"apply-forge-comment":                            {},
	"approve-digest":                                 {},
	"migrate-github":                                 {},
	"discover-github":                                {},
	"github-repository":                              {},
	"github-login":                                   {},
	"connection-account":                             {},
	"connection-profile":                             {},
	"credential-ref":                                 {},
}
