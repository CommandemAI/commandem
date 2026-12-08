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
    /// Go's note when the step's post reached the chat but was never recorded
    /// and the queue moved past it. Empty otherwise.
    var stranded: String = ""
    /// Go's reason when it will not ask the step on its own (filed long ago, or its
    /// project has been quiet). Empty otherwise.
    var stale: String = ""
    /// Go's reason when it holds the step back because it has no options and no note.
    var incomplete: String = ""
    /// Go's reason the Resolve with Admiral button cannot post this step. Empty when it can.
    var unpostable: String = ""
}

struct AdmiralStepQueue: Equatable {
    var count: Int
    var awaiting: Int
    var nextID: String
    var rows: [AdmiralStepRow]
    var alerts: [AdmiralAlertRow] = []
    var hiddenAlerts: [AdmiralHiddenAlert] = []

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
                                  message: str(s["message"]), stranded: str(s["stranded"]),
                                  stale: str(s["stale"]), incomplete: str(s["incomplete"]),
                                  unpostable: str(s["unpostable"]))
        }
        return AdmiralStepQueue(count: (o["count"] as? Int) ?? rows.count, awaiting: (o["awaiting"] as? Int) ?? 0,
                                nextID: str(o["next_id"]), rows: rows,
                                alerts: AdmiralAlertRow.decodeList(o["alerts"]))
    }
}

/// Wording, kept pure so a test can pin it.
enum AdmiralStepsText {
    /// Rows listed in the expanded document (one scrolled Text); the rest are summarized.
    static let maxShown = 50

    static func header(_ q: AdmiralStepQueue) -> String {
        q.count == 1 ? "Your steps: 1 waiting" : "Your steps: \(q.count) waiting"
    }

    static func statusLine(_ r: AdmiralStepRow) -> String {
        switch r.status {
        case "asked": return "Asked in this chat. Reply here."
        case "answered": return r.kind == "decision" ? "Answered" : "Answered, confirm done?"
        default:
            if !r.stranded.isEmpty { return "Posted, not recorded; skipped for now" }
            if !r.incomplete.isEmpty { return "Held back: " + r.incomplete }
            if !r.stale.isEmpty { return r.stale.prefix(1).uppercased() + r.stale.dropFirst() }
            return "Queued"
        }
    }

