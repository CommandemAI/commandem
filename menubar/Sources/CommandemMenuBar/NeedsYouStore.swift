import Foundation
import SwiftUI

// ONE answer to "what needs me" (Mission: one consistent needs-you count).
//
// Trigger: five surfaces gave five numbers (sidebar "Attn 8", Home "Needs you
// 10", the Inbox tab, a project Overview saying "Nothing needs you" under a
// red failing-check card, Monitor "needs action 82 of 523"). See
// docs/design-needs-you-count.md for the convicted mapping.
//
// Mechanism: each surface derived its own number from a different source with a
// different definition. Here the Go list (`inbox --next --json`, whose rows now
// equal the attention bucket plus decisions and stalled sessions) is read ONCE
// by this store and reduced to ONE value, `NeedsYouSummary`. Home's card, the
// title-bar badge, the sidebar line, the Inbox tab and every project Overview
// read that value; none of them counts anything itself.
// NeedsYouSingleSourceTests fails if a new Swift file counts it separately.

/// The one reduced value. Pure, so tests can build it from fixtures.
struct NeedsYouSummary: Equatable {
    var items: [NeedsYouItem]
    var phase: NeedsYouTally.Phase

    static let empty = NeedsYouSummary(items: [], phase: .loading)

    /// Items waiting on you (what Home's card, the badge and the Inbox tab show).
    var itemCount: Int { items.count }

    /// Distinct projects those items belong to, in list order.
    var projectNames: [String] {
        var seen = Set<String>()
        return items.map(\.project).filter { !$0.isEmpty && seen.insert($0).inserted }
    }
    var projectCount: Int { projectNames.count }

    /// Whether the list is known. While loading, callers keep their old fallback.
    var isKnown: Bool { phase != .loading }

    func items(for project: String) -> [NeedsYouItem] { items.filter { $0.project == project } }

    // Wording. Items and projects are always named, so two different numbers are
    // never both called "needs you".
    var itemsLabel: String { "\(itemCount) \(itemCount == 1 ? "item" : "items")" }
    var projectsLabel: String { "\(projectCount) \(projectCount == 1 ? "project" : "projects")" }
    /// The sidebar line under the filter, nil when nothing waits.
    var sidebarLine: String? {
        guard itemCount > 0 else { return nil }
        return itemCount == projectCount ? "\(itemsLabel) need you"
            : "\(itemsLabel) across \(projectsLabel) need you"
    }
    /// States the window every count here is taken over.
    static let windowNote = "Runs that finished or failed in the last 48 hours; everything else is current."
}

@Observable
@MainActor
final class NeedsYouStore {
    var source: NeedsYouSource
    var hidden: Set<String> = []
    @ObservationIgnored private var nextUnsupported = false
    @ObservationIgnored private var pollTask: Task<Void, Never>?
    @ObservationIgnored private var lastFetch = Date.distantPast
    /// Snapshot harness / tests: renders this source and never polls.
    let preview: NeedsYouSource?

    init(preview: NeedsYouSource? = nil) {
        self.preview = preview
        source = preview ?? .loading
    }

    // MARK: summary

    func currentSummary(model: CommandemModel) -> NeedsYouSummary {
        NeedsYouSummary(items: items(model: model), phase: phase(items: nil))
    }

    var wire: [NextItemWire] {
        switch source {
        case .loading: return []
        case .ok(let w), .fallback(let w), .next(let w, _, _, _): return w
        case .failed(let last, _, _): return last ?? []
        }
    }

    var isFallback: Bool {
        if case .fallback = source { return true }
        if case .failed = source, nextUnsupported { return true }
        return false
    }

    private func phase(items _: [NeedsYouItem]?) -> NeedsYouTally.Phase {
        switch source {
        case .loading: return .loading
        case .ok, .fallback: return .ok
        case .next(_, let failed, _, _): return failed.isEmpty ? .ok : .failed
        case .failed: return .failed
        }
    }

