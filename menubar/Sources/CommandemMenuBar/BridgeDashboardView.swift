import SwiftUI

// The Bridge dashboard's views (Mission m-92ecc379). BridgeDashboard decides
// the items; these draw them with the Overview's surfaces. The scrolled region
// is ONE LazyVStack over the flat, capped item list: no section composes an
// unbounded stack of rows, and nothing here shells out or reads a preference.

struct BridgeDashboardContent: View {
    let derived: BridgeDerived
    let now: Date
    var avatars: [String: ProjectAvatar] = [:]
    let expandedSquadrons: Set<String>
    let debriefFailedOnly: Bool
    var selectTile: (String) -> Void = { _ in }
    var showAll: (BridgeSectionID) -> Void = { _ in }
    var showAllProjects: () -> Void = {}
    var toggleSquadron: (String) -> Void = { _ in }
    var setDebriefFailedOnly: (Bool) -> Void = { _ in }
    var openReview: () -> Void = {}
    /// The Admiral tile (S11): its own view observes the status store, so a
    /// status update never re-evaluates the Bridge. Tap opens the Admiral tab.
    var admiral: BridgeAdmiralTile? = nil
    /// The morning brief card (Mission m-179a8ce1): the first thing on the Bridge.
    var morningBrief: MorningBriefCard? = nil
    var launchSquadron: () -> Void = {}
    var openPlan: () -> Void = {}
    var toggleCommandSection: (BridgeCommandSection) -> Void = { _ in }
    var coordination: CoordinationTile? = nil
    @Binding var quietProjectsExpanded: Bool

    var body: some View {
        if let morningBrief { morningBrief }
        DashTileGrid(tiles: BridgeDashboard.tiles(derived.counts), trailing: admiral.map { AnyView($0) }) { tile in
            DashTile(tile: tile, role: .filter(selected: false, action: { selectTile(tile.id) })) {
                if tile.id == "usage", !derived.counts.usage.isEmpty { DashUsageMeters(meters: derived.counts.usage) }
            }
        }
        .id("dashboard.tiles")
        if let coordination { coordination }
        ForEach(derived.items) { item in
            itemView(item).id(item.anchor?.id ?? item.id)
        }
    }

    private static func sectionLook(_ id: BridgeSectionID) -> (title: String, icon: String, tone: DashTone) {
        switch id {
        case .waiting: return ("Decisions", "exclamationmark.bubble.fill", .needsYou)
        case .trouble: return ("Trouble", "exclamationmark.triangle.fill", .failed)
        case .running: return ("Running now", "waveform", .info)
        case .queued: return ("Queued", "tray.full", .neutral)
        case .squadrons: return ("Squadrons", "person.3.fill", .neutral)
        default: return (id.title, "circle", .neutral)
        }
    }

    @ViewBuilder private func itemView(_ item: BridgeDashItem) -> some View {
        switch item {
        case .note(let text):
            DashQuietLines(lines: [text])
        case .header(let id, let count, let line):
            let look = Self.sectionLook(id)
            DashSectionHeader(title: look.title, systemImage: look.icon, count: count,
                              tone: count > 0 ? look.tone : .neutral, line: line)
                .overlay(alignment: .topTrailing) {
                    if id == .squadrons {
                        Button("Launch squadron…", action: launchSquadron).controlSize(.small)
                            .accessibilityIdentifier("bridge.launchSquadron")
                    }
                }
        case .row(let row):
            BridgeRowCard(row: row, now: now, avatar: avatars[row.project])
        case .staff(let board):
            BridgeStaffCard(board: board, now: now)
        case .squadron(let sq):
            BridgeSquadronCard(squadron: sq, now: now, expanded: expandedSquadrons.contains(sq.id),
                               toggle: { toggleSquadron(sq.id) })
        case .more(let id, let hidden):
            DashShowAllButton(title: "Show all \(hidden + (id == .squadrons ? BridgeDashboard.squadronCap : BridgeDashboard.cardCap))",
                              hint: "\(hidden) more in the full list", action: { showAll(id) })
        case .fleet(let fleet):
            BridgeFleetSection(fleet: fleet, now: now, quietExpanded: $quietProjectsExpanded,
                               showAll: showAllProjects)
        case .debrief(let d):
            BridgeDebriefCard(debrief: d, now: now, setFailedOnly: setDebriefFailedOnly, openReview: openReview)
        case .quiet(let lines):
            DashQuietLines(lines: lines)
        case .commandHeader(let section, let count, let line):
            let look = BridgeCommandLook.of(section)
            DashSectionHeader(title: section.title, systemImage: look.icon, count: count,
                              tone: .neutral, line: line)
                .padding(.top, Space.sm)
        case .lane(let row):
            BridgeLaneCard(row: row, now: now, avatar: avatars[row.project], openPlan: openPlan)
        case .campaign(let row):
            BridgeCampaignCard(row: row, avatar: avatars[row.project], openPlan: openPlan)
        case .mission(let row):
            BridgeMissionCard(row: row, avatar: avatars[row.project], openPlan: openPlan)
        case .commandMore(let section, let hidden, let isExpanded):
            DashShowAllButton(title: isExpanded ? "Show fewer" : "Show all \(hidden + BridgeCommand.cardCap)",
                              hint: isExpanded ? "" : "\(hidden) more", action: { toggleCommandSection(section) })
        case .commandDocument(_, let lines):
            BridgeCommandDocument(lines: lines)
        case .updates(let rows, let hasMore):
            BridgeUpdatesDocument(rows: rows, hasMore: hasMore)
        }
    }
}