    /// One scrolled document, not a stack of composed rows.
    static func document(_ q: AdmiralStepQueue, linkConfirm: Bool = false) -> AttributedString {
        var out = AttributedString()
        for r in q.rows.prefix(maxShown) {
            var title = AttributedString("\(r.project): \(r.title)\n")
            title.font = .callout
            out += title
            var status = AttributedString(statusLine(r) + (r.age.isEmpty ? "" : " (\(r.age))"))
            status.font = .caption
            status.foregroundColor = .secondary
            out += status
            // The one-tap confirmation rides in the document as a link, not a stacked button.
            if linkConfirm, r.status == "answered", r.kind != "decision",
               let id = r.id.addingPercentEncoding(withAllowedCharacters: .alphanumerics),
               let url = URL(string: "\(AdmiralStepsSection.confirmScheme)://confirm?id=\(id)") {
                var confirm = AttributedString("  Confirm done")
                confirm.font = .caption.bold()
                confirm.link = url
                out += confirm
            }
            out += AttributedString("\n")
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

    private(set) var observedStepCount: Int?

    @Published private(set) var queue: AdmiralStepQueue = .empty {
        didSet {
            observedStepCount = queue.count
            let current = readAlertIDs.intersection(queue.alerts.map(\.id))
            if current != readAlertIDs { readAlertIDs = current }
        }
    }
    @Published private var readAlertIDs: Set<String> = []

    var unreadAlertCount: Int { queue.alerts.count { !readAlertIDs.contains($0.id) } }

    func markAlertsRead() {
        let current = readAlertIDs.union(queue.alerts.map(\.id))
        if current != readAlertIDs { readAlertIDs = current }
    }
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
    /// How long a post may stay unrecorded before the queue stops holding for
    /// it (matches Go's stranded grace). The post is never repeated; the row
    /// carries Go's note and `failure` says it was skipped.
    var recordGiveUp: Duration = .seconds(600)

    /// Steps whose post the chat accepted but whose `asked` record has not
    /// landed yet: only the record is retried, the post is never repeated.
    private var postedUnrecorded: Set<String> = []
    private var postedAt: [String: ContinuousClock.Instant] = [:]
    /// Posted and not (yet) recorded as asked, or given up on: never posted
    /// again. Persisted (additive key) so a relaunch cannot repost a step whose
    /// record failed: Project3 t-22966361 was posted again after the 2026-11-28
    /// relaunch because this lived only in memory (Mission m-92ecc379).
    static let neverRepostKey = "commandem.admiralSteps.neverRepost"
    private var abandoned: Set<String> {
        get { Set(TestPrefsOverride.defaults.stringArray(forKey: Self.neverRepostKey) ?? []) }
        set { TestPrefsOverride.defaults.set(newValue.sorted(), forKey: Self.neverRepostKey) }
    }
    private var registeredAddress: String?
    private var registerFailures = 0
    private var registerSkips = 0
    private var registerAddress: String?
    /// The text of the current register failure, so a later success clears
    /// exactly that line and never another failure's.
    private var registerFailure: String?

    private func clearRegisterFailure() {
        if let f = registerFailure, failure == f { failure = nil }
        registerFailure = nil
    }

    /// Plain words for Go's register refusals; the raw `commandem:` line is
    /// never shown.
    static func registerFailureText(_ stderr: String) -> String {
        let s = stderr.lowercased()
        if s.contains("register @") || s.contains("already") || s.contains("held") {
            return "The name @admiral is held by another tab. Free it there, then it registers here."
        }
        return "The \(AdmiralBranding.name) name is not registered yet. Retrying."
    }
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

    /// Dismiss, snooze, restore or mute an alert: Go holds the state, so run the
    /// verb and re-read the queue. A refusal is shown in `failure`.
    func hide(_ action: AdmiralAlertHide) async {
        let r = await runner(action.arguments)
        if !r.ok {
            failure = firstLine(r.stderr, fallback: "That alert action did not go through.")
            return
        }
        // Show the result now: the refresh below can be absorbed by a poll
        // already in flight whose snapshot predates this action (owner
        // 2026-12-08, "The card never went away when I clicked").
        switch action {
        case .dismiss(let id), .snooze(let id, _):
            if let row = queue.alerts.first(where: { $0.id == id }) {
                queue.alerts.removeAll { $0.id == id }
                if !queue.hiddenAlerts.contains(where: { $0.id == id }) {
                    var until: Date?
                    if case .snooze(_, let how) = action, how != .tomorrow {
                        until = Date().addingTimeInterval(how == .quarterHour ? 900 : 3600)
                    }
                    queue.hiddenAlerts.append(AdmiralHiddenAlert(id: id, title: row.title,
                        snoozed: { if case .snooze = action { return true }; return false }(), until: until))
                }
            }
            locallyHidden[id] = pollsStarted
        case .restore, .muteTrigger:
            break
        }
        if polling { repollRequested = true } else { _ = await pollOnce() }
    }

    /// Alerts hidden here, keyed by the count of polls started at that moment.
    /// A poll that started no later than the hide read Go before it, so its
    /// copy of the alert is stale and is not shown.
    private var locallyHidden: [String: Int] = [:]
    private var pollsStarted = 0
    /// A refresh asked for while a poll was running; it runs when that poll ends.
    private var repollRequested = false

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
        var result: Bool
        repeat {
            repollRequested = false
            result = await pollPass()
        } while repollRequested
        return result
    }

    private func pollPass() async -> Bool {
        pollsStarted += 1
        let pass = pollsStarted
        let address = chatAddress()
        if let address {
            if address != registeredAddress && registerAddress != address {
                // A new chat address starts fresh: no backoff, no stale note.
                registerAddress = address
                registeredAddress = nil
                registerFailures = 0
                registerSkips = 0
                clearRegisterFailure()
            }
            if registeredAddress == nil {
                if registerSkips > 0 {
                    registerSkips -= 1 // backing off: at most one try per poll, spaced out
                } else {
                    let r = await runner(["admiral", "register", "--chat", address])
                    if r.ok {
                        registeredAddress = address
                        registerFailures = 0
                        clearRegisterFailure()
                    } else {
                        // Never give up: the chat's ledger row can trail its
                        // address after a relaunch. Retry with a bounded
                        // backoff (1, 2, 4, 8 polls, then every 8th).
                        registerFailures += 1
                        registerSkips = min(8, 1 << min(registerFailures - 1, 3)) - 1
                        let text = Self.registerFailureText(r.stderr)
                        registerFailure = text
                        failure = text
                    }
                }
            }
        }
        guard let q = AdmiralStepsDecode.queue(await runner(["admiral", "steps", "--json"])) else { return false }
        var published = q
        published.hiddenAlerts = AdmiralHiddenAlert.decode(await runner(AdmiralAlertHide.listHidden))
        for (id, hiddenAt) in locallyHidden {
            if pass > hiddenAt {
                locallyHidden[id] = nil // this read started after the hide: Go's answer stands
            } else {
                published.alerts.removeAll { $0.id == id }
                if let kept = queue.hiddenAlerts.first(where: { $0.id == id }),
                   !published.hiddenAlerts.contains(where: { $0.id == id }) {
                    published.hiddenAlerts.append(kept)
                }
            }
        }
        queue = published
        // Forget steps that left the queue (answered, closed or removed).
        let ids = Set(q.rows.map(\.id))
        let kept = abandoned.intersection(ids)
        if kept != abandoned { abandoned = kept }
        guard let address else { return false }
        // A post from before a relaunch whose record never landed: record it
        // (never post it again). Bounded by Go's own stranded grace.
        for row in q.rows where row.status == "pending" && abandoned.contains(row.id)
            && !postedUnrecorded.contains(row.id) {
            _ = await record(row, address: address, quiet: true)
        }
        // A post accepted earlier whose record failed: record it first.
        var recordedNow = false
        for id in Array(postedUnrecorded) {
            if let at = postedAt[id], at.duration(to: .now) > recordGiveUp {
                // Bounded retry: stop holding the queue for a post that cannot
                // be recorded; say so instead of waiting forever.
                postedUnrecorded.remove(id)
                postedAt[id] = nil
                abandoned.insert(id)
                failure = "A step was posted but could not be recorded; the queue moved on. See its note in Your steps."
                continue
            }
            if let row = q.rows.first(where: { $0.id == id }) {
                if await record(row, address: address) { recordedNow = true }
            } else { postedUnrecorded.remove(id) }
        }
        // `q` predates the record: post nothing from it this poll.
        if recordedNow || !postedUnrecorded.isEmpty { return recordedNow }
        guard !q.nextID.isEmpty, !postedUnrecorded.contains(q.nextID), !abandoned.contains(q.nextID),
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
            postedAt[row.id] = .now
            abandoned.insert(row.id) // persisted before the record, so a relaunch never reposts
            return await record(row, address: address)
        }
    }

