import SwiftUI

// BridgePane / ReviewPane: the live hosts of BridgeDoc and ReviewDoc
// (design-review 10 sections 2, 3 and 5). Each is an arm of
// `CommandemWindow.workPaneBody`, so the window body gains no modifier (the
// release type-check ceiling, SuperPane.swift). Data comes from the Go CLI
// through the existing models and decoders; nothing here is a fixture.
//
// Render rules held here: the scrolled region is ONE `Text` over the document
// (precedent SwarmListDocView); the header and notice are fixed views outside
// it; loaders run in `.task` and are cancelled with the pane; state is assigned
// only on change; no preference is read or written on a refresh path; no
// subprocess runs in a body. While the pointer is over the list a refresh is
// HELD and applied when it leaves, so a row never moves under a click (owner
// question 3 default), and the notice says so.

// MARK: loading

/// One load of everything the Bridge shows. Pure transport over existing verbs.
enum BridgeLive {
    struct Result: Equatable {
        var input: BridgeInput
        var runProjects: [String: String]
    }

    static func decodeRuns(_ output: String) -> [AgentRunJSON]? { ProgressWatch.decodeRuns(output) }

    static func decodeSquadrons(_ output: String) -> [SquadronJSON]? {
        guard let data = output.data(using: .utf8) else { return nil }
        return (try? JSONDecoder().decode(SquadronListJSON.self, from: data))?.squadrons
    }

    /// `prefs --json` settings value; the CLI sends a Bool or the string "true".
    static func stopWithoutAsking(prefsJSON output: String) -> Bool {
        guard let data = output.data(using: .utf8),
              let top = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let settings = top["settings"] as? [String: Any],
              let value = settings["squadron_stop_without_asking"] else { return false }
        if let b = value as? Bool { return b }
        return (value as? String)?.lowercased() == "true"
    }

    /// Counts for the To review line, over the last 48 hours of receipts.
    static func finished(from receipts: [ReceiptJSON]?, now: Date) -> BridgeFinished? {
        guard let receipts else { return nil }
        let recent = receipts.filter {
            guard let at = ISODateCache.parse($0.finished_at) else { return false }
            return now.timeIntervalSince(at) <= 48 * 3600
        }
        var lastDay: [String: Int] = [:]
        for r in recent where ReviewPlan.isFailure(r.reason) {
            guard let at = ISODateCache.parse(r.finished_at), now.timeIntervalSince(at) <= 24 * 3600 else { continue }
            lastDay[r.project, default: 0] += 1
        }
        return BridgeFinished(count: recent.count,
                              failed: recent.filter { ReviewPlan.isFailure($0.reason) }.count,
                              withBranch: recent.filter { !($0.branch ?? "").isEmpty }.count,
                              since: "2 days ago", project: nil,
                              failedLastDay: lastDay.values.reduce(0, +), failedLastDayByProject: lastDay)
    }

    /// Every failed or stopped run of the last 24 hours, newest first: the
    /// same set the Failed tile counts, so the tile and its list agree.
    static let failedListCap = 80
    static func failedLastDay(from receipts: [ReceiptJSON], now: Date) -> [ReceiptJSON] {
        let failed = receipts.filter {
            guard ReviewPlan.isFailure($0.reason), let at = ISODateCache.parse($0.finished_at) else { return false }
            return now.timeIntervalSince(at) <= 24 * 3600
        }
        return Array(failed.sorted { $0.finished_at > $1.finished_at }.prefix(failedListCap))
    }

    /// The newest finished runs for the Recently finished timeline. A render
    /// cap applied at load, so the Equatable input stays small.
    static let recentCap = 12
    static func recent(from receipts: [ReceiptJSON]?) -> [ReceiptJSON]? {
        guard let receipts else { return nil }
        return Array(receipts.sorted { $0.finished_at > $1.finished_at }.prefix(recentCap))
    }

    /// The Go failed count (`brief --morning --json`: one source, one window) is
    /// what the "Failed, last 24h" tile shows, so the tile and the brief cannot
    /// disagree. nil (verb missing or unreadable) leaves the receipts-derived count.
    static func applyFailedCount(from brief: MorningBrief?, to finished: BridgeFinished?) -> BridgeFinished? {
        guard let brief else { return finished }
        var out = finished ?? BridgeFinished()
        out.failedLastDay = brief.failedCount
        out.failedLastDayByProject = brief.failedByProject
        return out
    }

    /// The Go failed list as Bridge rows; nil when the brief was not read.
    static func failedRunRows(from brief: MorningBrief?) -> [BridgeFinishedRun]? {
        guard let brief else { return nil }
        return brief.failedRuns.map {
            BridgeFinishedRun(id: $0.runID, project: $0.project, task: $0.label,
                              outcome: $0.kind == "killed" ? "Stopped" : "Failed",
                              failed: true, finishedAt: $0.endedAt, who: "", runID: $0.runID, branch: $0.branch)
        }
    }

