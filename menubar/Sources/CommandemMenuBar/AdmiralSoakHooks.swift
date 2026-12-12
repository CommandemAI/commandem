import AppKit
import SwiftUI

// Harness hooks for the Admiral panel coupling study (Mission m-e1c2f028,
// docs/studies/admiral-coupling/PREREGISTRATION.md). They let LiveSoak hold one
// main screen fixed and vary only the Admiral panel beside it:
//
//   COMMANDEM_SOAK_ADMIRAL=closed|open|stream|stream-fast
//   COMMANDEM_SOAK_SCREEN=bridge|plan|chat
//   COMMANDEM_SOAK_PLANT_STALL_MS=N   (debug builds only)
//
// Every hook is gated on COMMANDEM_SOAK. Without it `Config.parse` returns an
// inactive config and nothing here runs. No provider is called: the stream is a
// synthetic answer pushed through the chat's own ingest.

enum AdmiralSoak {
    enum Arm: String, CaseIterable {
        case closed, open, stream
        case streamFast = "stream-fast"
        var panelOpen: Bool { self != .closed }
        var streams: Bool { self == .stream || self == .streamFast }
        var fastPollers: Bool { self == .streamFast }
    }

    enum Screen: String, CaseIterable {
        case bridge, plan, chat
        /// The hosting pane tag RenderWatch records for this screen.
        var pane: String { self == .chat ? "detail:chat" : rawValue }
    }

    struct Config: Equatable {
        var arm: Arm?
        var screen: Screen?
        var plantStallMS: Int?
        var errors: [String] = []
        var active: Bool { arm != nil || screen != nil || plantStallMS != nil }

        static var current: Config { parse(ProcessInfo.processInfo.environment) }

        static func parse(_ env: [String: String]) -> Config {
            var cfg = Config()
            guard let soak = env["COMMANDEM_SOAK"], !soak.isEmpty else { return cfg }
            if let raw = env["COMMANDEM_SOAK_ADMIRAL"] {
                if let a = Arm(rawValue: raw) { cfg.arm = a }
                else { cfg.errors.append("COMMANDEM_SOAK_ADMIRAL=\(raw) (want closed|open|stream|stream-fast)") }
            }
            if let raw = env["COMMANDEM_SOAK_SCREEN"] {
                if let s = Screen(rawValue: raw) { cfg.screen = s }
                else { cfg.errors.append("COMMANDEM_SOAK_SCREEN=\(raw) (want bridge|plan|chat)") }
            }
            if let raw = env["COMMANDEM_SOAK_PLANT_STALL_MS"] {
                if let n = Int(raw), n > 0 { cfg.plantStallMS = n }
                else { cfg.errors.append("COMMANDEM_SOAK_PLANT_STALL_MS=\(raw) (want a positive integer)") }
            }
            return cfg
        }
    }

    /// Synthetic long Admiral answer: deltas only, no tool rows or turn
    /// boundaries, at `tokenRate` per second in 20 Hz batches, until `deadline`.
    @MainActor
    static func driveLongAnswer(_ chat: CommandemChat, deadline: Date) -> Task<Void, Never> {
        Task { @MainActor in
            let perTick = max(1, Int((max(LiveSoak.tokenRate, 1) / 20).rounded()))
            let words = ["The", "fleet", "is", "steady;", "reading", "the", "ledger", "and",
                         "summarizing", "what", "needs", "you", "next,", "one", "item", "at", "a", "time."]
            var n = 0
            while Date() < deadline, !Task.isCancelled {
                for _ in 0..<perTick {
                    LiveSoak.emit(chat, ["event": "delta", "text": words[n % words.count] + " "])
                    n += 1
                }
                try? await Task.sleep(nanoseconds: 50_000_000)
            }
        }
    }

    /// Force the three Admiral pollers (status, wakes, steps) to 1 s.
    @MainActor
    static func forcePollers(model: CommandemModel) {
        let status = AdmiralStatusStore.shared
        status.stopPolling()
        status.startPolling(commandemPath: { model.commandemPath }, interval: .seconds(1))
        let wakes = AdmiralWakeDeliverer.shared
        wakes.stop(); wakes.pollInterval = .seconds(1); wakes.start()
        let steps = AdmiralStepsStore.shared
        steps.stop(); steps.pollInterval = .seconds(1); steps.start()
    }

    @MainActor
    static func pollerReadback() -> String {
        func s(_ d: Duration) -> String { "\(d.components.seconds)s" }
        return "status=\(s(AdmiralStatusStore.shared.pollInterval)) wakes=\(s(AdmiralWakeDeliverer.shared.pollInterval)) steps=\(s(AdmiralStepsStore.shared.pollInterval))"
    }

    /// What the app actually reached, read from the live panel model and RenderWatch.
    struct Readback: Equatable {
        var panelOpen: Bool?
        var size: String?
        var side: String?
        var shownWorkPane: String
        var detailSeen: Bool
    }

