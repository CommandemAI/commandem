import SwiftUI
import AppKit

// "Needs you": the ONE ranked list of everything waiting on a person, at the
// top of the all-projects Home (Mission m-3e8cf49c, phase 1).
//
// Trigger: Home answered "what needs me" with a two-row attention list that
// was mostly informational check noise while the real needs (approvals,
// stalled sessions, failed runs) sat in a hidden widget or a second panel.
// Evidence: usefulness judge, real registry 2026-11-04: attention 3 of which
// 2 were low-value; 3 stalled sessions hidden by default; inbox empty.
//
// Data. `commandem inbox --next --json` (internal/nextitem, the loop work's
// ordered merge of inbox + stalled) is read as-is: the Go side owns the
// wording and the merge, none of that logic is copied here. This file only
// (1) tiers the rows by KIND as the spec requires (approval, blocked or
// failed run, stalled, review, check), keeping the binary's own order inside
// a tier, (2) adds the rows the binary does not carry (live approvals from the
// stream, attention projects whose reason is a failing check) and (3) renders.
// A binary without `--next` falls back to `inbox --json` + `stalled --json`,
// mapped into the same wire shape. A failed read is shown as a failure, never
// as an empty list.

// MARK: - Wire

/// One element of `inbox --next --json`'s `items`. Everything is optional so a
/// newer or older binary decodes; absent fields stay absent, never invented.
struct NextItemWire: Decodable, Equatable {
    var id: String? = nil
    var source: String? = nil
    var kind: String? = nil
    var project: String? = nil
    var urgency: Int? = nil
    var reason: String? = nil
    var reason_kind: String? = nil
    var age: String? = nil
    var ref: String? = nil
    var action: String? = nil
    var url: String? = nil
    var node: String? = nil
    /// Only the fallback path knows this (from `stalled --json`); a newer
    /// `--next` may add it. Absent means unknown, never "external".
    var owned: Bool? = nil
    /// Go's tier ("decide", "blocked", "stalled", "review", "check"). Carried
    /// for display only; the list is already in Go's order.
    var tier: String? = nil
    /// For an approval this holds the command; never rendered.
    var detail: String? = nil
    var privacy_recovery: PrivacyRecoveryEpisode? = nil
    // Additive owner-step and Go-to-chat fields (all optional; an older binary
    // omits them). `category` is a NeedsYouCategoryVocab token.
    var category: String? = nil
    var mission_id: String? = nil
    var mission_title: String? = nil
    var note: String? = nil
    var chat_session: String? = nil
    var anchor: String? = nil
    var ask_excerpt: String? = nil
    var ask_excerpt_at: String? = nil
    var anchor_note: String? = nil
    // Owner-step answer state (additive): decision or task, and the owner's reply.
    var step_kind: String? = nil
    var answered_at: String? = nil
    var answer_excerpt: String? = nil
    var answer_status: String? = nil
    var answer_note: String? = nil
    var question: String? = nil
    var options: [String]? = nil
}

/// One input to the list (`sources.approvals`, `runs`, `snapshot`, `stalled`).
struct NextSourceWire: Decodable, Equatable {
    var status: String? = nil
    var count: Int? = nil
    var error: String? = nil
}

struct NextItemEnvelope: Decodable, Equatable {
    var items: [NextItemWire]? = nil
    var total: Int? = nil
    var line: String? = nil
    var sources: [String: NextSourceWire]? = nil
    var muted_count: Int? = nil
    /// Rows waiting in workspaces other than the active one. Additive: an older
    /// binary omits it, which reads as 0 (unknown, not a claim of none).
    var out_of_workspace: Int? = nil

    init(items: [NextItemWire]? = nil, total: Int? = nil, line: String? = nil,
         sources: [String: NextSourceWire]? = nil, muted_count: Int? = nil,
         out_of_workspace: Int? = nil) {
        self.items = items; self.total = total; self.line = line
        self.sources = sources; self.muted_count = muted_count
        self.out_of_workspace = out_of_workspace
    }

