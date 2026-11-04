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

    enum CodingKeys: String, CodingKey {
        case id, source, kind, project, urgency, reason, age, ref, node
        case reasonKind = "reason_kind"
    }

    init(id: String, source: String = "inbox", kind: String, project: String, urgency: Int = 0,
         reason: String, reasonKind: String = "waiting_on_you", age: String? = nil,
         ref: String? = nil, node: String? = nil) {
        self.id = id; self.source = source; self.kind = kind; self.project = project
        self.urgency = urgency; self.reason = reason; self.reasonKind = reasonKind
        self.age = age; self.ref = ref; self.node = node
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
    }
}

struct NextWaitingReport: Decodable {
    let items: [NextWaitingItem]
}

/// Where a walked item opens. Mirrors what the item's own primary surface does
/// (InboxFocusedActions), minus anything that acts.
enum NextWaitingDestination: Equatable {
    case approvals                 // Needs You, Approvals tab
    case review                    // Needs You, Review tab (plans, blocked, conflicts, reminders, remote)
    case finishedRun(String)       // a finished/failed run: the alerts lane's seam, NotificationDestination.finishedRunRoute
    case reviews                   // a PR waiting for review: the Reviews sheet
    case projectChat(String)       // the project's Chat tab (stalled session)
    case project(String)           // the project, tab unchanged (failing checks)

    static func `for`(_ item: NextWaitingItem) -> NextWaitingDestination {
        if let node = item.node, !node.isEmpty { return .review } // not a local project
        switch item.kind {
        case "approval": return .approvals
        case "run":
            // A run with no id has no report to open; fall back to the Review tab.
            return (item.ref ?? "").isEmpty ? .review : .finishedRun(item.ref ?? "")
        case "review": return .reviews
        case "stalled": return .projectChat(item.project)
        case "check": return item.project.isEmpty ? .review : .project(item.project)
        default: return .review // plan, blocked, conflict, reminder, anything new
        }
    }
}

enum NextWaitingWalker {
    /// The item after `afterID`, wrapping last -> first. An empty or vanished
    /// `afterID` starts at the first item. `index` is 1-based. Nil when empty.
    /// Mirrors internal/nextitem.After.
    static func advance(_ items: [NextWaitingItem], after afterID: String?)
        -> (item: NextWaitingItem, index: Int, total: Int)? {
        guard !items.isEmpty else { return nil }
        var pos = 0
        if let afterID, let i = items.firstIndex(where: { $0.id == afterID }) {
            pos = (i + 1) % items.count
        }
        return (items[pos], pos + 1, items.count)
    }

    /// True for the walker's own flash text, so the toast can scope its
    /// two-line clamp to it and leave every other flash untouched.
    static func isWalkerLine(_ s: String) -> Bool {
        s == "Nothing is waiting on you."
            || s.range(of: #"^\d+ of \d+: "#, options: .regularExpression) != nil
    }

    /// "2 of 7: why". Mirrors internal/nextitem.Line.
    static func line(index: Int, total: Int, reason: String) -> String {
        guard total > 0 else { return "Nothing is waiting on you." }
        let why = reason.trimmingCharacters(in: .whitespaces)
        return "\(index) of \(total): \(why.isEmpty ? "reason unknown" : why)"
    }
}

/// What a keypress does given what is cached. Pure so it is testable; the
/// controller never blocks on `.fetchThenAdvance`, it awaits off the key path.
enum NextWaitingPolicy {
    enum Plan: Equatable { case useCache, useCacheAndRefresh, fetchThenAdvance }
    static let freshFor: TimeInterval = 20
    /// Past this a cached list is too old to walk (hours-old reasons): wait
    /// for a fetch instead.
    static let tooOld: TimeInterval = 180

    static func plan(hasCache: Bool, cacheAge: TimeInterval?) -> Plan {
        guard hasCache, let cacheAge else { return .fetchThenAdvance }
        if cacheAge > tooOld { return .fetchThenAdvance }
        return cacheAge <= freshFor ? .useCache : .useCacheAndRefresh
    }
}

/// Holds the cached list and the cursor. One bounded fetch per stale press; no
/// timer, no polling.
@MainActor
final class NextWaitingController {
    static let shared = NextWaitingController()

    private var items: [NextWaitingItem] = []
    private var fetchedAt: Date?
    private var cursor: String?
    private var inFlight: Task<Void, Never>?
    private var advanceWhenLoaded = false

    /// Injected for tests and the snapshot; defaults to the real CLI.
    var fetcher: (String?) async -> [NextWaitingItem]? = { path in
        let r = await CommandemExec.capture(commandemPath: path, ["inbox", "--next", "--json", "--no-prs"], timeout: 20)
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(NextWaitingReport.self, from: data, context: "inbox --next")?.items
    }
    var now: () -> Date = Date.init

    func press(model: CommandemModel) {
        let age = fetchedAt.map { now().timeIntervalSince($0) }
        switch NextWaitingPolicy.plan(hasCache: fetchedAt != nil, cacheAge: age) {
        case .useCache:
            step(model: model)
        case .useCacheAndRefresh:
            step(model: model)
            refresh(model: model)
        case .fetchThenAdvance:
            model.flash("Looking for what's waiting on you...")
            advanceWhenLoaded = true
            refresh(model: model)
        }
    }

    private func refresh(model: CommandemModel) {
        guard inFlight == nil else { return }
        inFlight = Task { [weak self, weak model] in
            guard let self else { return }
            let path = model?.commandemPath
            let fetched = await self.fetcher(path)
            self.inFlight = nil
            if let fetched {
                self.items = fetched
                self.fetchedAt = self.now()
            }
            if self.advanceWhenLoaded, let model {
                self.advanceWhenLoaded = false
                if fetched == nil {
                    model.flash("Couldn't read what's waiting on you. Try again.")
                } else {
                    self.step(model: model)
                }
            }
        }
    }

    private func step(model: CommandemModel) {
        guard let next = NextWaitingWalker.advance(items, after: cursor) else {
            cursor = nil
            model.flash(NextWaitingWalker.line(index: 0, total: 0, reason: ""))
            return
        }
        cursor = next.item.id
        model.flash(NextWaitingWalker.line(index: next.index, total: next.total, reason: next.item.reason))
        open(NextWaitingDestination.for(next.item), model: model)
    }

    private func open(_ dest: NextWaitingDestination, model: CommandemModel) {
        // Deferred a turn: press() runs inside the window's own
        // pendingWindowCommand handler, and a second command set in the same
        // synchronous pass could be coalesced away.
        Task { @MainActor in self.openNow(dest, model: model) }
    }

    private func openNow(_ dest: NextWaitingDestination, model: CommandemModel) {
        switch dest {
        case .approvals: model.pendingWindowCommand = "approvals"
        case .review: model.pendingWindowCommand = "inbox"
        case .project(let p): model.pendingWindowCommand = "nextWaitingProject:\(p)"
        case .finishedRun(let runID):
            // The single seam the notification click uses, so a walked run and
            // a clicked alert open the same place.
            NotificationRouteApplier.apply(NotificationDestination.finishedRunRoute(runID: runID), model: model)
        case .reviews: model.pendingWindowCommand = "reviews"
        case .projectChat(let p):
            ChatRegistry.shared.viewState(for: p).tab = .chat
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
            }
        }
        .padding(.horizontal, 14).padding(.vertical, Space.sm)
        .background(.regularMaterial, in: Capsule())
        .overlay(Capsule().strokeBorder(.secondary.opacity(0.25)))
    }
}
