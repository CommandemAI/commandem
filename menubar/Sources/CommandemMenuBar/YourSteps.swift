import AppKit
import Foundation
import SwiftUI

// Owner steps in Needs you ("Your steps").
//
// Trigger (owner 2026-11-25): Needs you held stalls and approvals but not the
// things only the owner can do (account setups, purchases, decisions, manual
// uploads), and an item that came from a chat gave no way to land on the
// message that asks.
//
// Mechanism: Go (`owner-steps`, rules.OwnerSteps) decides which Mission tasks
// are steps, their order, snooze and age. This file is the shell only: it
// renders one card per step, runs the two owner actions through the verb off
// the main actor, and carries the Go-to-chat anchor. No policy lives here.
//
// Self-contained on purpose: Bridge (NeedsYouPanel) and the project Overview
// each take ONE insertion point that renders `YourStepsGroup` /
// `ProjectYourStepsSection`; everything else is in this file.

// MARK: - Note parsing (copyable links and commands)

/// One piece of a step's note. A command or link is shown in a copyable box.
enum StepNoteSegment: Equatable {
    case text(String)
    case link(URL)
    case command(String)
}

enum StepNoteParser {
    /// Splits a note into text, links and commands. A command is a line that
    /// starts with "$ " or is wrapped in backticks; a link is an http(s) URL.
    /// Pure and bounded: only the first 2000 characters are read.
    static func segments(_ note: String) -> [StepNoteSegment] {
        let clipped = String(note.prefix(2000))
        var out: [StepNoteSegment] = []
        for rawLine in clipped.split(separator: "\n", omittingEmptySubsequences: true) {
            let line = rawLine.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("$ ") {
                out.append(.command(String(line.dropFirst(2)).trimmingCharacters(in: .whitespaces)))
                continue
            }
            var rest = Substring(line)
            var text = ""
            func flush() {
                let t = text.trimmingCharacters(in: .whitespaces)
                if !t.isEmpty { out.append(.text(t)) }
                text = ""
            }
            while !rest.isEmpty {
                if rest.first == "`", let close = rest.dropFirst().firstIndex(of: "`") {
                    let cmd = String(rest[rest.index(after: rest.startIndex)..<close])
                    flush()
                    if !cmd.isEmpty { out.append(.command(cmd)) }
                    rest = rest[rest.index(after: close)...]
                } else if rest.hasPrefix("http://") || rest.hasPrefix("https://") {
                    let end = rest.firstIndex(where: { $0 == " " || $0 == "\t" }) ?? rest.endIndex
                    var token = String(rest[..<end])
                    while let last = token.last, ".,;)".contains(last) { token.removeLast() }
                    flush()
                    if let url = URL(string: token) { out.append(.link(url)) } else { text += token }
                    rest = rest[rest.index(rest.startIndex, offsetBy: min(token.count, rest.count))...]
                } else {
                    text.append(rest.removeFirst())
                }
            }
            flush()
        }
        return out
    }
}

// MARK: - The step value

struct YourStep: Identifiable, Equatable {
    let id: String
    let project: String
    let taskID: String
    let title: String
    let missionID: String
    let missionTitle: String
    let note: String
    let age: String
    let anchor: String?
    let chatSession: String?
    /// The saved, redacted asking message (nil when none was kept) and why an
    /// anchor could not be resolved at ask time.
    let askExcerpt: String?
    let anchorNote: String?
    /// Decision or task (a missing value reads as task) and the owner's reply
    /// found in the asking chat. Go decides both; the card only renders them.
    let stepKind: OwnerStepKindVocab
    let answeredAt: String?
    let answerExcerpt: String?
    /// Set when answer detection could not read the asking chat, so this step
    /// will not close by itself. Go decides; the card only words the reason.
    let answerStatus: String?
    let answerNote: String?

    /// Go closes a decision on the owner's answer, so a decision never reaches
    /// the card as answered; only a task does. The card shows "Answered in chat".
    var isAnsweredInChat: Bool { (answeredAt ?? "").isEmpty == false }

    var hasChat: Bool { (anchor ?? "").isEmpty == false }

    init?(item: NeedsYouItem) {
        guard item.kind == .ownerStep, let ref = item.ref, !ref.isEmpty else { return nil }
        id = item.id
        project = item.project
        taskID = ref
        title = item.reason
        missionID = item.missionID ?? ""
        missionTitle = item.missionTitle ?? ""
        note = item.note ?? ""
        age = item.age ?? ""
        anchor = item.anchor
        chatSession = item.chatSession
        askExcerpt = item.askExcerpt
        anchorNote = item.anchorNote
        stepKind = OwnerStepKindVocab(rawValue: item.stepKind ?? "") ?? .task
        answeredAt = item.answeredAt
        answerExcerpt = item.answerExcerpt
        answerStatus = item.answerStatus
        answerNote = item.answerNote
    }