    private enum CodingKeys: String, CodingKey {
        case items, total, line, sources, muted_count, out_of_workspace
    }

    /// Every field but the list is optional context; a wrong-typed
    /// `out_of_workspace` must not blank the whole list, so it decodes with
    /// `try?` and reads as absent.
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        items = try c.decodeIfPresent([NextItemWire].self, forKey: .items)
        total = try c.decodeIfPresent(Int.self, forKey: .total)
        line = try c.decodeIfPresent(String.self, forKey: .line)
        sources = try c.decodeIfPresent([String: NextSourceWire].self, forKey: .sources)
        muted_count = try c.decodeIfPresent(Int.self, forKey: .muted_count)
        out_of_workspace = (try? c.decodeIfPresent(Int.self, forKey: .out_of_workspace)) ?? nil
    }
}

// MARK: - Items

struct NeedsYouItem: Identifiable, Equatable {
    enum Kind: String, Equatable {
        case approval, plan, blocked, failedRun, stalled, review
        case finishedRun, conflict, reminder, check, other
        case ownerStep = "owner_step"

        /// FALLBACK ONLY. Ranking belongs to `internal/nextitem` (Go); on the
        /// `--next` path the shell keeps the binary's order untouched. This
        /// small local order is used solely when the binary has no `--next`
        /// (a stopgap until it lands): approval and plan, blocked or failed
        /// run, stalled, review, check.
        var rank: Int {
            switch self {
            case .approval, .plan: return 0
            case .blocked, .failedRun: return 1
            case .stalled: return 2
            case .review, .finishedRun, .conflict, .reminder, .other, .ownerStep: return 3
            case .check: return 4
            }
        }

        var label: String {
            switch self {
            case .approval: return "Approval"
            case .plan: return "Plan"
            case .blocked: return "Blocked"
            case .failedRun: return "Run failed"
            case .stalled: return "Stalled"
            case .review: return "Review"
            case .finishedRun: return "Finished"
            case .conflict: return "Conflict"
            case .reminder: return "Reminder"
            case .ownerStep: return "Your step"
            case .check: return "Check"
            case .other: return ""
            }
        }

        var tone: HomeTone {
            switch self {
            case .approval, .plan, .blocked, .stalled, .ownerStep: return .needsYou
            case .failedRun: return .failed
            default: return .neutral
            }
        }

        /// Worded for where the button really goes today: a LIST, not the
        /// exact item (the alerts lane's seam will do that). A PR row with a
        /// URL opens the PR itself.
        var primaryLabel: String {
            switch self {
            case .approval: return "Review approvals"
            case .plan: return "Review plans"
            case .failedRun, .finishedRun: return "Open debrief"
            case .review: return "Open reviews"
            case .stalled, .blocked: return "Open chat"
            case .conflict: return "Open roadmap"
            case .check: return "Open project"
            case .reminder: return "Open inbox"
            case .ownerStep: return "Go to chat"
            case .other: return "Open"
            }
        }

        /// Snooze and dismiss keep their existing meaning (project attention
        /// mute via `snooze` / `ack`). They only make sense for rows that are
        /// project attention; a decision (approval, plan, failed run) is not
        /// something to mute.
        var canMute: Bool { self == .check || self == .stalled }
    }