// MARK: one card per item

struct BridgeRowCard: View {
    let row: BridgeRow
    let now: Date
    let avatar: ProjectAvatar?
    @Environment(\.overviewAppearance) private var appearance

    private var tone: DashTone {
        switch row.kind {
        case .waitingPlan, .waitingContext, .waitingTool, .waitingStalled, .waitingBlocked: return .needsYou
        case .waitingFailed, .troubleCheck, .troubleSite, .troubleQuota, .troubleOutpost: return .failed
        case .running: return .info
        case .queued, .squadron: return .neutral
        }
    }

    private var kindChip: (String, String)? {
        switch row.kind {
        case .waitingTool: return ("Tool approval", "lock.shield")
        case .waitingPlan: return ("Plan to approve", "doc.text.magnifyingglass")
        case .waitingContext: return ("Context review", "doc.on.doc")
        case .waitingFailed: return ("Failed run", "xmark.octagon")
        case .waitingStalled: return ("Stalled", "pause.circle")
        case .waitingBlocked: return ("Blocked", "exclamationmark.circle")
        case .troubleSite: return ("Site", "globe")
        case .troubleCheck: return ("Check", "checklist")
        case .troubleQuota: return ("Quota", "gauge.with.dots.needle.67percent")
        case .troubleOutpost: return ("Outpost", "server.rack")
        case .running, .queued:
            guard let p = row.phase, !p.isEmpty else { return nil }
            return (p.replacingOccurrences(of: "_", with: " ").replacingOccurrences(of: "-", with: " ").capitalized,
                    row.kind == .running ? "circle.fill" : "clock")
        case .squadron: return nil
        }
    }