    init(id: String, project: String, taskID: String, title: String, missionID: String = "",
         missionTitle: String = "", note: String = "", age: String = "", anchor: String? = nil,
         chatSession: String? = nil, askExcerpt: String? = nil, anchorNote: String? = nil,
         stepKind: OwnerStepKindVocab = .task, answeredAt: String? = nil, answerExcerpt: String? = nil,
         answerStatus: String? = nil, answerNote: String? = nil) {
        self.answerStatus = answerStatus; self.answerNote = answerNote
        self.askExcerpt = askExcerpt; self.anchorNote = anchorNote
        self.stepKind = stepKind; self.answeredAt = answeredAt; self.answerExcerpt = answerExcerpt
        self.id = id; self.project = project; self.taskID = taskID; self.title = title
        self.missionID = missionID; self.missionTitle = missionTitle; self.note = note
        self.age = age; self.anchor = anchor; self.chatSession = chatSession
    }
}

// MARK: - Runner (the verb, off the main actor)

/// The two owner actions. Production runs `commandem owner-steps`; tests
/// substitute a fake and assert the call happened off the main thread.
protocol YourStepRunner: Sendable {
    func done(project: String, taskID: String) async -> YourStepResult
    func snooze(project: String, taskID: String, hours: Int) async -> YourStepResult
}

/// Outcome of one owner-step verb run. `reason` is the verb's own stderr
/// message (first line, `commandem: ` prefix stripped), empty when none.
struct YourStepResult: Sendable, Equatable {
    var ok: Bool
    var reason: String = ""

    static let success = YourStepResult(ok: true)
    static func failure(_ stderr: String = "") -> YourStepResult {
        YourStepResult(ok: false, reason: reasonLine(from: stderr))
    }

    /// First non-empty line of stderr with the `commandem: ` prefix removed.
    static func reasonLine(from stderr: String) -> String {
        for raw in stderr.split(whereSeparator: \.isNewline) {
            var line = raw.trimmingCharacters(in: .whitespaces)
            if line.isEmpty { continue }
            if line.hasPrefix("commandem: ") { line = String(line.dropFirst("commandem: ".count)) }
            return line
        }
        return ""
    }
}

struct CommandemYourStepRunner: YourStepRunner {
    let commandemPath: String?

    static func doneArgs(project: String, taskID: String) -> [String] {
        ["owner-steps", project, "--done", taskID]
    }
    static func snoozeArgs(project: String, taskID: String, hours: Int) -> [String] {
        ["owner-steps", project, "--snooze", taskID, "--for", "\(hours)h"]
    }

    func done(project: String, taskID: String) async -> YourStepResult {
        await run(Self.doneArgs(project: project, taskID: taskID))
    }
    func snooze(project: String, taskID: String, hours: Int) async -> YourStepResult {
        await run(Self.snoozeArgs(project: project, taskID: taskID, hours: hours))
    }

    private func run(_ args: [String]) async -> YourStepResult {
        guard let path = commandemPath else { return .failure() }
        return await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: path)
                p.arguments = args
                p.standardOutput = FileHandle.nullDevice
                let err = Pipe()
                p.standardError = err
                do {
                    try p.run()
                    // Drain before waiting so a chatty child cannot fill the pipe.
                    // Only the tail is kept: the verb's reason is a short line.
                    let data = err.fileHandleForReading.readDataToEndOfFile()
                    p.waitUntilExit()
                    if p.terminationStatus == 0 {
                        cont.resume(returning: .success)
                    } else {
                        let text = String(decoding: data.suffix(500), as: UTF8.self)
                        cont.resume(returning: .failure(text))
                    }
                } catch {
                    cont.resume(returning: .failure())
                }
            }
        }
    }
}

// MARK: - Controller

@MainActor
@Observable
final class YourStepsController {
    /// Ids hidden the moment the owner acts, before the next list read lands.
    private(set) var hidden: Set<String> = []
    private(set) var failure: String?
    /// Shows a plain line in the group (a refusal from Resolve with Admiral).
    func showNotice(_ text: String) { failure = text }
    @ObservationIgnored private let runner: any YourStepRunner
    @ObservationIgnored var onChanged: () -> Void

    init(runner: any YourStepRunner, onChanged: @escaping () -> Void = {}) {
        self.runner = runner
        self.onChanged = onChanged
    }

    /// A decision the owner already answered is closed by Go and never listed; if
    /// one slips through (an older read), it is hidden here rather than shown open.
    func visible(_ steps: [YourStep]) -> [YourStep] {
        steps.filter { !hidden.contains($0.id) && !($0.stepKind == .decision && $0.isAnsweredInChat) }
    }

    func markDone(_ step: YourStep) async {
        await act(step) { await self.runner.done(project: step.project, taskID: step.taskID) }
    }

    func snooze(_ step: YourStep, hours: Int = 24) async {
        await act(step) { await self.runner.snooze(project: step.project, taskID: step.taskID, hours: hours) }
    }