    let id: String
    let kind: Kind
    let project: String
    let reason: String
    var age: String? = nil
    /// Provider id ("codex", "claude") ONLY where the data carries one. The
    /// merged list does not name an agent for approvals or runs, so most rows
    /// have no badge rather than a guessed one.
    var agent: String? = nil
    var ref: String? = nil
    var url: String? = nil
    var node: String? = nil
    var sessionID: String? = nil
    /// nil = unknown. Only an owned session may be resumed.
    var owned: Bool? = nil
    var isPrivacyRecovery = false
    var inboxAction: String? = nil
    var privacyRecoveryID: String? {
        guard isPrivacyRecovery, let ref, !ref.isEmpty else { return nil }
        return ref
    }
    /// Go's `reason_kind` (nextitem: waiting_on_you, agent_silent,
    /// stopped_mid_job, unknown); nil when the row did not come from the wire.
    var reasonKind: String? = nil
    /// Go's `detail`: for an approval, the command the tool would run. Shown
    /// clipped as a preview, the way the Inbox approval card does.
    var preview: String? = nil
    var primaryLabel: String { isPrivacyRecovery ? "Review" : kind.primaryLabel }
    // Owner-step and waiting-chat data (additive; see YourSteps.swift).
    var missionID: String? = nil
    var missionTitle: String? = nil
    var note: String? = nil
    var chatSession: String? = nil
    var anchor: String? = nil
    /// The saved, redacted asking message and why an anchor stayed unresolved
    /// (additive; absent for old steps and for chats kept out of the record).
    var askExcerpt: String? = nil
    var anchorNote: String? = nil
    /// Owner steps: decision or task, and the owner's reply found in the asking
    /// chat (additive; absent until the owner answers there).
    var stepKind: String? = nil
    var answeredAt: String? = nil
    var answerExcerpt: String? = nil
    /// Why the asking chat could not be read ("unreadable" status only).
    var answerStatus: String? = nil
    var answerNote: String? = nil
    var question: String? = nil
    var options: [String] = []
}

/// A project that is in the attention bucket, reduced to what a row needs.
struct NeedsYouAttentionInput: Equatable {
    let name: String
    let reason: String
}

/// A live approval from the stream (no subprocess).
struct NeedsYouApprovalInput: Equatable {
    let id: String
    let project: String
    let tool: String
}

enum NeedsYouBuilder {
    /// Rows shown before "+N more".
    static let cap = 5

    static func kind(of w: NextItemWire) -> NeedsYouItem.Kind {
        switch w.kind ?? "" {
        case "approval": return .approval
        case "plan": return .plan
        case "blocked": return .blocked
        case "review": return .review
        case "conflict": return .conflict
        case "reminder": return .reminder
        case "owner_step": return .ownerStep
        case "stalled": return .stalled
        case "check", "attention": return .check
        case "run":
            // nextitem words a failed run "run failed: ..." and a finished one
            // "run finished, needs your review". The kind field alone cannot
            // tell them apart.
            return (w.reason ?? "").lowercased().hasPrefix("run failed") ? .failedRun : .finishedRun
        default: return .other
        }
    }

    /// The reason without a trailing "(age)" / "(idle age)" that the age column
    /// already shows.
    static func reasonWithoutAge(_ reason: String, age: String?) -> String {
        guard let age = age?.trimmingCharacters(in: .whitespaces), !age.isEmpty else { return reason }
        for suffix in [" (\(age))", " (idle \(age))"] where reason.hasSuffix(suffix) {
            return String(reason.dropLast(suffix.count))
        }
        return reason
    }