    private var who: String? {
        let parts = [row.agent.map(ChatAgentPrefs.label), row.model].compactMap { $0 }.filter { !$0.isEmpty }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private var age: String {
        if let label = row.ageLabel, !label.isEmpty { return label }
        guard let a = dashAge(row.stamp, now: now) else { return "age unknown" }
        return row.kind == .running ? "started " + a : a
    }

    private var fixNote: String? {
        switch row.fixState {
        case "staged"?: return "Fix staged, waiting on you"
        case "running"?: return "Being fixed by an agent run"
        case "failed"?: return "Fix attempt failed"
        case "unconfirmed"?: return "Fix not confirmed yet"
        default: return nil
        }
    }

    var body: some View {
        DashActionCard(project: row.project, avatar: avatar, note: age,
                       headline: BridgeDoc.clip(row.headline, BridgeDoc.taskCap), tone: tone,
                       identifier: "bridge.card.\(row.kind.rawValue)",
                       chips: { chips },
                       detail: { detailLine },
                       footer: {
                           if !row.actions.isEmpty {
                               DashActions(actions: row.actions, subject: row.headline).padding(.top, 2)
                           }
                       })
    }

    @ViewBuilder private var detailLine: some View {
        if !row.detail.isEmpty {
            HStack(spacing: 6) {
                if row.kind == .running {
                    Image(systemName: "waveform").font(.system(size: 10)).foregroundStyle(appearance.dash(.info))
                }
                Text(BridgeDoc.clip(row.detail, BridgeDoc.detailCap))
                    .font(.system(size: 11, design: [.running, .queued, .waitingTool].contains(row.kind) ? .monospaced : .default))
                    .foregroundStyle(appearance.secondary)
                    .truncationMode(.middle)
                    .lineLimit(2)
            }
        }
    }

    private var chips: some View {
        OverviewFlowLayout(spacing: 6) {
            if let chip = kindChip { DashChip(text: chip.0, systemImage: chip.1, tone: tone) }
            if let who { DashChip(text: who, systemImage: "cpu") }
            if let account = row.account, !account.isEmpty { DashChip(text: account, systemImage: "person.crop.circle") }
            if let node = row.node, !node.isEmpty { DashChip(text: "on " + BridgeDoc.clip(node, 40), systemImage: "server.rack") }
            if let fixNote { DashChip(text: fixNote, systemImage: "wrench.and.screwdriver", tone: .needsYou) }
            if let title = row.squadronTitle, !title.isEmpty {
                DashChip(text: BridgeDoc.clip(title, 60), systemImage: "person.3")
            }
            if let id = row.forSignal, !id.isEmpty {
                DashChip(text: "For: " + BridgeDoc.clip(row.forSummary ?? "signal \(id)", 80), systemImage: "link")
            }
        }
    }
}

// MARK: squadrons

struct BridgeSquadronCard: View {
    let squadron: BridgeSquadron
    @State private var messagesMember: BridgeSquadronMember?
    let now: Date
    let expanded: Bool
    let toggle: () -> Void
    /// Snapshots only: a frozen filter. Live use holds the filter in `filter`.
    var previewFilter: SquadronFilter? = nil
    @State private var filter = SquadronFilter()
    @Environment(\.overviewAppearance) private var appearance

    static func tone(_ m: SquadronMemberJSON) -> DashTone {
        switch m.stalenessVocab {
        case .stale?: return .needsYou
        case .dead?: return .failed
        default: break
        }
        switch m.statusVocab {
        case .running: return .info
        case .waitingBuildSlot: return .neutral
        case .waitingOwner, .blocked: return .needsYou
        case .done: return MissionTrustStateVocab.from(m.grade?.state) == .verified ? .good : .neutral
        case .stopped: return .failed
        }
    }

    private var facts: String {
        var parts: [String] = [squadron.project]
        parts.append(squadron.missionRef.flatMap { $0.isEmpty ? nil : $0 } ?? "No Mission")
        if let at = dashAge(squadron.createdAt, now: now) { parts.append("started " + at) }
        return parts.joined(separator: " · ")
    }

    var body: some View {
        let active = previewFilter ?? filter
        let filtered = active.apply(to: squadron)
        return card(filtered.squadron, filteredOut: filtered.hidden, active: active)
    }

