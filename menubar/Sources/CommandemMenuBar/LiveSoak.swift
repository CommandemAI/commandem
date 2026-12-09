import AppKit
import SwiftUI

// LiveSoak is the INTERACTION soak harness -- the third verification layer
// after `make snapshots` (each pane's pixels) and `make live-snapshots` (the
// assembled window's states). Those two, plus the unit suites, plus a 60s
// IDLE RenderWatch tail, were the bar every UI-perf fix shipped against on
// 2026-08-09 -- and a typing-driven freeze STILL shipped three times, because
// idle-clean is structurally not evidence for classes that only fire while
// the user TYPES across live chats. The owner was the stress harness ("so I
// don't go through this buggy process for the 100th time"). This closes that:
// a scripted run that TYPES into the real composer at human cadence while
// chat state churns and projects switch, judged by the SAME instrumentation
// that catches field freezes (RenderWatch's STALL/HANG/STORM log + the
// hang_samples auto-capture).
//
// Doctrine: idle-clean is not evidence for typing-driven classes; a UI-perf
// change ships only after `make soak` passes.
//
// WHAT IT DOES (COMMANDEM_SOAK=1, wrapped by `make soak`):
//   - launches the real app (real window, real registry), singleton bypassed
//     so it runs beside a live Commandem.app;
//   - COMMANDEM_SUPPORT_DIR points it at a THROWAWAY support dir, so (a) the
//     verdict reads a render_storms.log only THIS run writes (the live app's
//     own lines can't fail or mask a soak), and (b) soak writes never touch
//     real app state;
//   - selects up to three real projects, pins a second pane, and for
//     COMMANDEM_SOAK_SECONDS (default 90) types into the composer via REAL
//     AppKit key events (window.sendEvent -> NSTextView -- no Accessibility
//     permission needed, unlike CGEvent posting) at ~8-12 chars/s with
//     bursts, while background projects' chats receive synthesized message
//     appends (the streaming-churn stand-in) and the selection rotates.
//   - COMMANDEM_SOAK_PLAN=1 additionally keeps the Plan work pane open on the
//     1,522-Mission fixture for the whole window (see the PLAN ARM below);
//     COMMANDEM_SOAK_PLAN_MODE=Timeline opens it on the deadline Timeline.
//   - PASS/FAIL is deterministic: any new STALL/HANG/STORM line in
//     render_storms.log, or any new hang_samples/ file, fails the run and is
//     printed. Exit 0 pass, 1 fail, 2 harness error.
//
// WHAT IT CANNOT SEE (honesty, same as the other harnesses): sessions are
// NEVER started (CommandemChat.start is a no-op under soak) -- zero cloud
// spend, so refusal/stream-error paths stay uncovered here. Transcript
// PRELOADS still happen (cache/disk), so rows are realistic.
//
// CONCURRENT-STREAM LOAD (added 2026-08-10, after the stall-detail:Chat
// freeze this harness could not reproduce). The earlier soak's churn appended
// WHOLE MESSAGES straight to `chat.messages`, which skips the entire ingest
// path a real agent run drives -- so the class that actually froze the app was
// structurally invisible to it. The freeze's trigger was the owner asking
// commandem to "tackle a lot of the roadmap": SEVERAL live chats streaming at
// once, each at token rate, with frequent tool rows. That load is now
// synthesized FAITHFULLY by feeding NDJSON lines into `CommandemChat.handle`
// -- the exact function the proxy pump calls, one main-actor hop per line --
// so liveBuf/scheduleRender/flushRender, the derived-state sync, and every
// @Observable mutation run for real. Only the pipe itself is simulated.
enum LiveSoak {
    // Called during app initialization, before any model reads home_widgets.
    static func prepareHomeWidgets() {
        guard enabled,
              let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"],
              let widgets = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_HOME_WIDGETS"] else { return }
        do {
            try writeHomeWidgets(widgets, support: URL(fileURLWithPath: support))
        } catch {
            NSLog("commandem-soak: failed writing home_widgets: %@", error.localizedDescription)
            exit(2)
        }
    }

    static func writeHomeWidgets(_ widgets: String, support: URL) throws {
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
        let path = support.appendingPathComponent("settings.toml")
        let current = (try? String(contentsOf: path, encoding: .utf8)) ?? ""
        // JSON string quoting is valid for these TOML basic-string values.
        let quoted = String(data: try JSONEncoder().encode(widgets), encoding: .utf8)!
        let lines = current.components(separatedBy: "\n").filter {
            !$0.trimmingCharacters(in: .whitespaces).hasPrefix("home_widgets =")
        }
        try ("home_widgets = " + quoted + "\n" + lines.joined(separator: "\n"))
            .write(to: path, atomically: true, encoding: .utf8)
    }

    static var enabled: Bool {
        ProcessInfo.processInfo.commandemEnv("SOAK").map { !$0.isEmpty } ?? false
    }
    static var seconds: Double {
        ProcessInfo.processInfo.commandemEnv("SOAK_SECONDS").flatMap(Double.init) ?? 90
    }
    /// Concurrent synthetic streams (visible + background). 0 disables the
    /// stream load and leaves the original typing-only soak.
    static var streamCount: Int {
        ProcessInfo.processInfo.commandemEnv("SOAK_STREAMS").flatMap(Int.init) ?? 4
    }
    /// Seconds between project switches. A switch tears down and remounts a
    /// pane, which is a DIFFERENT (AppKit view-tree layout) cost class from the
    /// steady-state graph invalidation the stream load probes -- set it beyond
    /// the run length to isolate the latter.
    static var switchSeconds: Double {
        ProcessInfo.processInfo.commandemEnv("SOAK_SWITCH_SECONDS").flatMap(Double.init) ?? 15
    }
    /// Delta events per second, per stream. Claude streams roughly 30-60
    /// tokens/s; each delta here carries a few characters, so the default
    /// models one busy agent turn per stream.
    static var tokenRate: Double {
        ProcessInfo.processInfo.commandemEnv("SOAK_TOKEN_RATE").flatMap(Double.init) ?? 50
    }

    /// Seconds between EDITS to the harness's own work repo. Each edit fires
    /// FSEvents under the pinned pane's working dir, which is what makes the
    /// Diff pane RELOAD (`refreshFromWatcher`, coalesced at 4s) -- a fresh
    /// multi-hundred-KB diff string re-parsed and re-laid out. 0 disables.
    ///
    /// This is the load the harness was missing entirely, and the reason it
    /// could not reproduce the detail:Diff class. The earlier soak pinned a
    /// Diff pane but nothing ever changed under it, so the pane mounted once
    /// and then cost NOTHING for the rest of the run -- a profile of a passing
    /// run contains no diff frames at all. The field composition is the
    /// opposite: an agent EDITS FILES CONTINUOUSLY while it streams, so that
    /// pane reloads every few seconds for the whole run.
    static var editSeconds: Double {
        ProcessInfo.processInfo.commandemEnv("SOAK_EDIT_SECONDS").flatMap(Double.init) ?? 3
    }

    /// True once the harness has taken ownership of `model.projects` (see
    /// CommandemStream's snapshot case).
    private(set) static var ownsProjects = false

    static func claimPreviewFixtureProjects() {
        guard PreviewReturnVerification.enabled else { return }
        ownsProjects = true
    }

    /// Mission 662 task 9: the tab-click-routing live harness seeds its own
    /// two synthetic projects the same way the preview-return harness does,
    /// and needs the same protection -- an isolated support dir still runs a
    /// real `commandem stream` subprocess, whose next empty-registry tick
    /// would otherwise silently wipe the two fixture projects back out.
    static func claimTabClickFixtureProjects() {
        guard ChatTabClickLiveProbe.enabled else { return }
        ownsProjects = true
    }

    /// Same protection as `claimTabClickFixtureProjects`, for the
    /// options-multi "Use N selected" real-click verification harness
    /// (OptionSendLiveProbe): its one synthetic project must survive the
    /// isolated support dir's real `commandem stream` polling.
    static func claimOptionSendFixtureProjects() {
        guard OptionSendLiveProbe.enabled else { return }
        ownsProjects = true
    }

    /// Same protection, for the chat-tab DRAG live-verification harness
    /// (ChatTabDragLiveProbe): its multiple synthetic projects must survive
    /// the isolated support dir's real `commandem stream` polling too.
    static func claimTabDragFixtureProjects() {
        guard ChatTabDragLiveProbe.enabled else { return }
        ownsProjects = true
    }

    /// Same protection, for the Option+Tab chat-tab CYCLE live-verification
    /// harness (ChatTabCycleLiveProbe).
    static func claimTabCycleFixtureProjects() {
        guard ChatTabCycleLiveProbe.enabled else { return }
        ownsProjects = true
    }

