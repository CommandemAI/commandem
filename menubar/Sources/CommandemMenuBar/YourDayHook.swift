#if DEBUG
import AppKit
import Foundation

/// App-side test hook for `make your-day` (scripts/your-day.sh, the
/// YourDayTests target). It lets an out-of-process suite drive the REAL
/// assembled app without Accessibility: the suite drops a JSON command file in
/// `<support>/your-day/inbox/`, this hook runs it on the main actor and writes
/// `<support>/your-day/outbox/<id>.json` plus a fresh `state.json`.
///
/// Inert unless ALL of: a DEBUG build, COMMANDEM_YOUR_DAY=1, the live-harness
/// marker (COMMANDEM_LIVE_SNAPSHOT, which also isolates prefs and bypasses the
/// singleton locks) and an explicit COMMANDEM_SUPPORT_DIR. The owner's installed
/// release app compiles none of this.
///
/// Flow lanes add actions with `YourDayHook.register(name) { params, model in ... }`
/// and call their own registration function from `registerBuiltins()` below
/// (one line per lane, so merges stay trivial). Built-ins: ping, state,
/// selectProject, addTab, selectTab, sendMessage, setDefault, quit.
@MainActor
enum YourDayHook {
    nonisolated static let enabled: Bool = {
        let env = ProcessInfo.processInfo.environment
        return env["COMMANDEM_YOUR_DAY"] == "1"
            && !(env["COMMANDEM_LIVE_SNAPSHOT"] ?? "").isEmpty
            && !(env["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }()

    struct Outcome {
        var ok: Bool
        var detail: String = ""
        var data: [String: Any] = [:]
        static func fail(_ detail: String) -> Outcome { Outcome(ok: false, detail: detail) }
    }
    typealias Handler = (_ params: [String: Any], _ model: CommandemModel) async -> Outcome

    private static var handlers: [String: Handler] = [:]
    private static var started = false
    private static var seenCards: [[String: String]] = []

    static func register(_ name: String, _ handler: @escaping Handler) { handlers[name] = handler }

    static var root: URL {
        URL(fileURLWithPath: ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] ?? "/nonexistent")
            .appendingPathComponent("your-day", isDirectory: true)
    }

    /// Called from the CommandemChat approval-card setter: every card the
    /// owner would have been shown, whether or not it is still pending.
    static func noteApprovalCard(project: String, tool: String, preview: String, floor: Bool) {
        guard enabled else { return }
        seenCards.append(["project": project, "tool": tool, "preview": String(preview.prefix(200)),
                          "floor": floor ? "true" : "false", "ts": isoNow()])
    }

    static func start(model: CommandemModel) {
        guard enabled, !started else { return }
        started = true
        let fm = FileManager.default
        for sub in ["inbox", "outbox"] {
            try? fm.createDirectory(at: root.appendingPathComponent(sub), withIntermediateDirectories: true)
        }
        registerBuiltins()
        registerLanes()
        // Owner decision 2026-11-17: Midnight for every demo and capture.
        if let midnight = ThemeCatalog.all.first(where: { $0.id == "midnight" }) { ThemePrefs.apply(midnight) }
        write(["pid": ProcessInfo.processInfo.processIdentifier, "ts": isoNow()], to: root.appendingPathComponent("ready.json"))
        // .common mode: the poll must keep running while a menu is tracking
        // (event-tracking mode), or chooseMenuItem could never be processed.
        let timer = Timer(timeInterval: 0.2, repeats: true) { _ in
            MainActor.assumeIsolated { poll(model: model) }
        }
        RunLoop.main.add(timer, forMode: .common)
        FileHandle.standardError.write(Data("commandem-your-day: hook ready (\(root.path))\n".utf8))
    }

    private static var inFlight = Set<String>()

    private static func poll(model: CommandemModel) {
        let inbox = root.appendingPathComponent("inbox")
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: inbox.path) else { return }
        for name in names.sorted() where name.hasSuffix(".json") && !inFlight.contains(name) {
            let url = inbox.appendingPathComponent(name)
            guard let data = try? Data(contentsOf: url),
                  let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let action = obj["action"] as? String else { continue }
            inFlight.insert(name)
            try? FileManager.default.removeItem(at: url)
            let id = (obj["id"] as? String) ?? String(name.dropLast(5))
            let params = obj["params"] as? [String: Any] ?? [:]
            Task { @MainActor in
                let outcome: Outcome
                if let handler = handlers[action] { outcome = await handler(params, model) }
                else { outcome = .fail("unknown action \(action)") }
                var out: [String: Any] = ["id": id, "action": action, "ok": outcome.ok,
                                          "detail": outcome.detail, "data": outcome.data, "ts": isoNow()]
                out["state"] = snapshot(model: model)
                write(out, to: root.appendingPathComponent("outbox/\(id).json"))
                write(snapshot(model: model), to: root.appendingPathComponent("state.json"))
                inFlight.remove(name)
            }
        }
    }

    // MARK: built-ins

    private static func registerBuiltins() {
        register("ping") { _, _ in Outcome(ok: true, detail: "pong") }
        register("state") { _, _ in Outcome(ok: true) }
        register("selectProject") { params, model in
            guard let p = params["project"] as? String else { return .fail("project required") }
            model.pendingWindowCommand = "yourDay:selectProject:" + p
            return await waitConsumed(model)
        }
        register("addTab") { params, _ in
            guard let p = params["project"] as? String else { return .fail("project required") }
            let st = ChatTabStore.addTab(to: ChatRegistry.storageKey(for: p))
            return Outcome(ok: true, data: ["ids": st.ids, "selected": st.selected])
        }
        register("selectTab") { params, _ in
            guard let p = params["project"] as? String, let id = params["id"] as? Int else { return .fail("project and id required") }
            let st = ChatTabStore.select(id, in: ChatRegistry.storageKey(for: p))
            return Outcome(ok: true, data: ["ids": st.ids, "selected": st.selected])
        }
        register("sendMessage") { params, model in
            guard let p = params["project"] as? String, let text = params["text"] as? String else {
                return .fail("project and text required")
            }
            let agent = params["agent"] as? String ?? "claude"
            let mode = params["mode"] as? String ?? "default"
            let tab = params["tab"] as? Int ?? 0
            let key = tab == 0 ? ChatRegistry.storageKey(for: p) : ChatRegistry.chatTabKey(paneKey: ChatRegistry.storageKey(for: p), tab: tab)
            let chat = ChatRegistry.shared.chat(project: p, key: key, agent: agent)
            // The mounted pane owns starting its chat (it also stamps controlKey,
            // which its reattach guard compares). A chat started behind its back
            // is treated as a different conversation and restarted once the turn
            // ends or after 30 s, which would mask the stuck-turn safety net.
            // Give the pane a chance first; start it ourselves only as a fallback.
            let paneStart = Date().addingTimeInterval(15)
            while !chat.isRunning, Date() < paneStart { try? await Task.sleep(nanoseconds: 100_000_000) }
            if !chat.isRunning {
                chat.start(commandemPath: model.commandemPath, project: p, mode: mode,
                           resume: params["resume"] as? String, agent: agent)
            }
            let deadline = Date().addingTimeInterval(30)
            while !chat.isRunning, Date() < deadline { try? await Task.sleep(nanoseconds: 100_000_000) }
            guard chat.isRunning else { return .fail("chat did not start: \(chat.lastError ?? "no error")") }
            // A lane is live once the provider session is known; say so in the
            // app's own log so a suite can wait on it (and kill the app after).
            let live = Date().addingTimeInterval(20)
            while chat.sessionID == nil, Date() < live { try? await Task.sleep(nanoseconds: 100_000_000) }
            ChatTrace.note("YOUR-DAY lane-live project=\(p) agent=\(agent) tab=\(tab) session=\(chat.sessionID ?? "none")")
            // A scripted harness composed this text, not the owner: state (owner request)
            // explicitly (the same value an unstated send falls to) so the privacy
            // layer never treats it as owner-composed.
            chat.send(text, authorship: .unknown)
            return Outcome(ok: true, detail: "sent")
        }
        register("setDefault") { params, _ in
            guard let key = params["key"] as? String, let value = params["value"] else { return .fail("key and value required") }
            UserDefaults.standard.set(value, forKey: key)
            return Outcome(ok: true)
        }
        register("capture") { params, _ in
            guard let name = params["name"] as? String, !name.contains("/") else { return .fail("name required") }
            LiveSnapshot.capture(name)
            return Outcome(ok: true, detail: name)
        }
        // The planned relaunch: the real "Relaunch to update" admission and chat
        // pause (AppUpdateWatch.relaunchForUpdate, the same path Sparkle uses);
        // only the final launch step is the harness's, which exits so
        // YourDayApp can start the next process.
        register("relaunchPlanned") { _, _ in
            AppUpdateWatch.relaunchForUpdate {
                ChatTrace.note("RELAUNCH-STEP terminate-called")
                NSApp.terminate(nil)
                // Measured 2026-11-19 (RELAUNCH-STEP log): after should-terminate-entered the harness instance stays
                // alive for minutes under COMMANDEM_LIVE_SNAPSHOT. The real relaunch hands over to a helper that ends
                // the process, not NSApp.terminate; the stop sequence (chats stopped and journaled) has finished by
                // here, so ending the process stands in for the helper.
                DispatchQueue.main.asyncAfter(deadline: .now() + 3) {
                    ChatTrace.note("RELAUNCH-STEP terminate-stalled-exiting")
                    exit(0)
                }
            }
            // With a turn running the app asks the owner to confirm the stop; the harness answers as the owner
            // would (the second button, "Relaunch"), through the alert's own button.
            @MainActor func accept(_ tries: Int) {
                #if DEBUG
                if let alert = AppUpdateWatch.activeRelaunchConfirmationForTesting, alert.buttons.count > 1 {
                    ChatTrace.note("RELAUNCH-STEP confirmation-accepted")
                    alert.buttons[1].performClick(nil)
                    // The admission can ask again when the chat state changed while the owner decided, so keep
                    // answering for a while instead of stopping at the first alert.
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { MainActor.assumeIsolated { accept(min(tries, 80) - 1) } }
                    return
                }
                #endif
                guard tries > 0 else { return }
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { MainActor.assumeIsolated { accept(tries - 1) } }
            }
            await MainActor.run { accept(120) }
            return Outcome(ok: true, detail: "relaunch requested")
        }
        register("quit") { _, _ in
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { NSApp.terminate(nil) }
            return Outcome(ok: true, detail: "terminating")
        }
    }

    private static func waitConsumed(_ model: CommandemModel) async -> Outcome {
        for _ in 0..<80 {
            if model.pendingWindowCommand == nil { try? await Task.sleep(nanoseconds: 300_000_000); return Outcome(ok: true) }
            try? await Task.sleep(nanoseconds: 25_000_000)
        }
        return .fail("the window did not consume the command")
    }

    // MARK: state

    static func snapshot(model: CommandemModel) -> [String: Any] {
        var chats: [[String: Any]] = []
        for entry in ChatRegistry.shared.allChats() {
            let c = entry.chat
            let msgs = c.messages.suffix(40).map { m -> [String: Any] in
                ["role": m.role, "text": String(m.text.prefix(300)), "ts": iso(m.timestamp), "historical": m.historical]
            }
            chats.append(["key": entry.id, "project": entry.project, "agent": c.registryAgent,
                          "running": c.isRunning, "busy": c.busy, "session": c.sessionID ?? "",
                          "messageCount": c.messages.count, "messages": msgs,
                          "pendingApproval": c.pendingConfirm != nil, "lastError": c.lastError ?? "",
                          "promptTokens": c.promptTokens, "outputTokens": c.outputTokens,
                          "tokenUsageReported": c.tokenUsageReported])
        }
        let windows = NSApp.windows.map { w -> [String: Any] in
            ["class": String(describing: type(of: w)), "level": w.level.rawValue, "visible": w.isVisible,
             "title": w.title]
        }
        return ["pid": ProcessInfo.processInfo.processIdentifier, "ts": isoNow(),
                "projects": model.projects.map(\.name), "chats": chats,
                "approvalCardsSeen": seenCards, "windows": windows,
                "screenRecording": CGPreflightScreenCaptureAccess()]
    }

    private static func iso(_ d: Date) -> String { ISO8601DateFormatter().string(from: d) }
    private static func isoNow() -> String { iso(Date()) }

    private static func write(_ obj: [String: Any], to url: URL) {
        guard let data = try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys]) else { return }
        try? data.write(to: url, options: .atomic)
    }
}
#endif

#if !DEBUG
/// Release builds compile the your-day harness out. This inert stub keeps the
/// few production call sites (CommandemWindow's yourDay: command guard,
/// LiveSnapshot's start hook) compiling; `enabled` is always false, so none of
/// them can run.
enum YourDayHook {
    nonisolated static let enabled: Bool = false
    static func noteApprovalCard(project: String, tool: String, preview: String, floor: Bool) {}
    @MainActor static func start(model: CommandemModel) {}
}
#endif
