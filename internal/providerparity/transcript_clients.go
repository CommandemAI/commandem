package providerparity

import "fmt"

// TranscriptClient identifies a presentation surface, independently of the
// legacy provider/Profile contract. These declarations do not select a runtime.
type TranscriptClient string

const (
	TranscriptMacOS          TranscriptClient = "macos"
	TranscriptIOS            TranscriptClient = "ios"
	TranscriptWeb            TranscriptClient = "web"
	TranscriptWindowsPreview TranscriptClient = "windows_preview"
	TranscriptAndroid        TranscriptClient = "android"
	TranscriptSessionsCLI    TranscriptClient = "sessions_cli"
	TranscriptTUI            TranscriptClient = "tui"
)

type TranscriptCoverageStatus string

const (
	TranscriptCoverageUnknown       TranscriptCoverageStatus = "unknown"
	TranscriptFixtureDeclared       TranscriptCoverageStatus = "fixture_declared"
	TranscriptKnownFixtureFailure   TranscriptCoverageStatus = "known_fixture_failure"
	TranscriptPendingCurrentFixture TranscriptCoverageStatus = "pending_current_fixture"
	TranscriptNotApplicable         TranscriptCoverageStatus = "not_applicable_no_step_renderer"
)

// TranscriptClientCoverage describes only the normalized resident-detail
// presentation corpus. Evidence names repository sources/tests, not a live
// provider canary or an authorization to access archives, accounts or devices.
// It intentionally has no wire JSON registration or legacy Profile claim.
type TranscriptClientCoverage struct {
	Surface         Surface
	Agent           string
	Client          TranscriptClient
	Status          TranscriptCoverageStatus
	Reason          string
	CorpusSHA256    string
	CorpusCases     int
	Evidence        []string
	Limitations     []string
	RuntimeVerified bool
}

const transcriptCorpusSHA256 = "d9070db232ec40a6d474277eb276383fd94a3cdf9122798aa6790f0c84e49e8d"

// Six agents are in this presentation increment. Gemini ACP is a transport of
// Gemini, not a seventh agent; passive registry membership adds no coverage.
var transcriptCoverageAgents = [...]string{"claude", "codex", "gemini", "local", "antigravity", "grok"}
var transcriptCoverageClients = [...]TranscriptClient{
	TranscriptMacOS, TranscriptIOS, TranscriptWeb, TranscriptWindowsPreview,
	TranscriptAndroid, TranscriptSessionsCLI, TranscriptTUI,
}

