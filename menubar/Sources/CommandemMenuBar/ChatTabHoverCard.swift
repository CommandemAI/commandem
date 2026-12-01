import AppKit
import SwiftUI

/// Collected once after native hover dwell. The card holds values only: no
/// chat observation, timer, provider request or file read can run in its body.
struct ChatTabHoverSnapshot {
    let project: String
    let agentLabel: String
    let modelLabel: String
    let resolvedModelID: String?
    let effortLabel: String
    let account: String?
    let stateLabel: String
    let lastActivity: Date?
    let contextDetail: String?
    let turnCount: Int?
    let turnCountIsLowerBound: Bool
    let pendingApprovals: Int?
    let weeklyQuota: ComposerWeeklyQuotaPresentation?
    /// Stored requested configuration only; never a provider permission report.
    let requestedMode: String?
    let permanentNames: ChatTabNameLookup?
    /// Small qualifier under the model line (Local: configured but unconfirmed).
    let modelNote: String?
    /// The full caption ("Claude Sonnet") when the chip shows only the family.
    var caption: String? = nil

    /// A copy that leads with `caption`; the chip adds it, the provider need not.
    func withCaption(_ caption: String?) -> ChatTabHoverSnapshot {
        var copy = ChatTabHoverSnapshot(project: project, agentLabel: agentLabel, modelLabel: modelLabel,
            resolvedModelID: resolvedModelID, effortLabel: effortLabel, account: account, stateLabel: stateLabel,
            lastActivity: lastActivity, contextDetail: contextDetail, turnCount: turnCount,
            turnCountIsLowerBound: turnCountIsLowerBound, pendingApprovals: pendingApprovals,
            weeklyQuota: weeklyQuota, requestedMode: requestedMode, permanentNames: permanentNames,
            modelNote: modelNote)
        copy.caption = caption
        return copy
    }

    init(project: String, agentLabel: String, modelLabel: String, resolvedModelID: String? = nil,
         effortLabel: String, account: String? = nil, stateLabel: String,
         lastActivity: Date? = nil, contextDetail: String? = nil, turnCount: Int? = nil,
         turnCountIsLowerBound: Bool = false, pendingApprovals: Int? = nil,
         weeklyQuota: ComposerWeeklyQuotaPresentation? = nil, requestedMode: String? = nil,
         permanentNames: ChatTabNameLookup? = nil, modelNote: String? = nil) {
        self.project = project
        self.agentLabel = agentLabel
        self.modelLabel = modelLabel
        self.resolvedModelID = resolvedModelID
        self.effortLabel = effortLabel
        self.account = account
        self.stateLabel = stateLabel
        self.lastActivity = lastActivity
        self.contextDetail = contextDetail
        self.turnCount = turnCount
        self.turnCountIsLowerBound = turnCountIsLowerBound
        self.pendingApprovals = pendingApprovals
        self.weeklyQuota = weeklyQuota
        self.requestedMode = requestedMode
        self.permanentNames = permanentNames
        self.modelNote = modelNote
    }

    var requestedModeDetail: String {
        guard let requestedMode, !requestedMode.isEmpty else {
            return "Requested mode: Unknown (not provided)"
        }
        // Observe at most97 physical bytes before display mapping. A single
        // Character may contain arbitrarily many combining scalars.
        let rawPrefix = Array(requestedMode.utf8.prefix(97))
        let observed = rawPrefix.count > 96 ? rawPrefix
            : Array(ChatModePrefs.label(requestedMode).utf8.prefix(97))
        let shown: String
        if observed.count <= 96 {
            // This is the complete valid Swift String, not a truncated prefix.
            shown = String(decoding: observed, as: UTF8.self)
        } else {
            // The ellipsis is part of the96-byte VALUE budget. Trim at most
            // three incomplete scalar bytes; never walk unbounded graphemes.
            var prefix = Array(observed.prefix(96 - "…".utf8.count))
            var valid: String? = nil
            for _ in 0..<4 {
                if let decoded = String(bytes: prefix, encoding: .utf8) {
                    valid = decoded
                    break
                }
                prefix.removeLast()
            }
            shown = (valid ?? "") + "…"
        }
        return "Requested mode: " + shown
    }
}

struct ChatTabHoverCard: View {
    let snapshot: ChatTabHoverSnapshot

    static func nameDetail(for snapshot: ChatTabHoverSnapshot) -> String? {
        snapshot.permanentNames?.detailText
    }