    private func act(_ step: YourStep, _ call: @escaping () async -> YourStepResult) async {
        hidden.insert(step.id)
        failure = nil
        // Done or snoozed: the marker in the chat clears with the card.
        NeedsYouChatMarkers.shared.clear(itemID: step.id)
        let result = await call()
        if result.ok {
            onChanged()
        } else {
            hidden.remove(step.id)
            failure = result.reason.isEmpty
                ? "Could not update \"\(step.title)\". Nothing was changed."
                : "Could not update \"\(step.title)\": \(result.reason). Nothing was changed."
        }
    }
}

// MARK: - Go to chat anchors and the transcript marker

/// Resolves an anchor string to a message of the open transcript.
/// "latest" means the last assistant message; "last-ask" means the message whose
/// text matches the saved excerpt (and nothing when none does); "src:<sourceID>" matches a source-bound history message;
/// a UUID string matches a message id. Anything else falls back to the last
/// assistant message, so a stale anchor still lands near the question.
enum NeedsYouAnchor {
    /// Go stores a concrete transcript message as "uuid:<id>". The app's live
    /// messages carry their own ids, so such an anchor is matched through the
    /// saved excerpt (the tail of the asking message). A concrete anchor never
    /// falls back to "the last message": that drift is the defect it replaces.
    static let concretePrefix = "uuid:"

    /// Go's anchor for a project whose last Claude session ended asking. It is
    /// per PROJECT, not per chat, so it may only mark a message whose text
    /// matches the saved excerpt: a tab without that text (a Codex tab in the
    /// same project, say) shows no marker. Never the last-message fallback.
    static let lastAsk = "last-ask"

    static func resolve(_ anchor: String?, in messages: [CommandemChat.ChatMessage],
                        excerpt: String? = nil) -> UUID? {
        guard let anchor, !anchor.isEmpty else { return nil }
        if anchor.hasPrefix(concretePrefix) || anchor == lastAsk {
            return matchExcerpt(excerpt, in: messages)
        }
        if anchor.hasPrefix("src:") {
            let src = String(anchor.dropFirst(4))
            if let m = messages.first(where: { $0.sourceID == src }) { return m.id }
        } else if let u = UUID(uuidString: anchor), messages.contains(where: { $0.id == u }) {
            return u
        }
        return messages.last(where: { $0.role == "assistant" })?.id
    }

    /// Why a concrete anchor could not be jumped to, in plain words.
    static let notLoadedReason = "That message is no longer in the loaded chat (it was compacted, or the chat was closed or restarted), so Go to chat cannot jump to it. The saved copy is below."

    /// The outcome of a Go to chat for a step: a message to scroll to, an
    /// excerpt-only fallback with its reason, or nothing to jump to.
    enum Jump: Equatable {
        case none
        case message(UUID)
        case excerptOnly(reason: String)
    }

    static func jump(anchor: String?, excerpt: String?, anchorNote: String?,
                     in messages: [CommandemChat.ChatMessage]) -> Jump {
        guard let anchor, !anchor.isEmpty else { return .none }
        if let id = resolve(anchor, in: messages, excerpt: excerpt) { return .message(id) }
        if anchor.hasPrefix(concretePrefix) { return .excerptOnly(reason: notLoadedReason) }
        return .none
    }

    /// True when the excerpt is a question, a hand-back phrase, or an options
    /// list. A done phrase, a status narration, and a turn that only ended
    /// early are not asks. This is the same classifier the auto-continue loop
    /// uses, so the pill cannot flag a tail the loop would continue from.
    static func isAskExcerpt(_ excerpt: String?) -> Bool {
        switch ContinuationHalt.classify(excerpt ?? "") {
        case .options, .awaitingDecision:
            return true
        case .donePhrase, nil:
            return false
        }
    }

    /// Whitespace-collapsed tail of an excerpt, cut after any redaction mask so
    /// a masked secret can never break a match.
    static func matchTail(_ excerpt: String?) -> String? {
        guard var t = excerpt, !t.isEmpty else { return nil }
        if t.hasPrefix("...") { t.removeFirst(3) } // the cap marker is not message text
        if let r = t.range(of: "[redacted", options: .backwards), let close = t[r.upperBound...].firstIndex(of: "]") {
            t = String(t[t.index(after: close)...])
        }
        let norm = collapse(t)
        guard norm.count >= 12 else { return nil }
        return String(norm.suffix(100))
    }

    static func collapse(_ s: String) -> String {
        s.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
    }

    private struct MemoKey: Equatable { let tail: String; let count: Int; let lastID: UUID?; let lastLen: Int }
    private static let memoLock = NSLock()
    nonisolated(unsafe) private static var memo: (key: MemoKey, value: UUID?)?