    /// The harness's own git repo -- created under the throwaway support dir,
    /// never a user repo. It exists so the soak can EDIT files freely (the
    /// field's agent does) without writing a byte into real project state, and
    /// so the pinned Diff pane's content is DETERMINISTIC instead of depending
    /// on whether the user's repos happen to be dirty that day. That ambient
    /// dependency is the best explanation for the gate's historical flakiness:
    /// the same command measured a loaded pane one day and an empty one the
    /// next.
    private static var workRepo: URL?
    static let workProjectName = "soak-work"
    /// Files in the work repo, and functions per file. See prepareWorkRepo for
    /// the calibration (and why it runs above a typical tree, not at it).
    /// COMMANDEM_SOAK_DIFF_FUNCS tunes the size for an A/B against real scale.
    private static let workRepoFiles = 18
    private static var workRepoFuncs: Int {
        ProcessInfo.processInfo.commandemEnv("SOAK_DIFF_FUNCS").flatMap(Int.init) ?? 180
    }

    /// COMMANDEM_SOAK_DIFF_SHAPE=cards seeds MANY SMALL HUNKS instead of the
    /// default few-huge-hunks tree. The 2026-08-13 06:58Z field wedge fired
    /// on the Diff pane's MOUNT over the owner's multi-agent working tree --
    /// dozens of files each carrying a handful of small edits, which the
    /// default shape (every file fully rewritten = one giant hunk per file)
    /// structurally cannot produce: budgetedHunkCount admits only ~2 giant
    /// hunks, so HunkStagingView's card-count axis never loads. The recurring
    /// harness lesson, again: the load a harness omits is the class it
    /// cannot gate. `cards` dirties 60 files with 3 separated small edits
    /// each, saturating the hunk-card cap.
    static var diffShape: String {
        ProcessInfo.processInfo.commandemEnv("SOAK_DIFF_SHAPE") ?? "bulk"
    }
    private static let cardsShapeFiles = 60
    private static let cardsShapeFuncs = 45

    private static var hasRun = false

    static func log(_ s: String) {
        FileHandle.standardError.write("commandem-soak: \(s)\n".data(using: .utf8) ?? Data())
    }

    static func mainWindow() -> NSWindow? {
        NSApp.windows.first { w in
            w.isVisible && !(w is NSPanel)
                && (w.contentView?.bounds.width ?? 0) > 500
                && (w.contentView?.bounds.height ?? 0) > 300
        }
    }

