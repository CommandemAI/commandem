#if DEBUG
import AppKit
import SwiftUI

// The owner's choice set for the chat look (design review 11 and 14).
//
// ONE realistic long exchange rendered through the REAL ChatTranscriptView, so
// the settled TextKit document (the older messages) and the SwiftUI live rows
// (the newest six) both appear, for every look x colour level x appearance x
// width. Runs only when COMMANDEM_CHATLOOK=1 rides a snapshot launch; it uses a
// THROWAWAY UserDefaults suite for every read and for @AppStorage, so it can
// never touch the owner's real chat preferences.
extension Snapshot {

    /// A fictional but realistic exchange: a question, tool steps (with a real
    /// failure), a final answer with every block kind, a diff, an operator
    /// note and an options block. 21 messages: the first 15 are the document,
    /// the last 6 are live rows.
    @MainActor static func chatLookFixture() -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-3 * 3600)
        var minute = 0.0
        func stamp() -> Date { minute += 1.5; return t0.addingTimeInterval(minute * 60) }
        func msg(_ role: String, _ text: String, _ tweak: ((inout CommandemChat.ChatMessage) -> Void)? = nil)
            -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = stamp()
            tweak?(&m)
            return m
        }
        func tool(_ name: String, _ input: String, file: String = "", result: String = "ok", error: Bool = false,
                  failureKind: String = "") -> CommandemChat.ChatMessage {
            msg("tool", "") { m in
                m.toolID = "fx-\(UUID().uuidString.prefix(6))"
                m.toolName = name; m.toolInput = input; m.filePath = file
                m.toolResult = result; m.toolError = error; m.failureKind = failureKind
            }
        }
        let goFence = (1...30).map { i -> String in
            switch i {
            case 1: return "// RetryBudget is how long a check may keep retrying before it gives up."
            case 2: return "func RetryBudget(cfg Config) time.Duration {"
            case 3: return "\tif cfg.Timeout <= 0 {"
            case 4: return "\t\treturn defaultBudget // 30 * time.Second"
            case 5: return "\t}"
            case 6: return "\tbudget := cfg.Timeout * time.Duration(cfg.Attempts)"
            case 7: return "\tif budget > maxBudget {"
            case 8: return "\t\tbudget = maxBudget"
            case 9: return "\t}"
            case 10: return "\treturn budget"
            case 11: return "}"
            case 12: return ""
            case 13: return "// Run executes one check and returns its outcome."
            case 14: return "func Run(ctx context.Context, c Check, cfg Config) (Result, error) {"
            case 15: return "\tctx, cancel := context.WithTimeout(ctx, RetryBudget(cfg))"
            case 16: return "\tdefer cancel()"
            case 17: return "\tvar last error"
            case 18: return "\tfor attempt := 0; attempt < cfg.Attempts; attempt++ {"
            case 19: return "\t\tres, err := c.Probe(ctx)"
            case 20: return "\t\tif err == nil {"
            case 21: return "\t\t\treturn res, nil"
            case 22: return "\t\t}"
            case 23: return "\t\tlast = err"
            case 24: return "\t\tselect {"
            case 25: return "\t\tcase <-ctx.Done():"
            case 26: return "\t\t\treturn Result{}, fmt.Errorf(\"retry budget spent after %d attempts: %w\", attempt+1, last)"
            case 27: return "\t\tcase <-time.After(backoff(attempt)):"
            case 28: return "\t\t}"
            case 29: return "\t}"
            default: return "\treturn Result{}, last\n}"
            }
        }.joined(separator: "\n")

        let finalAnswer = """
        # Fixed: harbor-api deploy check

        The check was failing for one reason, and it is now fixed and covered by a test.

        ## What was wrong

        The merge changed the retry budget from a **count** to a **duration**, but `check.Run` still passed `3`. Every check therefore gave up after 3ms. See the [merge notes](https://example.com/harbor/merge-4412) for the original change.

        ### What I changed

        - Pass `cfg.Timeout * cfg.Attempts` instead of a bare count
          - the clamp in `RetryBudget` is unchanged
          - the default stays 30s when no timeout is set
        - Update `TestRetryBudget`, which still encoded the old unit
        - Add a regression case for a zero timeout

        > Retrying is cheap; retrying forever is not. The clamp stays.

        ### Result

        | Package | Tests | Status | Time | Notes |
        | --- | --- | --- | --- | --- |
        | internal/check | 48 | passed | 1.9s | the fixed package |
        | internal/probe | 31 | passed | 0.8s | unchanged |
        | internal/report | 22 | failed | 0.4s | needs the golden file |
        | cmd/harbor | 12 | skipped | 0s | requires a network |

        ```go
        \(goFence)
        ```

        Run the package on its own with `go test ./internal/check/...` or the whole suite:

        ```bash
        go test ./... && golangci-lint run
        ```

        All checks in `internal/check` pass in 1.9s; the 50% flake rate from yesterday is gone.
        """

        let diff = """
        Here is the change:

        ```diff
        --- a/internal/check/retry.go
        +++ b/internal/check/retry.go
        @@ -41,7 +41,7 @@ func Run(ctx context.Context, c Check, cfg Config) (Result, error) {
         	var last error
        -	ctx, cancel := context.WithTimeout(ctx, time.Duration(cfg.Attempts))
        +	ctx, cancel := context.WithTimeout(ctx, RetryBudget(cfg))
         	defer cancel()
        -	for attempt := 0; attempt < 3; attempt++ {
        +	for attempt := 0; attempt < cfg.Attempts; attempt++ {
         		res, err := c.Probe(ctx)
        ```
        """

        let wire = ChatAutomaticReason.operatorNote.wirePrefix
        let hint = "\n\n(To reply to @release-lane only: commandem announce --to @release-lane --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)"
        let note = msg("user", wire + "[operator from @release-lane] The release train leaves at 17:00. Anything that is not landed by then waits for tomorrow." + "\n\nSuggested replies: Land it | Hold" + hint) {
            $0.automaticReason = .operatorNote
        }

        return [
            msg("user", "The harbor-api deploy check started failing after yesterday's merge. Can you find out why and fix it?"),
            msg("assistant", "I'll start with the check config and the failing test, then work out what changed."),
            tool("Read", "internal/check/config.go", file: "internal/check/config.go"),
            tool("Read", "internal/check/retry.go", file: "internal/check/retry.go"),
            tool("Grep", "RetryBudget"),
            tool("Read", "internal/check/retry_test.go", file: "internal/check/retry_test.go"),
            msg("assistant", "Found it. The merge turned the retry budget into a duration, but one caller still passes a count, so every check gives up after 3ms."),
            tool("Edit", "internal/check/retry.go", file: "internal/check/retry.go"),
            tool("Edit", "internal/check/check.go", file: "internal/check/check.go"),
            tool("Bash", "go test ./internal/check/...", result: "--- FAIL: TestRetryBudget (0.00s)\n    retry_test.go:27: budget = 3ns, want 30s\nFAIL", error: true),
            msg("assistant", "One test still encodes the old unit. Updating it."),
            tool("Edit", "internal/check/retry_test.go", file: "internal/check/retry_test.go"),
            tool("Bash", "go test ./...", result: "ok  \tharbor/internal/check\t1.9s"),
            tool("Bash", "golangci-lint run", result: "0 issues."),
            msg("assistant", finalAnswer),
            // ---- the six live rows start here ----
            msg("user", "Show me the diff so I can review it."),
            msg("assistant", diff),
            note,
            msg("assistant", "Understood. I will not start anything new before the train leaves."),
            tool("Bash", "git status --short", result: " M internal/check/retry.go\n M internal/check/check.go\n M internal/check/retry_test.go"),
            msg("assistant", "Which follow-up should I take next\n\n```options\nOpen the pull request now\nAdd the golden file for internal/report first\nWait for the 17:00 train and land after\n```\n"),
        ]
    }

    /// A preset's look as the transcript's environment value.
    static func chatLook(for preset: ChatStylePreset?, colour: ChatColourLevel) -> TranscriptLookPrefs.Values {
        let v = (preset ?? .bubbles).values
        var look = TranscriptLookPrefs.Values(
            familyRaw: "", lineSpacingRaw: v.lineSpacing, wrapCode: false, densityRaw: v.density,
            userFillRaw: v.userFill, agentFillRaw: v.agentFill, measure: v.measure, columnRaw: v.column)
        look.colour = colour
        return look
    }

    @MainActor static func renderChatLooks(into dir: String) {
        let suiteName = "snapshot-chatlook-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suiteName)
        }
        let trace = { (name: String) in FileHandle.standardError.write(Data("commandem-snapshot: rendering \(name)\n".utf8)) }
        let messages = chatLookFixture()
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })

        struct Variant { let slug: String; let preset: ChatStylePreset?; let colour: ChatColourLevel }
        var variants: [Variant] = [.init(slug: "baseline-default", preset: nil, colour: .off)]
        for preset in [ChatStylePreset.page, .conversation, .console] {
            for level in ChatColourLevel.selectable {
                variants.append(.init(slug: "\(preset.rawValue)-\(level.rawValue)", preset: preset, colour: level))
            }
        }
        let only = ProcessInfo.processInfo.environment["COMMANDEM_CHATLOOK_ONLY"] ?? ""
        for variant in variants where only.isEmpty || variant.slug.contains(only) {
            // Every preset writes ITS keys into the throwaway suite, so the
            // pref-reading paths (radius, sender, stamp) match the look.
            (variant.preset ?? .bubbles).apply(to: defaults)
            let values = (variant.preset ?? .bubbles).values
            let look = chatLook(for: variant.preset, colour: variant.colour)
            for (scheme, dark) in [("dark", true), ("light", false)] {
                for width in [900, 1400] as [CGFloat] {
                    let name = "36-chatlook-\(variant.slug)-\(scheme)-\(Int(width))"
                    trace(name)
                    shot(name, into: dir, size: CGSize(width: width, height: 3300)) {
                        ChatLookFixtureView(messages: messages, values: values, look: look, dark: dark,
                                            defaults: defaults, actions: noop)
                    }
                }
            }
        }
    }
}

