#if DEBUG
import AppKit
import SwiftUI

// Contact-sheet renders for the note and thinking-run design variants (ChatNoteLookVariants.swift).
// Runs only when COMMANDEM_NOTELOOK=1 (or =saved) rides a snapshot launch. Like the chat-look sheet it
// uses a THROWAWAY UserDefaults suite for every read, so it never touches real preferences.
extension Snapshot {

    @MainActor static func noteLookFixture() -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-50 * 60)
        var minute = 0.0
        func stamp() -> Date { minute += 2.0; return t0.addingTimeInterval(minute * 60) }
        func msg(_ role: String, _ text: String, _ tweak: ((inout CommandemChat.ChatMessage) -> Void)? = nil)
            -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = stamp()
            tweak?(&m)
            return m
        }
        let wire = ChatAutomaticReason.operatorNote.wirePrefix
        func note(_ lane: String, address: String?, _ body: String, options: String? = nil, minutesAgo: Double,
                  pending: Bool = false) -> CommandemChat.ChatMessage {
            var text = wire + "[operator from @\(lane)] " + body
            if let options { text += "\n\nSuggested replies: " + options }
            if let address {
                text += "\n\n(To reply to @\(lane) only: commandem announce --to @\(lane) --yes -- Commandem \"<your reply>\"; its current lane address is \(address)@8a60477f-1111-2222-3333-444455556666)"
            }
            return msg("user", text) { m in
                m.automaticReason = .operatorNote
                m.timestamp = Date().addingTimeInterval(-minutesAgo * 60)
                m.queued = pending
            }
        }
        func think(_ text: String) -> CommandemChat.ChatMessage {
            msg("thinking", text) { $0.historical = true }
        }
        let longBody = "Archive summary: agreed, the rows will carry node (empty for local) and kind, and the coverage is documented as locally archived runs only. "
            + "Apply the journal lifetime rule to rows with an empty node; leave remote rows on their existing behaviour. "
            + (1...9).map { "Detail \($0): the reader keeps the existing window for rows older than the retention horizon, so the summary count and the reader count can differ until the next checkpoint; this is expected and is stated in the coverage line." }.joined(separator: " ")
            + "\n\nOpen questions\n- whether the lifetime rule should also cover rows with a stale node\n- whether the checkpoint phase name needs to change\n- who owns the golden file for the report package\n- when the next window opens"
        let structuredBody = """
        Batch 22 is ready for your lane. Three things, in this order:

        1. Fix the stale check at `AppUpdateWatch.swift:140`: it compares the launch time with the **bundle** path, not the executable.
        2. Add the snapshot case for the relaunch banner, dark and light.
        3. Update docs/testing.md with the new cohort names.

        Run the focused set before you report:

        ```bash
        go test ./internal/journal/... && make swift-test-batch
        ```

        Constraints
        - do not touch the reserved files
        - no preference write per message
        - commit each unit as it passes
        """
        let wallBody = String(repeating: "The coordinator wrote this as one unbroken paragraph: the release lane holds the train until the reader lands, the docs lane regenerates the reference after that, and nobody touches the reserved files in the meantime. ", count: 6)
        return [
            msg("user", "Where are we on the archive summary rows, and what is the release lane waiting for?"),
            msg("assistant", "The summary rows are written and covered by tests. The release lane is waiting for the coordinator to confirm how rows with an empty node should age out; I will keep going on the reader meanwhile."),
            note("commandem-coord", address: "claude", "Archive summary: agreed, the rows will carry node (empty for local) and kind, and the coverage is documented as locally archived runs only. Apply the journal lifetime rule to rows with an empty node; leave remote rows on their existing behaviour.", minutesAgo: 5),
            note("release-lane", address: "codex", "The release train leaves at 17:00. Anything that is not landed by then waits for tomorrow.", options: "Land it | Hold", minutesAgo: 4),
            note("docs-lane", address: "gemini", "Handoff: the CLI reference is regenerated and the verb index is updated. The remaining work is the one paragraph in the dependencies doc, which only you can word because it records the decision.", minutesAgo: 3),
            note("build-lane", address: "codex", "Status: build 41 is green; the full suite is queued behind the other build.", minutesAgo: 3),
            note("review-lane", address: "claude", "Status: review of the journal reader is half done, two comments so far.", minutesAgo: 2),
            note("qa-lane", address: nil, "Status: the soak run is waiting for a quiet machine.", minutesAgo: 2),
            note("commandem-coord", address: "claude", longBody, minutesAgo: 1),
            note("commandem-coord", address: "claude", structuredBody, minutesAgo: 0.9),
            note("release-lane", address: "codex", wallBody, minutesAgo: 0.8),
            note("ship-lane", address: "codex", "Handoff: the release notes are drafted and need your approval before they are filed. I have not sent anything.", minutesAgo: 0.5, pending: true),
            think("Waiting for profile compile"),
            think("Preparing profile command"),
            think("• Waiting on profile closure\n• Reviewing cache-miss fallback\n• Moving binding comparison earlier\n• Checking codec fence scope"),
            think("Checking build result path"),
            think("Checking queued wrapper"),
            think("Correcting dynamic read inputs"),
            think("• Construct archive summary metadata\n• Waiting on profiler queue\n• Waiting for queue slot"),
            think("Processing profile"),
            msg("tool", "") { m in
                m.toolID = "fx-1"; m.toolName = "Bash"; m.toolInput = "go test ./internal/journal/..."
                m.toolResult = "ok  \tcommandem/internal/journal\t0.4s"
            },
            msg("assistant", "The remaining profile run is queued behind the other build work. Source preparation for the conservative poll is ready, and the archive-summary dependency now has an owning lane, so I can prepare the inbox integration against an interface without touching the reserved files."),
        ]
    }

    /// A system notice (bare `[operator]` header, automatic provenance) between a lane note and a plain
    /// owner message that merely contains the same marker. Only the first two may become cards.
    @MainActor static func systemNoticeFixture() -> [CommandemChat.ChatMessage] {
        let wire = ChatAutomaticReason.operatorNote.wirePrefix
        func msg(_ text: String, minutesAgo: Double, automatic: Bool) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: "user", text: text)
            m.timestamp = Date().addingTimeInterval(-minutesAgo * 60)
            if automatic { m.automaticReason = .operatorNote }
            return m
        }
        let oldLane = "@example-\(AgentIconKind.claude.rawValue)-2"
        let newLane = "@example-\(AgentIconKind.grok.rawValue)"
        return [
            msg(wire + "[operator from @example-coord] Hold the release until the reader lands.", minutesAgo: 6, automatic: true),
            msg(wire + "[operator] \(oldLane) is now \(newLane); \(oldLane) still reaches it.\n\nLane instructions: docs/lane-rules.md",
                minutesAgo: 3, automatic: true),
            msg("[operator] I typed this marker myself, so it stays an ordinary message.", minutesAgo: 1, automatic: false),
        ]
    }

    /// Restored history: saved reasoning and saved steps, the two summary lines the owner captured.
    @MainActor static func savedActivityFixture(secondTurn: Bool = true) -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-3 * 3600)
        var minute = 0.0
        func stamp() -> Date { minute += 1.5; return t0.addingTimeInterval(minute * 60) }
        func msg(_ role: String, _ text: String, _ tweak: ((inout CommandemChat.ChatMessage) -> Void)? = nil)
            -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = stamp()
            m.historical = true
            tweak?(&m)
            return m
        }
        func reasoning(_ text: String) -> CommandemChat.ChatMessage {
            msg("history_activity", text) { $0.historyActivityKind = "thinking" }
        }
        func call(_ cmd: String) -> CommandemChat.ChatMessage {
            msg("history_activity", "") { m in
                m.historyActivityKind = "tool_call"; m.toolName = "exec"; m.toolInput = cmd
            }
        }
        func output(_ code: Int, _ line: String) -> CommandemChat.ChatMessage {
            msg("history_activity", "{\"exit_code\":\(code),\"output\":\"\(line)\"}") { $0.historyActivityKind = "tool_output" }
        }
        let commands = ["go build ./...", "go vet ./internal/journal/...", "go test ./internal/journal/...",
                        "git status --short", "git diff --stat", "rg -n checkpoint internal/journal",
                        "go test ./cmd/commandem/...", "make hooks", "git log --oneline -5", "go test -run TestSeal ./...",
                        "swift build --product CommandemMenuBar", "git diff -- menubar"]
        var out: [CommandemChat.ChatMessage] = [
            msg("user", "Check the journal reader against the new archive rows and tell me what is left.") { $0.historical = true },
        ]
        let thoughts = ["Reading the journal reader entry point", "Checking how rows with an empty node are filtered",
                        "• Comparing the reader count with the summary count\n• Looking for the retention horizon",
                        "Tracing the checkpoint phase name", "Planning the focused test run",
                        "• Confirming no golden file is needed\n• Checking the hook configuration", "Reading the failing assertion",
                        "Comparing against the previous run", "Preparing the summary of what is left"]
        out += thoughts.map(reasoning)
        for (i, c) in commands.enumerated() {
            out.append(call(c))
            out.append(output(i == 6 ? 1 : 0, i == 6 ? "FAIL  commandem/cmd/commandem 2.1s" : "ok  commandem/internal/journal 0.4s"))
        }
        out.append(msg("assistant", "Two things are left: the golden file for the report package, and the wording of the checkpoint phase name. The reader and the summary agree on every row that has a node.") { $0.historical = true })
        guard secondTurn else { return out }
        out.append(msg("user", "Now run the whole suite and report anything that fails.") { $0.historical = true })
        for i in 0..<25 {
            out.append(call("go test ./pkg\(i)/..."))
            out.append(output(0, "ok  commandem/pkg\(i) 0.\(i % 9 + 1)s"))
        }
        out.append(msg("assistant", "The whole suite passes except the report package, which needs its golden file.") { $0.historical = true })
        return out
    }

    @MainActor static func renderNoteLooks(into dir: String, kind: String) {
        if kind == "final" {
            renderNoteLooksCore(into: dir, saved: false, final: true)
            renderNoteLooksCore(into: dir, saved: true, final: true)
        } else {
            renderNoteLooksCore(into: dir, saved: kind == "saved", final: false)
        }
    }

    @MainActor private static func renderNoteLooksCore(into dir: String, saved: Bool, final: Bool) {
        let suiteName = "snapshot-notelook-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        // The product's own split: the newest rows are the live tail, everything older the settled document.
        defer {
            TestPrefsOverride.active = priorDefaults
            HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped; HarnessLookSwitch.expandAllRuns = false
            defaults.removePersistentDomain(forName: suiteName)
        }
        let trace = { (name: String) in FileHandle.standardError.write(Data("commandem-snapshot: rendering \(name)\n".utf8)) }
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })

        struct Variant { let slug: String; let note: NoteLookVariant; let think: ThinkLookVariant; let open: Bool }
        let variants: [Variant] = final
            ? (saved ? [.init(slug: "shipped-collapsed", note: .shipped, think: .shipped, open: false),
                        .init(slug: "shipped-expanded", note: .shipped, think: .shipped, open: true)]
                     : [.init(slug: "shipped-closed", note: .shipped, think: .shipped, open: false),
                        .init(slug: "shipped-open", note: .shipped, think: .shipped, open: true),
                        .init(slug: "legacy-today", note: .today, think: .today, open: false)])
            : saved
            ? [.init(slug: "today", note: .today, think: .today, open: false),
               .init(slug: "t1-collapsed", note: .today, think: .collapsed, open: false),
               .init(slug: "t1-expanded", note: .today, think: .collapsed, open: true),
               .init(slug: "t2-collapsed", note: .today, think: .timeline, open: false),
               .init(slug: "t2-expanded", note: .today, think: .timeline, open: true)]
            : [.init(slug: "baseline-today", note: .today, think: .today, open: false),
               .init(slug: "n1-message", note: .message, think: .today, open: false),
               .init(slug: "n2-card", note: .card, think: .today, open: false),
               .init(slug: "n3-dispatch", note: .dispatch, think: .today, open: false),
               .init(slug: "t1-collapsed", note: .today, think: .collapsed, open: false),
               .init(slug: "t1-open", note: .today, think: .collapsed, open: true),
               .init(slug: "t2-timeline", note: .today, think: .timeline, open: false),
               .init(slug: "t2-open", note: .today, think: .timeline, open: true)]
        struct Look { let slug: String; let preset: ChatStylePreset; let colour: ChatColourLevel }
        let looks: [Look] = (final ? [.init(slug: "conversation-calm", preset: .conversation, colour: .calm)] : []) + [
                             .init(slug: "conversation-vivid", preset: .conversation, colour: .vivid),
                             .init(slug: "page-balanced", preset: .page, colour: .balanced),
                             .init(slug: "console-balanced", preset: .console, colour: .balanced)]
        let only = ProcessInfo.processInfo.environment["COMMANDEM_NOTELOOK_ONLY"] ?? ""
        let messages = saved ? savedActivityFixture() : noteLookFixture()
        let widths: [CGFloat] = saved ? [900] : [900, 1400]
        for variant in variants {
            HarnessLookSwitch.note = variant.note
            HarnessLookSwitch.think = variant.think
            HarnessLookSwitch.expandAllRuns = variant.open
            for look in looks where only.isEmpty || "\(variant.slug)-\(look.slug)".contains(only) {
                look.preset.apply(to: defaults)
                let values = look.preset.values
                let lookValues = chatLook(for: look.preset, colour: look.colour)
                for (scheme, dark) in [("dark", true), ("light", false)] {
                    for width in widths {
                        let name = "\(final ? "38-final" : "37-notelook")-\(saved ? "saved" : "notes")-\(variant.slug)-\(look.slug)-\(scheme)-\(Int(width))"
                        trace(name)
                        shot(name, into: dir, size: CGSize(width: width, height: saved ? 2200 : 2400)) {
                            NoteLookFixtureView(messages: messages, values: values, look: lookValues, dark: dark,
                                                defaults: defaults, actions: noop)
                        }
                    }
                }
            }
        }
    }
}

