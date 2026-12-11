import SwiftUI
import AppKit

// Home's header line, vitals line, conditional chips and "Working now" card
// (Mission m-3e8cf49c, phase 1). The pure builders (quota state, due summary,
// vitals, chips) carry every decision so they are probe-tested without a view;
// the views below only render their output.
//
// Trigger: four bucket tiles ("Idle 50", "Projects 56"), a self-disclaiming
// Review tile and a second eight-tile glance bar led the page with permanent
// zeros and permanent amber (51 of 52 repos dirty). Evidence: usefulness and
// command-surface judges. Change: one calm vitals line (Waiting, Running and
// Quota always; Queued and Due soon only when nonzero) and chips that exist
// only when something is abnormal. Unknown stays unknown: a source that
// failed is marked as failed, never drawn as zero.

// MARK: - Quota

enum HomeQuotaState: Equatable {
    case loading
    case unavailable
    case unreported
    case reported(label: String, pct: Int)
    /// A finite percentage kept from an earlier read after the latest read
    /// failed or the cache went stale (Mission m-bd04e4a5). Never drawn as a
    /// current quota: it carries its age, or says the age is unknown.
    case stale(label: String, pct: Int, ageSeconds: Int?)

    /// The tightest reported subscription window across providers. A provider
    /// that reports no percentage (an unreported 5h window, a self-hosted
    /// model) is never drawn as 0%.
    static func from(rows: [FleetUsageRow]?, loaded: Bool) -> HomeQuotaState {
        guard let rows else { return loaded ? .unavailable : .loading }
        let known = rows.compactMap { r -> (FleetUsageRow, Double)? in
            guard let p = r.used_pct, p.isFinite else { return nil }
            return (r, p)
        }
        // The store marks retained rows stale after a failed read or an old
        // cache; `loaded` only says the source finished, so it is not read.
        // A stale row never outranks a fresh one: the tightest fresh window
        // leads, and the stale label shows only when no fresh row has a figure.
        func isStale(_ r: FleetUsageRow) -> Bool { r.cacheState == .stale || r.cacheState == .empty }
        let tightest = { (c: [(FleetUsageRow, Double)]) in c.max(by: { $0.1 < $1.1 }) }
        if let top = tightest(known.filter { !isStale($0.0) }) {
            return .reported(label: "\(top.0.provider) \(top.0.window)", pct: Int(top.1.rounded()))
        }
        guard let top = tightest(known) else { return .unreported }
        return .stale(label: "\(top.0.provider) \(top.0.window)", pct: Int(top.1.rounded()), ageSeconds: top.0.freshness)
    }

    var text: String {
        switch self {
        case .loading: return "…"
        case .unavailable: return "unavailable"
        case .unreported: return "unreported"
        case .reported(let label, let pct): return "\(label) \(pct)%"
        case .stale(let label, let pct, let age):
            return "\(label) \(pct)% (stale, \(AccountUsageFreshness.ageLabel(age)))"
        }
    }

    var fraction: Double? {
        if case .reported(_, let pct) = self { return Double(pct) / 100 }
        return nil
    }

    var tone: HomeTone {
        switch self {
        // A failed read is muted, not red: the one red banner lives with the
        // list that failed.
        case .unavailable: return .neutral
        case .reported(_, let pct) where pct >= 85: return .needsYou
        default: return .neutral
        }
    }
}

// MARK: - Due soon (real roadmap dates only)

struct HomeDueSummary: Equatable {
    struct Next: Equatable {
        let project: String
        let title: String
        let when: String
        let days: Int
    }
    var soonCount: Int
    var overdueCount: Int
    var next: Next?
}

enum HomeDue {
    static let soonDays = 7

