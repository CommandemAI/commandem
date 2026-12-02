import SwiftUI

// Project Bridge tiles, needs-you cards and the News badge. Mission m-8ec4342f,
// spec "Per view" rows for Project Bridge Overview, Control and Checks.
//
// Everything here is a pure function of values the loaders already hold, so a
// view body never reads a file or runs a process. Unknown is never drawn as
// zero: a source that could not be read gives the value "Unknown" and the
// reason in the tile's help; a source not read yet gives "...".

// MARK: - Overview row 1 (work)

enum OverviewWorkTiles {
    static let failedWindow: TimeInterval = 24 * 3600

    private static func unknown(_ id: String, _ label: String, _ image: String, _ why: String,
                                pending: Bool = false) -> OverviewTile {
        OverviewTile(id: id, label: label, value: pending ? "..." : "Unknown", detail: why,
                     systemImage: image, unknown: true)
    }

    /// The Waiting on you tile for one needs list. Shared by the saved-data
    /// build and the live overlay so the tile and the list cannot disagree.
    static func waiting(needs: OverviewSource<[OverviewNeed]>) -> OverviewTile {
        switch needs {
        case .unavailable(let why):
            return unknown("waiting", "Waiting on you", "hand.raised.fill", why)
        case .ok(let rows):
            return OverviewTile(id: "waiting", label: "Waiting on you", value: "\(rows.count)",
                                detail: rows.isEmpty ? "Nothing needs you" : "Needs your decision",
                                systemImage: "hand.raised.fill", tone: rows.isEmpty ? .neutral : .needsYou,
                                destination: rows.isEmpty ? nil : .approvals,
                                destinationLabel: rows.isEmpty ? nil : "Inbox")
        }
    }

    /// Waiting on you, Running, Queued, Failed in 24h.
    static func make(tracker: [ProjectDashboardSnapshot.TrackerRow]?, trackerWhy: String,
                     needs: OverviewSource<[OverviewNeed]>,
                     receipts: OverviewSource<[OverviewReceipt]>, project: String, now: Date) -> [OverviewTile] {
        var out: [OverviewTile] = []

        out.append(waiting(needs: needs))

        if let tracker {
            let inFlight: Set<String> = ["executing", "planning", "working", "running"]
            let runs = tracker.filter { $0.kind == "run" && inFlight.contains($0.state) && $0.liveVerified }.count
            let chats = tracker.filter { $0.kind == "lane" && $0.appOwnedState == true && $0.state == "busy" }.count
            let queued = tracker.filter { $0.kind == "run" && $0.state == "queued" }.count
            out.append(OverviewTile(id: "running", label: "Running", value: "\(runs + chats)",
                                    detail: runs + chats == 0 ? "Nothing is running"
                                        : [runs > 0 ? "\(runs) \(runs == 1 ? "run" : "runs")" : nil,
                                           chats > 0 ? "\(chats) \(chats == 1 ? "chat" : "chats")" : nil]
                                            .compactMap { $0 }.joined(separator: ", "),
                                    systemImage: "bolt.circle.fill",
                                    destination: .agents, destinationLabel: "Bridge"))
            out.append(OverviewTile(id: "queued", label: "Queued", value: "\(queued)",
                                    detail: queued == 0 ? "Queue is empty" : "Waiting for a slot",
                                    systemImage: "tray", destination: .agents, destinationLabel: "Bridge"))
        } else {
            out.append(unknown("running", "Running", "bolt.circle.fill", trackerWhy))
            out.append(unknown("queued", "Queued", "tray", trackerWhy))
        }

        switch receipts {
        case .unavailable(let why):
            out.append(unknown("failed24", "Failed in 24h", "xmark.octagon.fill", why))
        case .ok(let list):
            let n = list.filter { r in
                guard r.outcome == .failed, let at = OverviewDates.parse(r.finishedAt) else { return false }
                let age = now.timeIntervalSince(at)
                return age >= 0 && age <= failedWindow
            }.count
            out.append(OverviewTile(id: "failed24", label: "Failed in 24h", value: "\(n)",
                                    detail: n == 0 ? "No failed runs" : "Needs a retry or a look",
                                    systemImage: "xmark.octagon.fill", tone: n > 0 ? .failed : .neutral,
                                    destination: .receipts(filter: project), destinationLabel: "Reports"))
        }
        return out
    }
}

// MARK: - Needs-you cards