    /// What `load` puts in `input.finished`: the receipts-derived counts with the
    /// failed count overridden by the Go brief. The one seam the live path uses.
    static func liveFinished(receipts: [ReceiptJSON]?, brief: MorningBrief?, now: Date) -> BridgeFinished? {
        applyFailedCount(from: brief, to: finished(from: receipts, now: now))
    }

    /// The reads one Bridge load makes, as a seam so a test can stub a slow one.
    struct Reads {
        var capture: (_ args: [String], _ timeout: TimeInterval) async -> CommandemExec.Result
        var snapshot: () async -> CommandemMonitor.Snapshot?
        static func live(commandemPath: String?, snapshotOverride: CommandemMonitor.Snapshot?) -> Reads {
            Reads(capture: { args, timeout in
                      await CommandemExec.capture(commandemPath: commandemPath, args, timeout: timeout)
                  },
                  snapshot: { snapshotOverride == nil
                      ? await CommandemMonitor.fetchSnapshot(commandemPath: commandemPath) : snapshotOverride })
        }
    }

    static func load(commandemPath: String?, snapshotOverride: CommandemMonitor.Snapshot?, now: Date = Date()) async -> Result {
        await load(reads: .live(commandemPath: commandemPath, snapshotOverride: snapshotOverride), now: now, publish: { _ in })
    }

    /// One published state of a load: `sequence` rises with every applied read.
    struct Snapshot: Sendable { let sequence: Int; let result: Result }

    /// The input being built while reads arrive. A lock, not an actor, so the
    /// section tasks apply and snapshot synchronously.
    private final class Accumulator: @unchecked Sendable {
        private let lock = NSLock()
        private var result: Result
        private var sequence = 0
        init(seed: Result?) {
            var start = seed ?? Result(input: BridgeInput(), runProjects: [:])
            // Never "0 running" before the queue read has answered.
            if seed == nil { start.input.runsState = .notRead }
            result = start
        }
        /// Applies a change and returns the snapshot with a monotonic number, so
        /// a consumer can tell an older snapshot that arrives late.
        func apply(_ change: (inout Result) -> Void) -> Snapshot {
            lock.lock(); defer { lock.unlock() }
            change(&result)
            sequence += 1
            return Snapshot(sequence: sequence, result: result)
        }
    }

    /// One timed read: the verb and its duration go to the perf log (gated, off
    /// the caller's thread) so a slow section is named, not guessed.
    private static func timed(_ reads: Reads, _ args: [String], _ timeout: TimeInterval) async -> CommandemExec.Result {
        let started = Date()
        let result = await reads.capture(args, timeout)
        CommandemExec.perfWrite(String(format: "bridge.read %@ %.3fs ok=%@", args.prefix(3).joined(separator: " "),
                                       Date().timeIntervalSince(started), result.ok ? "1" : "0"))
        return result
    }