private struct NoteLookFixtureView: View {
    let chat: CommandemChat
    /// Read bookmarks are process-cached by project, independent of the defaults suite. Each owned
    /// fixture needs a fresh namespace as well as the throwaway suite; sibling panes must not share it.
    let readProject: String
    let values: ChatStylePreset.Values
    let look: TranscriptLookPrefs.Values
    let dark: Bool
    let defaults: UserDefaults
    let actions: ChatRowActions

    @MainActor init(messages: [CommandemChat.ChatMessage], values: ChatStylePreset.Values,
                    look: TranscriptLookPrefs.Values, dark: Bool, defaults: UserDefaults, actions: ChatRowActions,
                    thinking: String = "") {
        let readProject = "snapshot-chatlook-" + UUID().uuidString
        self.readProject = readProject
        // Use the actual bookmark path BEFORE the view's first markRead capture. Seeding through
        // UserDefaults alone cannot override ChatLastRead's in-memory pending bookmark.
        if let newest = messages.map(\.timestamp).max() { ChatLastRead.set(readProject, newest) }
        let c = CommandemChat()
        c.messages = messages
        c.connected = true
        c.thinking = thinking
        chat = c
        self.values = values; self.look = look; self.dark = dark
        self.defaults = defaults; self.actions = actions
    }