    /// Render-path safe: bounded to the newest 300 assistant rows and the last
    /// 1500 characters of each, and memoized on (tail, count, last row) so a
    /// body re-evaluation with an unchanged transcript costs one comparison.
    private static func matchExcerpt(_ excerpt: String?, in messages: [CommandemChat.ChatMessage]) -> UUID? {
        guard let tail = matchTail(excerpt) else { return nil }
        let key = MemoKey(tail: tail, count: messages.count, lastID: messages.last?.id, lastLen: messages.last?.text.utf8.count ?? 0)
        memoLock.lock()
        if let m = memo, m.key == key { memoLock.unlock(); return m.value }
        memoLock.unlock()
        var found: UUID?
        var seen = 0
        for m in messages.reversed() where m.role == "assistant" {
            seen += 1
            if seen > 300 { break }
            if collapse(String(m.text.suffix(1500))).contains(tail) { found = m.id; break }
        }
        memoLock.lock(); memo = (key, found); memoLock.unlock()
        return found
    }
}

struct NeedsYouChatMarker: Equatable {
    let itemID: String
    let anchor: String
    var excerpt: String = ""
}

/// Which chat message each project's open Needs you item points at. Derived
/// from the one shared list (`reconcile`), so a done or snoozed item loses its
/// marker with the next read. In-memory only; the transcript reads it without
/// any file IO.
@MainActor
@Observable
final class NeedsYouChatMarkers {
    static let shared = NeedsYouChatMarkers()

    private(set) var byProject: [String: NeedsYouChatMarker] = [:]
    /// Automatic pills require an explicit chat-ask row. The navigation
    /// marker can point at a roadmap or stalled item without showing a pill.
    private var askByProject: [String: NeedsYouChatMarker] = [:]
    /// Bumped by Go to chat; the pane scrolls to the anchor when it changes.
    private(set) var jumpToken: [String: Int] = [:]
    /// Bumped by "Branch from here"; the pane forks at the anchored message.
    private(set) var branchToken: [String: Int] = [:]
    /// Why the last Go to chat could not land on a message, per project.
    private(set) var unresolvedReason: [String: String] = [:]

    func marker(for project: String) -> NeedsYouChatMarker? { byProject[project] }

    /// Turns the owner marked "Not for me": their pill is cleared at once.
    /// `acknowledgedTurns` is this launch's immediate, per-message state;
    /// `persistedKeys` is what the Go corpus remembers across relaunches, keyed
    /// by session and message (see `turnKey`). The labeled example itself is
    /// stored by the Go recorder (AttentionFeedback.swift).
    private(set) var acknowledgedTurns: Set<UUID> = []
    private(set) var persistedKeys: Set<String> = []
    /// Why the persisted dismissals could not be read (nil when the last read worked).
    /// An unreadable corpus is not an empty one: the last good keys stay in place.
    private(set) var persistedReadFailure: String?
    /// A turn the owner raised ("Should have flagged me"), per project.
    private(set) var raisedTurn: [String: UUID] = [:]

    /// The stable identity of a turn across relaunches: the chat session plus
    /// the message's source id, else a hash of its text tail (message UUIDs are
    /// regenerated when a chat is reloaded).
    static func turnKey(session: String?, message m: CommandemChat.ChatMessage) -> String {
        let id: String
        if !m.sourceID.isEmpty { id = m.sourceID }
        else {
            var h: UInt64 = 0xcbf29ce484222325
            for b in NeedsYouAnchor.collapse(String(m.text.suffix(300))).utf8 { h = (h ^ UInt64(b)) &* 0x100000001b3 }
            id = "t:" + String(h, radix: 16)
        }
        return (session ?? "") + "|" + id
    }

    func acknowledge(turn: UUID) {
        if acknowledgedTurns.insert(turn).inserted {
            raisedTurn = raisedTurn.filter { $0.value != turn }
        }
    }
    func loadPersisted(_ keys: [String]) {
        let next = Set(keys)
        if next != persistedKeys { persistedKeys = next }
        if persistedReadFailure != nil { persistedReadFailure = nil }
    }
    /// A failed read keeps the last good keys and records why.
    func notePersistedReadFailed(_ why: String) {
        if persistedReadFailure != why { persistedReadFailure = why }
    }
    func raise(turn: UUID, project: String) {
        acknowledgedTurns.remove(turn)
        if raisedTurn[project] != turn { raisedTurn[project] = turn }
    }

    /// The message this chat's Needs you pill sits on: a turn the owner raised,
    /// else the project marker's message, never one the owner acknowledged
    /// (this launch or an earlier one).
    func visibleMessage(for project: String, session: String? = nil,
                        in messages: [CommandemChat.ChatMessage]) -> UUID? {
        if let r = raisedTurn[project], messages.contains(where: { $0.id == r }) { return r }
        let m = askByProject[project]
        guard let id = NeedsYouAnchor.resolve(m?.anchor, in: messages, excerpt: m?.excerpt),
              !acknowledgedTurns.contains(id),
              let msg = messages.first(where: { $0.id == id }),
              NeedsYouAnchor.isAskExcerpt(msg.text) else { return nil }
        if !persistedKeys.isEmpty,
           persistedKeys.contains(Self.turnKey(session: session, message: msg)) { return nil }
        return id
    }