    /// Loads every section concurrently and PUBLISHES after each read lands, so
    /// the slowest read (the full squadron list) never holds the first paint.
    /// The first load reads `squadron ls --brief` first and the full details
    /// after; `seed` is the last result, so a later refresh never blanks a
    /// section that has not been re-read yet.
    static func load(reads: Reads, now: Date = Date(), firstLoad: Bool = true, seed: Result? = nil,
                     publish: @escaping @Sendable (Snapshot) async -> Void) async -> Result {
        let acc = Accumulator(seed: seed)
        await withTaskGroup(of: Void.self) { group in
            group.addTask {
                let q = await timed(reads, ["queue", "--json"], 30)
                let runs = q.ok ? decodeRuns(q.output) : nil
                await publish(acc.apply { r in
                    r.input.runs = runs ?? []
                    // A failed or undecodable queue read is never "0 running".
                    if runs == nil {
                        let why = q.ok ? "the queue output could not be read" : q.combined.trimmingCharacters(in: .whitespacesAndNewlines)
                        r.input.runsState = .failed(String((why.isEmpty ? "commandem queue failed" : why).prefix(160)))
                    } else {
                        r.input.runsState = .ok
                    }
                    r.runProjects = Dictionary((runs ?? []).map { ($0.run_id, $0.project) }, uniquingKeysWith: { a, _ in a })
                })
            }
            group.addTask {
                var haveBrief = false
                if firstLoad {
                    let b = await timed(reads, ["squadron", "ls", "--json", "--brief"], 10)
                    if b.ok, let list = decodeSquadrons(b.output) {
                        haveBrief = true
                        await publish(acc.apply { r in r.input.squadrons = list; r.input.squadronsFailure = nil })
                    }
                }
                let f = await timed(reads, ["squadron", "ls", "--json"], 30)
                let list = f.ok ? decodeSquadrons(f.output) : nil
                if list == nil && haveBrief { return }  // keep the brief rows; the next refresh retries
                let why = "squadron ls failed or its output was unreadable"
                await publish(acc.apply { r in
                    if let list {
                        r.input.squadrons = list
                        r.input.squadronsFailure = nil
                    } else if r.input.squadrons == nil {
                        r.input.squadronsFailure = why
                    } else {
                        // A refresh that failed keeps the seeded rows and only says so.
                        r.input.squadronsFailure = why
                    }
                })
            }
            group.addTask {
                let p = await timed(reads, ["prefs", "--json"], 15)
                await publish(acc.apply { $0.input.squadronStopWithoutAsking = p.ok && stopWithoutAsking(prefsJSON: p.output) })
            }
            // Receipts and the morning brief feed one value (the Failed tile),
            // so they publish together once both have answered.
            group.addTask {
                async let receipts = timed(reads, ["queue", "--receipts", "--json"], 30)
                async let briefRead = timed(reads, ["brief", "--morning", "--json"], 15)
                let r = await receipts
                let b = await briefRead
                var receiptList: [ReceiptJSON]?
                var payloadOut: ReceiptsPayload?
                if r.ok, let data = r.output.data(using: .utf8),
                   let payload = try? JSONDecoder().decode(ReceiptsPayload.self, from: data) {
                    receiptList = payload.receipts
                    payloadOut = payload
                }
                let decodedBrief = MorningBrief.decode(ok: b.ok, output: b.output)
                await publish(acc.apply { out in
                    if let payload = payloadOut {
                        out.input.recent = recent(from: payload.receipts)
                        out.input.fleetLatestReceipts = BridgeFleet.latestReceipts(payload.receipts)
                        out.input.failedRecent = failedLastDay(from: payload.receipts, now: now)
                    }
                    out.input.finished = liveFinished(receipts: receiptList, brief: decodedBrief, now: now)
                    out.input.failedRuns = failedRunRows(from: decodedBrief)
                })
            }
            group.addTask {
                let started = Date()
                guard let snap = await reads.snapshot() else { return }
                CommandemExec.perfWrite(String(format: "bridge.read snapshot %.3fs", Date().timeIntervalSince(started)))
                await publish(acc.apply { r in
                    r.input.signals = snap.signals
                    r.input.bridgeSchema = snap.bridgeSchema
                    r.input.sourceErrors = [:]
                    for (name, status) in snap.sources { if let e = status.error, !e.isEmpty { r.input.sourceErrors[name] = e } }
                })
            }
        }
        let final = acc.apply { _ in }
        await publish(final)
        return final.result
    }

    static func context(for input: BridgeInput, runProjects: [String: String]) -> BridgeActionContext {
        var c = BridgeActionContext()
        c.runProjects = runProjects
        for squadron in input.squadrons ?? [] { c.register(squadron) }
        c.stopWithoutAsking = input.squadronStopWithoutAsking
        return c
    }
}

/// Last built document, keyed by what it was built from, so an unrelated body
/// evaluation rebuilds nothing. A reference type so reading it never writes state.
final class BridgeDocCache {
    private var key: BridgeDocKey?
    private var document: BridgeDoc.Document?
    func document(key: BridgeDocKey, build: () -> BridgeDoc.Document) -> BridgeDoc.Document {
        if self.key == key, let document { return document }
        let built = build()
        self.key = key
        document = built
        return built
    }
}

/// What has arrived during one reload, so each late read recomposes the whole
/// input. Main-actor confined.
@MainActor final class BridgeSections {
    var base: BridgeLive.Result?
    var command: BridgeCommandSource?
    var profiles: [AgentProfileRow]?
    var lastSequence = 0
    /// Takes a snapshot unless a newer one already landed (main hops from the
    /// section tasks are not ordered).
    func accept(_ snapshot: BridgeLive.Snapshot) -> Bool {
        guard snapshot.sequence > lastSequence else { return false }
        lastSequence = snapshot.sequence
        base = snapshot.result
        return true
    }
}

/// Which reload may write the pane. Reloads start from unstructured tasks, so
/// an older reload's late partial must not overwrite a newer one.
final class BridgeReloadGate {
    private(set) var generation = 0
    func begin() -> Int { generation += 1; return generation }
    func isCurrent(_ g: Int) -> Bool { g == generation }
}

// MARK: Bridge