    func items(model: CommandemModel) -> [NeedsYouItem] {
        var base = wire
        if preview == nil {
            let ids = model.privacyRecoveryInbox.knownRecoveryIDs
            base.removeAll { $0.ref.map(ids.contains) ?? false }
            let recovery = model.effectiveReviewProjection.items.filter { $0.recovery != nil }.map { row in
                NextItemWire(id: row.id, source: "inbox", kind: row.kind, project: row.project,
                             urgency: row.urgency, reason: row.title, ref: row.ref, action: row.action,
                             detail: row.detail, privacy_recovery: row.recovery)
            }
            for row in recovery {
                let index = base.firstIndex { ($0.urgency ?? 0) < (row.urgency ?? 0) } ?? base.endIndex
                base.insert(row, at: index)
            }
        }
        let approvals = model.pendingApprovals.map {
            NeedsYouApprovalInput(id: $0.id, project: $0.project, tool: $0.tool)
        }
        let attention = model.attentionProjects.map {
            NeedsYouAttentionInput(name: $0.name, reason: summary(of: $0))
        }
        // On a real --next read Go already folds checks and every other
        // attention reason in and ranks, so the shell adds no attention rows.
        var isNext = false
        if case .next = source { isNext = true }
        return NeedsYouBuilder.merged(wire: base, approvals: approvals,
                                      attention: isNext ? [] : attention, tiered: isFallback)
            .filter { !hidden.contains($0.id) }
    }

    // MARK: data

    func startPolling(model: CommandemModel) {
        guard preview == nil, pollTask == nil else { return }
        pollTask = Task { @MainActor [weak self, weak model] in
            while !Task.isCancelled {
                guard let self, let model else { return }
                await self.refresh(model: model)
                try? await Task.sleep(nanoseconds: (model.commandemPath == nil ? 3 : 60) * 1_000_000_000)
            }
        }
    }

    /// Coalesced: Home's own 20s loop and the app-lifetime loop share one read.
    func refresh(model: CommandemModel, force: Bool = false) async {
        guard preview == nil else { return }
        guard model.commandemPath != nil else { return }
        if !force, Date().timeIntervalSince(lastFetch) < 5 { return }
        lastFetch = Date()
        await model.refreshEffectiveInbox()
        var next: NeedsYouSource
        if nextUnsupported {
            next = await fallbackRead(model: model)
        } else {
            let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                ["inbox", "--next", "--json", "--no-prs"], timeout: 20)
            if r.ok, let d = r.output.data(using: .utf8),
               let env = try? JSONDecoder().decode(NextItemEnvelope.self, from: d) {
                next = NeedsYouSource.read(env)
            } else if !r.ok, (r.stderr + r.output).lowercased().contains("unknown flag") {
                nextUnsupported = true
                next = await fallbackRead(model: model)
            } else {
                next = failed(r.ok ? "the list could not be read" : firstLine(r.stderr, fallback: "the command failed"))
            }
        }
        guard !Task.isCancelled else { return }
        if next != source { source = next }
        if !hidden.isEmpty { hidden = [] }
        NeedsYouChatMarkers.shared.reconcile(items: items(model: model)) // YourSteps.swift: Go-to-chat markers
    }

    private func failed(_ message: String) -> NeedsYouSource {
        switch source {
        case .ok(let w), .fallback(let w), .next(let w, _, _, _):
            return .failed(last: w, lastAt: Date(), message: message)
        case .failed(let last, let at, _): return .failed(last: last, lastAt: at, message: message)
        case .loading: return .failed(last: nil, lastAt: nil, message: message)
        }
    }

    private func fallbackRead(model: CommandemModel) async -> NeedsYouSource {
        let inboxRead = await model.refreshEffectiveInbox()
        let s = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["stalled", "--json"], timeout: 10)
        let inbox: [CommandemInbox.Item]? = inboxRead.isComplete ? model.effectiveReviewProjection.items : nil
        let stalled = s.ok ? s.output.data(using: .utf8).flatMap {
            try? JSONDecoder().decode(StalledWidgetEnvelope.self, from: $0)
        } : nil
        guard let inbox, let stalled else {
            return failed(inbox == nil ? "the inbox could not be read" : "stalled sessions could not be read")
        }
        return .fallback(NeedsYouBuilder.fallbackWire(inbox: inbox, stalled: stalled.stalled ?? []))
    }

    private func firstLine(_ s: String, fallback: String) -> String {
        let l = s.split(separator: "\n").first.map(String.init) ?? ""
        return l.isEmpty ? fallback : String(l.prefix(120))
    }
}