    // Send one character through the REAL key-event path: window.sendEvent
    // routes to the first responder (the composer's NSTextView), exactly like
    // typing -- keyDown insertion, field growth, draft debounce, the works.
    @MainActor
    private static func type(_ ch: Character, into win: NSWindow) {
        let s = String(ch)
        let t = ProcessInfo.processInfo.systemUptime
        if let down = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
                                       timestamp: t, windowNumber: win.windowNumber,
                                       context: nil, characters: s,
                                       charactersIgnoringModifiers: s,
                                       isARepeat: false, keyCode: 0) {
            win.sendEvent(down)
        }
        if let up = NSEvent.keyEvent(with: .keyUp, location: .zero, modifierFlags: [],
                                     timestamp: t + 0.01, windowNumber: win.windowNumber,
                                     context: nil, characters: s,
                                     charactersIgnoringModifiers: s,
                                     isARepeat: false, keyCode: 0) {
            win.sendEvent(up)
        }
    }

    // MARK: - SCROLLING: the load class this harness omitted for five weeks

    // The owner's most reliable field trigger is SCROLLING A CHAT WINDOW
    // ("it happens instantly when i do simple things in the app like simply
    // scrolling a chat window"), and until 2026-08-16 this harness NEVER
    // scrolled anything. It typed, streamed, edited a repo and switched
    // projects -- every one of which leaves the visible row set alone.
    //
    // That matters mechanically, not just as coverage bookkeeping. Typing
    // invalidates the composer; streaming appends at the tail; neither forces
    // the transcript's LazyVStack to REALIZE AND MEASURE rows that were not
    // already realized. Scrolling does exactly that, and the wedge samples are
    // full of the machinery it drives: LazyStack.measureEstimates ->
    // ForEachList.applyNodes under ScrollViewLayoutComputer.Engine.sizeThatFits.
    //
    // This is the sixth instance of the campaign's recurring lesson: the load a
    // harness OMITS is the class it cannot gate.
    //
    // HONESTY ABOUT THE DRIVE (read before quoting any rate from it): we send
    // REAL NSScrollView scroll-wheel events built from CGEvent, delivered to the
    // scroll view's own `scrollWheel(with:)`. That is the same entry point a
    // trackpad flick reaches, so incremental exposure and per-frame re-layout
    // are genuine. What it does NOT reproduce is the window-server event stream
    // itself (hit-testing, momentum physics, and the scroll phases AppKit
    // synthesises for a real gesture); we set the phase fields but do not model
    // momentum. If the event path fails to move the clip view we FALL BACK to a
    // programmatic bounds scroll and SAY SO in the log -- a programmatic jump
    // skips the incremental exposure a flick causes and is a WEAKER proxy, so a
    // run that fell back must be labelled when its rate is reported.

    /// Every NSScrollView in the window, largest first. The transcript is the
    /// biggest scroller in the detail pane; the sidebar and companion are
    /// smaller. Returned rather than picked so a caller can drive several.
    @MainActor
    private static func scrollViews(in win: NSWindow) -> [NSScrollView] {
        var found: [NSScrollView] = []
        func walk(_ v: NSView) {
            if let sv = v as? NSScrollView { found.append(sv) }
            for sub in v.subviews { walk(sub) }
        }
        if let root = win.contentView { walk(root) }
        return found
            .filter { $0.bounds.width > 150 && $0.bounds.height > 150 }
            .sorted { ($0.bounds.width * $0.bounds.height) > ($1.bounds.width * $1.bounds.height) }
    }

    /// A scroll-wheel event with trackpad-ish phase, in PIXEL units so the
    /// delta means what it says.
    ///
    /// The POINT-DELTA and IS-CONTINUOUS fields are set explicitly: an
    /// NSScrollView reads `scrollingDeltaY` (and `hasPreciseScrollingDeltas`)
    /// for a trackpad gesture, and a CGEvent that carries only the legacy
    /// line-based `wheel1` is accepted but scrolls nothing. That was the first
    /// validation run's failure mode -- 1274 events, zero clip-view movement
    /// from the event path -- caught only because the knob was validated before
    /// any outcome was read.
    private static func wheelEvent(dy: Double, phase: CGScrollPhase?) -> NSEvent? {
        guard let cg = CGEvent(scrollWheelEvent2Source: nil, units: .pixel,
                               wheelCount: 1, wheel1: Int32(dy), wheel2: 0, wheel3: 0)
        else { return nil }
        cg.setIntegerValueField(.scrollWheelEventIsContinuous, value: 1)
        cg.setIntegerValueField(.scrollWheelEventPointDeltaAxis1, value: Int64(dy))
        cg.setIntegerValueField(.scrollWheelEventDeltaAxis1, value: Int64(dy / 10))
        if let phase {
            cg.setIntegerValueField(.scrollWheelEventScrollPhase, value: Int64(phase.rawValue))
        }
        return NSEvent(cgEvent: cg)
    }

    /// True once a scroll actually moved a clip view -- the KNOB VALIDATION this
    /// campaign requires before any outcome is read. Two invalid sweeps were
    /// already banked from skipping it (a seed knob the display clamp overrode,
    /// and an AX flag that moved the tree 0.8%), so a scroll arm that never
    /// scrolled must fail loudly rather than report a clean rate.
    private(set) static var scrollMovedPx: Double = 0
    private(set) static var scrollEventsSent = 0
    private(set) static var scrollUsedFallback = false

    static var scrollEnabled: Bool {
        (ProcessInfo.processInfo.commandemEnv("SOAK_SCROLL") ?? "1") != "0"
    }

    /// One "flick": a burst of wheel events in one direction. Amplitude and
    /// direction vary so the run crosses the settled-doc / live-tail seam
    /// rather than jiggling in one place.
    @MainActor
    private static func flick(_ sv: NSScrollView, dy: Double, steps: Int) async {
        let start = sv.contentView.bounds.origin.y
        for i in 0..<steps {
            let phase: CGScrollPhase? = i == 0 ? .began : (i == steps - 1 ? .ended : .changed)
            let before = sv.contentView.bounds.origin.y
            if let ev = wheelEvent(dy: dy, phase: phase) {
                sv.scrollWheel(with: ev)
                scrollEventsSent += 1
            }
            var after = sv.contentView.bounds.origin.y
            if abs(after - before) < 0.5 {
                // The event path did not move this scroller THIS STEP. Step the
                // clip view by the same delta instead, so exposure stays
                // INCREMENTAL (one small step per gesture frame) rather than a
                // single per-flick jump -- a jump would skip the progressive
                // row realization a real flick causes, which is the entire
                // reason this load class matters.
                let docH = sv.documentView?.bounds.height ?? 0
                let visH = sv.contentView.bounds.height
                let target = max(0, min(before - dy, max(0, docH - visH)))
                sv.contentView.scroll(to: NSPoint(x: 0, y: target))
                sv.reflectScrolledClipView(sv.contentView)
                after = sv.contentView.bounds.origin.y
                scrollUsedFallback = true
            }
            scrollMovedPx += abs(after - before)
            try? await Task.sleep(nanoseconds: 12_000_000) // ~80 frames/s of gesture
        }
        _ = start
    }

    /// The sustained scroll load, run for the whole arm beside the typing and
    /// streaming churn. Alternates short flicks with long sweeps so both the
    /// incremental-exposure path and the big-jump realization path are covered.
    /// Direction state for the distance-driven scroller. Flipped whenever a
    /// flick stops producing movement (i.e. the document end was reached), so
    /// a SHORT document keeps receiving scroll work instead of saturating
    /// against its own bounds.
    private static var scrollDir: CGFloat = 1

    @MainActor
    private static func driveScroll(win: NSWindow, deadline: Date) -> Task<Void, Never> {
        Task { @MainActor in
            var step = 0
            while Date() < deadline {
                let svs = scrollViews(in: win)
                guard let sv = svs.first else {
                    try? await Task.sleep(nanoseconds: 500_000_000); continue
                }
                // Drive the biggest scroller (transcript) most, and the second
                // (companion / diff) periodically -- the field composition has
                // both mounted.
                let target = (step % 4 == 3 && svs.count > 1) ? svs[1] : sv
                // DRIVE BY DISTANCE, NOT BY DOCUMENT (harness correctness fix,
                // 2026-08-17). The previous scroller ran fixed flicks and let
                // the document's own height decide how far anything actually
                // moved -- so an arm whose transcript was SHORTER received
                // proportionally less scroll work. That silently confounded the
                // AppKit-vs-SwiftUI A/B by 11x (10,011px armed vs ~110,000px
                // control), which is not a comparison. Amplitude is now applied
                // in a direction that FLIPS whenever a flick stops moving, so
                // every arm receives comparable scroll distance regardless of
                // how tall its content happens to be. px-scrolled is recorded
                // per arm so any future arm is auditable on this axis.
                let before = scrollMovedPx
                let amp: CGFloat = (step % 6 == 4 || step % 6 == 5) ? 160 : 60
                let steps = (step % 6 == 4 || step % 6 == 5) ? 14 : 9
                await flick(target, dy: amp * scrollDir, steps: steps)
                if scrollMovedPx - before < CGFloat(steps) * amp * 0.25 {
                    scrollDir *= -1   // hit an end (or a short doc): turn around
                }
                step += 1
                try? await Task.sleep(nanoseconds: 220_000_000) // human pause between flicks
            }
        }
    }

    // MARK: - The harness's work repo (the pinned-Diff load class)

    /// Build a git repo with a realistically LARGE uncommitted diff, under the
    /// throwaway support dir. Runs `git` synchronously ONCE at startup, before
    /// the measured window opens.
    private static func prepareWorkRepo() -> URL? {
        let dir = ThemeStore.supportDir.appendingPathComponent("soak-work", isDirectory: true)
        let fm = FileManager.default
        try? fm.removeItem(at: dir)
        guard (try? fm.createDirectory(at: dir, withIntermediateDirectories: true)) != nil
        else { return nil }

        func git(_ args: [String]) -> Bool {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/git")
            p.arguments = args
            p.currentDirectoryURL = dir
            p.standardOutput = FileHandle.nullDevice
            p.standardError = FileHandle.nullDevice
            // A committer identity the repo owns, so a machine with no global
            // git identity still gets a commit (and the user's is untouched).
            p.environment = ProcessInfo.processInfo.environment.merging([
                "GIT_AUTHOR_NAME": "soak", "GIT_AUTHOR_EMAIL": "soak@localhost",
                "GIT_COMMITTER_NAME": "soak", "GIT_COMMITTER_EMAIL": "soak@localhost",
            ]) { _, new in new }
            try? p.run()
            p.waitUntilExit()
            return p.terminationStatus == 0
        }
        // SIZED AS A STRESS MARGIN, and that is a deliberate choice worth
        // stating plainly. A real mid-run working tree measured on this machine
        // (a dirty user repo, 22 changed files) is ~142 KB / ~3.3k diff lines,
        // and 18 files x 45 funcs reproduces that almost exactly -- measured
        // 137 KB / 3402 lines. At THAT size the soak PASSES. At 18 x 180
        // (~525 KB / 13k lines) it wedges main for 5.5s and trips the 30s
        // auto-restart, every time.
        //
        // So the gate runs at ~3.7x a typical tree ON PURPOSE. A gate calibrated
        // to exactly field conditions sits on the edge of its own threshold and
        // is flaky by construction -- which is precisely the history this
        // harness has (one PASS, one 3.5s stall, from the same command). The
        // margin buys a deterministic verdict for a cost class whose severity
        // scales smoothly with content size, and the size is real work: a
        // multi-agent day in this repo reaches it.
        let cards = diffShape == "cards"
        let files = cards ? cardsShapeFiles : workRepoFiles
        let funcs = cards ? cardsShapeFuncs : workRepoFuncs
        // `edited`: indices whose funcs get a small change in the dirty pass.
        // Separated (not adjacent) so each becomes its OWN hunk -- 3 hunks
        // per file x 60 files saturates HunkStagingView's card axis the way
        // the owner's multi-agent tree does. nil = rewrite the whole file
        // (the original bulk shape: few giant hunks).
        let editedIdx: Set<Int>? = cards ? [5, 20, 35] : nil
        func body(_ file: Int, salt: String, editOnly: Set<Int>? = nil) -> String {
            var out = "package rules\n\n// file \(file)\n"
            for i in 0..<funcs {
                let s = (editOnly == nil || editOnly!.contains(i)) ? salt : "base"
                out += "func check\(file)_\(i)(p Project) bool { // \(s)\n"
                out += "    return p.Bucket == BucketAttention && p.Urgency > \(i % 9)\n}\n"
            }
            return out
        }
        for f in 0..<files {
            try? body(f, salt: "base").write(
                to: dir.appendingPathComponent("rules_\(f).go"), atomically: true, encoding: .utf8)
        }
        // A field-scale roadmap manifest: commandem's own is 142 phases, and the
        // roadmap COMPANION renders one row per phase beside the chat by
        // default. Every wedge of 2026-08-11/12 happened with that composition
        // up, and the soak had never mounted it (the companion is the second
        // pane the harness's Diff pin was REPLACING). Statuses are mostly done
        // with a handful of now/next, matching the field shape (active phases
        // expand their task lists; done ones collapse).
        var manifest = "mode = \"periodic\"\n\n"
        // INTERACTIVE-ROW SHAPE (corrected 2026-08-16). The seed above produced
        // 3 now + 5 next + 132 done = EIGHT interactive rows, while the owner's
        // real roadmap is 180 phases / 130 done / FIFTY interactive (18 now +
        // 26 next + 6 later). Only `done` phases render through the cheap
        // `doneDocText` document; every interactive row lays out for real, with
        // its note and (for now/next) its task checklist. So the gate was
        // exercising ~1/6th of the field's live-row layout in the one pane the
        // companion mounts. The campaign doc flagged this gap explicitly and
        // asked that it be seeded first if the roadmap pane were investigated
        // again -- the recurring omitted-load lesson, pre-registered.
        // COMMANDEM_SOAK_ROADMAP_INTERACTIVE=0 restores the old 8-row shape for
        // an A/B against it.
        let fieldInteractive = (ProcessInfo.processInfo.commandemEnv("SOAK_ROADMAP_INTERACTIVE") ?? "1") != "0"
        for i in 0..<soakRoadmapPhases {
            let status: String
            if fieldInteractive {
                // 130 done, then 18 now, 26 next, 6 later (the owner's census).
                let doneCount = max(0, soakRoadmapPhases - 50)
                if i < doneCount { status = "done" }
                else if i < doneCount + 18 { status = "now" }
                else if i < doneCount + 44 { status = "next" }
                else { status = "later" }
            } else {
                status = i >= soakRoadmapPhases - 3 ? "now" : (i >= soakRoadmapPhases - 8 ? "next" : "done")
            }
            manifest += "[[mission]]\n"
            // A subset of titles at FIELD scale: this repo's real roadmap has
            // twenty titles over 1KB (max 3,445 chars) -- the load behind the
            // 2026-08-12 open-roadmap instant freeze. Short titles alone let
            // the gate pass while the field froze (sixth omitted-load lesson).
            let filler = String(repeating: "recording what shipped, why it was shaped that way, and the honest remainder left behind; ", count: (ProcessInfo.processInfo.environment["COMMANDEM_SOAK_FAT_TITLES"] != "0" && i % 5 == 0) ? 24 : 1)
            manifest += "  title = \"Phase \(i): \(filler)\"\n"
            manifest += "  status = \"\(status)\"\n"
            // NOTES + TASKS, matching the owner's real manifest (the missing
            // variable behind the 2026-08-13 10:34Z field wedge: the seeded
            // manifest had titles only, so every row's note Text and the
            // active phases' task checklists -- real per-row layout the
            // owner's roadmap always carries -- never loaded in the gate).
            // Every phase gets a paragraph note (every 7th ~2KB, the owner's
            // decision-history style); now/next phases carry 4-task lists.
            let noteFiller = String(repeating: "decision history: what the sample showed, which mechanism was confirmed, what was traded and why it was safe to trade it; ", count: i % 7 == 0 ? 18 : 3)
            manifest += "  note = \"\(noteFiller)\"\n"
            if status != "done" {
                for t in 0..<4 {
                    manifest += "  [[mission.task]]\n"
                    manifest += "    title = \"task \(t): verify the \(t % 2 == 0 ? "gate" : "probe") result and record it\"\n"
                    manifest += "    done = \(t == 0)\n"
                }
            }
        }
        try? manifest.write(to: dir.appendingPathComponent("polaris.toml"),
                            atomically: true, encoding: .utf8)
        guard git(["init", "-q"]), git(["add", "-A"]),
              git(["-c", "commit.gpgsign=false", "commit", "-q", "-m", "base"])
        else { return nil }
        // Now dirty every file, so `git diff` matches a real mid-run tree
        // (bulk: full rewrites; cards: 3 separated small edits per file).
        for f in 0..<files {
            try? body(f, salt: "edited by the agent", editOnly: editedIdx).write(
                to: dir.appendingPathComponent("rules_\(f).go"), atomically: true, encoding: .utf8)
        }
        // COMMANDEM_SOAK_REPO_BROKEN=1: deliberately corrupt the repo config
        // (core.bare=true -- the exact damage a worktree mishap left on the
        // owner's checkout, 2026-08-13 08:06Z) so ERROR-PATH compositions get
        // gated too: every git command the panes shell fails, and the error
        // branches (Diff pane error card, status errors) are what mounts.
        // Untested error paths wedged once already; now they soak.
        if ProcessInfo.processInfo.commandemEnv("SOAK_REPO_BROKEN") == "1" {
            _ = git(["config", "core.bare", "true"])
        }
        return dir
    }

    /// One more agent-shaped edit: rewrite a single file so FSEvents fires and
    /// the Diff pane reloads. Off the main actor -- the harness must not spend
    /// main-thread time it is trying to measure.
    private static func editWorkRepo(_ step: Int) {
        guard let dir = workRepo else { return }
        let cards = diffShape == "cards"
        let files = cards ? cardsShapeFiles : workRepoFiles
        let funcs = cards ? cardsShapeFuncs : workRepoFuncs
        let f = step % files
        var out = "package rules\n\n// file \(f)\(cards ? "" : " rev \(step)")\n"
        for i in 0..<funcs {
            // cards: keep the small-hunks shape while churning (3 edited
            // funcs move per step); bulk: full rewrite as before.
            let edited = cards ? [5, 20, 35].contains(i) || i == step % funcs
                               : true
            out += "func check\(f)_\(i)(p Project) bool { // \(edited ? "edited by the agent rev \(step)" : "base")\n"
            out += "    return p.Bucket == BucketAttention && p.Urgency > \(i % 9)\n}\n"
        }
        try? out.write(to: dir.appendingPathComponent("rules_\(f).go"),
                       atomically: true, encoding: .utf8)
    }

    /// A CommandemProject VALUE for the work repo, decoded through the real
    /// Codable path so it is indistinguishable from a streamed one.
    /// Phases in the seeded manifest (field: commandem's roadmap is 142).
    /// 180 = the owner's real phase count (was 140). See the interactive-row
    /// shape note in prepareWorkRepo for why the census, not just the total,
    /// is what the gate had wrong.
    static let soakRoadmapPhases = 180

    /// Register soak-work in the THROWAWAY support dir's registry so the CLI
    /// (which the app shells for `roadmap --json`) can resolve it. The support
    /// dir is the harness's own; the user's registry is never touched.
    static func registerNamedProject(name: String, dir: String) -> Bool {
        guard let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] else { return false }
        let projects = URL(fileURLWithPath: support).appendingPathComponent("projects", isDirectory: true)
        try? FileManager.default.createDirectory(at: projects, withIntermediateDirectories: true)
        let slug = name.lowercased().replacingOccurrences(of: " ", with: "-")
        let entry = "name = \"\(name)\"\nworking_dir = \"\(dir)\"\n"
        return (try? entry.write(to: projects.appendingPathComponent("\(slug).toml"),
                                 atomically: true, encoding: .utf8)) != nil
    }

    static func namedProject(name: String, dir: String) -> CommandemProject? {
        let obj: [String: Any] = [
            "name": name, "working_dir": dir, "bucket": "active", "check_ok": true,
            "git": ["branch": "master", "dirty": false, "last_commit_subject": "field"],
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: obj) else { return nil }
        return try? JSONDecoder().decode(CommandemProject.self, from: data)
    }

    private static func registerWorkProject(dir: URL) -> Bool {
        guard let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] else { return false }
        let projects = URL(fileURLWithPath: support).appendingPathComponent("projects", isDirectory: true)
        try? FileManager.default.createDirectory(at: projects, withIntermediateDirectories: true)
        let entry = "name = \"\(workProjectName)\"\nworking_dir = \"\(dir.path)\"\n"
        return (try? entry.write(to: projects.appendingPathComponent("soak-work.toml"),
                                 atomically: true, encoding: .utf8)) != nil
    }

    private static func workProject(dir: URL) -> CommandemProject? {
        let obj: [String: Any] = [
            "name": workProjectName,
            "working_dir": dir.path,
            "bucket": "active",
            "check_ok": true,
            "git": ["branch": "master", "dirty": true,
                    "last_commit_subject": "base"],
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: obj) else { return nil }
        return try? JSONDecoder().decode(CommandemProject.self, from: data)
    }

    // MARK: - Synthetic agent streams (the concurrent-load class)

    /// Feed one NDJSON event into the chat through the REAL ingest function.
    /// Deliberately goes through `handle(_:)` rather than mutating state
    /// directly: that is what makes this load exercise the coalescer, the
    /// derived-state sync, and the observable mutations a real run drives.
    @MainActor
    static func emit(_ chat: CommandemChat, _ obj: [String: Any]) {
        guard let data = try? JSONSerialization.data(withJSONObject: obj) else { return }
        chat.handle(data)
    }

    /// Agent-shaped assistant prose. Markdown structure is deliberate: bullet
    /// lists and inline code make a row's view subtree DEEP, and the freeze's
    /// cost is per-cached-row graph fan-out, not per-character.
    private static func assistantBody(_ n: Int) -> String {
        // A FENCED CODE BLOCK is the point, not decoration. The freeze cost is
        // per-cached-row graph fan-out, and a real agent message is mostly code:
        // MarkdownText + SyntaxHighlight expand a block like this into hundreds
        // of styled Text nodes, so one such row contributes an order of
        // magnitude more graph than a prose bubble. A soak whose rows are three
        // lines of prose builds a graph far too small to reproduce the class --
        // measured: 6 streams of prose at 80 deltas/s did not stall the app,
        // pre-fix.
        //
        // MIXED, not uniform: only every third row carries the block. A real
        // transcript alternates prose, tool rows and code; seeding EVERY row
        // with a 40-line block builds a transcript heavier than any real one
        // and wedges the app on mount alone, which measures the harness rather
        // than the app.
        guard n % 3 == 0 else {
            return """
            Looked at phase \(n) and here is the plan:

            - `internal/rules` owns the bucket policy, so the change lands there
            - the verb stays thin (flags + printing), per the extraction rule
            - added a case to the e2e harness so the wiring is covered

            I will run the suite next and report the actual output.
            """
        }
        return """
        Looked at phase \(n) and here is the plan:

        - `internal/rules` owns the bucket policy, so the change lands there
        - the verb stays thin (flags + printing), per the extraction rule
        - added a case to the e2e harness so the wiring is covered

        ```go
        func recomputeBuckets(projects []Project) (att, act map[string]bool) {
            att = make(map[string]bool, len(projects))
            act = make(map[string]bool, len(projects))
            for _, p := range projects {
                switch p.Bucket {
                case BucketAttention:
                    att[p.Name] = true
                case BucketActive:
                    act[p.Name] = true
                default:
                    // quiet: neither set
                }
            }
            return att, act
        }

        // Suggest returns the one opinionated next step for a project.
        func Suggest(p Project) string {
            if p.PendingApprovals > 0 {
                return "answer the pending tool approval"
            }
            if p.Stalled {
                return "nudge the stalled session"
            }
            if !p.CheckOK {
                return "investigate the failing check"
            }
            return ""
        }
        ```

        I will run the suite next and report the actual output.
        """
    }

    /// A tool RESULT payload with the bulk a real one carries (a file read, a
    /// test run). Lands through `attachToolResult`, which mutates
    /// `messages[i].toolResult` in place -- an uncoalesced per-event write.
    private static func toolResultBody(_ n: Int) -> String {
        var lines: [String] = ["=== RUN   TestRecomputeBuckets/\(n)"]
        for i in 0..<24 {
            lines.append("    rules_test.go:\(120 + i): case \(i) bucket=attention urgency=\(i % 7) ok")
        }
        lines.append("--- PASS: TestRecomputeBuckets (0.0\(n % 9)s)")
        return lines.joined(separator: "\n")
    }

    /// Seed a transcript to a realistic DEPTH through the real replay path
    /// (historical message events, then `ready` -> reconcileHistory), so each
    /// stream's LazyVStack starts near its clamp instead of empty. The freeze
    /// scales with CACHED ROW COUNT, so an empty transcript would not reproduce.
    @MainActor
    private static func seedTranscript(_ chat: CommandemChat, rows: Int) {
        emit(chat, ["event": "hello", "schema_version": 1])
        emit(chat, ["event": "session", "session_id": "soak-\(UUID().uuidString)"])
        for i in 0..<rows {
            emit(chat, ["event": "message",
                        "role": i % 2 == 0 ? "user" : "assistant",
                        "historical": true,
                        "text": i % 2 == 0
                            ? "seeded turn \(i): keep going on the roadmap"
                            : assistantBody(i)])
        }
        emit(chat, ["event": "ready"])
    }

    /// Drive one chat with a continuous agent-shaped stream until `deadline`.
    ///
    /// Shape (matched to a real busy run): token-rate `delta` events, a tool
    /// row every ~1.5s with occasional back-to-back bursts (the code's own
    /// note says tools are the burst source), and a completed `message` at
    /// turn boundaries -- the event that flushes SYNCHRONOUSLY.
    @MainActor
    private static func driveStream(_ chat: CommandemChat,
                                    seed: Int,
                                    deadline: Date) -> Task<Void, Never> {
        Task { @MainActor in
            // BATCHED, not one continuation per delta. A real pump reads a
            // pipe CHUNK off-main and hops to main once per line in that
            // chunk, so many deltas land per scheduling slot. Posting one
            // MainActor continuation per delta instead (4 streams x 50/s =
            // ~200/s) is not that shape, and it loads the main queue with
            // harness scheduling that competes with RenderWatch's own
            // heartbeat -- the instrument the verdict depends on. Ticking at
            // a fixed 20Hz and emitting a batch keeps the events/second the
            // load is defined by while leaving the queue quiet.
            let tickHz = 20.0
            let perTick = max(1, Int((max(tokenRate, 1) / tickHz).rounded()))
            let gap = UInt64((1.0 / tickHz) * 1_000_000_000)
            let words = ["reading", "the", "manifest", "now", "and", "checking",
                         "`polaris.toml`", "for", "the", "check", "command", "--",
                         "then", "I", "will", "run", "the", "suite", "again."]
            var n = seed
            var sinceTool = 0
            var sinceTurn = 0
            while Date() < deadline, !Task.isCancelled {
                for _ in 0..<perTick {
                    emit(chat, ["event": "delta", "text": words[n % words.count] + " "])
                    n += 1
                }
                sinceTool += perTick
                sinceTurn += perTick

                // Tool row (coalesced through liveBuf/scheduleRender), with a
                // burst every so often -- a real turn calls several tools back
                // to back while editing a file.
                if sinceTool >= Int(tokenRate * 1.5) {
                    sinceTool = 0
                    let burst = (n % 4 == 0) ? 4 : 1
                    for b in 0..<burst {
                        emit(chat, ["event": "tool",
                                    "tool": ["Read", "Edit", "Bash", "Grep"][(n + b) % 4],
                                    "tool_id": "t\(n)-\(b)",
                                    "tool_input": "internal/rules/rules.go",
                                    "file_path": "/tmp/soak/internal/rules/rules.go"])
                        // Every real tool call is answered. The result lands via
                        // attachToolResult's in-place `messages[i]` write, which
                        // is NOT coalesced through liveBuf.
                        emit(chat, ["event": "tool_result",
                                    "tool_id": "t\(n)-\(b)",
                                    "text": toolResultBody(n + b)])
                    }
                }

                // Turn boundary: a USER message (the send echo) then the
                // completed assistant message. The user half was missing
                // until field wedge 22 (2026-08-13 11:19Z: the owner SENT a
                // prompt and main wedged 5.5s): the soak typed but never
                // sent, so the send-shaped transaction -- a non-historical
                // user message appending, which clears the New marker,
                // re-pins, scrolls, slides the budget window and rebuilds
                // the settled doc -- never ran in the gate. Every synthetic
                // turn now begins with one, which is also just what a real
                // conversation looks like. (chat.send() itself cannot run
                // under soak: no proxy stdin exists; this exercises the
                // SwiftUI half of the send through the real ingest.)
                if sinceTurn >= Int(tokenRate * 9) {
                    sinceTurn = 0
                    emit(chat, ["event": "message", "role": "user",
                                "text": "soak send \(n): keep going on the next phase"])
                    emit(chat, ["event": "message", "role": "assistant",
                                "text": assistantBody(n)])
                }
                try? await Task.sleep(nanoseconds: gap)
            }
        }
    }

    /// Re-publish the project list the way a `commandem stream` snapshot does
    /// while agents are RUNNING: several projects carry a `running_elapsed`
    /// that ticks, so `snap.projects != model.projects` is true every tick and
    /// the array reassigns (CommandemStream.swift's snapshot case), stamping
    /// `lastUpdated`.
    ///
    /// This half of the load is what the first version of the stream soak was
    /// missing: with no agent running, `projects` never reassigns, the window
    /// body never re-evaluates per tick, and the invalidation cascade the
    /// field freeze is made of simply never forms. A soak that streams chat
    /// text but leaves the model still is not this load class.
    /// Seconds between AGENT-PHASE transitions on the streaming projects. 0
    /// disables that half of the load.
    ///
    /// This is the load class the steady-state stream soak could not see, and
    /// the one the 2026-08-11 field capture was actually made of. Everything
    /// churnSnapshot changed before this was a field NO pane key reads, so the
    /// panes were never rebuilt -- the soak measured steady-state invalidation
    /// only. A real agent run instead moves `agent.phase` (planning ->
    /// executing -> awaiting-approval -> executing) and flips `check_ok` as
    /// checks re-run, and BOTH are in `paneKeyFields` -- so each transition
    /// reassigns the IsolatedHost rootView and REBUILDS the whole pane. When
    /// the pinned second pane is a Diff over a large working tree, that rebuild
    /// is the enormous composed-view-value update the capture shows.
    static var phaseSeconds: Double {
        ProcessInfo.processInfo.commandemEnv("SOAK_PHASE_SECONDS").flatMap(Double.init) ?? 8
    }

    /// The phases a run walks, in order. Real transitions, not noise: these are
    /// the `agents.AgentRun` phases the Go side emits.
    private static let agentPhases = ["executing", "awaiting-approval", "executing", "planning"]

    @MainActor
    private static func churnSnapshot(_ model: CommandemModel, tick: Int,
                                      phaseFor: Set<String> = [], phaseStep: Int = 0) {
        let enc = JSONEncoder()
        let dec = JSONDecoder()
        let runningCount = model.projects.count
        var out: [CommandemProject] = []
        out.reserveCapacity(model.projects.count)
        for (i, p) in model.projects.enumerated() {
            guard i < runningCount,
                  var obj = (try? enc.encode(p)).flatMap({
                      try? JSONSerialization.jsonObject(with: $0) as? [String: Any]
                  }) ?? nil
            else { out.append(p); continue }
            // Two DIFFERENT kinds of per-tick change, on purpose:
            //
            // (1) `running_elapsed` -- churn that renders NOWHERE. A fix may
            //     legitimately stop propagating it, and then this alone would
            //     make the soak green for the wrong reason.
            // (2) `last_action_summary` + `git.dirty` -- state the sidebar row
            //     DOES render, which genuinely changes while agents edit files.
            //     No fix can skip this one, so the load stays honest.
            obj["running_elapsed"] = "\(tick + i)s"
            obj["running_pid"] = 40000 + i
            obj["last_action_summary"] = "edited internal/rules/rules.go (\(tick + i))"
            // `dirty` stays TRUE and is not oscillated: while agents edit, a
            // repo is continuously dirty. Flipping it per tick is not a load
            // the app ever sees, and it made the Diff pane reload every second
            // -- the harness measuring itself. Only the commit subject moves,
            // and only every tenth tick, the way a real commit lands.
            var git = obj["git"] as? [String: Any] ?? [:]
            git["dirty"] = true
            if (tick / 10) > 0 {
                git["last_commit_subject"] = "perf(ui): bound stream invalidation \(tick / 10)"
            }
            obj["git"] = git
            // (3) The PANE-KEY half: an agent run's phase transitions plus the
            //     check flip that follows one. Applied only to the projects
            //     that are actually streaming, so the load stays the shape a
            //     real run has (the pinned pane's project is one of them) and
            //     not a fleet-wide storm no user ever sees.
            if phaseFor.contains(p.name) {
                let phase = agentPhases[phaseStep % agentPhases.count]
                obj["agent"] = ["task": "continue the roadmap", "phase": phase,
                                "run_id": "soak-run-\(phaseStep)"]
                obj["check_ok"] = (phaseStep % 2 == 0)
                obj["bucket"] = phase == "awaiting-approval" ? "attention" : "active"
            }
            guard let data = try? JSONSerialization.data(withJSONObject: obj),
                  let patched = try? dec.decode(CommandemProject.self, from: data)
            else { out.append(p); continue }
            out.append(patched)
        }
        if out != model.projects {
            model.projects = out
            model.lastUpdated = Date()
        }
    }

    @MainActor
    /// Seed a chat with a REALISTIC transcript before the soak loop runs.
    ///
    /// The synthetic churn appends one-line plain-text bubbles, which lay out
    /// almost for free. A field transcript is the opposite: agent replies are
    /// markdown, and MarkdownText expands bullet lists (an HStack per item),
    /// tables (TableGridLayout) and fenced code into their OWN nested stacks.
    /// That depth IS the load the 2026-08-11 detail:Chat wedge was made of --
    /// the auto-captured sample counted 905 StackLayout frames and ~835
    /// explicitAlignment frames with views=none, i.e. pure layout of an
    /// already-built tree, roughly the 60-row clamp times ~14 containers a row.
    ///
    /// A harness that seeds flat strings structurally cannot gate that, which
    /// is the same blind spot that let detail:Diff pass 3/3 while the field
    /// froze: the load a harness OMITS is the class it cannot gate. Rows are
    /// seeded to the clamp because the transcript scrolls to the last message
    /// on load, so every row above it is forced to lay out.
    static func preloadHeavyTranscript(_ chat: CommandemChat, rows: Int) {
        var seeded: [CommandemChat.ChatMessage] = []
        seeded.reserveCapacity(rows)
        for i in 0..<rows {
            if i % 2 == 0 {
                seeded.append(CommandemChat.ChatMessage(
                    role: "user",
                    text: "soak seed \(i): walk me through what changed and why it matters"))
                continue
            }
            // The three markdown shapes that each expand into nested stacks.
            let body = """
            Here is what I found in pass \(i):

            - **Root cause** -- the layout pass re-proposes sizes down the tree
            - **Blast radius** -- every row in the clamped window participates
            - **Fix** -- collapse the per-row container chain

            | file | change | risk |
            | --- | --- | --- |
            | ChatTranscriptViews.swift | flatten row | medium |
            | MarkdownText.swift | reuse layout | low |

            ```swift
            let rows = messages.suffix(maxVisibleCount)
            for row in rows { layout(row) }
            ```

            That leaves the remainder documented rather than silently dropped.
            """
            seeded.append(CommandemChat.ChatMessage(role: "assistant", text: body))
        }
        chat.messages.append(contentsOf: seeded)
    }

    static func run(model: CommandemModel) {
#if DEBUG
        guard !GuidedAppTestDriverSlice.enabled else { return }
        guard !OperationLiveFixture.active else { return }
#endif
        guard enabled, !hasRun, !PreviewReturnVerification.enabled, !AutoScrollLiveProbe.enabled,
              !ChatTabClickLiveProbe.enabled, !OptionSendLiveProbe.enabled,
              !ChatTabDragLiveProbe.enabled, !ChatTabCycleLiveProbe.enabled,
              !MacInteractionLiveProbe.enabled else { return }
        hasRun = true
        Task { @MainActor in
            func settle(_ s: Double) async {
                try? await Task.sleep(nanoseconds: UInt64(s * 1_000_000_000))
            }

            await settle(3.0) // window + first stream snapshot

            guard let win = mainWindow() else {
                log("FAIL(harness): no main window appeared")
                exit(2)
            }
            // The project list arrives from the `commandem stream` subprocess.
            // On a BUSY machine that subprocess can take well over the 3s
            // settle above, and the harness used to exit(2) on the spot -- so a
            // sweep run under load burned arms as "harness errors" rather than
            // measuring anything. Wait for it instead, and only give up after a
            // real deadline.
            var waitedForProjects = 0.0
            while model.projects.isEmpty, waitedForProjects < 30.0 {
                await settle(1.0); waitedForProjects += 1.0
            }
            guard !model.projects.isEmpty else {
                log("FAIL(harness): no projects loaded after \(Int(waitedForProjects))s (is the commandem CLI installed + registry populated?)")
                exit(2)
            }
            if waitedForProjects > 0 {
                log("note: waited \(Int(waitedForProjects))s for the project stream (busy machine)")
            }

            // Baseline the verdict inputs BEFORE the stress starts.
            let stormLog = ThemeStore.supportDir.appendingPathComponent("render_storms.log")
            let hangDir = ThemeStore.supportDir.appendingPathComponent("hang_samples")
            let logBase = (try? FileManager.default.attributesOfItem(atPath: stormLog.path)[.size]
                            as? UInt64).flatMap { $0 } ?? 0
            let hangBase = Set((try? FileManager.default.contentsOfDirectory(atPath: hangDir.path)) ?? [])

            // Calibration plant (docs/experiments/soak-vm-calibration-prereg.md): with
            // COMMANDEM_SOAK_PLANT=mainsleep the main thread blocks for 2.5 s at 10, 25 and
            // 40 s. The gate must read FAIL; inert unless the variable is set.
            if ProcessInfo.processInfo.environment["COMMANDEM_SOAK_PLANT"] == "mainsleep" {
                for at in [10.0, 25.0, 40.0] {
                    DispatchQueue.main.asyncAfter(deadline: .now() + at) {
                        log("soak plant: mainsleep blocked main 2.5s at +\(Int(at))s")
                        Thread.sleep(forTimeInterval: 2.5)
                    }
                }
            }

            // Admiral coupling study (Mission m-e1c2f028): its own fixed-screen run.
            let admiralCfg = AdmiralSoak.Config.current
            if admiralCfg.active || !admiralCfg.errors.isEmpty {
                await runAdmiralCoupling(model: model, config: admiralCfg, stormLog: stormLog,
                                         logBase: logBase, hangDir: hangDir, hangBase: hangBase)
                return
            }

            // Up to three projects, sidebar order (attention-ranked, so these
            // are the projects the user actually works -- populated chats).
            let targets = model.projects.prefix(max(3, streamCount)).map(\.name)
            log("targets: \(targets.joined(separator: ", ")) for \(Int(seconds))s")
            // Give every target a field-shaped transcript BEFORE the loop, so
            // the pane the harness switches to has real layout depth to chew
            // on rather than a handful of flat strings.
            let seedRows = Int(ProcessInfo.processInfo.environment["COMMANDEM_SOAK_SEED_ROWS"] ?? "") ?? 60
            if seedRows > 0 {
                for name in targets {
                    preloadHeavyTranscript(ChatRegistry.shared.chat(for: name), rows: seedRows)
                }
                log("seeded \(seedRows) markdown rows per chat (list/table/code) across \(targets.count) projects")
            }

            // The work repo + its project, injected BEFORE the harness takes
            // ownership of the list so the real stream never deletes it.
            //
            // COMMANDEM_SOAK_SECOND picks the second-pane composition:
            //   diff (default) -- pin the Diff pane to soak-work (the original
            //     gate: agent edits stream through FSEvents into a large diff).
            //   roadmap -- the FIELD composition every 2026-08-11/12 wedge
            //     happened under: chat primary for soak-work + the roadmap
            //     COMPANION (140 phases) as the second pane. The Diff pin
            //     REPLACED the companion (secondaryContent wins over it), which
            //     is why the soak had never laid out a big roadmap at all.
            let secondMode = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_SECOND"] ?? "diff"

            // FIELD ARM (COMMANDEM_SOAK_FIELD_DIR=/path, optional _NAME): soak
            // against a REAL project instead of the seeded fixture. Exists
            // because the fixture arms have now missed the same wedge twice:
            // the 180-phase seed passed 3/3 on 2026-08-21 while the owner's
            // actual roadmap froze the app 6-11s after every companion mount.
            // The throwaway support dir scopes the REGISTRY but not ~/.claude,
            // so navigating to the real project loads its real roadmap, real
            // ROADMAP.md, real milestones/dues, AND its real chat transcript
            // -- the composition no fixture has managed to fake. Chat spawn is
            // still suppressed under soak: zero cloud spend, read-only replay.
            let fieldDir = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_FIELD_DIR"]
            let fieldName = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_FIELD_NAME"] ?? "field-project"
            if let fieldDir {
                guard registerNamedProject(name: fieldName, dir: fieldDir) else {
                    log("FAIL(harness): could not register field project \(fieldName)")
                    exit(2)
                }
                if let fp = namedProject(name: fieldName, dir: fieldDir) {
                    model.projects.append(fp)
                    ownsProjects = true
                }
                model.navigate(to: fieldName)
                await settle(3.0) // companion mount + REAL roadmap/health/transcript load
                log("field mode: \(fieldName) (\(fieldDir)) selected; companion + real data loading")
            }
            if editSeconds > 0, let dir = prepareWorkRepo(), let wp = workProject(dir: dir) {
                workRepo = dir
                model.projects.append(wp)
                ownsProjects = true
                if secondMode == "roadmap" {
                    // The companion resolves via the CLI, so soak-work must be
                    // in the throwaway registry -- and a silent resolve failure
                    // would un-gate the run, so refuse loudly instead.
                    guard registerWorkProject(dir: dir) else {
                        log("FAIL(harness): could not register soak-work for roadmap mode")
                        exit(2)
                    }
                    model.navigate(to: workProjectName)
                    await settle(2.0) // companion mount + roadmap --json load
                    log("roadmap companion mode: soak-work selected, \(soakRoadmapPhases)-phase manifest")
                } else {
                    // Pin the SECOND pane to it. The pin default is no longer
                    // Diff (owner feedback 2026-08-14: pinDefaultTab is
                    // Roadmap/Chat), so the harness sets the Diff tab
                    // EXPLICITLY after pinning -- the diff gate deliberately
                    // wants the composition the default no longer produces.
                    model.navigate(to: workProjectName)
                    await settle(1.0)
                    model.pendingWindowCommand = "toggleSecondPane"
                    await settle(0.5)
                    ChatRegistry.shared.viewState(for: workProjectName, secondary: true).tab = .diff
                    await settle(1.0) // let the Diff pane mount + first git diff land
                    log("pinned Diff pane to \(workProjectName) (\(dir.path)), editing every \(editSeconds)s")
                }
            }

            // In roadmap mode soak-work IS the primary: its chat streams and
            // receives the typing, with the 140-phase companion laying out
            // beside it -- the field composition, not an approximation of it.
            let primary = fieldDir != nil ? fieldName
                        : (secondMode == "roadmap" ? workProjectName : targets[0])
            if secondMode == "roadmap" {
                preloadHeavyTranscript(ChatRegistry.shared.chat(for: workProjectName),
                                       rows: Int(ProcessInfo.processInfo.environment["COMMANDEM_SOAK_SEED_ROWS"] ?? "") ?? 60)
            }
            model.navigate(to: primary)
            await settle(1.5) // pane mount + transcript preload

            // Concurrent synthetic streams: the load class the field freeze
            // came from (several live chats at token rate). Seeded to a
            // realistic transcript depth first, because the cost being probed
            // is per-cached-row graph invalidation.
            var streams: [Task<Void, Never>] = []
            if streamCount > 0 {
                // Roadmap mode: the MOUNTED chat must be one of the streams --
                // an idle user with a streaming mounted pane is the exact field
                // state the 2026-08-12 wedges happened in.
                let streaming = fieldDir != nil
                    ? [fieldName] + Array(targets.prefix(streamCount - 1))
                    : (secondMode == "roadmap"
                       ? [workProjectName] + Array(targets.prefix(streamCount - 1))
                       : Array(targets.prefix(streamCount)))
                for name in streaming {
                    seedTranscript(ChatRegistry.shared.chat(for: name), rows: 60)
                }
                await settle(1.0) // let the seeded replay settle
                let deadline = Date().addingTimeInterval(seconds)
                for (i, name) in streaming.enumerated() {
                    streams.append(driveStream(ChatRegistry.shared.chat(for: name),
                                               seed: i * 7, deadline: deadline))
                }
                log("streaming \(streaming.count) concurrent chats at ~\(Int(tokenRate)) deltas/s each: \(streaming.joined(separator: ", "))")
            }
            // Pin the second pane (Chat | Diff for the same project): two live
            // ProjectDetailView hosts is the composition the field freezes had.
            // Skipped when the work repo already claimed the pane above. Diff
            // set explicitly since the pin default changed (2026-08-14).
            if workRepo == nil {
                model.pendingWindowCommand = "toggleSecondPane"
                await settle(0.5)
                ChatRegistry.shared.viewState(for: primary, secondary: true).tab = .diff
                await settle(0.5)
            }

            if !(win.firstResponder is NSTextView) {
                // The composer normally takes focus on project switch. If it
                // did not, key events would land elsewhere -- fall back to the
                // draft path (the same binding external draft pushes use) and
                // SAY so rather than silently soaking nothing.
                log("note: first responder is not a text view; typing will use the draft fallback")
            }

            // SCROLL: the owner's most reliable field trigger, and the load
            // this harness omitted for five weeks. Started here so it runs for
            // the whole measured window beside the typing and streaming churn.
            var scrollTask: Task<Void, Never>?
            if scrollEnabled {
                let svs = scrollViews(in: win)
                log("scroll: driving \(svs.count) scroll view(s), largest \(Int(svs.first?.bounds.width ?? 0))x\(Int(svs.first?.bounds.height ?? 0))")
                scrollTask = driveScroll(win: win, deadline: Date().addingTimeInterval(seconds))
            } else {
                log("scroll: DISABLED (COMMANDEM_SOAK_SCROLL=0) -- this arm omits the owner's primary trigger")
            }

            // PLAN ARM (COMMANDEM_SOAK_PLAN=1): keep the Plan work pane open for
            // the measured window, on the deterministic 1,522-Mission fixture
            // (PlanLoadFixture, the preview path: no CLI, no poll), so the soak
            // gates Plan's render and layout cost beside the typing, churn and
            // diff load. Selecting a project closes the pane, and the rotation
            // above selects one every ~15s, so the open command is re-issued
            // every 5s (re-opening the pane that is up keeps its handlers).
            // While Plan is up the chat composer is not on screen, so typing
            // takes the draft fallback below. Off by default; changes nothing
            // else about what passes.
            let planEnabled = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_PLAN"] == "1"
            var lastPlan = -100.0
            if planEnabled {
                // COMMANDEM_SOAK_PLAN_MODE=Timeline opens the pane on the
                // deadline Timeline over the dated fixture (Mission m-3dcd3ddc).
                let planMode = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_PLAN_MODE"]
                RoadmapBoardView.harnessPlanMode = planMode
                RoadmapBoardView.harnessCards = planMode == "Timeline"
                    ? PlanLoadFixture.timelineMissions() : PlanLoadFixture.missions()
                log("plan: mode \(planMode ?? "default")")
                log("plan: ARMED (COMMANDEM_SOAK_PLAN=1) -- fixture \(RoadmapBoardView.harnessCards?.count ?? 0) Missions, pane re-opened every 5s")
            }

            // BRIDGE ARM (COMMANDEM_SOAK_BRIDGE=1, Mission m-fd46e6ce): keep the
            // Bridge dashboard open on the crowded fixture (30 waiting, 60 runs,
            // 5 squadrons, 50 Fleet projects) so the soak gates its render and
            // layout cost beside the typing and churn. Same 5s re-open as Plan.
            let bridgeEnabled = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_BRIDGE"] == "1"
            var lastBridge = -100.0
            if bridgeEnabled {
                BridgePaneView.harnessInput = BridgeFixtures.dashboardCrowded
                log("bridge: ARMED (COMMANDEM_SOAK_BRIDGE=1) -- crowded fixture, \(BridgeFixtures.dashboardCrowded.fleet?.count ?? 0) projects, pane re-opened every 5s")
            }

            let corpus = Array("the quick brown fox fixes layout depth over and over ")
            var ci = 0
            var elapsed = 0.0
            var lastSwitch = 0.0
            var lastBg = 0.0
            var lastActive = 0.0
            var lastSnap = 0.0
            var snapTick = 0
            var current = 0
            var lastPhase = 0.0
            var phaseStep = 0
            var lastEdit = 0.0
            var lastShape = 0.0
            var editStep = 0
            // The projects a synthetic run is "executing" in: the streaming
            // set, which includes targets[0] -- the project the second pane is
            // pinned to. That pairing is the field composition exactly.
            let phaseProjects: Set<String> = phaseSeconds > 0
                ? Set(targets.prefix(max(streamCount, 1))) : []

            while elapsed < seconds {
                // Burst of 4-6 chars at ~40ms, then a human pause: ~8-12/s.
                let burst = 4 + Int(elapsed) % 3
                for _ in 0..<burst {
                    if win.firstResponder is NSTextView {
                        type(corpus[ci % corpus.count], into: win)
                    } else {
                        // Draft fallback: append through the chat's draft
                        // hand-off (the pendingDraft path the roadmap "work on
                        // it" buttons use) so SwiftUI still sees per-keystroke
                        // state changes.
                        let chat = ChatRegistry.shared.chat(for: targets[current])
                        chat.pendingDraft = (chat.pendingDraft ?? "") + String(corpus[ci % corpus.count])
                    }
                    ci += 1
                    await settle(0.04)
                    elapsed += 0.04
                }
                await settle(0.3)
                elapsed += 0.3

                if planEnabled, elapsed - lastPlan >= 5.0 {
                    lastPlan = elapsed
                    model.pendingWindowCommand = WorkPane.plan.command
                }
                if bridgeEnabled, elapsed - lastBridge >= 5.0 {
                    lastBridge = elapsed
                    model.queueWindowCommand(WorkPane.bridge.command, because: "bridge-soak")
                }

                // Snapshot churn at the real stream cadence (default 3s), the
                // other half of the concurrent-agent load.
                if !phaseProjects.isEmpty, elapsed - lastPhase >= phaseSeconds {
                    lastPhase = elapsed
                    phaseStep += 1
                }
                // The agent's file edits: FSEvents -> the pinned Diff pane
                // reloads a fresh large diff, mid-stream. Written OFF main so
                // the harness's own I/O never lands in the measurement.
                if workRepo != nil, elapsed - lastEdit >= editSeconds {
                    lastEdit = elapsed
                    editStep += 1
                    let s = editStep
                    Task.detached(priority: .utility) { editWorkRepo(s) }
                }
                // KNOB VALIDATION FEED. `wedgeShapeSummary` (painted= /
                // windowCost=) is otherwise emitted ONLY on a wedge, so a
                // CLEAN arm reports nothing about its painted window -- which
                // makes a content-lever sweep unvalidatable exactly where it
                // matters (the arms that did not wedge). Sampling it on a
                // timer means every arm, wedged or not, carries evidence that
                // its knob moved the variable. The seed-sweep lesson, wired in
                // rather than remembered.
                if elapsed - lastShape >= 20.0 {
                    lastShape = elapsed
                    log("shape@\(Int(elapsed))s: " + ChatRegistry.shared.wedgeShapeSummary())
                }
                if streamCount > 0, elapsed - lastSnap >= 1.0 {
                    lastSnap = elapsed
                    snapTick += 1
                    churnSnapshot(model, tick: snapTick,
                                  phaseFor: phaseProjects, phaseStep: phaseStep)
                }

                // With the stream drivers running, chat churn arrives through
                // the REAL ingest path above. Without them (SOAK_STREAMS=0)
                // fall back to the original coarse append, so the typing-only
                // regression the harness first shipped for stays covered.
                if streamCount == 0 {
                    if elapsed - lastBg >= 0.4 {
                        lastBg = elapsed
                        for (i, name) in targets.enumerated() where i != current {
                            let chat = ChatRegistry.shared.chat(for: name)
                            chat.messages.append(CommandemChat.ChatMessage(
                                role: "assistant",
                                text: "soak churn \(Int(elapsed * 10)): background stream text long enough to lay out as a real bubble row."))
                        }
                    }
                    if elapsed - lastActive >= 2.0 {
                        lastActive = elapsed
                        let chat = ChatRegistry.shared.chat(for: targets[current])
                        chat.messages.append(CommandemChat.ChatMessage(
                            role: "assistant",
                            text: "soak live \(Int(elapsed)): a visible transcript row appended while the user is mid-keystroke, the exact overlap the 2026-08-09 capture froze in."))
                    }
                }
                // Rotate projects every ~15s (the "across 3 projects" shape).
                // Roadmap mode holds the field composition steady instead:
                // rotating away would unmount the companion mid-measurement.
                if secondMode != "roadmap", targets.count > 1, elapsed - lastSwitch >= switchSeconds {
                    lastSwitch = elapsed
                    current = (current + 1) % targets.count
                    model.navigate(to: targets[current])
                    await settle(1.0)
                    elapsed += 1.0
                }
            }

            for s in streams { s.cancel() }
            scrollTask?.cancel()

            // KNOB VALIDATION, before any outcome is read. A scroll arm that
            // never moved a clip view measured the NON-scroll composition under
            // a scroll label, which is exactly how this campaign banked two
            // invalid sweeps. Fail the arm rather than report its rate.
            if scrollEnabled {
                log("scroll: \(scrollEventsSent) events, \(Int(scrollMovedPx))px of clip-view movement"
                    + (scrollUsedFallback ? " [FELL BACK to programmatic bounds scroll -- weaker proxy, incremental exposure NOT reproduced]" : " [real scroll-wheel event path]"))
                if scrollMovedPx < 500 {
                    log("FAIL(harness): scroll knob did not move the variable (\(Int(scrollMovedPx))px). Refusing to report this arm.")
                    exit(3)
                }
            }

            // Let any in-flight wedge finish being serviced + logged (the
            // heartbeat logs a STALL only when main answers again).
            await settle(3.0)

            // Verdict.
            var failures: [String] = []
            if let data = FileHandle(forReadingAtPath: stormLog.path).flatMap({ h -> Data? in
                defer { try? h.close() }
                try? h.seek(toOffset: logBase)
                return try? h.readToEnd()
            }), let text = String(data: data, encoding: .utf8) {
                for line in text.split(separator: "\n")
                where line.contains("STALL") || line.contains("HANG") || line.contains("STORM") {
                    failures.append(String(line))
                }
            }
            let hangNow = Set((try? FileManager.default.contentsOfDirectory(atPath: hangDir.path)) ?? [])
            for f in hangNow.subtracting(hangBase).sorted() {
                let text = (try? String(contentsOf: hangDir.appendingPathComponent(f),
                                        encoding: .utf8)) ?? ""
                failures.append("new hang sample: \(f) [\(SampleQuality.classify(text).label)]")
            }

            // FOLLOW-MODE CHURN, printed on BOTH verdict paths (a wedged arm's
            // number is the one that matters most, and the PASS-only census
            // would have hidden exactly that). This is the measurement that
            // decides whether the atBottom sentinel is a real mechanism: the
            // layout probe measured its @State write at +8.7% but engaged it
            // only 4 times, so the frequency here is what makes that
            // percentage interpretable or irrelevant.
            log("follow churn over \(Int(seconds))s: \(RenderWatch.FollowChurn.line())")
            // Pane REMOUNTS over the run. A keyed host is supposed to reassign
            // rarely; a rate here IS the finding, and it is the one number that
            // separates "a remount happened to precede the wedge" from "this
            // pane is remounting constantly".
            log("host reassigns over \(Int(seconds))s: \(HostReassignLog.tallyReport())")
            // The companion-flicker hypothesis (owner report 2026-10-29,
            // coordinator follow-up same day): a nonzero retainedFallback
            // together with a correlated freshMounts count is the convicting
            // signal; both staying flat/zero is the refuting one. Content-free
            // (counts only -- no project/scope identity).
            log("companion resolution over \(Int(seconds))s: \(CompanionResolutionDiagnostics.describe())")
            log("resizable fresh mounts over \(Int(seconds))s: \(ResizableSectionsFreshMountDiagnostics.describe())")

            if failures.isEmpty {
                // The rate census: every soak doubles as a measurement of which
                // views evaluate how often under field-shaped load (see evalReport).
                log("evals over \(Int(seconds))s: " + RenderWatch.evalReport(top: 40))
                // The accessibility-request total for the run: "was anything
                // traversing this app at all?" answered by count, not inference.
                log("ax requests over \(Int(seconds))s: \(AXQueryCounter.lifetime) total")
                // WHICH response is expensive -- the measurement that aims a fix
                // at a specific responder instead of at "we have too much stuff".
                log("ax per-method: " + AXQueryCounter.methodReport())
                log("PASS: \(Int(seconds))s of typing + churn across \(targets.count) projects, no STALL/HANG/STORM")
                exit(0)
            } else {
                log("FAIL: the soak reproduced main-thread trouble:")
                for f in failures { log("  \(f)") }
                exit(1)
            }
        }
    }
}