struct BridgePaneView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var paneHost: WorkPaneHost? = nil
    /// Snapshot seam: a prepared input renders without shelling or polling.
    var previewInput: BridgeInput? = nil
    var scope: BridgeScope = .all
    /// Soak seam (LiveSoak COMMANDEM_SOAK_BRIDGE=1): a fixed input for the
    /// real window's Bridge, so the soak measures render cost with no CLI.
    @MainActor static var harnessInput: BridgeInput?
    private var fixedInput: BridgeInput? { previewInput ?? Self.harnessInput }
    /// Snapshot seam: project identities for the cards.
    var previewAvatars: [String: ProjectAvatar]? = nil
    /// Snapshot seam: the fixture clock, so ages are stable.
    var previewNow: Date? = nil
    /// Snapshot seam: the command bar's role caption without its async load.
    var previewRolePayload: RolesSettingsPayload? = nil
    /// Snapshot seam: the Debrief card on its failed view.
    var previewDebriefFailed = false
    /// Snapshot seam: the Start work bar open.
    var previewStartWorkOpen = false
    var coordinationProject: String? = nil
    var coordinationCache: WorkbenchLaneCache? = nil
    /// Pop the pane into its own window (nil hides the action, e.g. in the popped-out copy).
    var popOut: (() -> Void)? = nil

    /// Snapshot seam: the Admiral tile. With a fixed input and no preview the
    /// tile is hidden, so existing fixtures render as before.
    var previewAdmiral: OverviewTile? = nil
    var previewAdmiralLines: [String] = []
    /// Frozen morning brief card for snapshots (nil in a fixed Bridge with none).
    var previewMorningBrief: MorningBriefCard? = nil

    @State private var loaded: BridgeLive.Result?
    @State private var held: BridgeLive.Result?
    @State private var reloadGate = BridgeReloadGate()
    @State private var hovering = false
    @State private var expandedSquadrons: Set<String> = []
    @SceneStorage("commandem.bridge.quietProjectsExpanded") private var quietProjectsExpanded = false
    /// "Show all" for a section: the one-document view of the full plan.
    @State private var documentSection: BridgeSectionID?
    @State private var debriefFailedOnly = false
    /// Command-view lists whose Show all document is open.
    @State private var expandedCommand: Set<BridgeCommandSection> = []
    @State private var cache = BridgeDashboardCache()
    @State private var docCache = BridgeDocCache()
    @State private var busy = false
    @State private var avatars: [String: ProjectAvatar] = [:]
    @State private var boardMissions: [String: BridgeMissionProgress] = [:]
    @State private var polls = 0
    /// The dashboard is derived after the first frame, so opening the Bridge
    /// (at launch it is the landing screen) paints its header first.
    @State private var firstFrameDone = false

    private static let pollSeconds: UInt64 = 10
    /// The roadmap board is one heavier subprocess; read it every sixth poll.
    private static let boardEvery = 6

    var body: some View {
        let _ = RenderWatch.tick("BridgeView", context: renderContext.inPane("bridge"))
        let result = fixedInput.map { BridgeLive.Result(input: $0, runProjects: [:]) } ?? loaded
        VStack(alignment: .leading, spacing: 0) {
            if fixedInput == nil, scope == .all, model.showsFirstRunSetup {
                FirstRunSetupWizard(commandemPath: model.commandemPath) {
                    model.queueWindowCommand("add", because: "first-run setup")
                }
                .padding([.horizontal, .top], Space.md)
            } else if let result, firstFrameDone || previewInput != nil {
                content(result)
            } else {
                Text("Loading the Bridge…").font(.callout).foregroundStyle(.secondary).padding(Space.md)
                Spacer(minLength: 0)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task(id: model.commandemPath) {
            await Task.yield()
            firstFrameDone = true
            await poll()
        }
    }

    @ViewBuilder private func content(_ result: BridgeLive.Result) -> some View {
        let input = withNeedsYou(result.input)
        let failedOnly = debriefFailedOnly || previewDebriefFailed
        // Ages and membership cutoffs share the dashboard clock.
        let now = previewNow ?? Date()
        let minute = Int(now.timeIntervalSince1970 / 60)
        let derived = cache.derived(.init(input: input, scope: scope.project ?? "",
                                          debriefFailedOnly: failedOnly, minute: minute,
                                          expandedCommand: expandedCommand)) {
            BridgeDashboard.derive(input: input, scope: scope, debriefFailedOnly: failedOnly, now: now,
                                   expandedCommand: expandedCommand)
        }
        BridgeHeader(runnerLine: derived.plan.runnerLine, showStopAll: derived.plan.showStopAll,
                     showAllowAgain: derived.plan.showAllowAgain, busy: busy,
                     stopAll: { stopAll() }, allowAgain: { allowAgain() },
                     runnerSettings: { paneHost?.handoff(.pane(.runner)) }, popOut: popOut)
        if hovering && held != nil {
            Text("Updates are held while the pointer is over the list.")
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal, Space.md).padding(.bottom, 4)
        }
        OverviewAppearanceBoundary(appearanceOverride: nil) {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.sm) {
                        BridgeCommandCard(model: model, previewRolePayload: previewRolePayload,
                                          openPane: { paneHost?.handoff(.pane($0)) },
                                          windowCommand: { model.queueWindowCommand($0, because: "bridge.action") },
                                          previewExpanded: previewStartWorkOpen)
                        if let section = documentSection {
                            documentView(derived.plan, section: section, now: now)
                        } else {
                            BridgeDashboardContent(
                                derived: derived, now: now, avatars: previewAvatars ?? avatars,
                                expandedSquadrons: expandedSquadrons, debriefFailedOnly: failedOnly,
                                selectTile: { id in selectTile(id, items: derived.items, proxy: proxy) },
                                showAll: { documentSection = $0 },
                                showAllProjects: { model.pendingWindowCommand = "monitor:projects" },
                                toggleSquadron: { id in
                                    if expandedSquadrons.contains(id) { expandedSquadrons.remove(id) } else { expandedSquadrons.insert(id) }
                                },
                                setDebriefFailedOnly: { debriefFailedOnly = $0 },
                                openReview: { paneHost?.handoff(.pane(.review)) },
                                admiral: BridgeAdmiralTile(
                                    fixed: fixedInput != nil, previewTile: previewAdmiral,
                                    previewLines: previewAdmiralLines, now: now,
                                    open: { model.pendingWindowCommand = AdmiralTab.windowCommand }),
                                morningBrief: fixedInput == nil ? MorningBriefCard(commandemPath: model.commandemPath) : previewMorningBrief,
                                launchSquadron: { model.pendingWindowCommand = "launchSquadron" },
                                openPlan: { paneHost?.handoff(.pane(.plan)) },
                                toggleCommandSection: { section in
                                    if expandedCommand.contains(section) { expandedCommand.remove(section) } else { expandedCommand.insert(section) }
                                },
                                coordination: CoordinationTile(
                                    project: scope.project ?? coordinationProject,
                                    commandemPath: model.commandemPath,
                                    workbenches: fixedInput == nil ? coordinationCache : nil),
                                quietProjectsExpanded: $quietProjectsExpanded)
                        }
                    }
                    .padding(Space.md)
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                }
                .task {
                    guard ClickWindowCapture.active, ClickWindowCapture.onlyCoordination,
                          let squadron = fixedInput?.squadrons?.first else { return }
                    guard let card = derived.items.first(where: {
                        if case .squadron(let candidate) = $0 { return candidate.id == squadron.id }
                        return false
                    }) else { return }
                    if ClickWindowCapture.expandSquadron {
                        expandedSquadrons.insert(squadron.id)
                    }
                    proxy.scrollTo(card.id, anchor: ClickWindowCapture.expandSquadron ? .top : .center)
                }
            }
        }
        .squadronFocus(expanded: $expandedSquadrons)
        .onHover { hovering = $0; if !$0, let held { loaded = held; self.held = nil } }
        .bridgeActions(model: model, paneHost: paneHost,
                       context: BridgeLive.context(for: input, runProjects: result.runProjects),
                       local: { handleLocal($0) }, onChanged: { Task { await reload() } })
    }

    /// The full list behind "Show all": the existing one-document Bridge, with
    /// the chosen section expanded to its hard cap.
    @ViewBuilder private func documentView(_ plan: BridgePlan, section: BridgeSectionID, now: Date) -> some View {
        let minute = Int(now.timeIntervalSince1970 / 60)
        let doc = docCache.document(key: BridgeDocKey(input: plan.sections.isEmpty ? BridgeInput() : (loaded?.input ?? fixedInput ?? BridgeInput()),
                                                      scope: scope.project ?? "", sections: [section],
                                                      squadrons: expandedSquadrons, minute: minute)) {
            BridgeDoc.build(plan: plan, now: now, width: 700, expanded: [section], expandedSquadrons: expandedSquadrons)
        }
        HStack {
            Button { documentSection = nil } label: { Label("Back to the dashboard", systemImage: "chevron.left") }
                .buttonStyle(.link)
            Spacer()
        }
        .padding(.top, Space.sm)
        Text(doc.text)
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func selectTile(_ id: String, items: [BridgeDashItem], proxy: ScrollViewProxy) {
        if id == "usage" { paneHost?.handoff(.pane(.usage)); return }
        if id == "failed" { debriefFailedOnly = true }
        guard let target = BridgeDashboard.target(forTile: id, in: items) else { return }
        withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { proxy.scrollTo(target, anchor: .top) }
    }

    /// The needs-you list is the app's one reduced value (NeedsYouStore); the
    /// Bridge reads it and never recounts. Its phase travels with it, so a
    /// failed read is never shown as nothing waiting.
    private func withNeedsYou(_ base: BridgeInput) -> BridgeInput {
        guard fixedInput == nil else { return base }
        var input = base
        input.needsYou = model.needsYou.items
        input.needsYouPhase = model.needsYou.phase
        return input
    }

    private func handleLocal(_ url: URL) -> Bool {
        if let id = BridgeDoc.squadronToggle(from: url) {
            if expandedSquadrons.contains(id) { expandedSquadrons.remove(id) } else { expandedSquadrons.insert(id) }
            return true
        }
        if let section = BridgeDoc.moreSection(from: url) {
            documentSection = section
            return true
        }
        return false
    }

    private func poll() async {
        guard fixedInput == nil, model.commandemPath != nil else { return }
        while !Task.isCancelled {
            await reload()
            try? await Task.sleep(nanoseconds: Self.pollSeconds * 1_000_000_000)
        }
    }

    private func reload() async {
        guard let commandemPath = model.commandemPath else { return }
        if polls % Self.boardEvery == 0 {
            let snap = await CommandemRoadmapBoard.loadSnapshotIfAvailable(commandemPath: commandemPath)
            if let snap {
                let next = BridgeFleet.currentMissions(snap.missions)
                if next != boardMissions { boardMissions = next }
            }
        }
        polls += 1
        // Off the main thread (the store's runner is not main-actor); a
        // missing verb shows "unavailable" on the tile, never an error.
        Task { await BridgeAdmiralTile.refresh(commandemPath: commandemPath) }
        Task { await MorningBriefStore.shared.refresh(commandemPath: commandemPath) }
        captureAvatars()
        // The fleet view reads concurrently with the rest, off the main actor,
        // on the same cadence. A failed read keeps the last good value, labeled
        // by the next successful read, never shown as an empty fleet.
        // Names for lanes and squadron members: one `profile ls --json` per
        // refresh, off the main actor, never per row. A failed read keeps the
        // last good names; the same rows feed the app-wide directory the chat
        // tabs read.
        let reads = BridgeLive.Reads.live(commandemPath: commandemPath, snapshotOverride: model.monitorSnapshot)
        let firstLoad = loaded == nil && held == nil
        let seed = loaded ?? held
        let sections = BridgeSections()
        let generation = reloadGate.begin()
        // Each section's read paints as it lands (a hover still holds the apply).
        let compose: @MainActor (BridgeLive.Snapshot?) -> Void = { partial in
            if let partial, !sections.accept(partial) { return }
            guard var fresh = sections.base, !Task.isCancelled, reloadGate.isCurrent(generation) else { return }
            let previousCommand = loaded?.input.command ?? held?.input.command
            if let c = sections.command {
                fresh.input.command = BridgeCommandSource.merged(fresh: c, previous: previousCommand)
            } else if let previousCommand {
                fresh.input.command = previousCommand
            }
            fresh.input.profiles = sections.profiles ?? loaded?.input.profiles ?? held?.input.profiles ?? []
            let activeChats = Dictionary(grouping: ChatRegistry.shared.allChats().filter {
                $0.chat.isRunning && $0.chat.busy
            }, by: \.project)
            fresh.input.fleet = model.projects.map { project in
                let agents = activeChats[project.name]?.map { $0.chat.thinkingProvider } ?? []
                return BridgeLive.fleetProject(project, mission: boardMissions[project.name], activeChatAgents: agents)
            }
            if hovering, loaded != nil {
                if held != fresh { held = fresh }
            } else if loaded != fresh {
                loaded = fresh
            }
        }
        async let command: Void = { let c = await BridgeCommandLoader.load(commandemPath: commandemPath)
            await MainActor.run { sections.command = c; compose(nil) } }()
        async let profileRows: Void = { let rows = await AgentProfileLoader.load(commandemPath: commandemPath)
            await MainActor.run {
                if let rows { sections.profiles = rows; AgentProfileDirectory.shared.update(rows) }
                compose(nil)
            } }()
        _ = await BridgeLive.load(reads: reads, firstLoad: firstLoad, seed: seed, publish: { partial in
            await MainActor.run { compose(partial) }
        })
        _ = await (command, profileRows)
    }

    /// Project identity from the sidebar's already-loaded projects, captured on
    /// the poll (never read per body evaluation).
    private func captureAvatars() {
        var next: [String: ProjectAvatar] = [:]
        for p in model.projects { next[p.name] = ProjectAvatar(p, size: 22) }
        if next != avatars { avatars = next }
    }

    private func stopAll() {
        busy = true
        Task {
            let r = await RunBrake.stopAll(model: model)
            model.flash(r.ok ? "Stopping all work" : "Stop all runs failed: \(String(r.combined.prefix(160)))")
            busy = false
            await reload()
        }
    }

    private func allowAgain() {
        busy = true
        Task {
            let r = await RunBrake.allowAgain(model: model)
            model.flash(r.ok ? "Work is allowed again" : "Allow runs again failed: \(String(r.combined.prefix(160)))")
            busy = false
            await reload()
        }
    }
}

