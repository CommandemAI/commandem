// Commandem CLI entry point.
//
// Verb surface is defined in cobracmd.go (cobra wiring) + per-verb
// files (status.go, verbs.go, chat.go, ...). See CLAUDE.md for the
// full command listing.
//
// Sources live in internal/sources/<name>/ and contribute their own
// data into project.Project. Dispatch actions live in internal/actions/.
// State (ack/snooze) persists to ~/Library/Application Support/commandem/.
package main

import (
	"os"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/incognito"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/stashguard"
)

func main() {
	if handled, code := tryPrivacyRecoveryReceiver(os.Args[1:]); handled {
		os.Exit(code)
	}
	// The agent git shim asks this binary to judge a git argv against the
	// hook-bypass rule (internal/stashguard + internal/policy).
	if len(os.Args) >= 2 && os.Args[1] == stashguard.GuardArg {
		os.Exit(stashguard.RunGuard(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == stashguard.NoteArg {
		os.Exit(stashguard.RunNote(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == stashguard.PostPushArg {
		os.Exit(stashguard.RunPostPush(os.Args[2:]))
	}
	if len(os.Args) == 2 && os.Args[1] == "--internal-write-window-preflight" {
		os.Exit(gitPushWriteWindowPreflight())
	}
	if len(os.Args) == 3 && os.Args[1] == "window" && os.Args[2] == "check" {
		os.Exit(gitLocalWriteWindowCheck())
	}
	if handled, code := tryProjectsDashboard(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := tryDoctorAttribution(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := tryACPPresets(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := tryDraftValidation(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := tryMatrixCaptureStatus(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := tryAgentFindingsCheck(os.Args[1:]); handled {
		os.Exit(code)
	}

	if handled, code := tryApprovalsExplain(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := trySwarmInspection(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := tryAnnounceNameList(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := tryAnnounceInspection(os.Args[1:]); handled {
		os.Exit(code)
	}
	if clisCatalogRequested(os.Args[1:]) {
		os.Exit(executeClisCatalog(os.Args[1:]))
	}
	if clisCapabilityInspectionRequested(os.Args[1:]) {
		os.Exit(executeClisCapabilityInspection(os.Args[1:]))
	}
	if archiveSearchRequested(os.Args[1:]) {
		os.Exit(executeArchiveSearch(os.Args[1:]))
	}
	if archiveReadRequested(os.Args[1:]) {
		os.Exit(executeArchiveRead(os.Args[1:]))
	}
	if archiveInspectionRequested(os.Args[1:]) {
		os.Exit(executeArchiveInspection(os.Args[1:]))
	}
	if archiveSetupRequested(os.Args[1:]) {
		os.Exit(executeArchiveSetup(os.Args[1:]))
	}
	if cursorImportApplyRequested(os.Args[1:]) {
		os.Exit(executeCursorImportApply(os.Args[1:]))
	}
	if cursorImportPreviewRequested(os.Args[1:]) {
		os.Exit(executeCursorImportPreview(os.Args[1:]))
	}
	if portableImportApplyRequested(os.Args[1:]) {
		os.Exit(executePortableImportApply(os.Args[1:]))
	}
	if portableImportPreviewRequested(os.Args[1:]) {
		os.Exit(executePortableImportPreview(os.Args[1:]))
	}
	if handled, code := tryPrivateDemo(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	if recoveryRetryPreviewRequested(os.Args[1:]) {
		os.Exit(executeRecoveryRetryPreview(os.Args[1:]))
	}
	if missionPollRequested(os.Args[1:]) {
		os.Exit(executeMissionPoll(os.Args[1:]))
	}
	// This diagnostic must not run normal startup's abandoned-session cleanup
	// or legacy support migration, even when its flags are invalid.
	if recoveryInboxRequested(os.Args[1:]) {
		os.Exit(executeRecoveryInbox(os.Args[1:]))
	}
	if !adapterPreviewStartupRequested(os.Args[1:]) {
		if purged, err := incognito.RecoverAbandoned(); err != nil {
			log.Warnf("incognito crash cleanup failed: %v", err)
		} else if purged > 0 {
			log.Infof("incognito crash cleanup purged %d abandoned session(s)", purged)
		}
	}
	agents.OnAuthFailure = alertAuthFailure
	agents.OnAuthFailureNotice = alertAuthFailureNotice
	os.Exit(execute(os.Args[1:]))
}