    /// Counts open Missions whose own `due` date is within a week or past, and
    /// names the earliest. A Mission without a due date contributes nothing:
    /// no date is ever invented from quota or run length.
    static func summarize(_ missions: [CommandemRoadmapBoard.Mission], today: Date = Date(),
                          calendar: Calendar = .current) -> HomeDueSummary {
        let start = calendar.startOfDay(for: today)
        var soon = 0, overdue = 0
        var earliest: (days: Int, m: CommandemRoadmapBoard.Mission)?
        for m in missions where m.status != "done" {
            guard let raw = m.due, let days = daysUntil(raw, from: start, calendar: calendar) else { continue }
            if days < 0 { overdue += 1 }
            if days <= soonDays { soon += 1 }
            if earliest == nil || days < earliest!.days { earliest = (days, m) }
        }
        return HomeDueSummary(
            soonCount: soon, overdueCount: overdue,
            next: earliest.map {
                HomeDueSummary.Next(project: $0.m.project, title: $0.m.title,
                                    when: phrase(days: $0.days), days: $0.days)
            })
    }

    static func daysUntil(_ raw: String, from start: Date, calendar: Calendar) -> Int? {
        let parts = raw.prefix(10).split(separator: "-", omittingEmptySubsequences: false)
        guard parts.count == 3, let y = Int(parts[0]), let mo = Int(parts[1]), let d = Int(parts[2]),
              let due = calendar.date(from: DateComponents(year: y, month: mo, day: d))
        else { return nil }
        return calendar.dateComponents([.day], from: start, to: calendar.startOfDay(for: due)).day
    }

    static func phrase(days: Int) -> String {
        switch days {
        case ..<(-1): return "\(-days) days overdue"
        case -1: return "1 day overdue"
        case 0: return "today"
        case 1: return "tomorrow"
        default: return "in \(days) days"
        }
    }
}

// MARK: - Feed summary (what siblings need from the data owner)

/// What the data-owning feed tells the rest of the page. One value, assigned
/// by the caller only when it changes.
struct HomeFeedSummary: Equatable {
    var running = 0
    var queued = 0
    var runsLoaded = false
    var runsStale = false
    var quota: HomeQuotaState = .loading
    var due: HomeDueSummary? = nil
}

// MARK: - Vitals

struct HomeVital: Identifiable, Equatable {
    let id: String
    let label: String
    let value: String
    var tone: HomeTone = .neutral
    var fraction: Double? = nil
    var help: String = ""
    /// `model.pendingWindowCommand` the vital opens, if any.
    var command: String? = nil
}

enum HomeVitals {
    static func build(tally: NeedsYouTally?, summary: HomeFeedSummary) -> [HomeVital] {
        var out: [HomeVital] = []

        // Waiting: the same number the Needs you list shows.
        switch tally?.phase ?? .loading {
        case .loading:
            out.append(HomeVital(id: "waiting", label: "Waiting", value: "…",
                                 help: "Reading what is waiting on you", command: "inbox"))
        case .ok:
            let n = tally?.total ?? 0
            out.append(HomeVital(id: "waiting", label: "Waiting", value: "\(n)",
                                 tone: n > 0 ? .needsYou : .neutral,
                                 help: "Things waiting on you", command: "inbox"))
        case .failed:
            let n = tally?.total ?? 0
            out.append(HomeVital(id: "waiting", label: "Waiting", value: "\(n)?", tone: .neutral,
                                 help: "The list could not be refreshed; this is the last known count",
                                 command: "inbox"))
        }

        // Running: a failed queue read keeps the last number but says so.
        if !summary.runsLoaded {
            out.append(HomeVital(id: "running", label: "Running", value: "…",
                                 help: "Reading the run queue", command: "runMonitor"))
        } else if summary.runsStale {
            out.append(HomeVital(id: "running", label: "Running", value: "\(summary.running) (stale)",
                                 tone: .neutral,
                                 help: "The run queue could not be read; this is the last known count",
                                 command: "runMonitor"))
        } else {
            out.append(HomeVital(id: "running", label: "Running", value: "\(summary.running)",
                                 help: "Agent runs in flight", command: "runMonitor"))
        }

        // Quota lives in the header only (one place, with its honest unknown).

        if summary.queued > 0 {
            out.append(HomeVital(id: "queued", label: "Queued", value: "\(summary.queued)",
                                 help: "Staged runs that have not started", command: "runMonitor"))
        }
        if let due = summary.due, due.soonCount > 0 {
            out.append(HomeVital(id: "due", label: "Due soon", value: "\(due.soonCount)",
                                 tone: due.overdueCount > 0 ? .needsYou : .neutral,
                                 help: due.overdueCount > 0
                                     ? "\(due.overdueCount) past due. Dates come from your roadmap."
                                     : "Roadmap Missions due within a week",
                                 command: "roadmapBoard"))
        }
        return out
    }
}

