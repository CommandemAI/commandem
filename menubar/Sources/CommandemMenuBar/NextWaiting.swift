import Foundation
import SwiftUI

// NextWaiting: one shortcut walks what is waiting on you, each with its reason.
//
// Ordering and wording are Go's (`commandem inbox --next --json`, backed by
// internal/nextitem): the inbox ranking merged with stalled sessions. This
// file only (1) decodes that list, (2) picks the item after the cursor,
// wrapping, (3) maps an item to where it opens, and (4) decides cache-or-fetch.
// NAVIGATION ONLY: nothing here approves, dismisses or runs anything.

/// One thing waiting on the owner, as `inbox --next --json` emits it.
struct NextWaitingItem: Decodable, Equatable {
    let id: String
    let source: String      // "inbox" | "stalled"
    let kind: String        // inbox kind, "stalled" or "check"
    let project: String
    var urgency: Int = 0
    let reason: String
    var reasonKind: String = "unknown"
    var age: String? = nil
    var ref: String? = nil
    var node: String? = nil
    var failure: Failure? = nil

    struct Failure: Decodable, Equatable {
        let kind: String
        var file: String?
        var line: Int?
        var action: String?
    }

    enum CodingKeys: String, CodingKey {
        case id, source, kind, project, urgency, reason, age, ref, node, failure
        case reasonKind = "reason_kind"
    }

    init(id: String, source: String = "inbox", kind: String, project: String, urgency: Int = 0,
         reason: String, reasonKind: String = "waiting_on_you", age: String? = nil,
         ref: String? = nil, node: String? = nil, failure: Failure? = nil) {
        self.id = id; self.source = source; self.kind = kind; self.project = project
        self.urgency = urgency; self.reason = reason; self.reasonKind = reasonKind
        self.age = age; self.ref = ref; self.node = node; self.failure = failure
    }

    init(from decoder: Decoder) throws {
        let v = try decoder.container(keyedBy: CodingKeys.self)
        id = try v.decode(String.self, forKey: .id)
        source = try v.decodeIfPresent(String.self, forKey: .source) ?? "inbox"
        kind = try v.decode(String.self, forKey: .kind)
        project = try v.decode(String.self, forKey: .project)
        urgency = try v.decodeIfPresent(Int.self, forKey: .urgency) ?? 0
        reason = try v.decodeIfPresent(String.self, forKey: .reason) ?? ""
        reasonKind = try v.decodeIfPresent(String.self, forKey: .reasonKind) ?? "unknown"
        age = try v.decodeIfPresent(String.self, forKey: .age)
        ref = try v.decodeIfPresent(String.self, forKey: .ref)
        node = try v.decodeIfPresent(String.self, forKey: .node)
        // Unknown/malformed optional cause metadata keeps the ordinary Debrief route.
        failure = try? v.decodeIfPresent(Failure.self, forKey: .failure)
    }
}

struct NextWaitingReport: Decodable {
    let items: [NextWaitingItem]
    /// Go's own line for the first item or, when the list is empty, the plain
    /// statement ("Nothing is waiting on you." or what could not be checked).
    var line: String? = nil
    var sources: [String: Source] = [:]

    struct Source: Decodable, Equatable {
        let status: String
        var count: Int = 0
        var error: String? = nil
    }

    /// Names of sources Go could not read, sorted. A list that is empty while
    /// this is non-empty is "unknown", never "nothing is waiting".
    var failedSources: [String] {
        sources.filter { $0.value.status == "error" }.map(\.key).sorted()
    }

    enum CodingKeys: String, CodingKey { case items, line, sources }

    init(items: [NextWaitingItem], line: String? = nil, sources: [String: Source] = [:]) {
        self.items = items; self.line = line; self.sources = sources
    }

    init(from decoder: Decoder) throws {
        let v = try decoder.container(keyedBy: CodingKeys.self)
        items = try v.decodeIfPresent([NextWaitingItem].self, forKey: .items) ?? []
        line = try v.decodeIfPresent(String.self, forKey: .line)
        sources = try v.decodeIfPresent([String: Source].self, forKey: .sources) ?? [:]
    }
}

/// Where a walked item opens, as exactly as an existing seam allows.
///
/// EXACT (an existing focus seam): approvals (the notification route, which
/// rechecks the approval is still pending), a PR (the Reviews sheet's
/// initialReviewID), a finished run (finishedRunRoute), a stalled session
/// (the project's Chat tab) and failing checks (the project's Checks tab).
/// NOT EXACT: plans, blocked asks, conflicts, reminders and remote rows open
/// the Needs You Review tab, which has no select-by-id, so the toast says so.
enum NextWaitingDestination: Equatable {
    case approval(ref: String, project: String)
    case reviewTab                     // Needs You, Review tab (no row selection exists)
    case finishedRun(String)           // the alerts lane's seam, NotificationDestination.finishedRunRoute
    case pullRequest(project: String, number: String)
    case pullRequests                  // the fleet-wide "N pull requests" row
    case stalled(String)               // the project's Chat tab
    case checks(String)                // the project's Checks tab
    case projectFile(project: String, relativePath: String)