extension BridgeLive {
    /// The Fleet card's facts from the project snapshot (no new read).
    static func fleetProject(_ p: CommandemProject, mission: BridgeMissionProgress?,
                             activeChatAgents: [String]) -> BridgeFleetProject {
        var f = BridgeFleetProject(name: p.name, emoji: p.iconEmoji, imagePath: p.iconImage,
                                   colorHex: p.iconColor, monogram: p.monogram)
        f.lastActivity = activityDate(p)?.ISO8601Format()
        f.lastSummary = p.lastActionSummary
        f.snapshotAgentRunning = p.agent?.phase != AgentPhase.waitingQuota.rawValue
            && AgentPhase.matches(p.agent?.phase, AgentPhase.inFlight)
        f.runningTask = p.agent?.task
        f.activeChatAgents = activeChatAgents
        f.waitingChat = p.hasWaitingChat
        f.aheadOfUpstream = p.git?.ahead
        f.uncommitted = p.git?.dirty == true
        if let results = p.checkResults, !results.isEmpty {
            f.checksFailing = results.filter { !$0.ok }.count
        } else if let ok = p.checkOK {
            f.checksFailing = ok ? 0 : 1
        }
        f.mission = mission
        return f
    }
}

/// Everything the document depends on, so an identical re-evaluation reuses it.
struct BridgeDocKey: Equatable {
    let input: BridgeInput
    let scope: String
    let sections: Set<BridgeSectionID>
    let squadrons: Set<String>
    let minute: Int
}