struct HomeVitalsLine: View {
    let vitals: [HomeVital]
    let onOpen: (String) -> Void
    var trailing: AnyView? = nil

    private func cell(_ v: HomeVital) -> some View {
        Button {
            if let c = v.command { onOpen(c) }
        } label: {
            HStack(spacing: 5) {
                Text(v.label).font(HomeType.label).foregroundStyle(HomeType.secondaryColor)
                Text(v.value).font(HomeType.value)
                    .foregroundStyle(v.tone == .neutral ? Color.primary : v.tone.color)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(v.help)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(v.label): \(v.value)")
    }

    var body: some View {
        HStack(alignment: .center, spacing: Space.md) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: Space.lg) { ForEach(vitals) { cell($0) } }
                VStack(alignment: .leading, spacing: Space.xs) { ForEach(vitals) { cell($0) } }
            }
            Spacer(minLength: Space.sm)
            if let trailing { trailing }
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

// MARK: - Chips (only when abnormal)

struct HomeChip: Identifiable, Equatable {
    let id: String
    let text: String
    var tone: HomeTone = .neutral
    var systemImage: String
    var command: String
}

enum HomeChips {
    /// Window in which a reminder counts as "due".
    static let reminderWindow: TimeInterval = 15 * 60

    /// A chip exists only for an abnormal state or a failed source. A healthy
    /// source produces nothing.
    static func build(machine: MachineWidgetData?, monitors: MonitorsWidgetData?,
                      boardUnread: Int, reminders: [RemindersWidgetRow]?,
                      git: ReposWidgetSummary?, failed: Set<String>,
                      now: Date = Date()) -> [HomeChip] {
        var out: [HomeChip] = []

        if failed.contains("machine") {
            out.append(HomeChip(id: "machine", text: "Machine status unavailable", tone: .neutral,
                                systemImage: "exclamationmark.triangle", command: "health"))
        } else if let m = machine {
            let drift = (m.clis ?? []).filter {
                $0.behind || ["degraded", "missing", "error", "unavailable"].contains($0.status)
            }.map(\.name)
            if !drift.isEmpty {
                let shown = drift.prefix(2).joined(separator: ", ")
                let more = drift.count > 2 ? " +\(drift.count - 2)" : ""
                out.append(HomeChip(id: "cli", text: "CLI drift: \(shown)\(more)", tone: .neutral,
                                    systemImage: "arrow.triangle.2.circlepath", command: "health"))
            }
            if m.pressure?.saturated == true {
                out.append(HomeChip(id: "pressure", text: "Machine saturated", tone: .needsYou,
                                    systemImage: "gauge.with.dots.needle.100percent", command: "health"))
            }
        }

        if failed.contains("monitors") {
            out.append(HomeChip(id: "monitors", text: "Monitors unavailable", tone: .neutral,
                                systemImage: "exclamationmark.triangle", command: "monitor"))
        } else if let mon = monitors {
            let down = (mon.checks ?? []).filter { $0.status != "up" }
            if !down.isEmpty {
                out.append(HomeChip(id: "down", text: "Monitor down: \(down.count)", tone: .failed,
                                    systemImage: "bolt.horizontal.circle", command: "monitor"))
            }
            let badDeploys = mon.deploys.filter { !$0.ok }
            if !badDeploys.isEmpty {
                out.append(HomeChip(id: "deploy", text: "Deploy failed: \(badDeploys[0].project)", tone: .failed,
                                    systemImage: "shippingbox", command: "monitor"))
            }
        }

        if boardUnread > 0 {
            out.append(HomeChip(id: "board", text: "Board: \(boardUnread) unread", tone: .neutral,
                                systemImage: "text.bubble", command: "notifications"))
        }

        if failed.contains("reminders") {
            out.append(HomeChip(id: "reminders", text: "Reminders unavailable", tone: .neutral,
                                systemImage: "exclamationmark.triangle", command: "notifications"))
        } else if let r = reminders {
            let due = r.filter {
                guard let d = HomeWidgetTimestamp.date($0.fires_at) else { return false }
                return d.timeIntervalSince(now) <= reminderWindow
            }
            if !due.isEmpty {
                out.append(HomeChip(id: "reminders", text: "Reminders due: \(due.count)", tone: .needsYou,
                                    systemImage: "bell", command: "notifications"))
            }
        }

        if failed.contains("repos") {
            out.append(HomeChip(id: "git", text: "Git status unavailable", tone: .neutral,
                                systemImage: "exclamationmark.triangle", command: "gitRollup"))
        } else if let g = git, g.behind > 0 {
            out.append(HomeChip(id: "behind", text: "Git behind: \(g.behind)", tone: .neutral,
                                systemImage: "arrow.down.circle", command: "gitRollup"))
        }
        return out
    }
}

/// Wraps chips onto as many lines as the width needs.
struct HomeFlowLayout: Layout {
    var spacing: CGFloat = Space.sm

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let maxW = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, rowH: CGFloat = 0, usedW: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > 0, x + size.width > maxW { x = 0; y += rowH + spacing; rowH = 0 }
            x += size.width + spacing
            rowH = max(rowH, size.height)
            usedW = max(usedW, x - spacing)
        }
        return CGSize(width: proposal.width ?? usedW, height: y + rowH)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, rowH: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > bounds.minX, x + size.width > bounds.maxX { x = bounds.minX; y += rowH + spacing; rowH = 0 }
            s.place(at: CGPoint(x: x, y: y), anchor: .topLeading, proposal: ProposedViewSize(size))
            x += size.width + spacing
            rowH = max(rowH, size.height)
        }
    }
}