    static func item(from w: NextItemWire) -> NeedsYouItem {
        let k = kind(of: w)
        let project = w.project ?? ""
        let id = w.id ?? "\(w.kind ?? "item"):\(project):\(w.ref ?? "")"
        var agent: String? = nil
        var session: String? = nil
        if k == .stalled {
            // id is "stalled:<project>:<source>:<session>".
            let parts = id.split(separator: ":", omittingEmptySubsequences: false).map(String.init)
            if parts.count >= 4 {
                agent = parts[parts.count - 2]
                session = parts[parts.count - 1]
            }
            if session == nil || session?.isEmpty == true { session = w.ref }
        }
        let reasonText = (w.reason ?? "").isEmpty ? "Needs your attention" : (w.reason ?? "")
        var item = NeedsYouItem(id: id, kind: k, project: project,
                            reason: reasonWithoutAge(reasonText, age: w.age),
                            age: (w.age ?? "").isEmpty ? nil : w.age,
                            agent: (agent ?? "").isEmpty ? nil : agent,
                            ref: w.privacy_recovery?.descriptor.id ?? w.ref, url: w.url, node: w.node, sessionID: session,
                            owned: w.owned, isPrivacyRecovery: w.privacy_recovery != nil, inboxAction: w.action)
        item.reasonKind = (w.reason_kind ?? "").isEmpty ? nil : w.reason_kind
        if k == .approval, let d = w.detail, !d.isEmpty { item.preview = d }
        item.missionID = w.mission_id; item.missionTitle = w.mission_title; item.note = w.note
        item.chatSession = w.chat_session; item.anchor = w.anchor
        item.askExcerpt = (w.ask_excerpt ?? "").isEmpty ? nil : w.ask_excerpt
        item.anchorNote = (w.anchor_note ?? "").isEmpty ? nil : w.anchor_note
        item.stepKind = (w.step_kind ?? "").isEmpty ? nil : w.step_kind
        item.answeredAt = (w.answered_at ?? "").isEmpty ? nil : w.answered_at
        item.answerExcerpt = (w.answer_excerpt ?? "").isEmpty ? nil : w.answer_excerpt
        item.answerStatus = (w.answer_status ?? "").isEmpty ? nil : w.answer_status
        item.answerNote = (w.answer_note ?? "").isEmpty ? nil : w.answer_note
        item.question = (w.question ?? "").isEmpty ? nil : w.question
        item.options = w.options ?? []
        return item
    }

    /// Merge. ORDER-PRESERVING by default (the `--next` path): live approvals
    /// the binary has not caught up with first, then the binary's rows exactly
    /// as ranked, then attention projects not already listed. `tiered: true`
    /// is the FALLBACK path only: a stable local sort by `Kind.rank`.
    static func merged(wire: [NextItemWire],
                       approvals: [NeedsYouApprovalInput] = [],
                       attention: [NeedsYouAttentionInput] = [],
                       tiered: Bool = false) -> [NeedsYouItem] {
        var items = wire.map(item(from:))
        var live: [NeedsYouItem] = []
        for a in approvals
        where !items.contains(where: { $0.kind == .approval && $0.ref == a.id }) {
            live.append(NeedsYouItem(id: "approval:\(a.project):\(a.id)", kind: .approval,
                                      project: a.project,
                                      reason: a.tool.isEmpty ? "waiting on your approval"
                                          : "waiting on your approval: \(a.tool)",
                                      ref: a.id))
        }
        items = live + items
        // A project already listed for a decision, stall or failed run is not
        // repeated as a check row: its row opens the same project.
        let listed = Set(items.map(\.project))
        for p in attention where !listed.contains(p.name) {
            items.append(NeedsYouItem(id: "check:\(p.name)", kind: .check, project: p.name,
                                      reason: p.reason))
        }
        guard tiered else { return items }
        return items.enumerated()
            .sorted { l, r in
                if l.element.kind.rank != r.element.kind.rank { return l.element.kind.rank < r.element.kind.rank }
                return l.offset < r.offset
            }
            .map(\.element)
    }

    /// Maps the older verbs' rows into the wire shape for a binary without
    /// `inbox --next`. Wording is whatever those verbs already say.
    static func fallbackWire(inbox: [InboxWidgetRow], stalled: [StalledWidgetRow]) -> [NextItemWire] {
        var out: [NextItemWire] = inbox.filter { $0.kind != "killed" }.sorted { $0.urgency > $1.urgency }.map { r in
            let reason = [r.title, r.detail].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " - ")
            return NextItemWire(id: "\(r.kind):\(r.project):\(r.ref)", source: "inbox", kind: r.kind,
                                project: r.project, urgency: r.urgency,
                                reason: r.kind == "run" && (r.detail ?? "").lowercased().hasPrefix("failed")
                                    ? "run failed: \(r.title)" : reason,
                                age: r.age, ref: r.ref, action: r.action, url: r.url, node: r.node)
        }
        out += stalled.map { s in
            let src = s.source ?? "claude"
            // Plain sentences from idle and owned. `suggestion` is a shell
            // command ("adopt with commandem chat ...") and never shown.
            let reason = s.owned
                ? "Session went quiet; you can nudge it to continue"
                : "External session went quiet; open its chat to pick it up"
            return NextItemWire(id: "stalled:\(s.project):\(src):\(s.sessionID ?? "")", source: "stalled",
                                kind: "stalled", project: s.project,
                                reason: reason, age: s.idle, ref: s.sessionID, owned: s.owned)
        }
        return out
    }
}