/// Fixed header: the runner line and the run brake. Equatable, so a body
/// evaluation that changes none of its values redraws nothing.
struct BridgeHeader: View, Equatable {
    let runnerLine: String?
    let showStopAll: Bool
    /// Only when the stop is known to be in force; the CLI does not report it yet, so today this is hidden.
    let showAllowAgain: Bool
    let busy: Bool
    var stopAll: () -> Void = {}
    var allowAgain: () -> Void = {}
    var runnerSettings: () -> Void = {}
    /// Not part of equality: a closure that only forwards to the controller.
    var popOut: (() -> Void)? = nil

    static func == (a: BridgeHeader, b: BridgeHeader) -> Bool {
        a.runnerLine == b.runnerLine && a.showStopAll == b.showStopAll && a.showAllowAgain == b.showAllowAgain && a.busy == b.busy
    }

    var body: some View {
        HStack(spacing: 10) {
            if let runnerLine { Text(runnerLine).font(.caption).foregroundStyle(.secondary) }
            Spacer()
            if showStopAll {
                Button(role: .destructive, action: stopAll) {
                    Label(RunBrake.stopAllTitle, systemImage: "stop.fill")
                }
                .help(RunBrake.stopAllHelp)
            }
            if showAllowAgain {
                Button(action: allowAgain) { Label(RunBrake.allowAgainTitle, systemImage: "arrow.uturn.left") }
                    .help(RunBrake.allowAgainHelp)
            }
            Button(action: runnerSettings) { Label("Runner settings", systemImage: "gearshape") }
            if let popOut { PopOutButton(kind: .allProjects, action: popOut) }
        }
        .controlSize(.small)
        .contextMenu { if let popOut { Button("Pop out", action: popOut) } }
        .disabled(busy)
        .padding(.horizontal, Space.md)
        .padding(.vertical, 6)
    }
}