struct HomeChipsRow: View {
    let chips: [HomeChip]
    let onOpen: (String) -> Void

    var body: some View {
        if !chips.isEmpty {
            HomeFlowLayout {
                ForEach(chips) { chip in
                    Button { onOpen(chip.command) } label: {
                        HStack(spacing: 5) {
                            Image(systemName: chip.systemImage).font(.system(size: 11))
                            Text(chip.text).font(.system(size: 12, weight: .medium))
                        }
                        .foregroundStyle(chip.tone == .neutral ? HomeType.secondaryColor : chip.tone.color)
                        .padding(.horizontal, 9).padding(.vertical, 4)
                        .background(chip.tone.color.opacity(chip.tone == .neutral ? 0.12 : 0.16), in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(chip.text)
                }
            }
        }
    }
}

// MARK: - Header (one line)

struct HomeHeaderLine: View {
    let model: CommandemModel
    /// Running fleet runs (the Working now card lists these).
    let runningRuns: Int
    /// Snapshot seam: replaces the working-chat count. nil in the real app.
    var workingChatsOverride: Int? = nil
    let quota: HomeQuotaState

    var body: some View {
        // The connection text reads model.lastUpdated, which the stream
        // restamps often: it lives in this leaf so the rest of Home does not
        // subscribe to it (ConnectionStatusBar documents the storm).
        HStack(spacing: Space.sm) {
            Image(nsImage: MascotFace.image(MascotExpr.from(bearMood(model)), form: .icon, px: 24))
                .resizable().frame(width: 24, height: 24)
                .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                .help(bearMood(model).label)
                .accessibilityHidden(true)
            CommandemWordmark().font(.headline)
            // "working" = exactly what the Working now card lists: running runs
            // plus chats that are replying or awaiting an approval.
            Text("\(model.projects.count) repos · \(runningRuns + (workingChatsOverride ?? HomeWorkingNowCard.workingChats().count)) working")
                .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            Spacer(minLength: Space.sm)
            HStack(spacing: 5) {
                Text("Quota").font(HomeType.label).foregroundStyle(HomeType.secondaryColor)
                Text(quota.text).font(HomeType.value)
                    .foregroundStyle(quota.tone == .neutral ? Color.primary : quota.tone.color)
                HomeMeter(fraction: quota.fraction, width: 36)
            }
            .help(quota == .unreported ? "No provider reports a usage percentage right now"
                  : "Tightest reported subscription window")
            .accessibilityElement(children: .combine)
            .accessibilityLabel("Quota: \(quota.text)")
            Circle()
                .fill(model.streamConnected ? StatusPalette.good : StatusPalette.warn)
                .frame(width: 7, height: 7)
                .accessibilityLabel(model.streamConnected ? "Connected" : "Reconnecting")
            Text(ConnectionStatusBar.text(for: model))
                .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
        }
    }
}

// MARK: - Working now (Fleet runs + chats that are doing something)

struct HomeRunRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let run: AgentRunJSON
    var identity: ProjectIdentityFields = ProjectIdentityFields()
    let onStop: () -> Void
    var onOpen: (() -> Void)? = nil

    static func == (l: Self, r: Self) -> Bool { l.run == r.run && l.identity == r.identity }

    private var started: Date? { ISODateCache.parseGoTime(run.started_at) }

    var body: some View {
        let _ = RenderWatch.tick("HomeRunRow", context: renderContext)
        let task = run.task.replacingOccurrences(of: "\n", with: " ")
        HomeRow(title: run.project,
                badges: (run.model ?? "").isEmpty ? [] : [HomeBadge(text: run.model ?? "")],
                detail: String(((run.live ?? "").isEmpty ? task : (run.live ?? "")).prefix(160)),
                leading: {
                    ProjectAvatar(emoji: identity.emoji, imagePath: identity.imagePath,
                                  colorHex: identity.colorHex, monogram: identity.monogram, size: 22)
                        .equatable()
                },
                trailing: {
                    HStack(spacing: Space.sm) {
                        if let started {
                            Text(started, style: .timer).font(HomeType.number)
                                .foregroundStyle(HomeType.secondaryColor)
                        }
                        Button("Stop", role: .destructive, action: onStop).controlSize(.small)
                    }
                })
            .contentShape(Rectangle())
            .onTapGesture { onOpen?() }
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(run.project), running")
    }
}

/// The four project-identity fields as one Equatable value.
struct ProjectIdentityFields: Equatable {
    var emoji: String? = nil
    var imagePath: String? = nil
    var colorHex: String? = nil
    var monogram: String? = nil