// Admiral skin (Mission m-dba62cfd): a relayed owner step drawn as an inset
// accent card between ordinary turns, in Midnight and light.
extension Snapshot {
    @MainActor static func renderAdmiralRelayScene(dark: Bool, into dir: String) {
        let suiteName = "snapshot-admiral-relay-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suiteName)
        }
        func msg(_ role: String, _ text: String, minute: Double) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = Date().addingTimeInterval(-3600 + minute * 60)
            return m
        }
        let step = "@Admiral [commandem owner step t-0a1b2c3d] Owner step from Nimbus: Pick the release channel\n\n"
            + "Show this step to the owner as written, with its options, and wait for their reply. Do not answer for them and do not act on it yourself; the app relays the reply to the lane that asked.\n\n"
            + "Project: Nimbus | Mission: Ship the registry | Kind: decision | Waiting: 2h\n\n"
            + "The beta can go out on the stable channel or on a separate beta channel. Stable reaches everyone at once."
        let messages = [
            msg("user", "What is waiting on me?", minute: 0),
            msg("assistant", "One owner step from Nimbus, and two lanes that are quiet. The step first.", minute: 5),
            msg("user", step, minute: 10),
            msg("assistant", "Pick the release channel for Nimbus: stable or a separate beta channel. Tell me which and I will relay it.", minute: 15),
        ]
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        ChatStylePreset.bubbles.apply(to: defaults)
        let values = ChatStylePreset.bubbles.values
        let look = chatLook(for: nil, colour: .off)
        shot("admiral-skin-relay-\(dark ? "dark" : "light")", into: dir, size: CGSize(width: 520, height: 520)) {
            ChatLookFixtureView(messages: messages, values: values, look: look, dark: dark,
                                defaults: defaults, actions: noop)
        }
    }
}