// MARK: - Route

/// Where a row's primary action goes. Kept as a small pure table so the
/// alerts lane's NotificationDestination seam can replace the body of
/// `route(for:)` when it lands (its Route type has the same cases); until
/// then this is the only place that maps a row to an item.
enum NeedsYouRoute: Equatable {
    case windowCommand(String)
    case inboxReview(String)
    /// The run's Debrief page (a finished or failed run row).
    case debrief(runID: String)
    case project(String)
    case projectTab(String, ProjectDetailView.Tab)
    case adoptSession(project: String, session: String, agent: String)
    case url(String)
    /// Go to chat: open the project's chat tab and scroll to the message that
    /// asks, marked until the item is done or snoozed (YourSteps.swift).
    case chatAnchor(project: String, anchor: String?, itemID: String)

    static func route(for item: NeedsYouItem) -> NeedsYouRoute {
        if let id = item.privacyRecoveryID { return .inboxReview(id) }
        if item.isPrivacyRecovery { return .windowCommand("inbox") }
        switch item.kind {
        case .approval: return .windowCommand("approvals")
        case .plan, .reminder: return .windowCommand("inbox")
        case .failedRun, .finishedRun:
            // The Debrief of this run; a row with no usable run id can only
            // open the Run Reports list.
            if let id = item.ref, DebriefDoc.isValidRunID(id) { return .debrief(runID: id) }
            return .windowCommand("receipts")
        case .blocked: return .projectTab(item.project, .chat)
        case .conflict: return .projectTab(item.project, .roadmap)
        case .review:
            if let u = item.url, !u.isEmpty { return .url(u) }
            return .windowCommand("reviews")
        case .stalled:
            // Resume only a session Commandem owns. An external live session
            // cannot be resumed (the provider refuses), so open the project's
            // Chat, whose session list lets the user choose.
            if let a = item.anchor, !a.isEmpty { // a waiting chat whose last message asks: Go to chat
                return .chatAnchor(project: item.project, anchor: a, itemID: item.id)
            }
            if item.owned == true, let s = item.sessionID, !s.isEmpty {
                return .adoptSession(project: item.project, session: s, agent: item.agent ?? "claude")
            }
            return .projectTab(item.project, .chat)
        case .check, .other: return .project(item.project)
        case .ownerStep: return .chatAnchor(project: item.project, anchor: item.anchor, itemID: item.id)
        }
    }
}

// MARK: - State

struct NeedsYouTally: Equatable {
    enum Phase: Equatable { case loading, ok, failed }
    var total: Int
    var phase: Phase
}

enum NeedsYouSource: Equatable {
    case loading
    case ok([NextItemWire])
    /// Rows from the older `inbox` + `stalled` verbs (binary without `--next`).
    case fallback([NextItemWire])
    /// A real `inbox --next` read. `failed` names sources Go could not read
    /// (the list may be incomplete, so it is never "nothing needs you");
    /// `muted` counts rows hidden by ack or snooze.
    case next([NextItemWire], failed: [String], muted: Int, otherWorkspaces: Int = 0)

    /// Maps the binary's envelope without reordering anything.
    static func read(_ env: NextItemEnvelope) -> NeedsYouSource {
        let failed = (env.sources ?? [:]).filter { $0.value.status == "error" }.keys.sorted()
        return .next(env.items ?? [], failed: failed, muted: env.muted_count ?? 0,
                     otherWorkspaces: max(0, env.out_of_workspace ?? 0))
    }
    /// `last` are the rows from the previous good read, still shown but marked.
    case failed(last: [NextItemWire]?, lastAt: Date?, message: String)
}