    init() {}
    init(_ p: CommandemProject?) {
        emoji = p?.iconEmoji; imagePath = p?.iconImage; colorHex = p?.iconColor; monogram = p?.monogram
    }
}

/// One chat that is doing something (replying, or stopped at an approval).
/// Reads turn-grade flags only, never the token-rate streaming properties.
struct HomeChatWorkRow: View {
    @Environment(\.renderContext) private var renderContext
    let project: String
    var chat: CommandemChat
    let identity: ProjectIdentityFields
    let onOpen: () -> Void

    var body: some View {
        let _ = RenderWatch.tick("HomeChatWorkRow", context: renderContext)
        let pending = chat.pendingConfirm
        HomeRow(title: project,
                badges: [HomeBadge(text: pending != nil ? "Approval" : "Replying",
                                   tone: pending != nil ? .needsYou : .neutral)],
                detail: pending.map { $0.tool.isEmpty ? "awaiting approval" : "awaiting approval: \($0.tool)" },
                leading: {
                    ProjectAvatar(emoji: identity.emoji, imagePath: identity.imagePath,
                                  colorHex: identity.colorHex, monogram: identity.monogram, size: 22)
                        .equatable()
                },
                trailing: {
                    HStack(spacing: Space.xs) {
                        if let pc = pending {
                            Button("Allow") { chat.decide(pc.id, allow: true) }.controlSize(.small)
                            Button("Deny", role: .destructive) { chat.decide(pc.id, allow: false) }
                                .controlSize(.small).tint(StatusPalette.bad)
                        } else {
                            Button("Stop") { chat.interrupt() }.controlSize(.small)
                        }
                        Button("Open", action: onOpen).controlSize(.small)
                    }
                })
    }
}

/// Fleet runs and busy chats as ONE section, hidden when there is nothing
/// working. It does its own chat reads, so a chat flipping busy re-renders
/// this card, not the page.
struct HomeWorkingNowCard: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    let running: [AgentRunJSON]
    let queuedCount: Int
    var onOpenProject: ((String) -> Void)? = nil
    let onKill: (AgentRunJSON) -> Void
    let onStopAll: () -> Void