extension OverviewNeed {
    /// Actions a card offers. Every one goes through `BridgeActionMap` (the same
    /// effects the fleet Bridge uses); nothing here runs a command itself.
    var cardActions: [BridgeAction] {
        guard !isPrivacyRecovery, DebriefDoc.isValidRunID(ref) else { return [] }
        switch kind {
        case "plan":
            return [BridgeAction(verb: .approve, targetID: ref, label: "Approve", confirm: true),
                    BridgeAction(verb: .stop, targetID: ref, label: "Stop", confirm: true)]
        case "blocked":
            return [BridgeAction(verb: .stop, targetID: ref, label: "Stop", confirm: true)]
        case "failedRun", "killed":
            return [BridgeAction(verb: .retry, targetID: ref, label: "Retry")]
        default:
            return []
        }
    }
}

enum OverviewCardCap {
    static let cards = 6
    static func visible<T>(_ items: [T], expanded: Bool) -> [T] { expanded ? items : Array(items.prefix(cards)) }
    static func hidden(_ count: Int) -> Int { max(0, count - cards) }
}

// MARK: - Runs chart header (tokens)

struct OverviewTokensHeader: Equatable {
    let value: String
    let subtitle: String?

    /// The tokens figure moves into the runs chart header. "mostly cache reads"
    /// only when the measured cache-read share is above half; otherwise the
    /// measured share, or nothing.
    static func make(_ s: OverviewSource<OverviewTokens>) -> OverviewTokensHeader {
        switch s {
        case .unavailable: return OverviewTokensHeader(value: "Unknown", subtitle: nil)
        case .ok(let t):
            let tile = OverviewTiles.tokens30d(s)
            guard t.total > 0 else { return OverviewTokensHeader(value: tile.value, subtitle: nil) }
            var sub: String?
            if let share = t.cacheReadShare, let n = Int(share.filter(\.isNumber)) {
                sub = n > 50 ? "mostly cache reads" : "\(share) cache reads"
            }
            return OverviewTokensHeader(value: tile.value, subtitle: sub)
        }
    }
}

// MARK: - News badge

enum NewsBadge {
    /// The badge text for an unread count; nil draws no badge at all.
    static func text(_ count: Int) -> String? { count > 0 ? (count > 99 ? "99+" : "\(count)") : nil }
    static func accessibilityLabel(title: String, count: Int) -> String {
        count > 0 ? "\(title), \(count) unread" : title
    }
}

/// The existing sidebar-style count capsule (`HomeCountBadge`), with the cap.
struct NewsCountBadge: View, Equatable {
    let count: Int
    var body: some View {
        if let t = NewsBadge.text(count) {
            Text(t)
                .font(.system(size: 11, weight: .semibold).monospacedDigit())
                .foregroundStyle(Color.accentColor)
                .padding(.horizontal, 6).padding(.vertical, 1)
                .background(Color.accentColor.opacity(0.16), in: Capsule())
                .accessibilityHidden(true)
        }
    }
}

// MARK: - Control and Checks tiles

enum ControlTiles {
    private static func pending(_ id: String, _ label: String, _ image: String) -> OverviewTile {
        OverviewTile(id: id, label: label, value: "...", detail: "Reading", systemImage: image, unknown: true)
    }