    func pillProvenance(for project: String, session: String? = nil, turn: UUID,
                        in messages: [CommandemChat.ChatMessage]) -> (sourceItemKind: String, rule: String)? {
        guard visibleMessage(for: project, session: session, in: messages) == turn else { return nil }
        if raisedTurn[project] == turn { return ("owner_feedback", "manual_raise") }
        return (NeedsYouItem.Kind.stalled.rawValue, "last_ask")
    }

    func token(for project: String) -> Int { jumpToken[project] ?? 0 }
    func branchToken(for project: String) -> Int { branchToken[project] ?? 0 }
    func reportUnresolved(project: String, reason: String?) {
        if unresolvedReason[project] != reason { unresolvedReason[project] = reason }
    }
    func requestBranch(project: String, anchor: String?, excerpt: String?) {
        if let anchor, !anchor.isEmpty {
            byProject[project] = NeedsYouChatMarker(itemID: "branch:\(project)", anchor: anchor, excerpt: excerpt ?? "")
        }
        branchToken[project, default: 0] += 1
    }

    /// Keep the first navigation anchor and the first verified ask per
    /// project. A roadmap step can have an exact chat anchor for navigation.
    func reconcile(items: [NeedsYouItem]) {
        var next: [String: NeedsYouChatMarker] = [:]
        var nextAsks: [String: NeedsYouChatMarker] = [:]
        for item in items {
            guard item.kind == .ownerStep || item.kind == .stalled,
                  let anchor = item.anchor, !anchor.isEmpty else { continue }
            let marker = NeedsYouChatMarker(itemID: item.id, anchor: anchor, excerpt: item.askExcerpt ?? "")
            if next[item.project] == nil { next[item.project] = marker }

            // AsksOwner is also true when a turn ended early, and matchTail
            // only checks length, so a status narration on an asked row used
            // to wear the pill. Require a real ask in the excerpt as well as
            // the exact asked row.
            if item.kind == .stalled, item.id == "asked:\(item.project)",
               item.reasonKind == "waiting_on_you", anchor == NeedsYouAnchor.lastAsk,
               NeedsYouAnchor.matchTail(item.askExcerpt) != nil,
               NeedsYouAnchor.isAskExcerpt(item.askExcerpt),
               nextAsks[item.project] == nil {
                nextAsks[item.project] = marker
            }
        }
        if next != byProject { byProject = next }
        if nextAsks != askByProject { askByProject = nextAsks }
    }

    #if DEBUG
    /// Live-snapshot scenario only: put the Needs you marker on a project's chat.
    func setMarkerForLiveScenario(project: String, anchor: String, excerpt: String) {
        let marker = NeedsYouChatMarker(itemID: "live:\(project)", anchor: anchor, excerpt: excerpt)
        byProject[project] = marker
        askByProject[project] = marker
    }
    #endif

    func clear(itemID: String) {
        byProject = byProject.filter { $0.value.itemID != itemID }
        askByProject = askByProject.filter { $0.value.itemID != itemID }
    }

    /// Go to chat: make sure the marker exists for `anchor` and ask the pane to
    /// scroll to it.
    func goToChat(project: String, anchor: String?, excerpt: String? = nil, itemID: String? = nil) {
        // The clicked step's own anchor wins over the first-item marker that
        // `reconcile` derived, so a second step lands on its own message.
        if let anchor, !anchor.isEmpty {
            let kept = byProject[project]?.anchor == anchor ? byProject[project]?.excerpt : nil
            byProject[project] = NeedsYouChatMarker(itemID: itemID ?? "goto:\(project)", anchor: anchor,
                                                    excerpt: excerpt ?? kept ?? "")
        }
        unresolvedReason[project] = nil
        jumpToken[project, default: 0] += 1
    }
}

// MARK: - Cards

/// A copyable box: a command or link with a copy button.
private struct StepCopyBox: View {
    let text: String
    let isLink: Bool
    var body: some View {
        HStack(spacing: Space.xs) {
            Text(text)
                .font(.system(.callout, design: .monospaced))
                .textSelection(.enabled)
                .lineLimit(2).truncationMode(.middle)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button {
                if isLink, let url = URL(string: text) { LinkOpen.open(url) }
            } label: { Image(systemName: "arrow.up.right.square") }
                .buttonStyle(.borderless).opacity(isLink ? 1 : 0).disabled(!isLink)
                .accessibilityLabel("Open link")
            Button {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(text, forType: .string)
            } label: { Image(systemName: "doc.on.doc") }
                .buttonStyle(.borderless)
                .accessibilityLabel("Copy \(isLink ? "link" : "command")")
        }
        .padding(.horizontal, Space.xs).padding(.vertical, 4)
        .background(Color.secondary.opacity(0.10), in: RoundedRectangle(cornerRadius: Radius.sm))
    }
}