// MARK: Review

enum ReviewLive {
    struct Result: Equatable {
        var input: ReviewInput
    }

    /// Decided counts from the receipts' own `branch_state`. Unknown stays unknown.
    static func decided(from receipts: [ReceiptJSON], now: Date) -> ReviewDecided {
        let week = receipts.filter {
            guard let at = ISODateCache.parse($0.finished_at) else { return false }
            return now.timeIntervalSince(at) <= 7 * 86400
        }
        let known = week.filter { $0.branch_state != nil && !($0.branch ?? "").isEmpty }
        guard !known.isEmpty else { return ReviewDecided(period: "7 days", count: nil, merged: nil, rejected: nil, estimatedCostUSD: nil) }
        let merged = known.filter { $0.branch_state == "merged" }.count
        let rejected = known.filter { $0.branch_state == "rejected" }.count
        return ReviewDecided(period: "7 days", count: merged + rejected, merged: merged, rejected: rejected, estimatedCostUSD: nil)
    }

    static func loadReceipts(commandemPath: String?, now: Date = Date()) async -> ReviewInput? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["queue", "--receipts", "--json"], timeout: 30)
        guard r.ok, let data = r.output.data(using: .utf8),
              let payload = try? JSONDecoder().decode(ReceiptsPayload.self, from: data) else { return nil }
        return ReviewInput(receipts: payload.receipts, pullRequests: nil, decided: decided(from: payload.receipts, now: now))
    }

    static func loadPullRequests(commandemPath: String?) async -> [CommandemReviews.PR]? {
        if case .loaded(let prs) = await CommandemReviews.listOutcome(commandemPath: commandemPath) { return prs }
        return nil
    }
}

