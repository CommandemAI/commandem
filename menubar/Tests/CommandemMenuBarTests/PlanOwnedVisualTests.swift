import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Never invokes SnapshotDelegate/renderAll or app startup.
private func ownedPlanVisualPhysicalRoot(_ raw: URL) throws -> URL {
    guard let buffer = Darwin.realpath(raw.path, nil) else {
        throw NSError(domain: "PlanVisualInvalidPhysicalRoot", code: 2)
    }
    defer { free(buffer) }
    let physical = String(cString: buffer)
    let root = URL(fileURLWithPath: physical, isDirectory: true)
    var rawAttributes = stat(), physicalAttributes = stat()
    guard root.path == physical,
          Darwin.lstat(raw.path, &rawAttributes) == 0,
          Darwin.lstat(physical, &physicalAttributes) == 0,
          rawAttributes.st_dev == physicalAttributes.st_dev,
          rawAttributes.st_ino == physicalAttributes.st_ino,
          rawAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
          physicalAttributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
          rawAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
          physicalAttributes.st_mode & mode_t(0o7777) == mode_t(0o700),
          rawAttributes.st_uid == geteuid(), physicalAttributes.st_uid == geteuid() else {
        throw NSError(domain: "PlanVisualInvalidPhysicalRoot", code: 3)
    }
    return root
}


// Same explicit opt-in convention as SettingsAutosaveCaptureTests and
// WebsiteShowcaseSampleTests. No request is a documented skip; a partially
// supplied/malformed request is invalid, never silently skipped.
private enum PlanOwnedVisualRequest {
    static func output(in environment: [String: String]) throws -> String {
        let flag = environment["COMMANDEM_PLAN_VISUAL_CAPTURE"]
        let output = environment["COMMANDEM_PLAN_VISUAL_OUTPUT"]
        if flag == nil && output == nil {
            throw XCTSkip("opt-in owned eight-Plan-view rendering; requires COMMANDEM_PLAN_VISUAL_CAPTURE=1 and an owned COMMANDEM_PLAN_VISUAL_OUTPUT")
        }
        guard flag == "1", let output, output.hasPrefix("/"), output != "/",
              output.utf8.count <= 4096, !output.utf8.contains(0),
              !output.split(separator: "/").contains("..") else {
            throw NSError(domain: "PlanVisualInvalidAdmission", code: 1)
        }
        return output // Shape only. Actual renderer must prove owned physical0700.
    }
}

final class PlanOwnedVisualAdmissionTests: XCTestCase {
    func testAbsentRequestIsNamedOptInSkip() throws {
        do {
            _ = try PlanOwnedVisualRequest.output(in: [:])
            XCTFail("Absent request must explicitly skip")
        } catch is XCTSkip { }
    }

    func testPartialOrMalformedRequestIsInvalidNotSkip() throws {
        let cases: [[String: String]] = [
            ["COMMANDEM_PLAN_VISUAL_CAPTURE": "1"],
            ["COMMANDEM_PLAN_VISUAL_OUTPUT": "/owned/synthetic/png"],
            ["COMMANDEM_PLAN_VISUAL_CAPTURE": "0", "COMMANDEM_PLAN_VISUAL_OUTPUT": "/owned/synthetic/png"],
            ["COMMANDEM_PLAN_VISUAL_CAPTURE": "1", "COMMANDEM_PLAN_VISUAL_OUTPUT": ""],
            ["COMMANDEM_PLAN_VISUAL_CAPTURE": "1", "COMMANDEM_PLAN_VISUAL_OUTPUT": "relative/png"],
            ["COMMANDEM_PLAN_VISUAL_CAPTURE": "1", "COMMANDEM_PLAN_VISUAL_OUTPUT": "/owned/../foreign"],
            ["COMMANDEM_PLAN_VISUAL_CAPTURE": "1", "COMMANDEM_PLAN_VISUAL_OUTPUT": "/"]
        ]
        for environment in cases {
            do {
                _ = try PlanOwnedVisualRequest.output(in: environment)
                XCTFail("Malformed/partial request must fail")
            } catch is XCTSkip {
                XCTFail("Malformed/partial request must not skip")
            } catch {
                XCTAssertEqual((error as NSError).domain, "PlanVisualInvalidAdmission")
            }
        }
    }