    /// The project this destination needs to exist in the window, if any.
    var project: String? {
        switch self {
        case .stalled(let p), .checks(let p), .projectFile(let p, _): return p
        default: return nil
        }
    }

    /// Toast wording for a destination that opens a list, not the item.
    var toastSuffix: String {
        self == .reviewTab ? " (opened the Review tab; select the item there)" : ""
    }

    static func `for`(_ item: NextWaitingItem) -> NextWaitingDestination {
        if let node = item.node, !node.isEmpty { return .reviewTab } // not a local project
        switch item.kind {
        case "approval": return .approval(ref: item.ref ?? "", project: item.project)
        case "run":
            if !item.project.isEmpty, let failure = item.failure,
               RunFailureKindVocab(rawValue: failure.kind) == .manifestSyntax, failure.action == "open-file",
               failure.file == "commandem.toml" {
                return .projectFile(project: item.project, relativePath: "commandem.toml")
            }
            // A run with no id has no report to open; fall back to the Review tab.
            return (item.ref ?? "").isEmpty ? .reviewTab : .finishedRun(item.ref ?? "")
        case "review":
            guard !item.project.isEmpty, let n = item.ref, !n.isEmpty else { return .pullRequests }
            return .pullRequest(project: item.project, number: n)
        case "stalled": return item.project.isEmpty ? .reviewTab : .stalled(item.project)
        case "check": return item.project.isEmpty ? .reviewTab : .checks(item.project)
        default: return .reviewTab // plan, blocked, conflict, reminder, anything new
        }
    }
}

enum NextWaitingWalker {
    /// The item after `afterID`, wrapping last -> first. `index` is 1-based.
    /// Nil when empty. With no cursor, the first item. When the cursor's item
    /// is gone (resolved since the last look), the walk goes to what took its
    /// place: the first item that followed it in `previous` and still exists,
    /// wrapping, else the first. (Go's `--after` restarts at the first item
    /// for a vanished id; the app keeps the position instead.)
    static func advance(_ items: [NextWaitingItem], after afterID: String?,
                        previous: [NextWaitingItem] = [])
        -> (item: NextWaitingItem, index: Int, total: Int)? {
        guard !items.isEmpty else { return nil }
        var pos = 0
        if let afterID {
            if let i = items.firstIndex(where: { $0.id == afterID }) {
                pos = (i + 1) % items.count
            } else if let old = previous.firstIndex(where: { $0.id == afterID }) {
                for k in 1...max(previous.count, 1) {
                    let cand = previous[(old + k) % previous.count]
                    if let j = items.firstIndex(where: { $0.id == cand.id }) { pos = j; break }
                }
            }
        }
        return (items[pos], pos + 1, items.count)
    }

    /// True for the walker's own flash text, so the toast can scope its
    /// two-line clamp to it and leave every other flash untouched.
    static func isWalkerLine(_ s: String) -> Bool {
        s == "Nothing is waiting on you."
            || s.hasPrefix("Nothing found, but couldn't check")
            || s.range(of: #"^\d+ of \d+: "#, options: .regularExpression) != nil
    }

    /// "2 of 7: why". Mirrors internal/nextitem.Line.
    static func line(index: Int, total: Int, reason: String) -> String {
        guard total > 0 else { return "Nothing is waiting on you." }
        let why = reason.trimmingCharacters(in: .whitespaces)
        return "\(index) of \(total): \(why.isEmpty ? "reason unknown" : why)"
    }

    /// Mirrors internal/nextitem.LineFor: names sources that could not be read.
    static func lineFor(index: Int, total: Int, reason: String, failed: [String]) -> String {
        guard !failed.isEmpty else { return line(index: index, total: total, reason: reason) }
        let list = failed.joined(separator: ", ")
        if total == 0 { return "Nothing found, but couldn't check: \(list)." }
        return line(index: index, total: total, reason: reason) + " (couldn't check: \(list))"
    }
}

enum NextWaitingPolicy {
    /// A press always asks Go. If the answer takes longer than this, the toast
    /// says it is checking (a cold snapshot can take 3-5 s) instead of nothing.
    static let slowAfterNanos: UInt64 = 400_000_000
}

/// Holds the previous list and the cursor. A press ALWAYS refetches, so a row
/// you just resolved is never walked to; the previous list only remembers where
/// the cursor was. One bounded fetch per press, no timer, no polling.
@MainActor
final class NextWaitingController {
    static let shared = NextWaitingController()

    private var previous: [NextWaitingItem] = []
    private var cursor: String?
    private var inFlight: Task<Void, Never>?
    var slowAfterNanos: UInt64 = NextWaitingPolicy.slowAfterNanos

    /// Injected for tests and the snapshot; defaults to the real CLI.
    var fetcher: (String?) async -> NextWaitingReport? = { path in
        let r = await CommandemExec.capture(commandemPath: path, ["inbox", "--next", "--json", "--no-prs"], timeout: 20)
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(NextWaitingReport.self, from: data, context: "inbox --next")
    }

