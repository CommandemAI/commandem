import SwiftUI

// Owner steps resolved through the Admiral (Mission m-e35424b8, owner decision
// 2026-11-26). Go owns every decision: `commandem admiral steps --json` says
// which step to ask next (one at a time) and the exact message to post;
// `admiral asked` records the post; `admiral relay` sends the owner's answer
// back to the lane that raised the step. This file is the shell: it posts the
// message the verb returned into the Admiral chat (the app, not the model),
// records it, and renders the section. Everything slow runs through the
// injected async runner (a subprocess, off the main thread).

struct AdmiralStepRow: Equatable, Identifiable {
    let id: String
    let project: String
    let taskID: String
    let title: String
    let kind: String
    let status: String
    let age: String
    let options: [String]
    let message: String
}

struct AdmiralStepQueue: Equatable {
    var count: Int
    var awaiting: Int
    var nextID: String
    var rows: [AdmiralStepRow]

    static let empty = AdmiralStepQueue(count: 0, awaiting: 0, nextID: "", rows: [])
}

enum AdmiralStepsDecode {
    static func queue(_ r: CommandemExec.Result) -> AdmiralStepQueue? {
        guard r.ok, let data = r.output.data(using: .utf8),
              let root = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
              let o = root["admiral_steps"] as? [String: Any] else { return nil }
        func str(_ v: Any?) -> String { (v as? String) ?? "" }
        let rows: [AdmiralStepRow] = ((o["steps"] as? [Any]) ?? []).compactMap { raw in
            guard let s = raw as? [String: Any], !str(s["id"]).isEmpty else { return nil }
            return AdmiralStepRow(id: str(s["id"]), project: str(s["project"]), taskID: str(s["task_id"]),
                                  title: str(s["title"]), kind: str(s["kind"]), status: str(s["status"]),
                                  age: str(s["age"]), options: ((s["options"] as? [Any]) ?? []).compactMap { $0 as? String },
                                  message: str(s["message"]))
        }
        return AdmiralStepQueue(count: (o["count"] as? Int) ?? rows.count, awaiting: (o["awaiting"] as? Int) ?? 0,
                                nextID: str(o["next_id"]), rows: rows)
    }
}

/// Wording, kept pure so a test can pin it.
enum AdmiralStepsText {
    static let maxShown = 6

    static func header(_ q: AdmiralStepQueue) -> String {
        q.count == 1 ? "Your steps: 1 waiting" : "Your steps: \(q.count) waiting"
    }

    static func statusLine(_ r: AdmiralStepRow) -> String {
        switch r.status {
        case "asked": return "Asked in this chat. Reply here."
        case "answered": return r.kind == "decision" ? "Answered" : "Answered, confirm done?"
        default: return "Queued"
        }
    }

    /// One scrolled document, not a stack of composed rows.
    static func document(_ q: AdmiralStepQueue) -> AttributedString {
        var out = AttributedString()
        for r in q.rows.prefix(maxShown) {
            var title = AttributedString("\(r.project): \(r.title)\n")
            title.font = .callout
            out += title
            var status = AttributedString(statusLine(r) + (r.age.isEmpty ? "" : " (\(r.age))") + "\n")
            status.font = .caption
            status.foregroundColor = .secondary
            out += status
        }
        let extra = q.rows.count - maxShown
        if extra > 0 { out += AttributedString("and \(extra) more\n") }
        return out
    }

    /// Answered task steps wait for one tap.
    static func confirmable(_ q: AdmiralStepQueue) -> [AdmiralStepRow] {
        q.rows.filter { $0.status == "answered" && $0.kind != "decision" }
    }
}

@MainActor
final class AdmiralStepsStore: ObservableObject {
    static let shared = AdmiralStepsStore()

    typealias Runner = @Sendable (_ args: [String]) async -> CommandemExec.Result
    typealias Sender = @MainActor (_ text: String) async -> AdmiralSendOutcome

    @Published private(set) var queue: AdmiralStepQueue = .empty
    @Published private(set) var failure: String?

    var runner: Runner
    var send: Sender
    /// The Admiral chat's address, nil until the chat exists.
    var chatAddress: @MainActor () -> String?
    /// True when the Admiral chat is between turns. A step posted while the
    /// Admiral runs a tool is folded into that tool's result by Claude Code
    /// instead of arriving as a user turn, so the post never appears as one
    /// and the ask can never be recorded (2026-11-27, t-342cb017). The queue
    /// therefore posts only on idle and defers while the chat is busy.
    var chatIdle: @MainActor () -> Bool
    /// True while the next step waits for the chat to go idle.
    @Published private(set) var deferredForBusy = false
    var recordRetries: Int
    var recordDelay: Duration
    var pollInterval: Duration

    /// Steps whose post the chat accepted but whose `asked` record has not
    /// landed yet: only the record is retried, the post is never repeated.
    private var postedUnrecorded: Set<String> = []
    private var registeredAddress: String?
    private var polling = false
    private var loop: Task<Void, Never>?

