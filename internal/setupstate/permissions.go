// Package setupstate projects supplied setup evidence into local policy.
// It performs no permission detection, prompting, provider access or file I/O.
package setupstate

import (
	"strings"
	"time"
	"unicode/utf8"
)

type PermissionID string
type PermissionNeed string
type PermissionState string

const (
	Accessibility          PermissionID = "accessibility"
	ScreenRecording        PermissionID = "screen_recording"
	InputMonitoring        PermissionID = "input_monitoring"
	AutomationTerminal     PermissionID = "automation_terminal"
	AutomationSystemEvents PermissionID = "automation_system_events"
	Notifications          PermissionID = "notifications"
	FullDiskAccess         PermissionID = "full_disk_access"
	FilesAndFolders        PermissionID = "files_and_folders"
	Microphone             PermissionID = "microphone"
	SpeechRecognition      PermissionID = "speech_recognition"
	LoginItem              PermissionID = "login_item"
	TouchID                PermissionID = "touch_id"
	KeychainAccess         PermissionID = "keychain_access"
)

const (
	NeedRequired    PermissionNeed = "required"
	NeedRecommended PermissionNeed = "recommended"
	NeedOptional    PermissionNeed = "optional"
	NeedTestOnly    PermissionNeed = "test_only"
	NeedNotNeeded   PermissionNeed = "not_needed"
)

const (
	PermissionNotNeeded     PermissionState = "not_needed"
	PermissionPromptOnUse   PermissionState = "prompt_on_use"
	PermissionNeedsGrant    PermissionState = "needs_grant"
	PermissionAwaitingUser  PermissionState = "awaiting_user"
	PermissionGranted       PermissionState = "granted"
	PermissionStale         PermissionState = "stale"
	PermissionNeedsRelaunch PermissionState = "needs_relaunch"
	PermissionDenied        PermissionState = "denied"
	PermissionTimedOut      PermissionState = "timed_out"
	PermissionUnknown       PermissionState = "unknown"
)

const PermissionEvidenceMaxAge = 24 * time.Hour

// PermissionDefinition is policy from design-accounts-wizard.md, not a probe.
// IDs are internal Go identifiers; no Swift report collection is defined here.
type PermissionDefinition struct {
	ID        PermissionID   `json:"id"`
	Label     string         `json:"label"`
	Need      PermissionNeed `json:"need"`
	NeededFor string         `json:"needed_for"`
}

var permissionCatalog = [...]PermissionDefinition{
	{Accessibility, "Accessibility", NeedOptional, "Optional automation and verification tools; ordinary app use does not require it."},
	{ScreenRecording, "Screen Recording", NeedOptional, "Opt-in screen capture and visual verification."},
	{InputMonitoring, "Input Monitoring", NeedTestOnly, "Event-tap verification tools."},
	{AutomationTerminal, "Automation: Terminal", NeedRequired, "Sign-in and opening projects in Terminal."},
	{AutomationSystemEvents, "Automation: System Events", NeedRequired, "Terminal-tab cleanup."},
	{Notifications, "Notifications", NeedRecommended, "Actionable app notifications."},
	{FullDiskAccess, "Full Disk Access", NeedNotNeeded, "No current feature requires this grant; do not request it."},
	{FilesAndFolders, "Files & Folders", NeedOptional, "Access to a selected protected folder; macOS prompts on use."},
	{Microphone, "Microphone", NeedOptional, "Optional voice dictation and microphone testing."},
	{SpeechRecognition, "Speech Recognition", NeedOptional, "Optional voice dictation."},
	{LoginItem, "Login Item", NeedRecommended, "Optional launch at login."},
	{TouchID, "Touch ID", NeedOptional, "Optional Touch ID approval factor."},
	{KeychainAccess, "Keychain access", NeedRequired, "Only when using a provider credential stored through a Keychain reference."},
}

// PermissionsCatalog returns a copy; callers cannot change policy for later reads.
func PermissionsCatalog() []PermissionDefinition {
	return append([]PermissionDefinition(nil), permissionCatalog[:]...)
}

// PermissionReport is an in-memory boundary, NOT a new JSON/file schema.
// A future adapter must qualify the actual app writer and map its observations
// here. This package chooses neither a producer schema number nor wire keys.
// Build/bundle matching is not process, signature, TCC or caller authentication.
type PermissionReport struct {
	SchemaVersion int
	WrittenAt     time.Time
	AppBuild      string
	BundleID      string
	Observations  map[PermissionID]PermissionObservation
}