    static let runCap = 8
    static let chatCap = 5

    /// The ONE definition of "a chat that is working": replying, or stopped at
    /// an approval. The header's count and this card's list both use it (the
    /// header used to count `isRunning`, a live claude process, which misses a
    /// resume-per-turn agent mid-turn and counts an idle connected claude).
    static func workingChats() -> [(id: String, project: String, chat: CommandemChat)] {
        ChatRegistry.shared.allChats().filter { $0.chat.busy || $0.chat.pendingConfirm != nil }
    }
    private func workingChats() -> [(id: String, project: String, chat: CommandemChat)] { Self.workingChats() }

    var body: some View {
        let _ = RenderWatch.tick("HomeWorkingNowCard", context: renderContext)
        let chats = workingChats()
        if running.isEmpty && chats.isEmpty {
            EmptyView()
        } else {
            HomeCard("Working now", systemImage: "bolt.fill", count: running.count + chats.count,
                     accessory: {
                HStack(spacing: Space.sm) {
                    if queuedCount > 0 {
                        Text("\(queuedCount) queued").font(HomeType.secondary)
                            .foregroundStyle(HomeType.secondaryColor)
                    }
                    Button(ProductWorkspace.fleet.title + "…") { FleetWindow.show(model: model) }
                        .controlSize(.small)
                    if !running.isEmpty {
                        Button(RunBrake.stopAllTitle, role: .destructive, action: onStopAll)
                            .controlSize(.small).tint(StatusPalette.bad)
                    }
                }
            }, content: {
                ForEach(running.prefix(Self.runCap)) { r in
                    HomeRunRow(run: r,
                               identity: ProjectIdentityFields(model.projects.first { $0.name == r.project }),
                               onStop: { onKill(r) },
                               onOpen: onOpenProject.map { open in { open(r.project) } })
                        .equatable()
                }
                if running.count > Self.runCap {
                    Text("+\(running.count - Self.runCap) more in \(ProductWorkspace.fleet.title)")
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
                ForEach(chats.prefix(Self.chatCap), id: \.id) { e in
                    HomeChatWorkRow(project: e.project, chat: e.chat,
                                    identity: ProjectIdentityFields(model.projects.first { $0.name == e.project }),
                                    onOpen: {
                        model.navigate(to: e.project)
                        ChatRegistry.shared.viewState(for: e.project).tab = .chat
                    })
                }
                if chats.count > Self.chatCap {
                    Text("+\(chats.count - Self.chatCap) more chats")
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
            })
        }
    }
}

// MARK: - Hygiene (collapsed, one line)

struct HomeHygieneLine: View, Equatable {
    let summary: ReposWidgetSummary?
    let failed: Bool
    let onOpen: () -> Void

    static func == (l: Self, r: Self) -> Bool { l.summary == r.summary && l.failed == r.failed }

    static func text(_ s: ReposWidgetSummary) -> String {
        "\(s.dirty) dirty · \(s.ahead) ahead · \(s.extra_branches) extra branches"
    }

    var body: some View {
        if failed {
            // The "Git status unavailable" chip already says it; no second
            // banner.
            EmptyView()
        } else if let s = summary {
            Button(action: onOpen) {
                HStack(spacing: Space.sm) {
                    Image(systemName: "arrow.triangle.branch")
                        .font(.system(size: 12)).foregroundStyle(HomeType.secondaryColor)
                    Text("Repo hygiene").font(.callout.weight(.semibold))
                    Text(Self.text(s)).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
                .homeCardSurface()
            }
            .buttonStyle(.plain)
            .help("Open \(ProductPaneName.gitAcrossProjects)")
        }
    }
}