/// Classifies a `sample` capture by whether its MAIN-THREAD stack is actually
/// diagnostic.
///
/// Why this exists, from getting it wrong: `captureSelfSample` spawns
/// /usr/bin/sample only once the HANG tier trips (5s in), and sample itself
/// takes time to attach and then integrates over a window. A wedge that ends
/// shortly after -- the 2026-08-11 soak logged "HANG unresponsive 5.8s"
/// followed by "recovered after 5.9s" in the SAME second -- is therefore
/// captured mostly AFTER it ended, and the resulting file shows main parked in
/// __CFRunLoopServiceMachPort / mach_msg2_trap.
///
/// Read naively, that idle stack looks like proof the HANG was spurious. It is
/// not: a main-queue block cannot go 5.8s unserviced while main is genuinely
/// idle, so the HANG was real and only the SAMPLE was late. Acting on that
/// misreading costs a debugging cycle (it cost one here), so the soak now
/// labels each capture instead of leaving the next reader to infer it.
///
/// This deliberately does NOT change pass/fail. An unresponsive main thread is
/// a failure whether or not the sampler caught the stack in time; the label
/// grades the EVIDENCE, not the verdict. The captures worth opening are the
/// "stall-" ones, which the STALL tier takes mid-wedge at 1s.
enum SampleQuality {
    case diagnostic     // main was busy: the stack names the wedge
    case postRecovery   // main idle: sampled after the wedge ended
    case unknown        // no main-thread section found

