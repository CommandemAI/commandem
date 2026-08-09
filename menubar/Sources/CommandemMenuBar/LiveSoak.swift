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
//   - PASS/FAIL is deterministic: any new STALL/HANG/STORM line in
//     render_storms.log, or any new hang_samples/ file, fails the run and is
//     printed. Exit 0 pass, 1 fail, 2 harness error.
//
// WHAT IT CANNOT SEE (honesty, same as the other harnesses): real claude
// streaming enters through the NDJSON proxy off-main and coalesces via
// liveBuf/flushRender; the synthesized churn appends whole messages at a
// similar cadence but does not exercise the proxy pipe itself. Sessions are
// NEVER started (CommandemChat.start is a no-op under soak) -- zero cloud
// spend, so refusal/stream-error paths stay uncovered here. Transcript
// PRELOADS still happen (cache/disk), so rows are realistic.
enum LiveSoak {
    static var enabled: Bool {
        ProcessInfo.processInfo.commandemEnv("SOAK").map { !$0.isEmpty } ?? false
    }
    static var seconds: Double {
        ProcessInfo.processInfo.commandemEnv("SOAK_SECONDS").flatMap(Double.init) ?? 90
    }

    private static var hasRun = false

    private static func log(_ s: String) {
        FileHandle.standardError.write("commandem-soak: \(s)\n".data(using: .utf8) ?? Data())
    }

    private static func mainWindow() -> NSWindow? {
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

    @MainActor
    static func run(model: CommandemModel) {
        guard enabled, !hasRun else { return }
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
            guard !model.projects.isEmpty else {
                log("FAIL(harness): no projects loaded (is the commandem CLI installed + registry populated?)")
                exit(2)
            }

            // Baseline the verdict inputs BEFORE the stress starts.
            let stormLog = ThemeStore.supportDir.appendingPathComponent("render_storms.log")
            let hangDir = ThemeStore.supportDir.appendingPathComponent("hang_samples")
            let logBase = (try? FileManager.default.attributesOfItem(atPath: stormLog.path)[.size]
                            as? UInt64).flatMap { $0 } ?? 0
            let hangBase = Set((try? FileManager.default.contentsOfDirectory(atPath: hangDir.path)) ?? [])

            // Up to three projects, sidebar order (attention-ranked, so these
            // are the projects the user actually works -- populated chats).
            let targets = model.projects.prefix(3).map(\.name)
            log("targets: \(targets.joined(separator: ", ")) for \(Int(seconds))s")

            model.navigate(to: targets[0])
            await settle(1.5) // pane mount + transcript preload
            // Pin the second pane (Chat | Diff for the same project): two live
            // ProjectDetailView hosts is the composition the field freezes had.
            model.pendingWindowCommand = "toggleSecondPane"
            await settle(1.0)

            if !(win.firstResponder is NSTextView) {
                // The composer normally takes focus on project switch. If it
                // did not, key events would land elsewhere -- fall back to the
                // draft path (the same binding external draft pushes use) and
                // SAY so rather than silently soaking nothing.
                log("note: first responder is not a text view; typing will use the draft fallback")
            }

            let corpus = Array("the quick brown fox fixes layout depth over and over ")
            var ci = 0
            var elapsed = 0.0
            var lastSwitch = 0.0
            var lastBg = 0.0
            var lastActive = 0.0
            var current = 0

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

                // Background streaming stand-in: append a message to each
                // NON-visible target's chat every ~400ms (the multi-live-chat
                // churn that triggered the field freeze).
                if elapsed - lastBg >= 0.4 {
                    lastBg = elapsed
                    for (i, name) in targets.enumerated() where i != current {
                        let chat = ChatRegistry.shared.chat(for: name)
                        chat.messages.append(CommandemChat.ChatMessage(
                            role: "assistant",
                            text: "soak churn \(Int(elapsed * 10)): background stream text long enough to lay out as a real bubble row."))
                    }
                }
                // The visible chat streams too, at turn-ish cadence.
                if elapsed - lastActive >= 2.0 {
                    lastActive = elapsed
                    let chat = ChatRegistry.shared.chat(for: targets[current])
                    chat.messages.append(CommandemChat.ChatMessage(
                        role: "assistant",
                        text: "soak live \(Int(elapsed)): a visible transcript row appended while the user is mid-keystroke, the exact overlap the 2026-08-09 capture froze in."))
                }
                // Rotate projects every ~15s (the "across 3 projects" shape).
                if targets.count > 1, elapsed - lastSwitch >= 15 {
                    lastSwitch = elapsed
                    current = (current + 1) % targets.count
                    model.navigate(to: targets[current])
                    await settle(1.0)
                    elapsed += 1.0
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
                failures.append("new hang sample: \(f)")
            }

            if failures.isEmpty {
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