    init(runner: @escaping Runner = { _ in CommandemExec.Result(ok: false, output: "", stderr: "not configured", exitCode: -1) },
         send: @escaping Sender = { _ in .failed("not configured") },
         chatAddress: @escaping @MainActor () -> String? = { nil },
         chatIdle: @escaping @MainActor () -> Bool = { true },
         recordRetries: Int = 4, recordDelay: Duration = .seconds(2), pollInterval: Duration = .seconds(20)) {
        self.runner = runner
        self.send = send
        self.chatAddress = chatAddress
        self.chatIdle = chatIdle
        self.recordRetries = recordRetries
        self.recordDelay = recordDelay
        self.pollInterval = pollInterval
    }

    func setQueueForPreview(_ q: AdmiralStepQueue) { queue = q }

    func start() {
        guard loop == nil else { return }
        loop = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                await self.pollOnce()
                try? await Task.sleep(for: self.pollInterval)
            }
        }
    }

    func stop() { loop?.cancel(); loop = nil }

    /// One poll: bind the @admiral name once per chat address, read the queue,
    /// and post the next step when Go names one.
    @discardableResult
    func pollOnce() async -> Bool {
        guard !polling else { return false }
        polling = true
        defer { polling = false }
        let address = chatAddress()
        if let address, address != registeredAddress {
            // Idempotent. A refusal (the name is held by another tab) is shown
            // once and not retried every poll.
            registeredAddress = address
            let r = await runner(["admiral", "register", "--chat", address])
            if !r.ok { failure = firstLine(r.stderr, fallback: "Could not register the Admiral name.") }
        }
        guard let q = AdmiralStepsDecode.queue(await runner(["admiral", "steps", "--json"])) else { return false }
        queue = q
        guard let address else { return false }
        // A post accepted earlier whose record failed: record it first.
        var recordedNow = false
        for id in postedUnrecorded {
            if let row = q.rows.first(where: { $0.id == id }) {
                if await record(row, address: address) { recordedNow = true }
            } else { postedUnrecorded.remove(id) }
        }
        // `q` predates the record: post nothing from it this poll.
        if recordedNow || !postedUnrecorded.isEmpty { return recordedNow }
        guard !q.nextID.isEmpty, !postedUnrecorded.contains(q.nextID),
              let row = q.rows.first(where: { $0.id == q.nextID }), row.status == "pending" else {
            deferredForBusy = false
            return false
        }
        // Idle only: a mid-turn post lands inside a tool result, not as a user
        // turn, and could never be recorded. The next poll tries again.
        guard chatIdle() else {
            deferredForBusy = true
            return false
        }
        deferredForBusy = false
        switch await send(row.message) {
        case .failed(let why):
            failure = "Could not post a step to \(AdmiralBranding.name): \(why)"
            return false
        case .accepted:
            failure = nil
            postedUnrecorded.insert(row.id)
            return await record(row, address: address)
        }
    }

    /// Records the post. The transcript can lag the chat's receipt, so a
    /// "not in the transcript yet" refusal is retried a few times.
    private func record(_ row: AdmiralStepRow, address: String) async -> Bool {
        for attempt in 0..<max(1, recordRetries) {
            let r = await runner(["admiral", "asked", row.taskID, "--anchor", "latest", "--chat", address])
            if r.ok {
                postedUnrecorded.remove(row.id)
                if let q = AdmiralStepsDecode.queue(await runner(["admiral", "steps", "--json"])) { queue = q }
                return true
            }
            if attempt + 1 < recordRetries { try? await Task.sleep(for: recordDelay) }
        }
        failure = "Posted a step but could not record it yet; will retry."
        return false
    }

    /// One tap on an answered task step: the existing owner action.
    func confirmDone(_ row: AdmiralStepRow) async {
        failure = nil
        let r = await runner(["owner-steps", row.project, "--done", row.taskID])
        if !r.ok { failure = firstLine(r.stderr, fallback: "Could not mark the step done.") }
        if let q = AdmiralStepsDecode.queue(await runner(["admiral", "steps", "--json"])) { queue = q }
    }

    private func firstLine(_ s: String, fallback: String) -> String {
        s.split(whereSeparator: \.isNewline).first.map(String.init) ?? fallback
    }
}

/// The "Your steps" section of the Admiral panel.
struct AdmiralStepsSection: View {
    @ObservedObject var store: AdmiralStepsStore

    var body: some View {
        if store.queue.count > 0 || store.failure != nil {
            Divider()
            VStack(alignment: .leading, spacing: Space.xs) {
                Text(AdmiralStepsText.header(store.queue)).font(.caption.bold())
                    .accessibilityIdentifier("admiral.steps.header")
                if store.queue.count > 0 {
                    Text(AdmiralStepsText.document(store.queue))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityIdentifier("admiral.steps.list")
                }
                ForEach(AdmiralStepsText.confirmable(store.queue)) { row in
                    Button("Confirm done: \(row.title)") { Task { await store.confirmDone(row) } }
                        .controlSize(.small).lineLimit(1)
                        .accessibilityIdentifier("admiral.steps.confirm.\(row.taskID)")
                }
                if let f = store.failure {
                    Text(f).font(.caption).foregroundStyle(.orange).lineLimit(2)
                        .accessibilityIdentifier("admiral.steps.failure")
                }
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityIdentifier("admiral.steps")
        }
    }
}