    @MainActor
    static func readback() -> Readback {
        let p = AdmiralPanelState.soakProbe
        return Readback(panelOpen: p?.isOpen, size: p?.size.rawValue, side: p?.side.rawValue,
                        shownWorkPane: RenderWatch.shownWorkPane,
                        detailSeen: PlantedStall.hasPane { $0.hasPrefix("detail:") })
    }

    static func matches(_ r: Readback, arm: Arm?, screen: Screen) -> Bool {
        if let arm, r.panelOpen != arm.panelOpen { return false }
        switch screen {
        case .bridge, .plan: return r.shownWorkPane == screen.rawValue
        case .chat: return r.shownWorkPane.isEmpty && r.detailSeen
        }
    }
}

/// Zero-size probe attached inside a screen's render-context scope. It records
/// that pane's context so the planted stall is entered "from" the screen under test.
struct PlantedStallProbe: View {
    @Environment(\.renderContext) private var renderContext
    var body: some View {
        let _ = PlantedStall.registerIfSoak(renderContext)
        Color.clear.frame(width: 0, height: 0).accessibilityHidden(true)
    }
}

#if DEBUG
/// The study's planted control: a synchronous main-thread block of `ms` every
/// `everyTicks` sampler ticks (1 s each; 30 in the study), tagged to the pane of
/// the screen under test. The block is queued on main BEFORE the heartbeat, so
/// the beat is enqueued behind it and its enqueue-to-service gap is the stall.
/// Debug builds only; a release build has no such code path.
enum PlantedStall {
    private static let lock = NSLock()
    private static var contexts: [String: RenderWatch.Context] = [:]
    private static var armed: (ms: Int, every: Int, pane: String)?
    private static var ticks = 0
    private(set) static var firedCount = 0
    private(set) static var skippedNoPane = 0

    static func registerIfSoak(_ ctx: RenderWatch.Context) -> Int {
        guard LiveSoak.enabled else { return 0 }
        register(ctx)
        return 0
    }

    static func register(_ ctx: RenderWatch.Context) {
        lock.withLock { contexts[ctx.pane] = ctx }
    }

    static func hasPane(_ match: (String) -> Bool) -> Bool {
        lock.withLock { contexts.keys.contains(where: match) }
    }

    static func arm(ms: Int, everyTicks: Int, pane: String) {
        lock.withLock { armed = (ms, max(1, everyTicks), pane); ticks = 0; firedCount = 0; skippedNoPane = 0 }
    }

    static func disarm() { lock.withLock { armed = nil } }

    /// Called from the RenderWatch sampler queue, once per tick, before the heartbeat.
    static func sampleTick() {
        let plan: (Int, RenderWatch.Context?)? = lock.withLock {
            guard let a = armed else { return nil }
            ticks += 1
            guard ticks % a.every == 0 else { return nil }
            guard let ctx = contexts[a.pane] else { skippedNoPane += 1; return nil }
            firedCount += 1
            return (a.ms, ctx)
        }
        guard let (ms, ctx) = plan, let context = ctx else { return }
        DispatchQueue.main.async { stall(ms: ms, context: context) }
    }

    /// Blocks the calling (main) thread for `ms`, re-asserting the screen's
    /// context each slice so the heartbeat's activity label is that pane.
    static func stall(ms: Int, context: RenderWatch.Context) {
        let end = Date().addingTimeInterval(Double(ms) / 1000)
        while Date() < end {
            RenderWatch.recordLayout(context)
            Thread.sleep(forTimeInterval: 0.005)
        }
    }
}
#else
enum PlantedStall {
    static func registerIfSoak(_ ctx: RenderWatch.Context) -> Int { 0 }
    static func register(_ ctx: RenderWatch.Context) {}
    static func hasPane(_ match: (String) -> Bool) -> Bool { false }
}
#endif