    private func card(_ squadron: BridgeSquadron, filteredOut: Int, active: SquadronFilter) -> some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(alignment: .top, spacing: Space.md) {
                Image(systemName: "person.3.fill").font(.system(size: 14))
                    .foregroundStyle(appearance.dash(.info)).frame(width: 22, height: 22)
                VStack(alignment: .leading, spacing: 3) {
                    Text(BridgeDoc.clip(squadron.title, 80)).font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(appearance.primary).lineLimit(1)
                    Text(facts).font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(1)
                    if let c = squadron.coordinator, !c.isEmpty {
                        let heartbeat = squadron.members.first { $0.id == c }?.member.heartbeat_at
                        let pulse = dashAge(heartbeat, now: now).map { " · pulse " + $0 } ?? ""
                        Label("Coordinator: " + BridgeDoc.clip(c, 40) + pulse, systemImage: "star.circle")
                            .font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(1)
                    }
                }
                Spacer(minLength: Space.sm)
                if let stop = squadron.stopAll {
                    VStack(alignment: .trailing, spacing: 3) {
                        DashActions(actions: [stop], subject: squadron.title)
                        if stop.label == "Ask all to stop" {
                            Text("No process is recorded. This records a request.")
                                .font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(2)
                        }
                    }
                }
            }
            if let queue = squadron.queue {
                HStack(spacing: Space.sm) {
                    Text(BridgeDoc.squadronQueueStatus(queue))
                        .font(.caption).foregroundStyle(appearance.secondary)
                    if let action = squadron.queueAction {
                        DashActions(actions: [action], subject: squadron.title)
                    }
                }
            }
            let progress = squadron.progressSegments
            if !progress.isEmpty {
                SquadronProgressBar(segments: progress)
            }
            if self.squadron.members.count > 1 {
                SquadronFilterBar(filter: previewFilter == nil ? $filter : .constant(active),
                                  members: self.squadron.members, hidden: filteredOut)
            }
            let chips = BridgeDoc.squadronChips(squadron)
            let hidden = squadron.members.count - chips.count
            OverviewFlowLayout(spacing: 6) {
                ForEach(chips) { entry in
                    memberChip(entry)
                }
                if hidden > 0 {
                    Text("+\(hidden) more").font(.system(size: 11))
                        .foregroundStyle(appearance.secondary).fixedSize()
                }
            }
            HStack(spacing: Space.sm) {
                Text(BridgeDoc.squadronCountsLine(squadron) + (BridgeDoc.squadronGradeLine(squadron).map { " · " + $0 } ?? ""))
                    .font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(2)
                Spacer(minLength: Space.sm)
                Button(action: toggle) {
                    Label(expanded ? "Hide details" : "Open", systemImage: expanded ? "chevron.up" : "chevron.down")
                        .font(.system(size: 11))
                }
                .buttonStyle(.link)
                .accessibilityIdentifier("bridge.squadron.toggle")
            }
            if let line = BridgeDoc.squadronCardWarning(squadron) {
                warning(line)
            }
            if expanded {
                Divider().opacity(0.5)
                SquadronDetail(squadron: squadron, now: now)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("bridge.card.squadron")
        .sheet(item: $messagesMember) { entry in
            SquadronMemberMessagesSheet(project: squadron.project, squadron: squadron.id, member: entry.member.id,
                                        title: entry.displayName ?? entry.member.id)
        }
    }

    private func warning(_ text: String) -> some View {
        Label(text, systemImage: "exclamationmark.triangle.fill")
            .font(.system(size: 11)).foregroundStyle(appearance.dash(.needsYou)).lineLimit(1)
            .help(text)
    }

    private func memberChip(_ entry: BridgeSquadronMember) -> some View {
        let m = entry.member
        let tone = Self.tone(m)
        let who = [m.agent, m.model].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "/")
        let task = m.task.flatMap { $0.isEmpty ? nil : $0 } ?? "no task reported"
        return HStack(spacing: 5) {
            Circle().fill(appearance.dash(tone)).frame(width: 7, height: 7)
            Text(entry.displayName.map { BridgeDoc.clip($0, 44) } ?? BridgeDoc.clip(m.id, 24)).font(.system(size: 11, weight: .medium))
            Text(BridgeDoc.memberStatusWord(m)).font(.system(size: 11)).opacity(0.8)
        }
        .foregroundStyle(appearance.dashInk(tone))
        .padding(.horizontal, 8).padding(.vertical, 3)
        .background(appearance.dash(tone).opacity(tone == .neutral ? 0.12 : 0.16), in: Capsule())
        .fixedSize()
        .contentShape(Capsule())
        .onTapGesture { messagesMember = entry }
        .accessibilityIdentifier("bridge.squadron.member.chip.\(m.id)")
        .help([entry.tagHelp, m.role, who.isEmpty ? nil : who, BridgeDoc.clip(task, BridgeDoc.taskCap), m.why].compactMap { $0 }
                .filter { !$0.isEmpty }.joined(separator: "\n"))
        .accessibilityElement(children: .combine)
    }

}