/// Wording for the answered state, kept pure so a test can pin it.
enum YourStepCardText {
    /// One plain sentence for why a step will not close on its own, nil when
    /// detection is fine (waiting for a reply, answered, or not applicable).
    static func unreadableLine(status: String?, note: String?) -> String? {
        guard status == "unreadable" else { return nil }
        switch note ?? "" {
        case "anchor_not_found":
            return "The asking message is too far back to find, so this will not close when you answer. Mark it done yourself."
        case "session_unknown", "transcript_missing", "no_chat":
            return "The chat that asked this is gone, so this will not close when you answer. Mark it done yourself."
        case "unsupported_agent":
            return "This chat's agent cannot be read for answers. Mark it done yourself."
        default:
            return "Commandem could not read the asking chat, so mark this done yourself."
        }
    }

    static func answeredLine(_ excerpt: String?) -> String {
        let e = (excerpt ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return e.isEmpty ? "Answered in chat" : "Answered in chat: \(e)"
    }
}

struct YourStepCard: View {
    let step: YourStep
    var onDone: () -> Void
    var onSnooze: () -> Void
    var onGoToChat: (() -> Void)? = nil
    /// Resolve with Admiral: every owner step is asked and answered through the
    /// Admiral, which relays the answer to the lane that raised it.
    var onResolve: (() -> Void)? = nil
    /// Branch from here: offered when the asking message is in the loaded chat.
    var onBranch: (() -> Void)? = nil
    /// What Go to chat can do for this step right now.
    var jump: NeedsYouAnchor.Jump = .none

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(alignment: .firstTextBaseline, spacing: Space.xs) {
                Image(systemName: "person.fill.checkmark").foregroundStyle(HomeTone.needsYou.color)
                Text(step.title).font(.headline).lineLimit(3)
                Spacer(minLength: Space.sm)
                if !step.age.isEmpty { Text(step.age).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor) }
            }
            Text([step.project, step.missionTitle].filter { !$0.isEmpty }.joined(separator: " / "))
                .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor).lineLimit(1)
            ForEach(Array(StepNoteParser.segments(step.note).enumerated()), id: \.offset) { _, seg in
                switch seg {
                case .text(let t): Text(t).font(.callout).fixedSize(horizontal: false, vertical: true)
                case .link(let u): StepCopyBox(text: u.absoluteString, isLink: true)
                case .command(let c): StepCopyBox(text: c, isLink: false)
                }
            }
            if step.isAnsweredInChat {
                HStack(alignment: .firstTextBaseline, spacing: Space.xs) {
                    Image(systemName: "checkmark.bubble.fill").foregroundStyle(Color.green)
                    Text(YourStepCardText.answeredLine(step.answerExcerpt))
                        .font(.callout).lineLimit(4).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(Space.xs)
                .background(Color.green.opacity(0.12), in: RoundedRectangle(cornerRadius: Radius.sm))
                .accessibilityIdentifier("yoursteps.answered.\(step.taskID)")
            }
            if let line = YourStepCardText.unreadableLine(status: step.answerStatus, note: step.answerNote) {
                Text(line).font(.caption).foregroundStyle(HomeType.secondaryColor)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("yoursteps.unreadable.\(step.taskID)")
            }
            if case .excerptOnly(let reason) = jump {
                VStack(alignment: .leading, spacing: 2) {
                    Text(reason).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                        .fixedSize(horizontal: false, vertical: true)
                    if let ex = step.askExcerpt, !ex.isEmpty {
                        Text(ex).font(.callout).lineLimit(8).textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(Space.xs)
                            .background(Color.secondary.opacity(0.10), in: RoundedRectangle(cornerRadius: Radius.sm))
                            .accessibilityIdentifier("yoursteps.excerpt.\(step.taskID)")
                    } else {
                        Text("No copy of the message was saved for this step.")
                            .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    }
                }
            }
            HStack(spacing: Space.xs) {
                Button("Done", action: onDone).buttonStyle(.borderedProminent).controlSize(.small)
                    .tint(step.isAnsweredInChat ? Color.green : nil)
                    .accessibilityIdentifier("yoursteps.done.\(step.taskID)")
                Button("Snooze", action: onSnooze).controlSize(.small)
                    .accessibilityIdentifier("yoursteps.snooze.\(step.taskID)")
                if let onGoToChat, step.hasChat {
                    Button("Go to chat", action: onGoToChat).controlSize(.small)
                        .accessibilityIdentifier("yoursteps.chat.\(step.taskID)")
                }
                if let onBranch, case .message = jump {
                    Button("Branch from here", action: onBranch).controlSize(.small)
                        .help("Fork the conversation at the message that asked, keeping the original")
                        .accessibilityIdentifier("yoursteps.branch.\(step.taskID)")
                }
                if let onResolve {
                    Button("Resolve with Admiral", action: onResolve).controlSize(.small)
                        .help("Open \(AdmiralBranding.name): it asks you this step in its chat and sends your answer to the lane that raised it")
                        .accessibilityIdentifier("yoursteps.resolve.\(step.taskID)")
                }
            }
        }
        .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(HomeTone.needsYou.color.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.md))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Your step: \(step.title)")
    }
}