// MARK: - Row

struct NeedsYouRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let item: NeedsYouItem
    var emoji: String? = nil
    var imagePath: String? = nil
    var colorHex: String? = nil
    var monogram: String? = nil
    let onPrimary: () -> Void
    var onSnooze: (() -> Void)? = nil
    var onDismiss: (() -> Void)? = nil

    @State private var hovering = false

    static func == (l: Self, r: Self) -> Bool {
        l.item == r.item && l.emoji == r.emoji && l.imagePath == r.imagePath
            && l.colorHex == r.colorHex && l.monogram == r.monogram
            && (l.onSnooze == nil) == (r.onSnooze == nil)
    }

    private var badges: [HomeBadge] {
        var b: [HomeBadge] = []
        if !item.kind.label.isEmpty { b.append(HomeBadge(text: item.kind.label, tone: item.kind.tone)) }
        if let a = item.agent, !a.isEmpty { b.append(HomeBadge(text: ChatAgentPrefs.label(a))) }
        return b
    }

    @ViewBuilder private var secondaryItems: some View {
        if let onSnooze { Button("Snooze 24h", action: onSnooze) }
        if let onDismiss { Button("Dismiss", action: onDismiss) }
    }

    var body: some View {
        let _ = RenderWatch.tick("NeedsYouRow", context: renderContext)
        HomeRow(title: item.project, badges: badges, detail: item.reason, meta: item.age,
                leading: {
                    ProjectAvatar(emoji: emoji, imagePath: imagePath, colorHex: colorHex,
                                  monogram: monogram, size: 22)
                        .equatable()
                },
                trailing: {
                    HStack(spacing: Space.xs) {
                        if onSnooze != nil || onDismiss != nil {
                            // Secondary actions live in a hover-revealed menu
                            // (and the context menu), never as three equal
                            // buttons on every row.
                            Menu { secondaryItems } label: { Image(systemName: "ellipsis") }
                                .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                                .opacity(hovering ? 1 : 0)
                                .accessibilityLabel("More actions for \(item.project)")
                        }
                        Button(item.primaryLabel, action: onPrimary)
                            .buttonStyle(.borderedProminent).controlSize(.small)
                    }
                })
            // The attention row's tint, kept: a decision is amber, a failed run
            // red, a quiet check a faint neutral wash (colour keeps one meaning).
            .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
            .background((item.kind.tone == .neutral ? Color.secondary : item.kind.tone.color)
                .opacity(item.kind.tone == .neutral ? 0.06 : 0.08),
                        in: RoundedRectangle(cornerRadius: Radius.md))
            .onHover { hovering = $0 }
            .contextMenu { secondaryItems }
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(item.project), \(item.kind.label.isEmpty ? "needs you" : item.kind.label)")
            .accessibilityHint(item.reason)
    }
}

// MARK: - Panel