extension LiveSoak {
    /// The coupling-study run: ONE fixed main screen, the Admiral panel in the
    /// requested state, no typing, no project rotation, no scrolling. Only the
    /// panel varies, so any render or stall difference belongs to it. Reports the
    /// panel state it actually reached (read back from the panel model), the
    /// per-pane render totals and the STALL/HANG/STORM lines of the run.
    /// Exit 0 ok, 1 HANG seen, 3 the readback does not match the request
    /// (the preregistered "design is broken" condition).
    @MainActor
    static func runAdmiralCoupling(model: CommandemModel, config cfg: AdmiralSoak.Config,
                                   stormLog: URL, logBase: UInt64, hangDir: URL, hangBase: Set<String>) async {
        func settle(_ s: Double) async { try? await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000)) }
        let screen = cfg.screen ?? .bridge
        let seconds = LiveSoak.seconds
        if !cfg.errors.isEmpty {
            for e in cfg.errors { log("FAIL(harness): bad admiral soak env: \(e)") }
            exit(2)
        }
        #if !DEBUG
        if cfg.plantStallMS != nil {
            log("FAIL(harness): COMMANDEM_SOAK_PLANT_STALL_MS needs a debug build")
            exit(2)
        }
        #endif
        log("admiral: arm=\(cfg.arm?.rawValue ?? "unset") screen=\(screen.rawValue) plantStallMS=\(cfg.plantStallMS.map(String.init) ?? "off") for \(Int(seconds))s")

        let names = model.projects.map(\.name)
        guard let host = AdmiralTab.hostProject(in: names) else {
            log("FAIL(harness): no project to host the screen"); exit(2)
        }

        // 1. The screen, held fixed.
        switch screen {
        case .chat:
            model.pendingWindowCommand = WorkPane.closeCommand
            await settle(0.5)
            model.navigate(to: host)
        case .bridge:
#if DEBUG
            BridgePaneView.harnessInput = BridgeFixtures.dashboardCrowded
#endif
            model.queueWindowCommand(WorkPane.bridge.command, because: "bridge-soak")
        case .plan:
            RoadmapBoardView.harnessCards = PlanLoadFixture.missions()
            model.pendingWindowCommand = WorkPane.plan.command
        }
        await settle(2.0)

        // 2. The panel, then the pollers and the stream for the arms that want them.
        if let arm = cfg.arm {
            model.pendingWindowCommand = arm.panelOpen ? "admiralSize:strip" : "admiralSize:closed"
            await settle(1.5)
            if arm.fastPollers { AdmiralSoak.forcePollers(model: model) }
        }
        var stream: Task<Void, Never>?
        if cfg.arm?.streams == true {
            guard let chat = AdmiralWakeWiring.chat(projects: names) else {
                log("FAIL(harness): the Admiral chat is not available to stream into"); exit(2)
            }
            stream = AdmiralSoak.driveLongAnswer(chat, deadline: Date().addingTimeInterval(seconds))
        }
        await settle(1.0)

        // 3. Read back what was actually reached, before any measurement counts.
        let reached = AdmiralSoak.readback()
        let ok = AdmiralSoak.matches(reached, arm: cfg.arm, screen: screen)
        log("admiral: reached panelOpen=\(reached.panelOpen.map(String.init) ?? "unknown") size=\(reached.size ?? "unknown") side=\(reached.side ?? "unknown") shownPane=\(reached.shownWorkPane.isEmpty ? "detail" : reached.shownWorkPane) pollers[\(AdmiralSoak.pollerReadback())] streaming=\(cfg.arm?.streams == true) -> \(ok ? "MATCHES request" : "MISMATCH")")
        guard ok else {
            log("FAIL(harness): the panel/screen state reached does not match the request. Refusing to report this arm.")
            exit(3)
        }

        // 4. The planted control, entered from a view on the screen under test.
        #if DEBUG
        if let ms = cfg.plantStallMS {
            PlantedStall.arm(ms: ms, everyTicks: 30, pane: screen.pane)
            log("admiral: planted stall armed \(ms)ms every 30s on pane=\(screen.pane)")
        }
        #endif

        // 5. Hold. No typing, rotation or scrolling.
        var elapsed = 0.0
        while elapsed < seconds { await settle(1.0); elapsed += 1.0 }
        stream?.cancel()
        #if DEBUG
        PlantedStall.disarm()
        #endif
        await settle(3.0)

        // 6. Report.
        let final = AdmiralSoak.readback()
        log("admiral: end panelOpen=\(final.panelOpen.map(String.init) ?? "unknown") size=\(final.size ?? "unknown") shownPane=\(final.shownWorkPane.isEmpty ? "detail" : final.shownWorkPane) pollers[\(AdmiralSoak.pollerReadback())]")
        let byPane = RenderWatch.cumulativePaneSnapshot().mapValues { $0.values.reduce(0, +) }
        log("admiral: renders by pane over the process: " + byPane.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }.joined(separator: " "))
        var stalls: [String] = [], hangs: [String] = [], storms: [String] = []
        if let data = FileHandle(forReadingAtPath: stormLog.path).flatMap({ h -> Data? in
            defer { try? h.close() }
            try? h.seek(toOffset: logBase)
            return try? h.readToEnd()
        }), let text = String(data: data, encoding: .utf8) {
            for line in text.split(separator: "\n").map(String.init) {
                if line.contains("HANG") { hangs.append(line) }
                else if line.contains("STALL main busy") { stalls.append(line) }
                else if line.contains("STORM") { storms.append(line) }
            }
        }
        let newSamples = Set((try? FileManager.default.contentsOfDirectory(atPath: hangDir.path)) ?? []).subtracting(hangBase)
        log("admiral: result stalls=\(stalls.count) hangs=\(hangs.count) storms=\(storms.count) newHangSamples=\(newSamples.count)")
        for l in stalls + hangs + storms { log("  \(l)") }
        if hangs.isEmpty { log("PASS(harness): admiral coupling arm ran; judge the numbers against the preregistration"); exit(0) }
        log("FAIL: HANG seen during the arm"); exit(1)
    }
}