    func press(model: CommandemModel) {
        guard inFlight == nil else { return } // one fetch at a time; the press in flight will answer
        let slow = Task { [weak model, slowAfterNanos] in
            try? await Task.sleep(nanoseconds: slowAfterNanos)
            if !Task.isCancelled { model?.flash("Checking what's waiting on you...") }
        }
        inFlight = Task { [weak self, weak model] in
            guard let self else { return }
            let report = await self.fetcher(model?.commandemPath)
            slow.cancel()
            self.inFlight = nil
            guard let model else { return }
            guard let report else {
                model.flash("Couldn't read what's waiting on you. Try again.")
                return
            }
            self.step(report, model: model)
        }
    }

    private func step(_ report: NextWaitingReport, model: CommandemModel) {
        let failed = report.failedSources
        guard let next = NextWaitingWalker.advance(report.items, after: cursor, previous: previous) else {
            cursor = nil
            previous = []
            // Go's own words for an empty list: nothing waiting, or what could not be checked.
            model.flash(report.line ?? NextWaitingWalker.lineFor(index: 0, total: 0, reason: "", failed: failed))
            return
        }
        previous = report.items
        cursor = next.item.id
        let dest = NextWaitingDestination.for(next.item)
        // A project-bound destination for a project the window does not list
        // (unregistered, or a hidden lane) says so and touches no view state.
        if let p = dest.project, !model.projects.contains(where: { $0.name == p }) {
            model.flash("That project is no longer registered.")
            return
        }
        model.flash(NextWaitingWalker.lineFor(index: next.index, total: next.total,
                                              reason: next.item.reason, failed: failed) + dest.toastSuffix)
        open(dest, model: model)
    }

    private func open(_ dest: NextWaitingDestination, model: CommandemModel) {
        // Deferred a turn: press() can run inside the window's own
        // pendingWindowCommand handler, and a second command set in the same
        // synchronous pass could be coalesced away.
        Task { @MainActor in self.openNow(dest, model: model) }
    }

    private func setTab(_ tab: ProjectDetailView.Tab, project: String) {
        let vs = ChatRegistry.shared.viewState(for: project)
        if vs.tab != tab { vs.tab = tab } // no write when already there
    }

    private func openNow(_ dest: NextWaitingDestination, model: CommandemModel) {
        switch dest {
        case .approval(let ref, let project):
            // The notification-click route: rechecks the approval is still pending.
            WindowFocusEvidence.withRoute(.named("next-waiting.approval")) {
                NotificationCenter.default.post(name: .commandemOpenApproval, object: nil,
                                                userInfo: ["reference": ref, "project": project])
            }
        case .reviewTab: model.pendingWindowCommand = "inbox"
        case .pullRequest(let project, let number):
            model.pendingWindowCommand = "reviewsFocus:\(project)#\(number)"
        case .pullRequests: model.pendingWindowCommand = "reviews"
        case .projectFile(let project, let relativePath):
            model.openFileRequest = FileOpenRequest(project: project, relativePath: relativePath)
        case .finishedRun(let runID):
            // The single seam the notification click uses, so a walked run and
            // a clicked alert open the same place.
            NotificationRouteApplier.apply(NotificationDestination.finishedRunRoute(runID: runID), model: model)
        case .stalled(let p):
            setTab(.chat, project: p)
            model.pendingWindowCommand = "nextWaitingProject:\(p)"
        case .checks(let p):
            setTab(.activity, project: p) // the Checks tab
            model.pendingWindowCommand = "nextWaitingProject:\(p)"
        }
    }
}

/// The small "2 of 7: why" capsule. The window's status toast renders through
/// this, so what the snapshot shows is what ships.
struct StatusToastView: View {
    let message: String
    var actionTitle: String? = nil
    var onAction: () -> Void = {}
    /// Present on action toasts: a close control, so a banner never has to be
    /// waited out (the account-switch banner had none).
    var onClose: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: Space.md) {
            if NextWaitingWalker.isWalkerLine(message) {
                // Hugs its text (no greedy max-width frame, which would stretch
                // every capsule to the cap); two lines at most.
                Text(message).font(.callout).lineLimit(2).fixedSize(horizontal: false, vertical: true)
            } else {
                Text(message).font(.callout)
            }
            if let actionTitle {
                Button(actionTitle, action: onAction)
                    .buttonStyle(.borderless)
                    .fontWeight(.semibold)
                if let onClose {
                    Button(action: onClose) {
                        Image(systemName: "xmark").font(.system(size: 10, weight: .semibold))
                    }
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
                    .help("Dismiss")
                    .accessibilityLabel("Dismiss")
                }
            }
        }
        .padding(.horizontal, 14).padding(.vertical, Space.sm)
        .background(.regularMaterial, in: Capsule())
        .overlay(Capsule().strokeBorder(.secondary.opacity(0.25)))
    }
}