    /// "Resolve with Admiral" on one card: posts exactly the clicked step, or
    /// returns a plain reason it could not (never the oldest step instead).
    /// Go says whether the step is postable; the shell only knows whether the
    /// chat is ready and idle.
    enum ResolveOutcome: Equatable {
        case posted
        case refused(String)
    }

    func resolve(project: String, taskID: String) async -> ResolveOutcome {
        guard !polling else { return .refused("Admiral busy: it is posting another step. Try again in a moment.") }
        polling = true
        defer { polling = false }
        guard let q = AdmiralStepsDecode.queue(await runner(["admiral", "steps", "--json"])) else {
            return .refused("Nothing to post: the step list could not be read.")
        }
        queue = q
        if q.rows.isEmpty { return .refused("Nothing to post: no owner steps are waiting.") }
        guard let row = q.rows.first(where: { $0.taskID == taskID && $0.project == project }) else {
            return .refused("Nothing to post: that step is no longer waiting.")
        }
        if !row.unpostable.isEmpty { return .refused(row.unpostable) }
        if postedUnrecorded.contains(row.id) || abandoned.contains(row.id) {
            return .refused("Step not postable: it was already posted to \(AdmiralBranding.name).")
        }
        guard let address = chatAddress() else {
            return .refused("Admiral busy: its chat is not ready yet. Open it and try again.")
        }
        guard chatIdle() else {
            return .refused("Admiral busy: it is mid-turn. Try again when it finishes.")
        }
        switch await send(row.message) {
        case .failed(let why):
            return .refused("Could not post to \(AdmiralBranding.name): \(why)")
        case .accepted:
            failure = nil
            postedUnrecorded.insert(row.id)
            postedAt[row.id] = .now
            abandoned.insert(row.id)
            _ = await record(row, address: address)
            return .posted
        }
    }

    /// Records the post. The transcript can lag the chat's receipt, so a
    /// "not in the transcript yet" refusal is retried a few times.
    private func record(_ row: AdmiralStepRow, address: String, quiet: Bool = false) async -> Bool {
        let attempts = quiet ? 1 : max(1, recordRetries)
        for attempt in 0..<attempts {
            let r = await runner(["admiral", "asked", row.taskID, "--anchor", "latest", "--chat", address])
            if r.ok {
                postedUnrecorded.remove(row.id)
                postedAt[row.id] = nil
                abandoned.remove(row.id)
                if let q = AdmiralStepsDecode.queue(await runner(["admiral", "steps", "--json"])) { queue = q }
                return true
            }
            if attempt + 1 < attempts { try? await Task.sleep(for: recordDelay) }
        }
        if !quiet { failure = "Posted a step but could not record it yet; will retry." }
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
        guard var line = s.split(whereSeparator: \.isNewline).first.map(String.init) else { return fallback }
        if line.hasPrefix("commandem: ") { line.removeFirst("commandem: ".count) } // never show the raw CLI prefix
        return line
    }
}