// ResolveTranscriptClientCoverage requires an exact declared identity. It never
// falls back from an unknown client to macOS or from an unknown agent to Claude.
func ResolveTranscriptClientCoverage(surface Surface, agent string, client TranscriptClient) (TranscriptClientCoverage, error) {
	entry := TranscriptClientCoverage{
		Surface: surface, Agent: agent, Client: client, Status: TranscriptCoverageUnknown,
		Reason:      "No canonical transcript fixture coverage is declared for this exact agent/client.",
		Limitations: []string{"No live-provider, transport, default/named Profile or archive-reader verification is implied."},
	}
	if surface != TranscriptCondensing {
		return entry, fmt.Errorf("transcript client coverage requires surface %q", TranscriptCondensing)
	}
	knownAgent := false
	for _, candidate := range transcriptCoverageAgents {
		knownAgent = knownAgent || candidate == agent
	}
	if !knownAgent {
		return entry, fmt.Errorf("undeclared transcript coverage agent %q", agent)
	}
	knownClient := false
	for _, candidate := range transcriptCoverageClients {
		knownClient = knownClient || candidate == client
	}
	if !knownClient {
		return entry, fmt.Errorf("undeclared transcript coverage client %q", client)
	}
	switch client {
	case TranscriptSessionsCLI:
		entry.Status = TranscriptNotApplicable
		entry.Reason = "The human sessions transcript prints role/text, without a detail-step renderer."
		entry.Evidence = []string{"cmd/commandem/sessions.go"}
	case TranscriptTUI:
		entry.Status = TranscriptNotApplicable
		entry.Reason = "The TUI displays project/inbox status, without a chat transcript step renderer."
		entry.Evidence = []string{"cmd/commandem/verbs.go"}
	case TranscriptAndroid:
		entry.Status = TranscriptNotApplicable
		entry.Reason = "Android chat renders text; detail-step rendering is outside its current scope."
		entry.Evidence = []string{"android/README.md", "android/app/src/main/kotlin/app/commandem/android/ui/ChatScreen.kt"}
	case TranscriptWindowsPreview:
		entry.Reason = "Windows preview renders individual detail expanders; canonical grouping/runtime coverage is unverified."
		entry.Evidence = []string{"windows/Commandem.WinUI/Views/ChatReplyView.cs"}
	}
	if agent == "gemini" {
		entry.Limitations = append(entry.Limitations, "Gemini headless and ACP have different reasoning mappings; this key does not verify either transport.")
	}
	if agent == "antigravity" || agent == "grok" {
		entry.Limitations = append(entry.Limitations, "No real Antigravity/Grok provider canary is established by this declaration.")
	}
	if agent == "claude" && (client == TranscriptIOS || client == TranscriptWeb) {
		entry.Status = TranscriptFixtureDeclared
		entry.Reason = "Grouping is already fine for the two readable 17/29 mapped fixtures through the saved-history HTTP route and existing client consumers; this declaration requires no grouping product change."
		entry.CorpusSHA256 = transcriptCorpusSHA256
		entry.CorpusCases = 2
		entry.Evidence = []string{
			"contract/fixtures/transcript_presentation/v1.json",
			"cmd/commandem/web_chat_claude_shared_route_test.go",
			"cmd/commandem/web_chat_claude_live_grouping_test.go",
		}
		entry.Limitations = append(entry.Limitations,
			"Narration preservation is a separate live-text accumulator unit; this grouping declaration does not attest that behavior.",
			"Only readable mapped activity is declared; empty reasoning, counted omissions and encryption provenance are not verified by these two cases.",
			"No native mounted, physical-device, live provider, account or runtime verification is implied.")
		if client == TranscriptIOS {
			entry.Evidence = append(entry.Evidence, "ios/Tests/CommandemAPITests.swift", "ios/Tests/MobileActivityGroupingTests.swift")
		} else {
			entry.Evidence = append(entry.Evidence, "web/src/format/chatActivity.test.ts", "web/src/components/ChatMessageBubble.test.tsx", "web/src/state/chatReducer.test.ts")
		}
		return entry, nil
	}
	if agent == "codex" && client == TranscriptWindowsPreview {
		entry.Status = TranscriptFixtureDeclared
		entry.CorpusSHA256 = transcriptCorpusSHA256
		entry.CorpusCases = 16
		entry.Reason = "The shared 16-case corpus passes through the actual portable managed projection in a 46-test .NET 10/macOS cohort; Windows native/runtime coverage remains unverified."
		entry.Evidence = []string{
			"contract/fixtures/transcript_presentation/v1.json",
			"windows/Commandem.Client/ChatActivity.cs",
			"windows/Commandem.Client/Presentation.cs",
			"windows/Commandem.Tests/ChatActivityGroupingTests.cs",
			"windows/Commandem.WinUI/Views/ChatReplyView.cs",
			"windows/README.md",
		}
		entry.Limitations = append(entry.Limitations,
			"Portable managed fixture proof only: the WinUI view is source-wired but not compiled or mounted by the .NET 10/macOS driver.",
			"Windows .NET 9 ARM64/x64 build, UI, interaction, Credential Locker, live stream adapter and provider canary remain UNVERIFIED; earlier native acceptance belongs to earlier units.",
			"Generic DTO acceptance does not verify another Windows agent route or reconstruct original text/activity interleaving; missing readable text establishes no encryption provenance.")
		return entry, nil
	}
	if agent != "codex" || client != TranscriptMacOS && client != TranscriptIOS && client != TranscriptWeb {
		return entry, nil
	}

	entry.CorpusSHA256 = transcriptCorpusSHA256
	entry.CorpusCases = 16
	entry.Evidence = []string{"contract/fixtures/transcript_presentation/v1.json"}
	entry.Limitations = append(entry.Limitations, "Synthetic resident details do not reconstruct original text/activity interleaving or verify a live provider.")
	switch client {
	case TranscriptMacOS:
		entry.Status = TranscriptFixtureDeclared
		entry.Reason = "The current 24-method Mac fixture cohort exits zero for the expanded 16-case count/omission contract, including matching codec controls; this is not live-provider runtime attestation."
		entry.Evidence = append(entry.Evidence, "menubar/Tests/CommandemMenuBarTests/ChatTranscriptSharedCorpusTests.swift")
	case TranscriptIOS:
		entry.Status = TranscriptFixtureDeclared
		entry.Reason = "Current 29 Foundation and six mounted synthetic-phone methods pass the expanded count/omission contract; root visual review covers five of 11 screenshots, including the activity-hidden omission notice."
		entry.Evidence = append(entry.Evidence, "ios/Tests/MobileActivityGroupingTests.swift", "ios/Tests/MobileTranscriptTests.swift", "ios/UITests/MobileActivityGroupingUITests.swift")
		entry.Limitations = append(entry.Limitations, "Recollapse proves content removal; its screenshots capture animation. Settled geometry is established only for the initial collapsed state, not a lasting blank-tail guarantee.", "SwiftUI accessibilityIdentifier propagation remains unknown; the mounted controls use exact button queries.")
	case TranscriptWeb:
		entry.Status = TranscriptFixtureDeclared
		entry.Reason = "Current 193 web tests, typecheck and asset generation pass; three synthetic 320-pixel scenarios produce five reviewed component captures for readable, counted and omitted activity."
		entry.Evidence = append(entry.Evidence, "web/src/format/chatActivity.test.ts", "web/src/components/ChatMessageBubble.test.tsx", "web/src/state/chatReducer.test.ts", "web/assets_test.go")
		entry.Limitations = append(entry.Limitations, "Component captures are not a full App or physical-phone certification; missing readable text does not establish encryption provenance. The omission-only component has no activity data, not an activity-off product preference.")
	}
	return entry, nil
}

// TranscriptClientCoverageMatrix enumerates only the six scoped agents and
// seven explicitly named clients. It is not an all-platform support claim.
func TranscriptClientCoverageMatrix() []TranscriptClientCoverage {
	entries := make([]TranscriptClientCoverage, 0, len(transcriptCoverageAgents)*len(transcriptCoverageClients))
	for _, agent := range transcriptCoverageAgents {
		for _, client := range transcriptCoverageClients {
			entry, _ := ResolveTranscriptClientCoverage(TranscriptCondensing, agent, client)
			entries = append(entries, entry)
		}
	}
	return entries
}