/// The "Your steps" group: one card per step. Renders nothing when empty.
struct YourStepsGroup: View {
    let steps: [YourStep]
    let controller: YourStepsController
    var onGoToChat: (YourStep) -> Void = { _ in }
    var onResolve: (YourStep) -> Void = { _ in }
    var onBranch: (YourStep) -> Void = { _ in }
    var jumpFor: (YourStep) -> NeedsYouAnchor.Jump = { _ in .none }

    var body: some View {
        let shown = controller.visible(steps)
        if !shown.isEmpty || controller.failure != nil {
            HomeCard("Your steps", systemImage: "person.fill.checkmark", count: shown.count, tone: .needsYou) {
                if let f = controller.failure {
                    Text(f).font(HomeType.secondary).foregroundStyle(HomeTone.failed.color)
                }
                ForEach(shown) { step in
                    YourStepCard(step: step,
                                 onDone: { Task { await controller.markDone(step) } },
                                 onSnooze: { Task { await controller.snooze(step) } },
                                 onGoToChat: { onGoToChat(step) },
                                 onResolve: { onResolve(step) },
                                 onBranch: { onBranch(step) },
                                 jump: jumpFor(step))
                }
            }
        }
    }
}

/// Bridge insertion: reads the shared list, owns a controller wired to the verb.
struct BridgeYourSteps: View {
    let model: CommandemModel
    let items: [NeedsYouItem]
    var onOpenProject: (String) -> Void
    @State private var controller: YourStepsController?

    var body: some View {
        let steps = items.compactMap(YourStep.init(item:))
        YourStepsGroup(steps: steps, controller: controller ?? placeholder,
                       onGoToChat: { step in
            NeedsYouChatMarkers.shared.goToChat(project: step.project, anchor: step.anchor,
                                                excerpt: step.askExcerpt, itemID: step.id)
            ChatRegistry.shared.viewState(for: step.project).tab = .chat
            onOpenProject(step.project)
        }, onResolve: { step in
            // Posts the clicked step (not the oldest); a refusal is shown as
            // its plain reason on the step list.
            AdmiralWakeWiring.openPanel()
            Task {
                let outcome = await AdmiralStepsStore.shared.resolve(project: step.project, taskID: step.taskID)
                if case .refused(let why) = outcome { (controller ?? placeholder).showNotice(why) }
            }
        }, onBranch: { step in
            NeedsYouChatMarkers.shared.requestBranch(project: step.project, anchor: step.anchor, excerpt: step.askExcerpt)
            ChatRegistry.shared.viewState(for: step.project).tab = .chat
            onOpenProject(step.project)
        }, jumpFor: { step in Self.jump(for: step) })
        .task {
            if controller == nil {
                controller = YourStepsController(runner: CommandemYourStepRunner(commandemPath: model.commandemPath),
                                                 onChanged: { Task { await model.needsYouStore.refresh(model: model) } })
            }
        }
    }

    /// Resolved against the chat only when one already exists (never creates
    /// one from a render path); a not-yet-open chat reports its reason on the
    /// first Go to chat instead.
    @MainActor
    static func jump(for step: YourStep) -> NeedsYouAnchor.Jump {
        if let reason = NeedsYouChatMarkers.shared.unresolvedReason[step.project],
           (step.anchor ?? "").hasPrefix(NeedsYouAnchor.concretePrefix) {
            return .excerptOnly(reason: reason)
        }
        guard let chat = ChatRegistry.shared.existingChat(for: step.project) else { return .none }
        let j = NeedsYouAnchor.jump(anchor: step.anchor, excerpt: step.askExcerpt, anchorNote: step.anchorNote, in: chat.messages)
        if case .message = j { return j }
        return .none
    }

    private var placeholder: YourStepsController {
        YourStepsController(runner: CommandemYourStepRunner(commandemPath: nil))
    }
}

/// Project Overview insertion: this project's steps, same cards.
struct ProjectYourStepsSection: View {
    let model: CommandemModel
    let project: String
    var onOpenChat: (String) -> Void = { _ in }

    var body: some View {
        BridgeYourSteps(model: model, items: model.needsYou.items(for: project), onOpenProject: onOpenChat)
    }
}

// MARK: - Waiting-chat question and option chips

/// The first line of what a waiting chat asks, with its options as chips.
/// Tapping a chip drafts it in that project's composer; it never sends.
struct AskedQuestionChips: View {
    let question: String
    let options: [String]
    let onDraft: (String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(question).font(.callout).lineLimit(2)
            if !options.isEmpty {
                HStack(spacing: Space.xs) {
                    ForEach(Array(options.prefix(4).enumerated()), id: \.offset) { _, o in
                        Button(o) { onDraft(o) }.controlSize(.small).lineLimit(1)
                            .accessibilityHint("Drafts this answer in the composer without sending")
                    }
                }
            }
        }
    }

    /// The production draft action: the composer's existing hand-off.
    @MainActor
    static func draft(_ text: String, project: String) {
        ChatRegistry.shared.chat(for: project).pendingDraft = text
        ChatRegistry.shared.viewState(for: project).tab = .chat
    }
}