struct ReviewPaneView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var paneHost: WorkPaneHost? = nil
    /// Snapshot seam: a prepared input renders without shelling.
    var previewInput: ReviewInput? = nil
    var scope: BridgeScope = .all
    /// Snapshot seams: card identities and the fixture clock.
    var previewAvatars: [String: ProjectAvatar]? = nil
    var previewNow: Date? = nil
    /// Snapshot seam: render with a tile filter already on (a preview has no taps).
    var previewFilter: ReviewFilter? = nil
    /// Snapshot seam: the diff a preview shows (a preview never shells).
    var previewDiff: ReviewDiffContent = .loading

    @State private var input: ReviewInput?
    @State private var failed = false
    @State private var filter: ReviewFilter?
    @State private var avatars: [String: ProjectAvatar] = [:]
    /// Derived on load and on a filter change, never in body (Fable spec).
    @State private var derived: ReviewDerived?
    @State private var derivedFor: ReviewDashboardKey?

    private static let pollSeconds: UInt64 = 20

    private var activeFilter: ReviewFilter? { filter ?? previewFilter }

    var body: some View {
        let _ = RenderWatch.tick("ReviewView", context: renderContext.inPane("review"))
        let shown = previewInput ?? input
        VStack(alignment: .leading, spacing: 0) {
            if let shown {
                let view = derivedView(shown)
                ReviewDiffPaneHost(derived: view, now: now, commandemPath: model.commandemPath,
                                   previewContent: previewInput == nil ? nil : previewDiff,
                                   filter: activeFilter, onEmptyAction: emptyAction)
                .bridgeActions(model: model, paneHost: paneHost, context: context(shown),
                               onChanged: { Task { await reloadReceipts() } })
            } else if failed {
                Text("Review could not be read. The receipts command failed; it retries every 20 seconds.")
                    .font(.callout).foregroundStyle(.secondary).padding(Space.md)
                Spacer(minLength: 0)
            } else {
                Text("Loading Review…").font(.callout).foregroundStyle(.secondary).padding(Space.md)
                Spacer(minLength: 0)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task { await load() }
    }

    private var now: Date {
        previewNow ?? Date(timeIntervalSince1970: TimeInterval(Int(Date().timeIntervalSince1970 / 60) * 60))
    }

    /// The stored derivation when it matches; a preview (snapshot) derives
    /// once inline because no load runs there.
    private func derivedView(_ shown: ReviewInput) -> ReviewDerived {
        let key = ReviewDashboardKey(input: shown, scope: scope.project ?? "", filter: activeFilter,
                                     minute: Int(now.timeIntervalSince1970 / 60))
        if let derived, derivedFor == key { return derived }
        return ReviewDashboard.derive(input: shown, scope: scope, now: now, filter: activeFilter)
    }

    private func rederive() {
        guard let shown = previewInput ?? input else { return }
        let key = ReviewDashboardKey(input: shown, scope: scope.project ?? "", filter: activeFilter,
                                     minute: Int(now.timeIntervalSince1970 / 60))
        guard key != derivedFor else { return }
        derived = ReviewDashboard.derive(input: shown, scope: scope, now: now, filter: activeFilter)
        derivedFor = key
    }

    private func emptyAction(_ kind: ReviewEmptyState.Kind) {
        switch kind {
        case .nothingToReview: paneHost?.handoff(.pane(.receipts))
        case .filterHidesAll: filter = nil; rederive()
        }
    }

    private func selectTile(_ id: String) {
        if id == "decided" { paneHost?.handoff(.pane(.receipts)); return }
        filter = ReviewDashboard.toggled(filter, tile: id)
        rederive()
    }

    private func context(_ input: ReviewInput) -> BridgeActionContext {
        var c = BridgeActionContext()
        c.pullRequestIDs = Set((input.pullRequests ?? []).map(\.id))
        return c
    }

    private func load() async {
        guard previewInput == nil else { return }
        var next: [String: ProjectAvatar] = [:]
        for p in model.projects { next[p.name] = ProjectAvatar(p, size: 22) }
        if next != avatars { avatars = next }
        // Receipts first (fast); the pull-request fan-out can take a minute and
        // fills its section in when it lands. A failed read is said, not hidden.
        await reloadReceipts()
        let outcome = await CommandemReviews.listOutcome(commandemPath: model.commandemPath)
        if !Task.isCancelled, var current = input {
            switch outcome {
            case .loaded(let prs): current.pullRequests = prs; current.pullRequestError = nil
            case .failed(let why): current.pullRequests = nil; current.pullRequestError = why.isEmpty ? "the reviews command failed" : why
            }
            if current != input { input = current; rederive() }
        }
        while !Task.isCancelled {
            try? await Task.sleep(nanoseconds: Self.pollSeconds * 1_000_000_000)
            if Task.isCancelled { break }
            await reloadReceipts()
        }
    }

    private func reloadReceipts() async {
        guard var fresh = await ReviewLive.loadReceipts(commandemPath: model.commandemPath) else {
            if input == nil { failed = true }
            return
        }
        if Task.isCancelled { return }
        fresh.pullRequests = input?.pullRequests
        fresh.pullRequestError = input?.pullRequestError
        failed = false
        if input != fresh { input = fresh }
        rederive()
    }
}

struct ReviewDashboardKey: Equatable {
    let input: ReviewInput
    let scope: String
    let filter: ReviewFilter?
    let minute: Int
}