private struct SquadronProgressBar: View {
    let segments: [SquadronProgressSegment]
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Canvas { context, size in
            let total = segments.reduce(0) { $0 + $1.count }
            guard total > 0 else { return }
            let width = size.width / CGFloat(total)
            var x: CGFloat = 0
            for segment in segments {
                let end = x + CGFloat(segment.count) * width
                let part = CGRect(x: x, y: 0, width: end - x, height: size.height)
                context.fill(Path(part), with: .color(appearance.dash(Self.tone(segment.status)).opacity(0.55)))

                let dead = CGFloat(segment.dead) * width
                let stale = CGFloat(segment.stale) * width
                hatch(context, CGRect(x: end - stale - dead, y: 0, width: stale, height: size.height),
                      color: appearance.dashInk(.needsYou))
                hatch(context, CGRect(x: end - dead, y: 0, width: dead, height: size.height),
                      color: appearance.dashInk(.failed))
                x = end
            }
        }
        .frame(height: 6)
        .clipShape(Capsule())
        .accessibilityHidden(true)
    }

    private static func tone(_ status: SquadronMemberStatusVocab) -> DashTone {
        switch status {
        case .running: return .info
        case .waitingOwner, .blocked: return .needsYou
        case .stopped: return .failed
        case .waitingBuildSlot, .done: return .neutral
        }
    }

    private func hatch(_ context: GraphicsContext, _ rect: CGRect, color: Color) {
        guard rect.width > 0 else { return }
        var clipped = context
        clipped.clip(to: Path(rect))
        var stripes = Path()
        for x in stride(from: rect.minX - rect.height, to: rect.maxX, by: 4) {
            stripes.move(to: CGPoint(x: x, y: rect.maxY))
            stripes.addLine(to: CGPoint(x: x + rect.height, y: rect.minY))
        }
        clipped.stroke(stripes, with: .color(color), lineWidth: 1)
    }
}

// MARK: debrief (recently finished)

/// "Debrief": the last finished runs, or the failed set the Failed tile counts.
struct BridgeDebriefCard: View {
    let debrief: BridgeDebrief
    let now: Date
    let setFailedOnly: (Bool) -> Void
    let openReview: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Image(systemName: "doc.text.magnifyingglass").font(.system(size: 12)).foregroundStyle(appearance.secondary)
                Text("Debrief").font(.subheadline.weight(.semibold)).foregroundStyle(appearance.heading)
                Picker("", selection: Binding(get: { debrief.failedOnly }, set: { setFailedOnly($0) })) {
                    Text("Recent").tag(false)
                    Text(debrief.failedOnly ? "Failed, 24h (\(debrief.total ?? 0))" : "Failed, 24h").tag(true)
                }
                .pickerStyle(.segmented).labelsHidden().fixedSize().controlSize(.small)
                .accessibilityIdentifier("bridge.debrief.mode")
                Spacer(minLength: Space.sm)
                Button(action: openReview) {
                    HStack(spacing: 2) {
                        Text("Open Review")
                        Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold))
                    }
                    .font(.system(size: 11))
                }
                .buttonStyle(.plain).foregroundStyle(appearance.secondary)
                .accessibilityIdentifier("bridge.debrief.openReview")
            }
            if debrief.runs.isEmpty {
                Text(debrief.failedOnly ? "No run failed or stopped in the last 24 hours." : "No finished runs recorded yet.")
                    .font(HomeType.secondary).foregroundStyle(appearance.secondary)
            } else {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(debrief.runs.enumerated()), id: \.element.id) { i, run in
                        timelineRow(run, last: i == debrief.runs.count - 1)
                    }
                }
                if let total = debrief.total, total > debrief.runs.count {
                    Text("\(total - debrief.runs.count) more in Review").font(.system(size: 11)).foregroundStyle(appearance.secondary)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .padding(.top, Space.md)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("bridge.card.debrief")
    }

    private func timelineRow(_ run: BridgeFinishedRun, last: Bool) -> some View {
        let tone: DashTone = run.failed ? .failed : .neutral
        return HStack(alignment: .top, spacing: Space.sm) {
            VStack(spacing: 0) {
                Circle().fill(run.failed ? appearance.dash(.failed) : appearance.secondary.opacity(0.6))
                    .frame(width: 8, height: 8).padding(.top, 5)
                Rectangle().fill(appearance.secondary.opacity(last ? 0 : 0.25)).frame(width: 1)
                    .frame(maxHeight: .infinity)
            }
            .frame(width: 10)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    Text(run.project).font(.system(size: 11, weight: .medium)).foregroundStyle(appearance.secondary)
                        .lineLimit(1)
                    Text(BridgeDoc.clip(run.task, BridgeDoc.taskCap)).font(.system(size: 12))
                        .foregroundStyle(appearance.primary).lineLimit(1)
                    Spacer(minLength: Space.sm)
                    DashChip(text: BridgeDoc.clip(run.outcome, 40), tone: tone)
                    Text(dashAge(run.finishedAt, now: now) ?? "age unknown").font(.system(size: 11).monospacedDigit())
                        .foregroundStyle(appearance.secondary).frame(minWidth: 56, alignment: .trailing)
                }
                if !run.who.isEmpty {
                    Text(run.who).font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(1)
                }
                let actions = run.actions
                if !actions.isEmpty {
                    // Links the Bridge's openURL handler routes (Open: the run's
                    // Debrief; Diff: the branch review). Link is focusable, so
                    // Tab and Space reach it without the mouse.
                    HStack(spacing: Space.sm) {
                        ForEach(actions, id: \.verb) { action in
                            if let url = BridgeDoc.url(for: action) {
                                Link(action.label, destination: url)
                                    .font(.system(size: 11))
                                    .accessibilityLabel("\(action.label) \(BridgeDoc.clip(run.task, 40))")
                                    .accessibilityIdentifier("bridge.failed.\(action.verb.rawValue)")
                            }
                        }
                    }
                }
            }
            .padding(.bottom, last ? 0 : 8)
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