    var body: some View {
        ChatTranscriptView(project: readProject, chat: chat,
                           bubbleColorName: values.color, fontDesignName: values.design,
                           fontSizeName: values.size, showAllHistory: true, expandedTools: [],
                           findScrollTarget: nil, isResume: false, onShowAllHistory: {}, actions: actions)
            .equatable()
            .environment(\.transcriptLook, look)
            .environment(\.transcriptPalette,
                         look.colour == .off ? nil : TranscriptPalette.current(dark: dark))
            .environment(\.chatAgentName, "Codex")
            .defaultAppStorage(defaults)
            .preferredColorScheme(dark ? .dark : .light)
            .background(Color(nsColor: dark ? NSColor(srgbRed: 0.137, green: 0.141, blue: 0.157, alpha: 1)
                                            : NSColor.white))
    }
}

// MARK: Mandatory cohort cases for the chat look (Snapshot.renderAll; SnapshotTests lists the files)

extension Snapshot {
    /// The exchange the hairline rule is about: one reply with prose, then a user turn, then steering.
    @MainActor static func exchangeFixture() -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-40 * 60)
        func msg(_ role: String, _ text: String, _ minute: Double, _ tweak: ((inout CommandemChat.ChatMessage) -> Void)? = nil)
            -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = t0.addingTimeInterval(minute * 60)
            tweak?(&m)
            return m
        }
        func bash(_ cmd: String, _ minute: Double) -> CommandemChat.ChatMessage {
            msg("tool", "", minute) { m in m.toolID = "hx-\(Int(minute))"; m.toolName = "Bash"; m.toolInput = cmd; m.toolResult = "ok" }
        }
        return [
            msg("user", "Is the journal reader ready to merge?", 1),
            msg("assistant", "Yes. The reader passes its focused tests and the summary rows agree with it on every row that has a node.", 2),
            bash("go test ./internal/journal/...", 3),
            msg("user", "Good. Run the whole suite before you land it.", 20),
            bash("go test ./...", 21),
            msg("user", "Skip the soak run for now.", 22) { $0.steering = true },
            bash("git status --short", 23),
            msg("user", "And tell me when it is in.", 24) { $0.steering = true },
            msg("assistant", "The suite is green. I am landing it now.", 30),
            msg("user", "Thanks.", 31),
            msg("assistant", "It is in.", 32),
        ]
    }

    /// Agent starts, in the settled document (the first rows) and in the live tail (the last six).
    @MainActor static func agentRowFixture() -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-30 * 60)
        func msg(_ role: String, _ text: String, _ minute: Double, _ tweak: ((inout CommandemChat.ChatMessage) -> Void)? = nil)
            -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = t0.addingTimeInterval(minute * 60)
            tweak?(&m)
            return m
        }
        func agent(_ name: String, _ input: String, _ minute: Double, done: Bool = true) -> CommandemChat.ChatMessage {
            msg("tool", "", minute) { m in
                m.toolID = "ag-\(Int(minute))"; m.toolName = name; m.toolInput = input
                m.toolResult = done ? "The agent finished." : nil
            }
        }
        return [
            msg("user", "Audit the open-with commits, then fan the fixes out.", 1),
            agent("Agent", #"{"description":"Audit Open With commits","subagent_type":"fable","prompt":"Pre-mortem the three commits."}"#, 2),
            msg("assistant", "The audit found two defects. I am starting one agent for each.", 6),
            msg("user", "Go ahead.", 7),
            agent("Agent", #"{"description":"Fix the stale bookmark path","subagent_type":"general-purpose","prompt":"..."}"#, 8),
            agent("Task", #"{"description":"Add the missing snapshot case","prompt":"..."}"#, 9),
            agent("Agent", #"{"subagent_type":"Explore","prompt":"..."}"#, 10),
            agent("Agent", "{not json", 11, done: false),
            msg("tool", "", 12) { m in m.toolID = "ag-b"; m.toolName = "Bash"; m.toolInput = "git status --short"; m.toolResult = "ok" },
            msg("assistant", "Three agents are running. I will report when they return.", 13),
        ]
    }

    /// A turn in flight: restored and live thinking, then a thought still streaming.
    @MainActor static func streamingThinkingFixture() -> (messages: [CommandemChat.ChatMessage], thinking: String) {
        let t0 = Date().addingTimeInterval(-10 * 60)
        func msg(_ role: String, _ text: String, _ minute: Double) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = t0.addingTimeInterval(minute * 60)
            return m
        }
        let messages = [
            msg("user", "Find out why the reader count and the summary count disagree.", 1),
            msg("assistant", "I will compare the two counts on the archived rows first.", 2),
            msg("thinking", "Reading the journal reader entry point", 3),
            msg("thinking", "Checking how rows with an empty node are filtered", 3.2),
            msg("thinking", "\u{2022} Comparing the reader count with the summary count\n\u{2022} Looking for the retention horizon", 3.4),
            msg("thinking", "Tracing the checkpoint phase name", 3.6),
            msg("thinking", "Planning the focused test run", 3.8),
        ]
        let thinking = "The summary counts rows at the last checkpoint, and the reader counts rows now.\n"
            + "So the two can differ until the next checkpoint runs.\n"
            + "Checking whether the coverage line already says that"
        return (messages, thinking)
    }

    /// Three thinking groups in one chat, to check the timeline line against its dots: one step (plain text,
    /// no dot, no line), three steps (a line from the first dot to the last), and a last step that wraps to several
    /// lines (the line still stops at that step's dot, not at the bottom of its text).
    @MainActor static func timelineStepCountsFixture() -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-10 * 60)
        var n = 0.0
        func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
            n += 1
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = t0.addingTimeInterval(n * 20)
            return m
        }
        let wrapped = "Working out why the two counts disagree: the summary reads the last checkpoint while the reader "
            + "counts rows as they are now, so the totals can differ until the next checkpoint runs, and the "
            + "coverage line should say that in plain words instead of leaving it to be inferred."
        return [
            msg("user", "Show the three timeline cases."),
            msg("assistant", "One step first."),
            msg("thinking", "Reading the journal reader entry point"),
            msg("assistant", "Now three steps."),
            msg("thinking", "Reading the journal reader entry point"),
            msg("thinking", "Checking how rows with an empty node are filtered"),
            msg("thinking", "Planning the focused test run"),
            msg("assistant", "Now a last step that wraps."),
            msg("thinking", "Reading the journal reader entry point"),
            msg("thinking", wrapped),
            msg("assistant", "Done."),
        ]
    }

    /// Saved steps where one command fails with an exit code and one fails with none.
    @MainActor static func failedStepsFixture() -> [CommandemChat.ChatMessage] {
        var out = savedActivityFixture(secondTurn: false)
        guard let at = out.lastIndex(where: { $0.historyActivityKind == "tool_output" }) else { return out }
        out[at].text = "sandbox denied the write to /usr/local/bin"
        out[at].historyReportedError = true
        return out
    }

    /// One reply holding every block type: a code block, inline code, a quote, an alert quote, a two-column
    /// and a five-column table, a list and a diff. `settled` appends six short rows so the reply is drawn by
    /// the settled document; without them it is drawn by the live rows.
    @MainActor static func blocksFixture(settled: Bool) -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-30 * 60)
        func msg(_ role: String, _ text: String, _ minute: Double) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = t0.addingTimeInterval(minute * 60)
            return m
        }
        let reply = """
        The reader is fixed. The check lives in `AppUpdateWatch.swift` and runs every 30 seconds.

        ```swift
        func isStale(_ launch: Date, bundle: URL) -> Bool {
            let modified = try? bundle.resourceValues(forKeys: [.contentModificationDateKey])
            return (modified?.contentModificationDate ?? .distantPast) > launch
        }
        ```

        > The owner asked for one batch, so nothing lands until every block type reads well.

        > [!WARNING]
        > The soak run has not been repeated on a quiet machine.

        | Check | Result |
        |---|---|
        | Focused tests | passed |
        | Snapshot cohort | passed |
        | Soak | blocked |

        | Area | Owner | State | Evidence | Next step |
        |---|---|---|---|---|
        | Timeline | lane 1 | done | 523 focused tests | none |
        | Note cards | lane 1 | done | mounted reader pages with notes in restored history | review the render |
        | Tables | lane 1 | failed | bands broke at the tab stops | redraw as one strip |

        What is left:

        - regenerate the CLI reference
        - rerun the soak on a quiet machine
          - with the app relaunched first

        ```diff
        - let maxCol: CGFloat = 260
        + let budget = style.measure > 0 ? style.measure : 640
        ```
        """
        var out = [msg("user", "Show me every block type in one reply.", 1), msg("assistant", reply, 2)]
        if settled {
            for i in 0..<3 {
                out.append(msg("user", "Short follow-up \(i + 1).", Double(3 + 2 * i)))
                out.append(msg("assistant", "Short answer \(i + 1).", Double(4 + 2 * i)))
            }
        }
        return out
    }

    /// Two status lines and two closed cards, so each type has one directly comparable native pitch.
    /// Six ordinary companion rows put the SAME four notes in the settled document on the right.
    @MainActor static func noteSpacingPairFixture() -> (tail: [CommandemChat.ChatMessage], document: [CommandemChat.ChatMessage]) {
        let start = Date().addingTimeInterval(-30 * 60)
        func message(_ role: String, _ text: String, _ index: Int) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            m.timestamp = start.addingTimeInterval(Double(index) * 30)
            return m
        }
        let bodies = ["Status: build is green.", "Status: tests are green.",
                      "The reader is merged and pages.", "Handoff: the table fixes are yours."]
        let notes = bodies.enumerated().map { index, body in
            var m = message("user", ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @coord-lane] " + body, index)
            m.automaticReason = .operatorNote
            return m
        }
        let companions = (0..<6).map { index in
            message(index.isMultiple(of: 2) ? "user" : "assistant", "Spacing fixture companion \(index + 1).", index + 4)
        }
        return (notes, notes + companions)
    }

    @MainActor static func renderChatLookCohort(into dir: String, tailComparisonOnly: Bool = false) {
        let suiteName = "snapshot-chatlook-cohort-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let priorNote = HarnessLookSwitch.note, priorThink = HarnessLookSwitch.think
        let priorRuns = HarnessLookSwitch.expandAllRuns, priorNotes = HarnessLookSwitch.expandAllNotes
        let priorTailBodies = HarnessLookSwitch.tailBodies
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
        HarnessLookSwitch.expandAllRuns = false; HarnessLookSwitch.expandAllNotes = false
        HarnessLookSwitch.tailBodies = .document
        defer {
            TestPrefsOverride.active = priorDefaults
            HarnessLookSwitch.note = priorNote; HarnessLookSwitch.think = priorThink; HarnessLookSwitch.expandAllRuns = priorRuns
            HarnessLookSwitch.expandAllNotes = priorNotes
            HarnessLookSwitch.tailBodies = priorTailBodies
            defaults.removePersistentDomain(forName: suiteName)
        }
        let trace = { (name: String) in FileHandle.standardError.write(Data("commandem-snapshot: rendering \(name)\n".utf8)) }
        // A fixture project, so a note's file references resolve the way they do in a real chat (a reference
        // is a link only inside the chat's project; with no project every reference is plain code text).
        let fixtureURL = URL(fileURLWithPath: dir, isDirectory: true)
            .appendingPathComponent("note-project-" + UUID().uuidString, isDirectory: true)
        do {
            try FileManager.default.createDirectory(at: fixtureURL, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
        } catch {
            FileHandle.standardError.write(Data("commandem-snapshot: private note fixture unavailable\n".utf8))
            return // Mandatory inventory will report the missing renders.
        }
        defer { try? FileManager.default.removeItem(at: fixtureURL) }
        let fixtureRoot = fixtureURL.path
        NoteFileRefs.store(.init(["menubar/Sources/CommandemMenuBar/AppUpdateWatch.swift", "docs/testing.md"]), root: fixtureRoot)
        var fixtureActions = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        fixtureActions.projectRoot = fixtureRoot
        let noop = fixtureActions
        struct Case {
            let slug: String; let preset: ChatStylePreset; let colour: ChatColourLevel
            let messages: [CommandemChat.ChatMessage]; var thinking = ""; var expand = false; let height: CGFloat
            var widths: [CGFloat] = [900]
            var expandNotes = false
        }
        let streaming = streamingThinkingFixture()
        var cases: [Case] = [
            .init(slug: "timeline-streaming", preset: .conversation, colour: .vivid, messages: streaming.messages,
                  thinking: streaming.thinking, height: 520),
            .init(slug: "timeline-settled", preset: .conversation, colour: .vivid,
                  messages: noteLookFixture().filter { OperatorNoteCard.card(for: $0) == nil }, height: 620),
            .init(slug: "timeline-steps", preset: .conversation, colour: .vivid, messages: timelineStepCountsFixture(),
                  height: 700, widths: [560]),
            .init(slug: "steps-failure", preset: .conversation, colour: .vivid, messages: failedStepsFixture(),
                  expand: true, height: 980),
            .init(slug: "saved-collapsed", preset: .conversation, colour: .vivid,
                  messages: savedActivityFixture(secondTurn: false), height: 420),
            .init(slug: "saved-expanded", preset: .conversation, colour: .vivid,
                  messages: savedActivityFixture(secondTurn: false), expand: true, height: 980),
            .init(slug: "agent-row", preset: .conversation, colour: .vivid, messages: agentRowFixture(), height: 620),
            .init(slug: "agent-row-calm", preset: .conversation, colour: .calm, messages: agentRowFixture(), height: 620),
        ]
        cases.append(.init(slug: "system-notice", preset: .conversation, colour: .vivid,
                           messages: systemNoticeFixture(), height: 420))
        for preset in [ChatStylePreset.conversation, .console, .page] {
            cases.append(.init(slug: "hairline-\(preset.rawValue)", preset: preset, colour: .balanced,
                               messages: exchangeFixture(), height: 720))
        }
        // Every block type in one reply, per look, drawn by the settled document; and once by the live rows.
        for (preset, colour) in [(ChatStylePreset.conversation, ChatColourLevel.vivid), (.console, .balanced), (.page, .balanced)] {
            cases.append(.init(slug: "blocks-\(preset.rawValue)", preset: preset, colour: colour,
                               messages: blocksFixture(settled: true), height: 1500))
        }
        cases.append(.init(slug: "blocks-live", preset: .conversation, colour: .vivid,
                           messages: blocksFixture(settled: false), height: 1300))
        // Notes between agents: every card state (note, handoff, status line, long, structured, wall of text,
        // queued), per look, at two widths. With the product's live tail the newest six cards are drawn by
        // the tail's fragment hosts and the older ones by the settled document: both paths in one render.
        let notes = noteLookFixture().filter { OperatorNoteCard.card(for: $0) != nil }
        for (preset, colour) in [(ChatStylePreset.conversation, ChatColourLevel.vivid), (.console, .balanced), (.page, .balanced)] {
            cases.append(.init(slug: "notes-\(preset.rawValue)", preset: preset, colour: colour, messages: notes,
                               height: 1900, widths: [900, 1400]))
        }
        // COVERAGE THE RE-AUDIT FOUND MISSING (2026-11-13). Colour off: every block type and the notes with
        // the colour layer disabled. Calm for notes. The Timeline and saved steps under Console and Page (they
        // were only ever rendered in Conversation). An opened note.
        cases.append(.init(slug: "blocks-off", preset: .conversation, colour: .off,
                           messages: blocksFixture(settled: true), height: 1500))
        cases.append(.init(slug: "blocks-live-off", preset: .conversation, colour: .off,
                           messages: blocksFixture(settled: false), height: 1300))
        cases.append(.init(slug: "notes-off", preset: .conversation, colour: .off, messages: notes, height: 1900))
        cases.append(.init(slug: "notes-calm", preset: .conversation, colour: .calm, messages: notes, height: 1900))
        cases.append(.init(slug: "notes-expanded", preset: .conversation, colour: .vivid, messages: notes,
                           height: 3000, expandNotes: true))
        for (preset, colour) in [(ChatStylePreset.console, ChatColourLevel.balanced), (.page, .balanced)] {
            cases.append(.init(slug: "timeline-streaming-\(preset.rawValue)", preset: preset, colour: colour,
                               messages: streaming.messages, thinking: streaming.thinking, height: 520))
            cases.append(.init(slug: "saved-expanded-\(preset.rawValue)", preset: preset, colour: colour,
                               messages: savedActivityFixture(secondTurn: false), expand: true, height: 980))
        }
        func renderCases() {
            for c in cases {
                c.preset.apply(to: defaults)
                let values = c.preset.values
                let lookValues = chatLook(for: c.preset, colour: c.colour)
                HarnessLookSwitch.expandAllRuns = c.expand
                HarnessLookSwitch.expandAllNotes = c.expandNotes
                for (scheme, dark) in [("dark", true), ("light", false)] {
                    for width in c.widths {
                        let name = "39-chatlook-\(c.slug)-\(scheme)" + (c.widths.count > 1 ? "-\(Int(width))" : "")
                        trace(name)
                        shot(name, into: dir, size: CGSize(width: width, height: c.height)) {
                            NoteLookFixtureView(messages: c.messages, values: values, look: lookValues, dark: dark,
                                                defaults: defaults, actions: noop, thinking: c.thinking)
                        }
                    }
                }
            }
        }
        // COMMANDEM_CHATLOOK_SLUG=<slug>: render just that case (a dev shortcut; the full cohort is the gate).
        if let only = ProcessInfo.processInfo.environment["COMMANDEM_CHATLOOK_SLUG"], !only.isEmpty {
            cases = cases.filter { $0.slug == only }
            renderCases()
            return
        }
        let noteSpacingPair = noteSpacingPairFixture()
        // The SAME reply in the live tail (left) and in the settled document (right), per look: the two
        // renderers side by side, so a difference between them is visible in one image.
        for (preset, colour) in [(ChatStylePreset.conversation, ChatColourLevel.vivid), (.console, .balanced), (.page, .balanced)] {
            preset.apply(to: defaults)
            let values = preset.values
            let lookValues = chatLook(for: preset, colour: colour)
            for (scheme, dark) in [("dark", true), ("light", false)] {
                let name = "39-chatlook-tail-vs-document-\(preset.rawValue)-\(scheme)"
                trace(name)
                shot(name, into: dir, size: CGSize(width: 1800, height: 1500)) {
                    HStack(alignment: .top, spacing: 0) {
                        NoteLookFixtureView(messages: blocksFixture(settled: false), values: values, look: lookValues,
                                            dark: dark, defaults: defaults, actions: noop)
                            .frame(width: 900)
                        NoteLookFixtureView(messages: blocksFixture(settled: true), values: values, look: lookValues,
                                            dark: dark, defaults: defaults, actions: noop)
                            .frame(width: 900)
                    }
                    .preferredColorScheme(dark ? .dark : .light)
                }
                let notesName = "39-chatlook-tail-vs-document-notes-\(preset.rawValue)-\(scheme)"
                trace(notesName)
                shot(notesName, into: dir, size: CGSize(width: 1800, height: 1200)) {
                    HStack(alignment: .top, spacing: 0) {
                        NoteLookFixtureView(messages: noteSpacingPair.tail, values: values, look: lookValues,
                                            dark: dark, defaults: defaults, actions: noop)
                            .frame(width: 900)
                        NoteLookFixtureView(messages: noteSpacingPair.document, values: values, look: lookValues,
                                            dark: dark, defaults: defaults, actions: noop)
                            .frame(width: 900)
                    }
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        if tailComparisonOnly { return } // Twelve actual body/note comparisons, one bounded child.
        // The transcript's bottom edge against the composer: the last reply, its breathing room, the edge.
        for (scheme, dark) in [("dark", true), ("light", false)] {
            ChatStylePreset.conversation.apply(to: defaults)
            let values = ChatStylePreset.conversation.values
            let lookValues = chatLook(for: .conversation, colour: .vivid)
            let name = "39-chatlook-composer-edge-\(scheme)"
            trace(name)
            let exchange = Array(exchangeFixture().suffix(3))
            shot(name, into: dir, size: CGSize(width: 900, height: 420)) {
                VStack(spacing: 0) {
                    NoteLookFixtureView(messages: exchange, values: values, look: lookValues, dark: dark,
                                        defaults: defaults, actions: noop)
                    TranscriptComposerEdge(palette: TranscriptPalette.current(dark: dark))
                    Text("Message")
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, minHeight: 56, alignment: .leading)
                        .padding(.horizontal, 16)
                        .background(Color(nsColor: dark ? NSColor(srgbRed: 0.137, green: 0.141, blue: 0.157, alpha: 1) : .white))
                }
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
        renderCases()
    }

}

/// The file names `Snapshot.renderChatLookCohort` writes (SnapshotTests asserts each exists and is not blank).
enum ChatLookCohort {
    static let slugs = ["timeline-streaming", "timeline-settled", "timeline-steps", "steps-failure", "saved-collapsed", "saved-expanded",
                        "agent-row", "agent-row-calm", "hairline-conversation", "hairline-console", "hairline-page",
                        "blocks-conversation", "blocks-console", "blocks-page", "blocks-live", "composer-edge",
                        "blocks-off", "blocks-live-off", "notes-off", "notes-calm", "notes-expanded",
                        "timeline-streaming-console", "timeline-streaming-page",
                        "saved-expanded-console", "saved-expanded-page",
                        "tail-vs-document-conversation", "tail-vs-document-console", "tail-vs-document-page",
                        "tail-vs-document-notes-conversation", "tail-vs-document-notes-console", "tail-vs-document-notes-page"]
    static let noteLooks = ["conversation", "console", "page"]
    static let names: [String] = slugs.flatMap { ["39-chatlook-\($0)-dark.png", "39-chatlook-\($0)-light.png"] }
        + noteLooks.flatMap { look in
            ["dark", "light"].flatMap { scheme in ["900", "1400"].map { "39-chatlook-notes-\(look)-\(scheme)-\($0).png" } }
        }
}
#endif