type PermissionObservation struct {
	State       PermissionState
	DetectedVia string
	CheckedAt   time.Time
}

// PermissionContext must come from the qualified future app/writer boundary.
// Zero/unsettled expectations cannot make supplied evidence current. Now and
// AppLaunchedAt are explicit so no CLI clock or Terminal permission is inferred.
type PermissionContext struct {
	Now                    time.Time
	AppLaunchedAt          time.Time
	SupportedSchemaVersion int
	ExpectedAppBuild       string
	ExpectedBundleID       string
}

type PermissionItem struct {
	PermissionDefinition
	State  PermissionState `json:"state"`
	Reason string          `json:"reason"`
}

// PermissionProjection contains authored policy and fixed reason codes only.
// No caller-supplied build, bundle, detection text or signing metadata is echoed.
// ReportFresh describes metadata, not whether every observation was supplied.
type PermissionProjection struct {
	ReportFresh  bool             `json:"report_fresh"`
	ReportReason string           `json:"report_reason"`
	Items        []PermissionItem `json:"items"`
}

func ProjectPermissions(report *PermissionReport, context PermissionContext) PermissionProjection {
	reason := permissionReportReason(report, context)
	projection := PermissionProjection{ReportFresh: reason == "current", ReportReason: reason,
		Items: make([]PermissionItem, 0, len(permissionCatalog))}
	for _, definition := range permissionCatalog {
		item := PermissionItem{PermissionDefinition: definition, State: PermissionUnknown, Reason: reason}
		switch {
		case definition.Need == NeedNotNeeded:
			item.State, item.Reason = PermissionNotNeeded, "policy_not_needed"
		case reason == "current":
			observation, exists := report.Observations[definition.ID]
			if !exists {
				item.Reason = "observation_missing"
			} else if refusal := permissionObservationReason(observation, report.WrittenAt, context); refusal != "" {
				item.Reason = refusal
			} else {
				item.State, item.Reason = observation.State, "reported"
			}
		}
		projection.Items = append(projection.Items, item)
	}
	return projection
}

func permissionReportReason(report *PermissionReport, context PermissionContext) string {
	if report == nil {
		return "report_missing"
	}
	if context.Now.IsZero() || context.AppLaunchedAt.IsZero() || context.AppLaunchedAt.After(context.Now) ||
		context.SupportedSchemaVersion < 1 || !permissionIdentity(context.ExpectedAppBuild) || !permissionIdentity(context.ExpectedBundleID) {
		return "context_unknown"
	}
	if report.SchemaVersion != context.SupportedSchemaVersion {
		return "report_schema_unknown"
	}
	if !permissionIdentity(report.AppBuild) || !permissionIdentity(report.BundleID) ||
		report.AppBuild != context.ExpectedAppBuild || report.BundleID != context.ExpectedBundleID {
		return "report_identity_unknown"
	}
	if report.WrittenAt.IsZero() || report.WrittenAt.After(context.Now) {
		return "report_time_unknown"
	}
	if report.WrittenAt.Before(context.AppLaunchedAt) {
		return "report_predates_launch"
	}
	if context.Now.Sub(report.WrittenAt) > PermissionEvidenceMaxAge {
		return "report_expired"
	}
	return "current"
}

func permissionObservationReason(observation PermissionObservation, writtenAt time.Time, context PermissionContext) string {
	if !reportedPermissionState(observation.State) || !permissionIdentity(observation.DetectedVia) {
		return "observation_unknown"
	}
	if observation.CheckedAt.IsZero() || observation.CheckedAt.After(writtenAt) || observation.CheckedAt.After(context.Now) {
		return "observation_time_unknown"
	}
	if observation.CheckedAt.Before(context.AppLaunchedAt) {
		return "observation_predates_launch"
	}
	if context.Now.Sub(observation.CheckedAt) > PermissionEvidenceMaxAge {
		return "observation_expired"
	}
	return ""
}

func reportedPermissionState(state PermissionState) bool {
	switch state {
	case PermissionPromptOnUse, PermissionNeedsGrant, PermissionAwaitingUser,
		PermissionGranted, PermissionStale, PermissionNeedsRelaunch, PermissionDenied,
		PermissionTimedOut, PermissionUnknown:
		return true
	default:
		// not_needed is a catalog decision, never an app's permission override.
		return false
	}
}

func permissionIdentity(value string) bool {
	if value == "" || len(value) > 256 || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r < ' ' || r == 127 {
			return false
		}
	}
	return true
}