// MARK: fleet

struct BridgeFleetSection: View {
    let fleet: BridgeFleetSelection
    let now: Date
    @Binding var quietExpanded: Bool
    let showAll: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            DashSectionHeader(title: "Fleet", systemImage: "square.grid.2x2", count: fleet.total)
            if fleet.total == 0 {
                Text("No projects registered yet. Use Add project in the command bar.")
                    .font(HomeType.secondary).foregroundStyle(appearance.secondary)
            }
            grid(fleet.active)
            if fleet.hiddenActive > 0 {
                DashShowAllButton(title: "Show all \(fleet.total) projects",
                                  hint: "\(fleet.hiddenActive) more active projects", action: showAll)
            }
            if !fleet.quiet.isEmpty {
                Button {
                    quietExpanded.toggle()
                } label: {
                    let count = fleet.quiet.count
                    Label(count == 1 ? "1 quiet project" : "\(count) quiet projects",
                          systemImage: quietExpanded ? "chevron.down" : "chevron.right")
                        .font(HomeType.secondary).foregroundStyle(appearance.secondary)
                }
                .buttonStyle(.plain)
                .accessibilityValue(quietExpanded ? "Expanded" : "Collapsed")
                .accessibilityIdentifier("bridge.fleet.quiet")
                if quietExpanded { grid(fleet.quiet) }
            }
        }
    }

    private func grid(_ cards: [BridgeFleetCard]) -> some View {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 240), spacing: Space.sm)], spacing: Space.sm) {
            ForEach(cards) { card in
                BridgeFleetCardView(card: card, now: now)
            }
        }
    }
}

struct BridgeFleetCardView: View {
    let card: BridgeFleetCard
    let now: Date
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        let p = card.project
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                p.avatar
                Text(p.name).font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(appearance.primary).lineLimit(1)
                Spacer(minLength: 4)
                if card.waiting > 0 {
                    DashChip(text: "\(card.waiting) waiting", systemImage: "exclamationmark.bubble.fill", tone: .needsYou)
                }
            }
            if let work = card.liveWork {
                detail(work)
            }
            if let result = card.result {
                detail([result, dashAge(card.resultAt, now: now)].compactMap { $0 }.joined(separator: " "))
            } else if let failures = p.checksFailing, failures > 0 {
                detail(failures == 1 ? "Check failed" : "\(failures) checks failed")
            } else if let age = dashAge(p.lastActivity, now: now) {
                detail([age, p.lastSummary].compactMap { $0 }.joined(separator: " · "))
            }
            if let mission = p.mission, mission.isAtRisk, let state = mission.deadline {
                HStack(spacing: Space.xs) {
                    DashChip(text: state.label, systemImage: "flag", tone: state == .late ? .failed : .needsYou)
                    detail(mission.title)
                }
            }
            if let ahead = p.aheadOfUpstream, ahead > 0 {
                detail(ahead == 1 ? "1 commit ahead of upstream" : "\(ahead) commits ahead of upstream")
            }
            if p.uncommitted { detail("Uncommitted changes") }
            if let url = BridgeDoc.url(for: card.action) {
                Link(card.action.label, destination: url)
                    .font(.system(size: 11, weight: .semibold))
                    .accessibilityIdentifier("bridge.fleet.action")
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .overviewCardSurface(tone: card.waiting > 0 ? .needsYou : .neutral)
        .accessibilityIdentifier("bridge.fleet.card")
    }

    private func detail(_ text: String) -> some View {
        Text(BridgeDoc.clip(text, 120))
            .font(.system(size: 11)).foregroundStyle(appearance.secondary)
            .lineLimit(2)
    }
}