// Privacy redesign (Mission m-b09be8d3): the label chip in every look, the
// refusal card in each state, and the Settings control. Part of renderAll, so
// `make snapshots` and SnapshotTests cover them. No CLI, no real preference.
extension Snapshot {
    static let privacyChipLooks: [(slug: String, preset: ChatStylePreset?)] = [
        ("bubbles", nil), ("page", .page), ("conversation", .conversation), ("console", .console),
    ]

    /// Nine messages: the first three settle into the TextKit document, the
    /// last six are live rows, and a labelled message appears in both.
    @MainActor static func privacyChipFixture() -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-2 * 3600)
        var minute = 0.0
        func msg(_ role: String, _ text: String, _ label: ChatPrivacyLabel? = nil) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            minute += 4 // far enough apart that every turn keeps its header
            m.timestamp = t0.addingTimeInterval(minute * 60)
            m.privacyLabel = label
            return m
        }
        let email = ChatPrivacyLabel(kinds: ["email_address"], insertedContent: false,
                                     ruleID: .ownerLabel, ruleSource: .default, authorship: .ownerComposed)
        let inserted = ChatPrivacyLabel(kinds: ["email_address", "payment_card"], insertedContent: true,
                                        ruleID: .ownerLabel, ruleSource: .globalSetting, authorship: .ownerRelayed)
        let relayed = ChatPrivacyLabel(kinds: ["us_ssn"], insertedContent: false,
                                       ruleID: .logOnlyDefault, ruleSource: .default, authorship: .relayed)
        return [
            msg("user", "Please send the summary to dana@example.org once the build is green.", email),
            msg("assistant", "I will send it as soon as the build finishes."),
            msg("user", "Here is the billing note I pasted from the terminal, card ending and contact included.", inserted),
            msg("assistant", "Got it. I have what I need for the invoice."),
            msg("user", "Also copy the same address on the follow-up.", email),
            msg("assistant", "Done. Both messages are queued for the green build."),
            msg("user", "No personal data in this one, just checking the plan."),
            msg("assistant", "The plan is unchanged."),
            msg("user", "Forwarded note from the release lane with an applicant record.", relayed),
        ]
    }

    @MainActor static func renderPrivacyRedesignSamples(into dir: String) {
        let suiteName = "snapshot-privacy-redesign-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suiteName)
        }
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let messages = privacyChipFixture()
        for (slug, preset) in privacyChipLooks {
            (preset ?? .bubbles).apply(to: defaults)
            let values = (preset ?? .bubbles).values
            let look = chatLook(for: preset, colour: .off)
            for (scheme, dark) in [("light", false), ("dark", true)] {
                shot("37-privacy-chip-\(slug)-\(scheme)", into: dir, size: CGSize(width: 900, height: 900)) {
                    ChatLookFixtureView(messages: messages, values: values, look: look, dark: dark,
                                        defaults: defaults, actions: noop)
                }
            }
        }
        ChatStylePreset.bubbles.apply(to: defaults)

        func issue(_ configure: (inout ChatPrivacyIssueOccurrence) -> Void) -> ChatPrivacyIssueOccurrence {
            var value = ChatPrivacyIssueOccurrence(kind: .reviewRequired, phase: .turn, auditFailed: false)
            configure(&value)
            return value
        }
        let cards: [(String, ChatPrivacyIssueOccurrence)] = [
            ("ackable", issue {
                $0.occurrenceID = "po-0123456789abcdef01234567"; $0.ackable = true; $0.canResend = true
                $0.kinds = ["email_address"]; $0.ruleID = .ownerAsk; $0.ruleSource = .globalSetting
                $0.authorship = .ownerComposed; $0.cause = .sensitiveFindings
            }),
            ("ackable-refused", issue {
                $0.occurrenceID = "po-0123456789abcdef01234567"; $0.ackable = true; $0.canResend = true
                $0.kinds = ["email_address", "payment_card"]; $0.ruleID = .otherAsk; $0.ruleSource = .projectSetting
                $0.authorship = .relayed; $0.cause = .sensitiveFindings; $0.ackState = .refused
            }),
            ("blocked-rule", issue {
                $0.kinds = ["email_address"]; $0.ruleID = .ownerBlock; $0.ruleSource = .globalSetting
                $0.authorship = .ownerComposed; $0.cause = .sensitiveFindings
            }),
            ("blocked-credential", {
                var value = ChatPrivacyIssueOccurrence(kind: .blocked, phase: .turn, auditFailed: false)
                value.cause = .credential
                return value
            }()),
        ]
        for (slug, value) in cards {
            for (scheme, dark) in [("light", false), ("dark", true)] {
                shot("37-privacy-card-\(slug)-\(scheme)", into: dir, size: CGSize(width: 860, height: 120)) {
                    ChatPrivacyIssueBanner(issue: value, onSettings: {}, onDismiss: {},
                                           onSendAnyway: {}, onEdit: {})
                        .padding(Space.sm)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }

        var state = PrivacyMessagesSettingsModel.State()
        state.global = [.owner: .label, .other: .ask]
        state.projects = [.owner: ["harbor-api": .block]]
        state.effective = [.owner: .init(rule: .block, source: .projectSetting),
                           .other: .init(rule: .ask, source: .globalSetting)]
        let variants: [(String, PrivacyMessagesSettingsModel)] = [
            ("default", PrivacyMessagesSettingsModel(preloaded: .init())),
            ("project", PrivacyMessagesSettingsModel(preloaded: state, project: "harbor-api")),
        ]
        for (slug, model) in variants {
            for (scheme, dark) in [("light", false), ("dark", true)] {
                shot("37-privacy-settings-\(slug)-\(scheme)", into: dir, size: CGSize(width: 620, height: 520)) {
                    Form {
                        Section("Privacy") {
                            PrivacyMessagesSettingsControl(model: model, projects: ["harbor-api", "tide-web"])
                        }
                    }
                    .formStyle(.grouped)
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }

    /// Every PNG renderPrivacyRedesignSamples writes (SnapshotTests expects each).
    nonisolated static var privacyRedesignSnapshotNames: [String] {
        var names: [String] = []
        for scheme in ["light", "dark"] {
            names += ["bubbles", "page", "conversation", "console"].map { "37-privacy-chip-\($0)-\(scheme).png" }
            names += ["ackable", "ackable-refused", "blocked-rule", "blocked-credential"]
                .map { "37-privacy-card-\($0)-\(scheme).png" }
            names += ["default", "project"].map { "37-privacy-settings-\($0)-\(scheme).png" }
        }
        return names
    }
}

/// Hosts the real transcript (document + live rows) with the same environment
/// the chat pane supplies, and a private defaults store for @AppStorage.
private struct ChatLookFixtureView: View {
    let chat: CommandemChat
    let values: ChatStylePreset.Values
    let look: TranscriptLookPrefs.Values
    let dark: Bool
    let defaults: UserDefaults
    let actions: ChatRowActions

    @MainActor init(messages: [CommandemChat.ChatMessage], values: ChatStylePreset.Values,
                    look: TranscriptLookPrefs.Values, dark: Bool, defaults: UserDefaults, actions: ChatRowActions) {
        let c = CommandemChat()
        c.messages = messages
        c.connected = true
        chat = c
        self.values = values; self.look = look; self.dark = dark
        self.defaults = defaults; self.actions = actions
    }

    var body: some View {
        ChatTranscriptView(project: "harbor-api", chat: chat,
                           bubbleColorName: values.color, fontDesignName: values.design,
                           fontSizeName: values.size, showAllHistory: true, expandedTools: [],
                           findScrollTarget: nil, isResume: false, onShowAllHistory: {}, actions: actions)
            .equatable()
            .environment(\.transcriptLook, look)
            .environment(\.transcriptPalette,
                         look.colour == .off ? nil : TranscriptPalette.current(dark: dark))
            .environment(\.chatAgentName, ChatAgentPrefs.label("claude"))
            .defaultAppStorage(defaults)
            .preferredColorScheme(dark ? .dark : .light)
            .background(Color(nsColor: dark ? NSColor(srgbRed: 0.137, green: 0.141, blue: 0.157, alpha: 1)
                                            : NSColor.white))
    }
}
#endif