struct NeedsYouPanel: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    let onSelect: (String) -> Void
    var due: HomeDueSummary? = nil
    var onTally: ((NeedsYouTally) -> Void)? = nil
    /// Snapshot harness / tests: renders this source and never polls.
    var preview: NeedsYouSource? = nil

    /// The shared app-wide store, or a private fixture store for a preview.
    private let store: NeedsYouStore

    init(model: CommandemModel, onSelect: @escaping (String) -> Void,
         due: HomeDueSummary? = nil,
         onTally: ((NeedsYouTally) -> Void)? = nil,
         preview: NeedsYouSource? = nil) {
        self.model = model
        self.onSelect = onSelect
        self.due = due
        self.onTally = onTally
        self.preview = preview
        store = preview.map { NeedsYouStore(preview: $0) } ?? model.needsYouStore
    }

    private var source: NeedsYouSource { store.source }
    private var items: [NeedsYouItem] { store.items(model: model) }
    private var isFallback: Bool { store.isFallback }

    private var tally: NeedsYouTally {
        NeedsYouTally(total: items.count, phase: store.currentSummary(model: model).phase)
    }

    private var mutedCount: Int {
        if case .next(_, _, let m, _) = source { return m }
        return 0
    }

    private var otherWorkspaces: Int {
        if case .next(_, _, _, let o) = source { return o }
        return 0
    }

    private var failure: (message: String, staleNote: String?)? {
        if case .next(_, let failed, _, _) = source, !failed.isEmpty {
            return ("couldn't check: " + failed.joined(separator: ", "), nil)
        }
        guard case .failed(let last, let lastAt, let message) = source else { return nil }
        let stale: String? = last == nil ? nil
            : "Showing the last read" + (lastAt.map { " from \(Self.clock.string(from: $0))" } ?? "") + "."
        return (message, stale)
    }

    private static let clock: DateFormatter = {
        let f = DateFormatter(); f.dateFormat = "HH:mm"; return f
    }()

    var body: some View {
        let _ = RenderWatch.tick("NeedsYouPanel", context: renderContext)
        let all = items
        let list = all.filter { $0.kind != .ownerStep } // owner steps render in BridgeYourSteps (YourSteps.swift)
        let hasSteps = list.count != all.count
        let fail = failure
        VStack(alignment: .leading, spacing: Space.sm) {
            if preview == nil, let status = model.effectiveReviewProjection.statusText {
                Text(status).font(HomeType.secondary).foregroundStyle(HomeTone.failed.color)
            }
            if hasSteps { BridgeYourSteps(model: model, items: all, onOpenProject: onSelect) } // YourSteps.swift
            if list.isEmpty && fail == nil && !hasSteps {
                if case .loading = source {
                    HomeEmptyLine(title: "Checking what needs you", detail: "", systemImage: "ellipsis.circle",
                                  tone: .neutral)
                } else if preview == nil && !model.effectiveReviewProjection.isComplete {
                    HomeEmptyLine(title: "Review coverage is incomplete", detail: "Open Inbox to inspect known items.",
                                  systemImage: "exclamationmark.triangle", tone: .failed)
                } else {
                    HomeEmptyLine(title: Self.quietTitle(fallback: isFallback, repos: model.projects.count,
                                                         reviewTotal: model.effectiveReviewTotal,
                                                         otherWorkspaces: otherWorkspaces),
                                  detail: [Self.otherWorkspacesLine(otherWorkspaces).map { $0 + "." },
                                           Self.mutedLine(mutedCount), Self.dueLine(due)]
                                      .compactMap { $0 }.joined(separator: " "))
                }
            } else if list.isEmpty, let fail {
                HomeFailureLine(source: "what's waiting on you", detail: fail.message,
                                onRetry: { Task { await refresh() } })
                    .homeCardSurface(tint: HomeTone.failed.color)
            } else if !list.isEmpty {
                HomeCard(BucketLabel.attention.long, systemImage: BucketLabel.attention.icon, count: list.count, tone: .needsYou) {
                    if let fail {
                        HomeFailureLine(source: "the latest list", detail: fail.message,
                                        staleNote: fail.staleNote, onRetry: { Task { await refresh() } })
                    }
                    ForEach(list.prefix(NeedsYouBuilder.cap)) { item in row(item) }
                    if list.count > NeedsYouBuilder.cap {
                        Button("+\(list.count - NeedsYouBuilder.cap) more") {
                            model.pendingWindowCommand = "inbox"
                        }
                        .buttonStyle(.plain)
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                        .help("Open the full inbox")
                    }
                    if let o = Self.otherWorkspacesLine(otherWorkspaces) {
                        Text(o).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    }
                    if let m = Self.mutedLine(mutedCount) {
                        Text(m).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    }
                    let summary = store.currentSummary(model: model)
                    Text("\(items.count) items across \(Set(items.map(\.project)).count) projects. " + NeedsYouSummary.windowNote)
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                        .accessibilityIdentifier("needsyou.window-note.\(summary.itemCount)")
                }
            }
        }
        .onChange(of: tally, initial: true) { _, t in onTally?(t) }
        .task {
            guard preview == nil else { return }
            while !Task.isCancelled {
                await refresh()
                try? await Task.sleep(nanoseconds: 20 * 1_000_000_000)
            }
        }
    }

    /// The fallback path never read PRs, so it must not claim "nothing needs
    /// you" unless the review queue is known to be empty.
    /// With rows waiting in other workspaces, an empty list here is not an
    /// all-clear, so the sentence is scoped to this workspace.
    static func quietTitle(fallback: Bool, repos: Int, reviewTotal: Int?,
                           otherWorkspaces: Int = 0) -> String {
        if !fallback && otherWorkspaces > 0 { return "Nothing needs you in this workspace" }
        if fallback && reviewTotal != 0 {
            return "No approvals, runs or stalled sessions across \(repos) repos"
        }
        return "Nothing needs you across \(repos) repos"
    }

    static func otherWorkspacesLine(_ n: Int) -> String? {
        n > 0 ? "\(n) more in other workspaces" : nil
    }

    static func mutedLine(_ n: Int) -> String? {
        n > 0 ? "\(n) muted by ack or snooze." : nil
    }

    static func dueLine(_ due: HomeDueSummary?) -> String? {
        guard let n = due?.next else { return nil }
        return "Next due: \(n.title) (\(n.project)), \(n.when)."
    }

    @ViewBuilder private func row(_ item: NeedsYouItem) -> some View {
        let p = model.projects.first(where: { $0.name == item.project })
        NeedsYouRow(item: item, emoji: p?.iconEmoji, imagePath: p?.iconImage,
                    colorHex: p?.iconColor, monogram: p?.monogram,
                    onPrimary: { apply(NeedsYouRoute.route(for: item)) },
                    onSnooze: item.kind.canMute ? { snooze(item) } : nil,
                    onDismiss: item.kind.canMute ? { dismiss(item) } : nil)
            .equatable()
        if let q = item.question { // waiting chat: the question and option chips (YourSteps.swift)
            AskedQuestionChips(question: q, options: item.options) { AskedQuestionChips.draft($0, project: item.project) }
                .padding(.horizontal, Space.sm)
        }
    }

    private func apply(_ route: NeedsYouRoute) {
        switch route {
        case .windowCommand(let c): model.queueWindowCommand(c, because: "home.attention")
        case .inboxReview(let id): model.openPrivacyRecovery(id)
        case .debrief(let id): model.openDebrief(runID: id)
        case .project(let p): onSelect(p)
        case .projectTab(let p, let tab):
            ChatRegistry.shared.viewState(for: p).tab = tab
            onSelect(p)
        case .adoptSession(let p, let session, let agent):
            let state = ChatRegistry.shared.viewState(for: p)
            state.selectSession(session, agent: agent, account: "default")
            state.tab = .chat
            model.navigate(to: p)
        case .url(let u):
            if let url = URL(string: u) { LinkOpen.open(url) }
        case .chatAnchor(let p, let anchor, _):
            NeedsYouChatMarkers.shared.goToChat(project: p, anchor: anchor)
            ChatRegistry.shared.viewState(for: p).tab = .chat
            onSelect(p)
        }
    }

    private func snooze(_ item: NeedsYouItem) {
        store.hidden.insert(item.id)
        CommandemDispatch.snooze(commandemPath: model.commandemPath, project: item.project,
                                 duration: SnoozePrefs.defaultDuration)
        model.flash("Snoozed \(item.project) 24h")
    }

    private func dismiss(_ item: NeedsYouItem) {
        store.hidden.insert(item.id)
        if let p = model.projects.first(where: { $0.name == item.project }) {
            model.dismissAttention(p)
        } else {
            CommandemDispatch.ack(commandemPath: model.commandemPath, project: item.project)
        }
    }

    // MARK: data

    private func refresh() async { await store.refresh(model: model) }
}