    static func summaryLine(agentLabel: String, modelLabel: String, effortLabel: String) -> String {
        [agentLabel, modelLabel, effortLabel]
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text(snapshot.project).font(Typography.projectName)
            if let caption = snapshot.caption, !caption.isEmpty {
                Text(caption).font(.caption).fontWeight(.medium)
            }
            if let detail = Self.nameDetail(for: snapshot) {
                Text(detail).font(.caption.monospaced())
                    .fixedSize(horizontal: false, vertical: true)
            }
            Text(Self.summaryLine(agentLabel: snapshot.agentLabel, modelLabel: snapshot.modelLabel,
                                  effortLabel: snapshot.effortLabel))
                .font(.caption).fixedSize(horizontal: false, vertical: true)
            if let note = snapshot.modelNote, !note.isEmpty {
                Text(note).font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Text(snapshot.requestedModeDetail).font(.caption)
                .fixedSize(horizontal: false, vertical: true)
            Text("Provider-effective mode is not reported.").font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if let id = snapshot.resolvedModelID, id != snapshot.modelLabel {
                Text(id).font(.caption2.monospaced()).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let account = snapshot.account, !account.isEmpty, account != "default" {
                Text("Profile: \(account)").font(.caption)
            }
            Divider()
            Text(snapshot.stateLabel).font(.caption).fontWeight(.medium)
            if let lastActivity = snapshot.lastActivity {
                Text("Last activity: \(lastActivity.formatted(date: .abbreviated, time: .shortened))")
                    .font(.caption2).foregroundStyle(.secondary)
            } else {
                Text("Last activity unavailable").font(.caption2).foregroundStyle(.secondary)
            }
            Text(snapshot.contextDetail ?? "Context unavailable").font(.caption2)
                .fixedSize(horizontal: false, vertical: true)
            if let count = snapshot.turnCount {
                Text("Loaded turns: \(count)\(snapshot.turnCountIsLowerBound ? "+" : "")")
                    .font(.caption2)
            } else {
                Text("Loaded turns unavailable").font(.caption2).foregroundStyle(.secondary)
            }
            if let pending = snapshot.pendingApprovals, pending > 0 {
                Text("Pending approvals: \(pending)").font(.caption2).foregroundStyle(StatusPalette.warn)
            }
            if let quota = snapshot.weeklyQuota {
                HStack(spacing: Space.xs) {
                    Circle().fill(quota.tone.color).frame(width: 6, height: 6)
                    Text("Weekly quota: \(quota.percentageText) used\(quota.stale ? " · stale" : "")")
                        .font(.caption2.monospacedDigit())
                }
            }
        }
        // Same quiet material/geometry as SidebarHoverCardView. A native
        // click-through panel keeps this out of the tab's selection/drag tree.
        .padding(Space.md)
        .frame(width: SidebarHoverCardView.width, alignment: .leading)
        .fixedSize(horizontal: false, vertical: true)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: Radius.lg))
        .overlay(RoundedRectangle(cornerRadius: Radius.lg)
            .strokeBorder(Color.secondary.opacity(0.22), lineWidth: 0.5))
        .shadow(color: .black.opacity(0.22), radius: 14, y: 6)
        .accessibilityElement(children: .combine)
    }
}

/// Mirrors the sidebar's single floating, click-through panel. Owner identity
/// makes a late exit from one chip unable to hide another chip's card.
@MainActor
final class ChatTabHoverCardController {
    static let shared = ChatTabHoverCardController()
    private var panel: NSPanel?
    private var owner: UUID?
    private(set) var debugSnapshot: ChatTabHoverSnapshot?
    var debugPanel: NSPanel? { panel }

    func show(_ snapshot: ChatTabHoverSnapshot, owner: UUID, near point: NSPoint) {
        if HoverCardPolicy.suppressed { return }
        self.owner = owner
        debugSnapshot = snapshot
        let panel = self.panel ?? makePanel()
        self.panel = panel
        let host = NSHostingView(rootView: ChatTabHoverCard(snapshot: snapshot))
        panel.contentView = host
        let size = host.fittingSize
        var origin = NSPoint(x: point.x + 14, y: point.y - size.height - 14)
        if let screen = NSScreen.screens.first(where: { NSPointInRect(point, $0.frame) }) ?? NSScreen.main {
            origin.x = max(screen.visibleFrame.minX + 4,
                           min(origin.x, screen.visibleFrame.maxX - size.width - 4))
            origin.y = max(screen.visibleFrame.minY + 4, origin.y)
        }
        panel.setFrame(NSRect(origin: origin, size: size), display: true)
        panel.requestFocus(.orderFrontRegardless, because: "show-tab-hover-card")
    }

    func hide(owner: UUID) {
        guard self.owner == owner else { return }
        hideAll()
    }

    func hideAll() {
        owner = nil
        debugSnapshot = nil
        panel?.orderOut(nil)
        // The reusable panel must not keep the dismissed account/session
        // snapshot alive through its hosting view between hover requests.
        panel?.contentView = nil
    }

    private func makePanel() -> NSPanel {
        let panel = NSPanel(contentRect: .zero, styleMask: [.nonactivatingPanel, .borderless],
                            backing: .buffered, defer: true)
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = false
        panel.level = HoverCardPolicy.level
        panel.hidesOnDeactivate = true
        panel.isReleasedWhenClosed = false
        panel.collectionBehavior = [.transient, .ignoresCycle, .fullScreenAuxiliary]
        panel.ignoresMouseEvents = true
        return panel
    }
}