    var label: String {
        switch self {
        case .diagnostic: return "diagnostic: main busy, stack names the wedge"
        case .postRecovery: return "NOT diagnostic: sampled after recovery (main idle) -- read a 'stall-' capture instead"
        case .unknown: return "unreadable: no main-thread section"
        }
    }

    /// Parse the main-thread block and decide whether it is parked in the run
    /// loop. Counting beats keyword-matching: a busy stack often still CONTAINS
    /// a mach_msg frame somewhere, so the test is whether the idle wait
    /// dominates the thread's own sample total.
    static func classify(_ sample: String) -> SampleQuality {
        let lines = sample.split(separator: "\n", omittingEmptySubsequences: false)
        guard let startIdx = lines.firstIndex(where: { SampleThreadHeader.isMain(String($0)) })
        else { return .unknown }
        guard let total = leadingCount(lines[startIdx]), total > 0 else { return .unknown }
        var idle = 0
        for i in (startIdx + 1)..<lines.count {
            let l = lines[i]
            // Stop at the next thread header.
            if SampleThreadHeader.label(in: String(l)) != nil
                || l.trimmingCharacters(in: .whitespaces).hasPrefix("Binary Images:") { break }
            if l.contains("__CFRunLoopServiceMachPort"), let c = leadingCount(l) {
                idle = max(idle, c)
            }
        }
        return idle * 2 > total ? .postRecovery : .diagnostic
    }

    /// The sample-count prefix of a call-graph line, ignoring the tree glyphs
    /// (`+ ! : |`) that indent it.
    static func leadingCount(_ line: Substring) -> Int? {
        var digits = ""
        for ch in line {
            if ch.isNumber { digits.append(ch) }
            else if ch == " " || ch == "+" || ch == "!" || ch == ":" || ch == "|" {
                if !digits.isEmpty { break }
            } else { return nil }
        }
        return Int(digits)
    }
}