    /// Process, Last check, Last deploy.
    static func control(_ s: ControlPaneState?, runningPID: Int?, now: Date = Date()) -> [OverviewTile] {
        guard let s else {
            return [pending("process", "Process", "play.circle"), pending("lastcheck", "Last check", "checklist"),
                    pending("lastdeploy", "Last deploy", "shippingbox")]
        }
        let process: OverviewTile
        if s.failed.contains(.manifest) && runningPID == nil {
            // Same truth as the row below the tiles: unknown, not "no run command".
            process = OverviewTile(id: "process", label: "Process", value: "Unknown",
                                   detail: "The manifest could not be read", systemImage: "play.circle", unknown: true)
        } else {
        switch ControlLogic.processLine(runCommand: s.manifest.runCommand, runningPID: runningPID) {
        case .running:
            process = OverviewTile(id: "process", label: "Process", value: "Running", detail: runningPID.map { "pid \($0)" },
                                   systemImage: "play.circle.fill", tone: .good)
        case .stopped:
            process = OverviewTile(id: "process", label: "Process", value: "Stopped", detail: "Run command is set",
                                   systemImage: "stop.circle")
        case .noRunCommand:
            process = OverviewTile(id: "process", label: "Process", value: "None", detail: "No run command", systemImage: "play.circle", unknown: true)
        }
        }
        let check: OverviewTile
        if s.failed.contains(.check) && s.check == nil {
            check = OverviewTile(id: "lastcheck", label: "Last check", value: "Unknown",
                                 detail: "The last check could not be read", systemImage: "checklist", unknown: true)
        } else if let c = s.check {
            let age = ControlLogic.age(c.startedAt, now: now)
            let src = c.source.map { ControlCheck.sourceLabel($0) }
            let detail = [age.isEmpty ? nil : age, src].compactMap { $0 }.joined(separator: " \u{00B7} ")
            check = OverviewTile(id: "lastcheck", label: "Last check", value: c.stale ? "Stale" : (c.ok ? "Passing" : "Failing"),
                                 detail: detail.isEmpty ? nil : detail,
                                 systemImage: c.ok ? "checklist" : (c.stale ? "clock.badge.exclamationmark" : "xmark.octagon.fill"),
                                 tone: c.stale ? .needsYou : (c.ok ? .good : .failed))
        } else {
            check = OverviewTile(id: "lastcheck", label: "Last check", value: "None", detail: "No check run yet",
                                 systemImage: "checklist", unknown: true)
        }
        let deploy: OverviewTile
        if s.failed.contains(.deploy) && s.deploy == nil {
            deploy = OverviewTile(id: "lastdeploy", label: "Last deploy", value: "Unknown",
                                  detail: "Deploy history could not be read", systemImage: "shippingbox", unknown: true)
        } else if let d = s.deploy {
            let age = ControlLogic.age(d.at, now: now)
            deploy = OverviewTile(id: "lastdeploy", label: "Last deploy", value: d.ok ? "Shipped" : "Failed",
                                  detail: [d.version.isEmpty ? nil : d.version, age.isEmpty ? nil : age]
                                      .compactMap { $0 }.joined(separator: " \u{00B7} "),
                                  systemImage: "shippingbox", tone: d.ok ? .good : .failed)
        } else {
            deploy = OverviewTile(id: "lastdeploy", label: "Last deploy", value: "None", detail: "No deploys recorded",
                                  systemImage: "shippingbox", unknown: true)
        }
        return [process, check, deploy]
    }

    /// Passing, Failing, Unknown, Last run. `check --last --json` reports each
    /// check as ok or not ok, so Unknown is 0 after a read and "Unknown" itself
    /// when the read failed or no run exists.
    static func checks(_ s: ControlPaneState?, now: Date = Date()) -> [OverviewTile] {
        func all(_ value: String, _ detail: String, unknown: Bool = true) -> [OverviewTile] {
            [OverviewTile(id: "passing", label: "Passing", value: value, detail: detail, systemImage: "checkmark.circle", unknown: unknown),
             OverviewTile(id: "failing", label: "Failing", value: value, detail: detail, systemImage: "xmark.octagon", unknown: unknown),
             OverviewTile(id: "unknown", label: "Unknown", value: value, detail: detail, systemImage: "questionmark.circle", unknown: unknown),
             OverviewTile(id: "lastrun", label: "Last run", value: value, detail: detail, systemImage: "clock", unknown: unknown)]
        }
        guard let s else { return all("...", "Reading") }
        guard let c = s.check else {
            return s.failed.contains(.check) ? all("Unknown", "The last check could not be read")
                                             : all("None", "No check run yet")
        }
        let failing = c.failing.count
        let passing = c.passing
        let age = ControlLogic.age(c.startedAt, now: now)
        let src = c.source.map { ControlCheck.sourceLabel($0) }
        if c.stale {
            // Older than 7 days: never counted as passing or failing.
            return [
                OverviewTile(id: "passing", label: "Passing", value: "Stale", detail: "Not counted as passing",
                             systemImage: "checkmark.circle", tone: .needsYou),
                OverviewTile(id: "failing", label: "Failing", value: "Stale", detail: "Too old to count",
                             systemImage: "xmark.octagon", unknown: true),
                OverviewTile(id: "unknown", label: "Unknown", value: "0", detail: nil, systemImage: "questionmark.circle"),
                OverviewTile(id: "lastrun", label: "Last run", value: age.isEmpty ? "Unknown" : age,
                             detail: (src.map { $0 + ", " } ?? "") + "older than 7 days",
                             systemImage: "clock", tone: .needsYou),
            ]
        }
        if let src, passing == nil {
            // A gate that records pass or fail but no per-check counts.
            return [
                OverviewTile(id: "passing", label: "Passing", value: c.ok ? "Passed" : "0", detail: c.ok ? src : nil,
                             systemImage: "checkmark.circle", tone: c.ok ? .good : .neutral),
                OverviewTile(id: "failing", label: "Failing", value: c.ok ? "0" : "Failed", detail: c.ok ? nil : src,
                             systemImage: "xmark.octagon", tone: c.ok ? .neutral : .failed),
                OverviewTile(id: "unknown", label: "Unknown", value: "0", detail: nil, systemImage: "questionmark.circle"),
                OverviewTile(id: "lastrun", label: "Last run", value: age.isEmpty ? "Unknown" : age, detail: src,
                             systemImage: "clock", unknown: age.isEmpty),
            ]
        }
        return [
            OverviewTile(id: "passing", label: "Passing", value: passing.map(String.init) ?? "Unknown",
                         detail: passing == nil ? "Count not reported" : nil, systemImage: "checkmark.circle",
                         tone: (passing ?? 0) > 0 && failing == 0 ? .good : .neutral, unknown: passing == nil),
            OverviewTile(id: "failing", label: "Failing", value: "\(failing)",
                         detail: failing == 0 ? nil : c.failing.prefix(2).joined(separator: ", ") + (failing > 2 ? " +\(failing - 2)" : ""),
                         systemImage: "xmark.octagon", tone: failing > 0 ? .failed : .neutral),
            OverviewTile(id: "unknown", label: "Unknown", value: "0", detail: nil, systemImage: "questionmark.circle"),
            OverviewTile(id: "lastrun", label: "Last run", value: age.isEmpty ? "Unknown" : age, detail: src,
                         systemImage: "clock", unknown: age.isEmpty),
        ]
    }
}