// MARK: - Pane hookup

/// Scrolls the chat to the anchored message when Go to chat is tapped, whether
/// the pane was already open (token change) or mounts afterward (onAppear sees
/// a newer token than it last honored). One line in CommandemChatPane applies it.
struct NeedsYouJumpModifier: ViewModifier {
    let project: String
    let messages: [CommandemChat.ChatMessage]
    @Binding var target: UUID?
    /// Branch from here: called with the asking message (nil when it is not
    /// in the loaded transcript) once the owner asks to branch.
    var onBranch: (UUID?) -> Void = { _ in }
    @State private var honored = 0
    @State private var honoredBranch = 0

    func body(content: Content) -> some View {
        let token = NeedsYouChatMarkers.shared.token(for: project)
        let branch = NeedsYouChatMarkers.shared.branchToken(for: project)
        content
            .onChange(of: token) { _, _ in jump() }
            .onChange(of: branch) { _, _ in doBranch() }
            .onAppear {
                if token != honored { jump() }
                if branch != honoredBranch { doBranch() }
            }
    }

    private func markerResolution() -> UUID? {
        let marker = NeedsYouChatMarkers.shared.marker(for: project)
        return NeedsYouAnchor.resolve(marker?.anchor, in: messages, excerpt: marker?.excerpt)
    }

    private func doBranch() {
        honoredBranch = NeedsYouChatMarkers.shared.branchToken(for: project)
        onBranch(markerResolution())
    }

    private func jump() {
        let token = NeedsYouChatMarkers.shared.token(for: project)
        honored = token
        let marker = NeedsYouChatMarkers.shared.marker(for: project)
        guard let id = markerResolution() else {
            // A concrete anchor that is not in the loaded transcript: say so on
            // the step instead of landing somewhere else.
            let concrete = marker?.anchor.hasPrefix(NeedsYouAnchor.concretePrefix) == true
            NeedsYouChatMarkers.shared.reportUnresolved(project: project, reason: concrete ? NeedsYouAnchor.notLoadedReason : nil)
            return
        }
        NeedsYouChatMarkers.shared.reportUnresolved(project: project, reason: nil)
        target = id
        // Clear shortly after so a second Go to chat to the same message scrolls again.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) { if target == id { target = nil } }
    }
}

// MARK: - Get help and Branch from here (pure parts)

/// The draft "Get help" drops into the project's composer. It tees text for
/// review and never sends. No model output; plain assembly of the step.
enum StepHelp {
    static func draft(for step: YourStep) -> String {
        var lines = ["Please walk me through resolving this step, one action at a time, and tell me how we will know it is done.", ""]
        lines.append("Step: \(step.title)")
        if !step.note.isEmpty { lines.append("Note: \(step.note)") }
        if !step.missionID.isEmpty || !step.missionTitle.isEmpty {
            lines.append("Mission: \([step.missionID, step.missionTitle].filter { !$0.isEmpty }.joined(separator: " "))")
        }
        lines.append("Project: \(step.project)")
        if let ex = step.askExcerpt, !ex.isEmpty {
            lines.append("")
            lines.append("The message that raised it (saved, redacted):")
            lines.append(String(ex.prefix(2048)).split(separator: "\n", omittingEmptySubsequences: false).map { "> " + $0 }.joined(separator: "\n"))
        }
        return lines.joined(separator: "\n")
    }

    /// The production hand-off: the composer's existing pendingDraft, then the chat tab.
    @MainActor
    static func open(_ step: YourStep) {
        ChatRegistry.shared.chat(for: step.project).pendingDraft = draft(for: step)
        ChatRegistry.shared.viewState(for: step.project).tab = .chat
    }
}

enum StepBranchPlan: Equatable {
    case fork
    case rewind(fromEnd: Int, expect: String)
    case unavailable(String)
}

enum StepBranch {
    /// Branch at the asking message: rewind to just before the next owner
    /// message (so the ask is kept), or fork when the ask is the last turn.
    /// Gated by the same canRewind as edit-and-rewind.
    static func plan(messages: [CommandemChat.ChatMessage], askID: UUID, canRewind: Bool) -> StepBranchPlan {
        guard canRewind else {
            return .unavailable("Branching is unavailable for this provider or privacy mode. Earlier history is unchanged.")
        }
        guard let idx = messages.firstIndex(where: { $0.id == askID }) else {
            return .unavailable("That message is not in the loaded chat, so there is nothing to branch from.")
        }
        var userNumber = 0
        for (i, m) in messages.enumerated() where m.role == "user" {
            userNumber += 1
            if i > idx, !m.queued {
                guard let t = ChatPaneView.rewindTarget(messages, beforeUserIndex: userNumber) else { break }
                return .rewind(fromEnd: t.fromEnd, expect: t.expect)
            }
        }
        return .fork
    }
}