// MARK: command bar (Home's Start work, always visible)

/// Home's command bar, unchanged (HomeCommandBar: broadcast a goal, run a
/// command, queue a task, announce, message a project), plus Home's quick links
/// in one row. Broadcast and Announce entry points focus it through
/// model.pendingInletMode, which HomeCommandBar consumes.
struct BridgeCommandCard: View {
    let model: CommandemModel
    var previewRolePayload: RolesSettingsPayload? = nil
    let openPane: (WorkPane) -> Void
    let windowCommand: (String) -> Void
    /// Snapshot seam: render with the bar open.
    var previewExpanded = false
    @Environment(\.overviewAppearance) private var appearance
    /// Collapsed by default, as inside Home's "Start work": the bar is not
    /// mounted until opened, so landing on the Bridge at launch does not
    /// build it (soak 2026-11-20: a 1.0 s launch stall listed HomeCommandBar
    /// x8). A Broadcast or Announce entry (pendingInletMode) opens it.
    @SceneStorage("commandem.bridge.startWorkOpen") private var stored = false
    private var expanded: Bool { previewExpanded || stored }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Button { stored.toggle() } label: {
                    HStack(spacing: Space.sm) {
                        Image(systemName: expanded ? "chevron.down" : "chevron.right")
                            .font(.system(size: 10, weight: .semibold)).foregroundStyle(appearance.secondary).frame(width: 12)
                        Image(systemName: "paperplane").font(.system(size: 12)).foregroundStyle(appearance.secondary)
                        Text("Start work").font(.subheadline.weight(.semibold)).foregroundStyle(appearance.heading)
                        if !expanded {
                            Text("Broadcast a goal, run a command, queue a task, message a project")
                                .font(HomeType.secondary).foregroundStyle(appearance.secondary).lineLimit(1)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("bridge.startwork.toggle")
                Spacer(minLength: Space.sm)
                quickLinks
            }
            if expanded {
                HomeCommandBar(model: model, onSelect: { model.navigate(to: $0, reason: "opened from the Bridge") },
                               previewRolePayload: previewRolePayload, embedded: true)
            }
        }
        .onAppear { if model.pendingInletMode != nil { stored = true } }
        .onChange(of: model.pendingInletMode) { _, mode in if mode != nil { stored = true } }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityIdentifier("bridge.card.command")
    }

    private var quickLinks: some View {
        HStack(spacing: 4) {
            link("Add project", "plus") { windowCommand("add") }
            link("Command palette", "command") { windowCommand("palette") }
            link("Plan", "map") { openPane(.plan) }
            link("Log", "clock.arrow.circlepath") { openPane(.activity) }
            link("Usage", "chart.bar") { openPane(.usage) }
            link("Health", "stethoscope") { windowCommand("monitor:projects") }
            link("All signals", "dot.radiowaves.left.and.right") { openPane(.monitor) }
        }
        .controlSize(.small)
    }

    private func link(_ title: String, _ icon: String, _ action: @escaping () -> Void) -> some View {
        Button(action: action) { Label(title, systemImage: icon).labelStyle(.iconOnly) }
            .buttonStyle(.borderless)
            .foregroundStyle(appearance.secondary)
            .help(title)
            .accessibilityLabel(title)
            .accessibilityIdentifier("bridge.quicklink." + title.lowercased().replacingOccurrences(of: " ", with: "-"))
    }
}