/// A grid of tile cards for the Control and Checks panes. Same surface as the
/// Overview tiles (OverviewTileCard); no destination, so no button wrapper.
struct ProjectTileGrid: View {
    @Environment(\.renderContext) private var renderContext
    let tiles: [OverviewTile]
    var body: some View {
        let _ = RenderWatch.tick("ProjectTileGrid", context: renderContext)
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 150), spacing: Space.sm)], spacing: Space.sm) {
            ForEach(tiles) { t in
                OverviewTileCard(tile: t)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel("\(t.label): \(t.value). \(t.detail ?? "")")
            }
        }
    }
}

// MARK: - Checks to chat

enum ChecksChatHandoff {
    static func draft(project: String, failing: [String]) -> String {
        let names = failing.isEmpty ? "the failing checks" : failing.prefix(5).joined(separator: ", ")
        return "The last check run for \(project) failed: \(names). Find the cause, show me the evidence, and propose a fix."
    }

    /// Places the draft in the composer and shows chat. It never sends: the
    /// only effects it takes are the two closures, and neither submits.
    static func place(project: String, failing: [String], setDraft: (String) -> Void, showChat: () -> Void) {
        setDraft(draft(project: project, failing: failing))
        showChat()
    }
}

/// The header of the Checks pane: tiles from the shared ControlPaneCache, and
/// "Open in chat" when a check is failing.
struct ChecksTilesHeader: View {
    let project: String
    let model: CommandemModel
    @State private var state: ControlPaneState? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            ProjectTileGrid(tiles: ControlTiles.checks(state))
            if let c = state?.check, !c.ok, !c.stale {
                HStack(spacing: Space.sm) {
                    Button("Open in chat") {
                        ChecksChatHandoff.place(project: project, failing: c.failing, setDraft: { text in
                            ChatRegistry.shared.chat(for: project).pendingDraft = text
                        }, showChat: { ChatRegistry.shared.viewState(for: project).tab = .chat })
                    }
                    .controlSize(.small)
                    .help("Places a draft in this project's chat composer. Nothing is sent.")
                    .accessibilityIdentifier("checks.openInChat")
                    Text("Places a draft; nothing is sent.").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
            }
        }
        .padding(Space.sm)
        .task(id: project) {
            state = ControlPaneCache.shared.get(project)
            let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["check", project, "--last", "--json"])
            guard !Task.isCancelled else { return }
            let read = ControlLogic.readCheck(ok: r.ok, output: r.combined)
            let next = ControlLogic.applying(check: read, to: state ?? ControlPaneCache.shared.get(project))
            if next != state { state = next }
            // Share the one cache entry so Control and Checks cannot disagree.
            if ControlPaneCache.shared.get(project) != nil, ControlLogic.shouldCache(next) {
                ControlPaneCache.shared.put(project, next)
            }
        }
    }
}

extension ControlLogic {
    /// A state with only its check row replaced. A failed read keeps the
    /// previous check and marks the field failed; it never reads as "none".
    static func applying(check read: ControlRead<ControlCheck>, to previous: ControlPaneState?) -> ControlPaneState {
        var out = previous ?? ControlPaneState(hasManifest: true)
        out.failed.remove(.check)
        switch read {
        case .value(let v): out.check = v
        case .absent: out.check = nil
        case .failed: out.failed.insert(.check)
        }
        return out
    }
}