    func testValidShapeProceedsToSeparateOwnershipProof() throws {
        let path = "/owned/synthetic/png"
        XCTAssertEqual(try PlanOwnedVisualRequest.output(in: [
            "COMMANDEM_PLAN_VISUAL_CAPTURE": "1", "COMMANDEM_PLAN_VISUAL_OUTPUT": path
        ]), path)
        // This control asserts parsing only; it does not claim this path exists
        // or is owned. Actual rendering separately calls realpath/lstat.
    }
}

@MainActor
final class PlanOwnedVisualTests: XCTestCase {
    private typealias Board = CommandemRoadmapBoard
    @MainActor private final class Witness { var refreshAttempts = 0 }

    private func withOwnedDefaults(mode: String = "Table", sort: RoadmapSortMode = .workflow,
                                   _ body: (UserDefaults, CommandemModel, Board.RefreshFixture, Witness) throws -> Void) rethrows {
        let suite = "commandem-plan-owned-visual-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else {
            XCTFail("INSTRUMENT_INVALID: named defaults suite unavailable"); return
        }
        defaults.set(mode, forKey: "commandem.plan.view")
        defaults.set("all", forKey: "commandem.plan.scope")
        defaults.set(sort.rawValue, forKey: "commandem.planSort")
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in XCTFail("INSTRUMENT_INVALID: manifest write") })
        XCTAssertNil(model.commandemPath)
        let witness = Witness()
        // Preview branch returns before this fixture. Its presence also prevents
        // .onChange(modeRaw) from spawning an implicit production Board refresh.
        let refused = Board.RefreshFixture(makePorts: {
            witness.refreshAttempts += 1
            XCTFail("INSTRUMENT_INVALID: preview attempted refresh ports")
            return Board.RefreshPorts(board: { _ in nil }, plan: { _ in nil },
                                      tasks: { _, _ in [:] }, counts: { _, _ in nil })
        }, run: { _ in
            witness.refreshAttempts += 1
            XCTFail("INSTRUMENT_INVALID: preview attempted fixture refresh")
        }, initialMode: mode, initialScope: "all")
        try body(defaults, model, refused, witness)
        XCTAssertEqual(witness.refreshAttempts, 0, "INSTRUMENT_INVALID: unexpected refresh")
    }

    func testRetainsEightExistingPlanPresentations() throws {
        let keys: [String] = ["HOME", "CFFIXED_USER_HOME", "COMMANDEM_HOME", "POLARIS_HOME",
                              "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
        let output = try PlanOwnedVisualRequest.output(in: ProcessInfo.processInfo.environment)
        let root = try ownedPlanVisualPhysicalRoot(URL(fileURLWithPath: output, isDirectory: true))
        for key in keys {
            guard let value = ProcessInfo.processInfo.environment[key], value.hasPrefix(root.deletingLastPathComponent().path + "/") else {
                XCTFail("INSTRUMENT_INVALID: private child environment missing " + key); return
            }
        }
        XCTAssertNil(ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT"])
        XCTAssertNil(ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT"])
        XCTAssertNil(ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT_SCALE"])
        XCTAssertNil(ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT_SCALE"])
        let dir = root.path
        let boardCards: [CommandemRoadmapBoard.Mission] = [
            .init(project: "commandem", workingDir: "", missionID: "m-12345678", index: 3,
                  title: "Roadmap PM board", status: "now", note: "kanban + list",
                  issue: 142, tasksDone: 2, tasksTotal: 3, due: "2026-08-01",
                  priority: 1, estimate: "M", plannedStart: "2026-09-25",
                  plannedEnd: "2026-10-02", dependsOn: ["api@m-87654321"],
                  dependencyIssues: ["missing dependency: api@m-87654321"],
                  gateID: "release", gateReadiness: "preflighted"),
            .init(project: "web", workingDir: "", index: 2, title: "Fuzzy search", status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
            .init(project: "api", workingDir: "", missionID: "m-23456789", index: 4,
                  title: "Retry race", status: "next", note: "backoff + jitter",
                  issue: nil, tasksDone: nil, tasksTotal: nil, due: nil,
                  estimate: "S", plannedStart: "2026-09-29", plannedEnd: "2026-10-05",
                  dependsOn: ["commandem@m-12345678"]),
            .init(project: "web", workingDir: "", index: 5, title: "i18n pass", status: "next", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
            .init(project: "api", workingDir: "", index: 6, title: "Response caching", status: "later", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil, priority: 3, estimate: "L"),
            .init(project: "commandem", workingDir: "", index: 1, title: "Peer review", status: "done", note: "PR inbox + AI", issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
            .init(project: "commandem", workingDir: "", index: 2, title: "Secrets masking", status: "done", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil),
        ]
        // Checklist detail for the commandem "now" card (matches its 2/3 counts),
        // keyed by Card.id, so the board's toggleable task rows render.
        let boardTasks: [String: [RoadmapTask]] = [
            "commandem\tm-12345678": [
                RoadmapTask(title: "Kanban columns + drag", done: true),
                RoadmapTask(title: "List toggle", done: true),
                RoadmapTask(title: "Card task checkboxes", done: false),
            ],
        ]
        let planGate = CommandemGate.Entry(path: ".commandem/gates/release.json", readiness: "preflighted",
            contract: .init(id: "release", revision: "sha256:4ad0", title: "Release proof",
                missionRef: "commandem#3", goal: "The roadmap workspace is release-ready.",
                claims: [.init(id: "plan-works", statement: "Plan renders and its actions preserve roadmap state.",
                    evidence: [.init(id: "snapshots", kind: "test", path: nil,
                                    description: "Unit tests and the laptop snapshot pass.")],
                    checks: [.init(id: "verify", kind: "command",
                                   command: "make menubar-test && make snapshots", timeoutSeconds: 900)])],
                protectedInputs: [.init(kind: "test", path: "menubar/Tests", revision: nil, sha256: nil)],
                failurePolicy: "stop-honestly",
                limitations: ["Does not prove behavior on every display size."],
                provenance: .init(source: "user-authored", reviewed: true),
                preflight: .init(status: "passed", finishedAt: "2026-09-23T12:00:00Z")),
            issues: [], written: false)
        let planCapacity: [CommandemRoadmapBoard.CapacityRow] = [
            .init(provider: "codex", account: "work", kind: "subscription", window: "5h",
                  usedPct: 86, amountUSD: nil, resetsAt: "2026-09-25T20:00:00Z",
                  freshness: 18, source: "read-only quota RPC"),
            .init(provider: "claude", account: "studio", kind: "subscription", window: "7d",
                  usedPct: 42, amountUSD: nil, resetsAt: nil,
                  freshness: 50, source: "local status cache"),
            .init(provider: "gemini", account: "default", kind: "subscription", window: "plan",
                  usedPct: nil, amountUSD: nil, resetsAt: nil,
                  freshness: nil, source: "no numeric quota feed"),
        ]
        let planResourceCapacity: [CommandemRoadmapBoard.ResourceCapacityRow] = [
            .init(id: "concurrency:agents", kind: "concurrency", name: "Agent slots",
                  state: "available", detail: "2 active · 3 queued",
                  used: 2, total: 4, usedPct: 50,
                  source: "live agent-lock ledger and durable run store"),
            .init(id: "local:host", kind: "local", name: "This Mac",
                  state: "busy", detail: "12 cores · 2 ollama models",
                  used: nil, total: nil, usedPct: 91,
                  source: "1-minute host load, physical memory, and local /models"),
            .init(id: "remote:buildbox", kind: "remote", name: "buildbox",
                  state: "available", detail: "1 active · slots unknown",
                  used: nil, total: nil, usedPct: nil,
                  source: "Outpost queue reachable; slot ceiling is not reported"),
            .init(id: "human:availability", kind: "human", name: "Human time",
                  state: "unknown", detail: "Not configured",
                  used: nil, total: nil, usedPct: nil,
                  source: "No calendar or weekly-hours source is configured"),
        ]
        let planCurrentCards = boardCards.map { card -> CommandemRoadmapBoard.Mission in
            var card = card
            if card.project == "commandem" && card.index == 3 { card.dependencyIssues = [] }
            if card.project == "api" && card.index == 6 { card.missionID = "m-87654321" }
            return card
        }
        let planCapacityClean = planCapacity.filter { $0.provider != "gemini" }
        let boardCampaigns: [CommandemRoadmapBoard.Campaign] = [
            .init(project: "commandem", workingDir: "", index: 1,
                  title: "Ship publicly", status: "now", why: "A trustworthy v1.0",
                  due: "2026-09-30", missionsDone: 3, missionsTotal: 5),
        ]
        var planScenario = PlanScenarioDocument()
        planScenario.stage(.title("Release-ready Plan workspace"), for: boardCards[0])
        planScenario.stage(.priority(2), for: boardCards[0])
        planScenario.changes.append(.init(
            project: "commandem", missionID: "m-12345678",
            missionRef: "commandem@m-12345678", field: .due,
            before: .text("2026-07-31"), after: .text("2026-10-10")))
        planScenario.undo = [.init(
            project: "api", missionID: "m-23456789",
            missionRef: "api@m-23456789", field: .status,
            before: .text("next"), after: .text("now"))]


        let missing = CommandemGate.Entry(path: "", readiness: "missing", contract: nil,
                                         issues: [], written: false)
        let missingGates = Dictionary(uniqueKeysWithValues: boardCards.map { ($0.id, missing) })
        var boardGates = missingGates
        boardGates["commandem\tm-12345678"] = planGate
        // Current fixture assigns api@m-87654321, unlike boardCards; cover
        // that exact current-only identity so no inspector catalog load runs.
        var currentGates = Dictionary(uniqueKeysWithValues: planCurrentCards.map { ($0.id, missing) })
        currentGates["commandem\tm-12345678"] = planGate
        withOwnedDefaults(mode: "Board") { defaults, m, refused, _ in
            shot("23-roadmap-board", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: boardCards,
                    previewSourceErrors: ["usage": "quota probe unavailable; roadmap data remains current"],
                    previewPlanMode: "Board", previewCapacity: planCapacity,
                    previewTasks: boardTasks, previewGateEntries: boardGates, refreshFixture: refused)
            }
        }
        withOwnedDefaults { defaults, m, refused, _ in
            shot("23-plan-current", into: dir, size: CGSize(width: 1160, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: planCurrentCards,
                    previewCapacity: planCapacityClean, previewTasks: boardTasks,
                    previewGateEntries: currentGates, refreshFixture: refused).preferredColorScheme(.dark)
            }
        }
        // The 980 pt window with rail and details panel: heading on one line,
        // a title column that survives (Plan 980 defects).
        for (suffix, dark) in [("light", false), ("dark", true)] {
            withOwnedDefaults(mode: "Table") { defaults, m, refused, _ in
                shot("23g-plan-980-" + suffix, into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                    RoadmapBoardView(model: m, previewCards: planCurrentCards, previewPlanMode: "Table",
                        previewCapacity: planCapacityClean, previewTasks: boardTasks,
                        previewGateEntries: currentGates, refreshFixture: refused)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        // Details panel closed at 980, and open at 1200 and 1400: columns the
        // narrow window dropped come back as the table gets room.
        withOwnedDefaults(mode: "Table") { defaults, m, refused, _ in
            shot("23g-plan-980-closed-light", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                var view = RoadmapBoardView(model: m, previewCards: planCurrentCards, previewPlanMode: "Table",
                    previewCapacity: planCapacityClean, previewTasks: boardTasks,
                    previewGateEntries: currentGates, refreshFixture: refused)
                view.previewNoSelection = true
                return view.preferredColorScheme(.light)
            }
        }
        for width in [1200, 1400] as [CGFloat] {
            withOwnedDefaults(mode: "Table") { defaults, m, refused, _ in
                shot("23g-plan-\(Int(width))-light", into: dir, size: CGSize(width: width, height: 620), defaults: defaults) {
                    RoadmapBoardView(model: m, previewCards: planCurrentCards, previewPlanMode: "Table",
                        previewCapacity: planCapacityClean, previewTasks: boardTasks,
                        previewGateEntries: currentGates, refreshFixture: refused)
                        .preferredColorScheme(.light)
                }
            }
        }
        withOwnedDefaults(mode: "Table") { defaults, m, refused, _ in
            shot("23b-roadmap-search", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: boardCards, previewCampaigns: boardCampaigns,
                    previewSearchText: "commandem", previewTasks: boardTasks,
                    previewGateEntries: missingGates, refreshFixture: refused)
            }
        }
        withOwnedDefaults(mode: "Dependencies") { defaults, m, refused, _ in
            shot("23c-plan-dependencies", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: boardCards, previewPlanMode: "Dependencies",
                    previewTasks: boardTasks, previewGateEntries: missingGates, refreshFixture: refused)
            }
        }
        withOwnedDefaults(mode: "Timeline") { defaults, m, refused, _ in
            shot("23d-plan-timeline", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: boardCards, previewPlanMode: "Timeline",
                    previewTasks: boardTasks, previewGateEntries: missingGates, refreshFixture: refused)
            }
        }
        withOwnedDefaults { defaults, m, refused, _ in
            shot("23e-plan-capacity", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: boardCards, previewCapacity: planCapacity,
                    previewResourceCapacity: planResourceCapacity, previewTasks: boardTasks,
                    previewGateEntries: missingGates, refreshFixture: refused)
            }
        }
        withOwnedDefaults { defaults, m, refused, _ in
            shot("23f-plan-scenario-overlay", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: boardCards, previewScenario: planScenario,
                    previewTasks: boardTasks, previewGateEntries: missingGates, refreshFixture: refused)
            }
        }
        var pinnedBoardCards = boardCards
        pinnedBoardCards[1].pinned = true
        pinnedBoardCards[4].pinned = true
        withOwnedDefaults(sort: .priority) { defaults, m, refused, _ in
            shot("23j-plan-sort-menu-pinned", into: dir, size: CGSize(width: 980, height: 620), defaults: defaults) {
                RoadmapBoardView(model: m, previewCards: pinnedBoardCards,
                    previewCampaigns: [], previewTasks: boardTasks,
                    previewGateEntries: missingGates, refreshFixture: refused).preferredColorScheme(.dark)
            }
        }
        let expected = ["23-roadmap-board", "23-plan-current", "23b-roadmap-search",
                        "23c-plan-dependencies", "23d-plan-timeline", "23e-plan-capacity",
                        "23f-plan-scenario-overlay", "23g-plan-980-light", "23g-plan-980-dark", "23g-plan-980-closed-light", "23g-plan-1200-light", "23g-plan-1400-light", "23j-plan-sort-menu-pinned"]
        for name in expected {
            let path = root.appendingPathComponent(name + ".png")
            let data = try Data(contentsOf: path)
            XCTAssertGreaterThan(data.count, 5000, "INSTRUMENT_INVALID: incomplete PNG " + name)
            print("plan-owned-visual retained=" + name + ".png bytes=" + String(data.count))
        }
    }
    private func shot(_ name: String, into dir: String,
                             size: CGSize, defaults: UserDefaults,
                             @ViewBuilder _ view: () -> some View) {
        let root = view()
            .defaultAppStorage(defaults)
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor))
        let host = NSHostingView(rootView: AnyView(root))
        host.frame = CGRect(origin: .zero, size: size)
        let offscreen = CGRect(x: -10000, y: -10000,
                               width: size.width, height: size.height)
        let win = NSWindow(contentRect: offscreen,
                            styleMask: [.borderless], backing: .buffered,
                            defer: false)
        win.contentView = host
        // This test owns the whole window/view lifetime. Unmount before the
        // per-case named suite is removed/restored; orderOut alone does not
        // explicitly release a hidden NSWindow's content tree.
        win.isReleasedWhenClosed = false
        defer {
            win.orderOut(nil)
            win.contentView = nil
            win.close()
        }
        // Determinism: never let a text field engage focus in the harness.
        // Whether first-responder status (the caret / focused-field
        // appearance) lands before cacheDisplay is a runloop race, and it
        // rendered e.g. the files pane's "Filter files" strip at two
        // different brightnesses across identical-code runs. Views that
        // request focus themselves also gate on isSnapshotting (the
        // command palette); this covers AppKit's own auto-focus of the
        // first field.
        win.initialFirstResponder = nil
        win.setIsVisible(true)
        win.makeFirstResponder(nil)
        // Let SwiftUI lay out and async work (.task/.onAppear) finish.
        //
        // This used to be an UNCONDITIONAL
        // `RunLoop.current.run(until: Date().addingTimeInterval(0.8))`,
        // paid once per shot() call (~320 calls) regardless of whether the
        // view needed any settle time at all -- measured as 256-262s,
        // ~48% of total Swift test-execution time, in
        // SnapshotTests.testRenderAllProducesExpectedPNGs (2026-10-20
        // causal audit). settleUntilStable keeps the same WORST case (the
        // 0.8s hard cap below is unchanged, so a view whose .task/.onAppear
        // genuinely needs the full window still gets it) but exits as soon
        // as the rendered pixels stop changing, which is the common case.
        settleUntilStable(host: host)
        win.makeFirstResponder(nil)
        host.layoutSubtreeIfNeeded()
        // POLARIS_SNAPSHOT_SCALE=2 renders at 2x pixel density (crisp on retina
        // for the marketing landing). Default 1x keeps the dev-eyeball renders
        // byte-cheap and unchanged. We size an NSBitmapImageRep to scale*points
        // pixels but keep its logical size at points, so cacheDisplay upsamples
        // the real SwiftUI pipeline into it.
        let scale = ProcessInfo.processInfo.commandemEnv("SNAPSHOT_SCALE")
            .flatMap { Int($0) } ?? 1
        let rep: NSBitmapImageRep?
        if scale > 1,
           let r = NSBitmapImageRep(bitmapDataPlanes: nil,
                                    pixelsWide: Int(host.bounds.width) * scale,
                                    pixelsHigh: Int(host.bounds.height) * scale,
                                    bitsPerSample: 8, samplesPerPixel: 4,
                                    hasAlpha: true, isPlanar: false,
                                    colorSpaceName: .deviceRGB,
                                    bytesPerRow: 0, bitsPerPixel: 0) {
            r.size = host.bounds.size
            rep = r
        } else {
            rep = host.bitmapImageRepForCachingDisplay(in: host.bounds)
        }
        guard let rep else { win.orderOut(nil); XCTFail("INSTRUMENT_INVALID: no bitmap"); return }
        host.cacheDisplay(in: host.bounds, to: rep)
        if let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: URL(fileURLWithPath: "\(dir)/\(name).png"))
        }
        win.orderOut(nil)
    }

    // settleUntilStable spins the run loop in short slices, capturing an
    // unscaled comparison bitmap after each slice, and returns once the
    // rendered pixels have been UNCHANGED for a full `requiredQuiet`
    // window -- not merely unchanged across one pair of samples. It never
    // spins past `hardCap` wall time, which is the ORIGINAL fixed-delay
    // value, so a view whose .task/.onAppear work genuinely keeps
    // changing (or starts changing late) still gets exactly the same
    // total wait it got before this change; it just no longer forces
    // every OTHER view to pay for it too.
    //
    // A naive "two consecutive identical frames" check was tried first
    // and is NOT sufficient: a view can sit visually static for a short
    // lull -- not because it has finished, but because its `.task` work
    // (a `CommandemExec.capture` round trip through
    // DispatchQueue.global -> a checked continuation -> a MainActor hop)
    // simply hasn't been scheduled back yet, which measurably lags under
    // machine load even when the call itself resolves instantly (e.g.
    // GateComposerCard's `refresh()` with no real subprocess to run --
    // `commandemPath == nil` in the snapshot fixture short-circuits
    // `CommandemExec.capture` to an immediate failure result, yet the
    // `loading` flag still only flips once that result is marshaled back
    // to the view). A 2-sample check caught exactly this: comparing
    // dir-A (unconditional 0.8s wait, this repo's pre-change baseline)
    // against an early build of this function with minSlices=2 showed 25
    // views -- every one embedding a `.task`-driven async refresh
    // (GateComposerCard's Gate badge, RoadmapBoardView's Timeline/
    // Capacity/Scenario panes, several chat panes) -- captured in a
    // transient mid-refresh state (e.g. the Gate row's ProgressView still
    // showing, "Commit to Week" present because the taller "no contract
    // attached" copy that pushes it out of the scrollview's visible frame
    // hadn't rendered yet). Requiring a full `requiredQuiet` window of
    // continuous non-change (not just the presence of a brief lull)
    // gives that hop time to land before stability is declared.
    private func settleUntilStable(host: NSHostingView<AnyView>,
                                           sliceInterval: TimeInterval = 0.04,
                                           requiredQuiet: TimeInterval = 0.4,
                                           hardCap: TimeInterval = 0.8) {
        let start = Date()
        let deadline = start.addingTimeInterval(hardCap)
        var previous: Data?
        var lastChanged = start
        while true {
            let now = Date()
            guard now < deadline else { return }
            RunLoop.current.run(until: min(deadline, now.addingTimeInterval(sliceInterval)))
            host.layoutSubtreeIfNeeded()
            let current = comparisonBitmapData(of: host)
            if previous == nil || current == nil || previous != current {
                lastChanged = Date()
            }
            previous = current
            if Date().timeIntervalSince(lastChanged) >= requiredQuiet {
                return
            }
        }
    }

    // comparisonBitmapData renders the host's CURRENT pixels (the same
    // unscaled bitmapImageRepForCachingDisplay the scale==1 final-output
    // path below uses -- cheap, and representative of what actually
    // ships for the common, non -SNAPSHOT_SCALE case) and returns its raw
    // plane bytes for byte-equality comparison. Returns nil for a
    // not-yet-laid-out zero-size frame; settleUntilStable then simply
    // keeps spinning until the hard cap, same as if nothing ever matched.
    private func comparisonBitmapData(of host: NSHostingView<AnyView>) -> Data? {
        guard let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { return nil }
        host.cacheDisplay(in: host.bounds, to: rep)
        guard let plane = rep.bitmapData else { return nil }
        return Data(bytes: plane, count: rep.bytesPerRow * rep.pixelsHigh)
    }
}
