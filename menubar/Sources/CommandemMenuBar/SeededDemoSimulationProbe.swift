#if DEBUG
import AppKit
import CryptoKit
import Foundation

/// Finite isolated integration probe with an optional owned-window capture handoff. All transport and mailbox work is real;
/// only the three admitted provider processes replay scripted replies.
enum SeededDemoSimulationProbe {
    static let environmentKey = "COMMANDEM_SEEDED_DEMO_SIMULATION_PROBE"
    static let tickTrace = TickTrace()
    @MainActor static var splitApplied = false
    final class TickTrace: @unchecked Sendable {
        private let lock = NSLock()
        private var entries: [[String: Any]] = []
        private let enabled = ProcessInfo.processInfo.environment[environmentKey] == "1"
            && ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_SIMULATION"] == "1"
        func record(_ phase: String) {
            guard enabled else { return }
            lock.lock(); defer { lock.unlock() }
            guard entries.count < 128 else { return }
            entries.append(["phase": phase, "uptime": ProcessInfo.processInfo.systemUptime])
        }
        func snapshot() -> [[String: Any]] {
            lock.lock(); defer { lock.unlock() }
            return entries
        }
    }

    @MainActor static func run(model: CommandemModel, demo: SeededDemoWorkspace.Context) async {
        guard ProcessInfo.processInfo.environment[environmentKey] == "1", demo.simulation != nil,
              ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == nil else { return }
        var chats: [CommandemChat] = []
        var result: [String: Any] = ["schema_version": 1, "passed": false,
            "scope": "real app/proxy/watcher with simulated agents; capture requests only when explicitly selected", "real_provider_turns": 0]
        func wait(_ name: String, _ predicate: () -> Bool) async throws {
            let deadline = ProcessInfo.processInfo.systemUptime + 25
            while !predicate() {
                guard ProcessInfo.processInfo.systemUptime < deadline else {
                    throw SeededDemoWorkspace.Refusal(reason: name + "; chat errors=" + chats.compactMap(\.lastError).joined(separator: "; "))
                }
                try await Task.sleep(nanoseconds: 50_000_000)
            }
        }
        do {
            try await wait("five isolated projects") { model.projects.count == 5 }
            let project = "Harbor Desk"
            ChatAutoContinuePrefs.setDefaultOn(false)
            ChatAutoContinuePrefs.setArmed(false, for: project)
            HarnessPrefs.store.set("Harbor demo", forKey: UserProfilePrefs.nameKey)
            HarnessPrefs.store.set("⚓", forKey: UserProfilePrefs.emojiKey)
            HarnessPrefs.store.set("#3B82F6", forKey: UserProfilePrefs.colorKey)
            let pane = ChatRegistry.storageKey(for: project)
            guard ChatTabStore.state(for: pane).ids == [0] else {
                throw SeededDemoWorkspace.Refusal(reason: "simulation requires a fresh three-tab fixture")
            }
            let second = ChatTabStore.addTab(to: pane).selected
            let third = ChatTabStore.addTab(to: pane).selected
            let providers = ["claude", "codex", "gemini"]
            let names = ["harbor-plan", "harbor-build", "harbor-review"]
            let ids = [0, second, third]
            let roles = ["planner", "developer", "reviewer"]
            model.navigate(to: project, reason: "isolated simulated coordination probe")
            for index in 0..<3 {
                let namespace = ChatTabStore.resolvedNamespace(forLocalID: ids[index], inPane: pane)
                ChatTabRolePrefs.setRole(roles[index], project: project, preferenceKey: namespace)
                guard ChatTabCaptionPrefs.set(["Plan", "Build", "Review"][index], for: namespace) else {
                    throw SeededDemoWorkspace.Refusal(reason: "local caption assignment refused")
                }
                let state = ChatRegistry.shared.viewState(project: project, key: namespace)
                state.chatAgent = providers[index]
                state.chatMode = "default"; state.chatModel = "default"; state.chatEffort = "default"
                state.chatWorkbench = false; state.chatPick = .fresh; state.tab = .chat
                let assigned = await CommandemExec.capture(commandemPath: demo.backend.path,
                    ["announce", "name", "ensure", project, providers[index], namespace, "--json"], timeout: 10)
                guard assigned.ok, let data = assigned.output.data(using: .utf8),
                      let object = try JSONSerialization.jsonObject(with: data) as? [String: Any],
                      let binding = object["binding"] as? [String: Any], let old = binding["name"] as? String else {
                    throw SeededDemoWorkspace.Refusal(reason: "real tab name allocation refused: " + assigned.combined)
                }
                let renamed = await CommandemExec.capture(commandemPath: demo.backend.path,
                    ["announce", "name", "rename", old, names[index], "--json"], timeout: 10)
                guard renamed.ok else { throw SeededDemoWorkspace.Refusal(reason: "real tab rename refused: " + renamed.combined) }
                let chat = ChatRegistry.shared.chat(project: project, key: namespace, agent: providers[index])
                chats.append(chat)
                chat.start(commandemPath: demo.cli.path, project: project, mode: "default",
                    resume: nil, model: "default", effort: "default", agent: providers[index], noSeed: true)
                guard chat.lastError == nil else { throw SeededDemoWorkspace.Refusal(reason: "explicit simulation start refused: " + (chat.lastError ?? "unknown")) }
            }
            try await wait("three actual ready proxy processes") { chats.allSatisfy(\.canAcceptNamedAnnounce) }
            // Use the ordinary watcher, never a sink or a probe-owned
            // replacement drain/acknowledgement.
            AnnounceWatch.start()
            // Submitting a background task is not evidence that it ran. Wait
            // for the ordinary watcher, without invoking a tick ourselves.
            let watcherDeadline = ProcessInfo.processInfo.systemUptime + 90
            while !tickTrace.snapshot().contains(where: { $0["phase"] as? String == "named_complete" }) {
                guard ProcessInfo.processInfo.systemUptime < watcherDeadline else {
                    throw SeededDemoWorkspace.Refusal(reason: "ordinary watcher did not complete its first tick within 90 seconds")
                }
                try await Task.sleep(nanoseconds: 50_000_000)
            }
            let inputs = [
                "Please coordinate the two checkout-rule cases with Build and Review. Keep this demonstration offline.",
                "Please wait for Plan's bounded checkout-rule task. Explain what you will check.",
                "Please wait for Build's local check result. Keep production integration unverified."
            ]
            let initialReplies = [
                "I will ask Build to check the two local cases, then ask Review to describe the limits.",
                "I will check available equipment and an overdue borrower when Plan's note arrives.",
                "I will review the local evidence and distinguish it from production integration."
            ]
            // Bring both receivers through real first turns before staging.
            for index in [1, 2] {
                chats[index].send(inputs[index])
                try await wait("initial receiver reply") {
                    !chats[index].busy && chats[index].messages.contains { $0.role == "assistant" && $0.text == initialReplies[index] }
                }
            }
            chats[0].send(inputs[0])
            let finalReplies = [
                "Review agrees that the two local cases are covered. The broader checkout flow is still unverified.",
                "The local fixture check passed both tests. I sent the actual result to Review; production integration is unverified.",
                "The two fixture cases passed. I sent Plan the limits of that evidence; this does not verify production integration."
            ]
            // Each real handoff gets the same finite budget as an initial
            // turn. One cumulative25-second budget incorrectly treated three
            // sequential watcher/provider round trips as one request.
            for index in [1, 2, 0] {
                try await wait("real watcher-delivered reply from " + providers[index]) {
                    !chats[index].busy && chats[index].messages.contains {
                        $0.role == "assistant" && $0.text == finalReplies[index]
                    }
                }
            }
            guard !chats.contains(where: { chat in
                chat.messages.contains { $0.role == "system" && $0.text.contains("interactive approval unavailable") }
            }) else {
                throw SeededDemoWorkspace.Refusal(reason: "simulation requires the real approval gate; static fallback refused")
            }
            let before = chats.map { $0.messages.count }
            try await Task.sleep(nanoseconds: 4_000_000_000)
            guard chats.map({ $0.messages.count }) == before else {
                throw SeededDemoWorkspace.Refusal(reason: "unexpected duplicate or extra simulated turn")
            }
            let history = await CommandemExec.capture(commandemPath: demo.backend.path,
                ["announce", "--history", "--json"], timeout: 10)
            guard history.ok, let data = history.output.data(using: .utf8),
                  let object = try JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let receipts = object["receipts"] as? [[String: Any]], receipts.count == 3,
                  receipts.allSatisfy({ $0["outcome"] as? String == "delivered" }),
                  Set(receipts.compactMap { $0["lane_name"] as? String }) == Set(names) else {
                throw SeededDemoWorkspace.Refusal(reason: "three actual delivered mailbox receipts required: " + history.combined)
            }
            var receiverProof: [[String: Any]] = []
            for index in 0..<3 {
                let path = demo.root.appendingPathComponent("projects/harbor-desk/.simulation/" + providers[index] + "-received.jsonl")
                let bytes = try Data(contentsOf: path)
                guard bytes.count <= 65536 else { throw SeededDemoWorkspace.Refusal(reason: "receiver record bound") }
                let records = try bytes.split(separator: 10).map { try JSONSerialization.jsonObject(with: Data($0)) as? [String: Any] }
                guard records.count == 2, let first = records[0], let last = records[1],
                      first["step"] as? Int == 0, last["step"] as? Int == 1,
                      first["input_sha256"] as? String == SHA256.hash(data: Data(inputs[index].utf8)).map({ String(format: "%02x", $0) }).joined(),
                      last["session"] as? String == chats[index].sessionID,
                      let actualNote = chats[index].messages.last(where: { $0.role == "user" }),
                      last["input_sha256"] as? String == SHA256.hash(data: Data(actualNote.text.utf8)).map({ String(format: "%02x", $0) }).joined() else {
                    throw SeededDemoWorkspace.Refusal(reason: "actual receiver digest/session mismatch for " + providers[index])
                }
                guard let card = OperatorNoteCard.card(for: actualNote), card.roleID == roles[(index + 2) % 3] else {
                    throw SeededDemoWorkspace.Refusal(reason: "actual delivered sender role missing or wrong")
                }
                receiverProof.append(["agent": providers[index], "address": chats[index].announceAddress,
                    "preference_key": chats[index].registryPreferenceKey,
                    "session": chats[index].sessionID ?? "", "received": [first, last]])
            }
            var actionProof: [[String: Any]] = []
            for provider in providers {
                let path = demo.root.appendingPathComponent("projects/harbor-desk/.simulation/" + provider + "-actions.jsonl")
                let data = try Data(contentsOf: path)
                guard data.count <= 65536 else { throw SeededDemoWorkspace.Refusal(reason: "action record bound") }
                let lines = data.split(separator: 10)
                guard lines.count == 1,
                      let action = try JSONSerialization.jsonObject(with: Data(lines[0])) as? [String: Any],
                      action["outcome"] as? String == "staged", action["announce_exit"] as? Int == 0 else {
                    throw SeededDemoWorkspace.Refusal(reason: "actual staged action receipt required")
                }
                if provider == "codex" {
                    guard action["check_exit"] as? Int == 0,
                          (action["check_output"] as? String)?.contains("Ran 2 tests") == true else {
                        throw SeededDemoWorkspace.Refusal(reason: "actual two-test check receipt required")
                    }
                }
                actionProof.append(action)
            }
            result["actions"] = actionProof
            result["receivers"] = receiverProof
            result["receipts"] = receipts
            result["roles"] = roles
            if let theme = ProcessInfo.processInfo.environment["COMMANDEM_HARBOR_COORDINATION_CAPTURE"] {
                result["captures"] = try await capture(model: model, demo: demo, pane: pane, ids: ids, theme: theme)
            }
            result["passed"] = true
        } catch { result["error"] = String(describing: error) }
        result["lane_states"] = chats.map { $0.seededSimulationNamedAvailability() }
        result["watcher_trace"] = tickTrace.snapshot()
        let registered = ChatRegistry.shared.runningChats(for: "Harbor Desk")
        result["probe_lanes_registered"] = chats.map { chat in registered.contains { $0 === chat } }
        result["registered_lanes"] = registered.map { $0.seededSimulationNamedAvailability() }
        let observedMailbox = await Task.detached(priority: .utility) { () -> [String: Any] in
            do {
                let records = try NamedAnnounceStore.pending()
                return ["path": NamedAnnounceStore.dir.path, "pending_ids": records.map(\.id)]
            } catch { return ["path": NamedAnnounceStore.dir.path, "error": String(describing: error)] }
        }.value
        result["mailbox_observation"] = observedMailbox
        AnnounceWatch.stop()
        CommandemStream.active?.stop()
        for chat in chats { chat.stop() }
        try? await Task.sleep(nanoseconds: 2_000_000_000)
        do {
            let output = demo.root.appendingPathComponent("SIMULATION_RESULT.json")
            try JSONSerialization.data(withJSONObject: result, options: [.sortedKeys, .prettyPrinted]).write(to: output, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: output.path)
        } catch { fputs("simulation result write failed\n", stderr); exit(1) }
        exit(result["passed"] as? Bool == true ? 0 : 1)
    }
    /// Uses the same owned-window/acknowledgement protocol as LiveSnapshot.
    /// No messages, role cards or delivery receipts are manufactured here.
    @MainActor static func capture(model: CommandemModel, demo: SeededDemoWorkspace.Context,
                                  pane: String, ids: [Int], theme: String) async throws -> [[String: Any]] {
        let env = ProcessInfo.processInfo.environment
        guard ["light", "dark"].contains(theme), demo.simulation != nil,
              UserDefaults.standard.string(forKey: ThemePrefs.modeKey) == theme,
              let window = NSApp.windows.first(where: { $0.isVisible && !($0 is NSPanel) && ($0.contentView?.bounds.width ?? 0) > 500 }),
              window.attachedSheet == nil else { throw SeededDemoWorkspace.Refusal(reason: "owned fixed-theme capture window required") }
        let output = demo.root.appendingPathComponent("coordination-captures", isDirectory: true)
        let attributes = try FileManager.default.attributesOfItem(atPath: output.path)
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              try FileManager.default.contentsOfDirectory(atPath: output.path).isEmpty else {
            throw SeededDemoWorkspace.Refusal(reason: "fresh private capture directory required")
        }
        NSWindow.allowsAutomaticWindowTabbing = false
        window.tabbingMode = .disallowed
        window.setContentSize(NSSize(width: 1500, height: 900))
        model.pendingWindowCommand = "seededCoordination:split"
        let routeDeadline = ProcessInfo.processInfo.systemUptime + 10
        while model.pendingWindowCommand != nil {
            guard ProcessInfo.processInfo.systemUptime < routeDeadline else { throw SeededDemoWorkspace.Refusal(reason: "split route not consumed") }
            try await Task.sleep(nanoseconds: 50_000_000)
        }
        guard splitApplied else { throw SeededDemoWorkspace.Refusal(reason: "owned split layout was not applied") }
        ChatRegistry.shared.viewState(for: "Harbor Desk", secondary: true).tab = .overview
        guard let screen = window.screen ?? NSScreen.main else { throw SeededDemoWorkspace.Refusal(reason: "capture display missing") }
        let available = screen.visibleFrame
        guard available.width >= window.frame.width, available.height >= window.frame.height else { throw SeededDemoWorkspace.Refusal(reason: "capture window exceeds display") }
        window.setFrameOrigin(NSPoint(x: available.midX - window.frame.width / 2, y: available.midY - window.frame.height / 2))
        NSApp.unhideWithoutActivation()
        window.alphaValue = 1
        window.collectionBehavior.insert(.moveToActiveSpace)
        window.requestFocus(.orderFrontRegardless, because: "seeded-demo-probe")
        var rows: [[String: Any]] = []
        let stages = [(ids[0], "plan-before-display"), (ids[0], "plan"), (ids[1], "build"), (ids[2], "review")]
        for (index, stage) in stages.enumerated() {
            ChatTabStore.select(stage.0, in: pane)
            try await Task.sleep(nanoseconds: 2_000_000_000)
            window.contentView?.layoutSubtreeIfNeeded()
            if index > 0 {
                window.displayIfNeeded()
                CATransaction.flush()
                try await Task.sleep(nanoseconds: 2_000_000_000)
            }
            var views: [[String: Any]] = []
            var pending: [(NSView, [Int])] = window.contentView.map { [($0, [])] } ?? []
            while let (view, path) = pending.popLast(), views.count < 2000 {
                var row: [String: Any] = ["class": String(describing: type(of: view)), "frame": NSStringFromRect(view.convert(view.bounds, to: nil)),
                    "bounds": NSStringFromRect(view.bounds), "hidden": view.isHiddenOrHasHiddenAncestor,
                    "alpha": view.alphaValue, "needs_layout": view.needsLayout, "needs_display": view.needsDisplay,
                    "z_path": path, "layer_z": view.layer?.zPosition ?? 0]
                if let chip = view as? ChatTabChipView { row["caption"] = chip.item.displayTitle }
                if let effect = view as? NSVisualEffectView {
                    row["material"] = effect.material.rawValue
                    row["blending_mode"] = effect.blendingMode.rawValue
                    row["effect_state"] = effect.state.rawValue
                }
                if #available(macOS 26, *), let glass = view as? NSGlassEffectView {
                    row["material"] = "NSGlassEffectView"
                    row["glass_style"] = glass.style.rawValue
                }
                views.append(row)
                pending.append(contentsOf: view.subviews.enumerated().map { ($0.element, path + [$0.offset]) })
            }
            let geometry: [String: Any] = ["window_frame": NSStringFromRect(window.frame),
                "content_layout": NSStringFromRect(window.contentLayoutRect), "content_bounds": NSStringFromRect(window.contentView?.bounds ?? .zero),
                "style_mask": window.styleMask.rawValue, "window_key": window.isKeyWindow, "window_main": window.isMainWindow, "app_active": NSApp.isActive, "layout_variant": env["COMMANDEM_HARBOR_LAYOUT_COMPARISON"] ?? "legacy", "views": views]
            try JSONSerialization.data(withJSONObject: geometry, options: [.prettyPrinted, .sortedKeys]).write(to: output.appendingPathComponent(stage.1 + "-geometry.json"), options: .atomic)
            guard Set(views.compactMap { $0["caption"] as? String }).isSuperset(of: ["Plan", "Build", "Review"]) else {
                throw SeededDemoWorkspace.Refusal(reason: "actual custom tab captions missing")
            }
            let chrome = WindowChromeOcclusion.inspect(window.contentView!)
            let audit: [String: Any] = ["chips": chrome.chipCount, "backdrops": chrome.backdropCount,
                "complete": chrome.complete, "overlaps": chrome.findings.map { ["chip": $0.chip, "backdrop": $0.backdrop,
                    "chip_frame": NSStringFromRect($0.chipFrame), "backdrop_frame": NSStringFromRect($0.backdropFrame)] }]
            try JSONSerialization.data(withJSONObject: audit, options: [.prettyPrinted, .sortedKeys]).write(to: output.appendingPathComponent(stage.1 + "-occlusion.json"), options: .atomic)
            guard chrome.complete, chrome.chipCount >= 3, chrome.backdropCount > 0, chrome.findings.isEmpty else {
                throw SeededDemoWorkspace.Refusal(reason: "native titlebar material occludes \(chrome.findings.count) chips")
            }
            guard window.attachedSheet == nil, window.isVisible, window.isOnActiveSpace,
                  window.effectiveAppearance.bestMatch(from: [.aqua, .darkAqua]) == (theme == "dark" ? .darkAqua : .aqua),
                  let windows = CGWindowListCopyWindowInfo(.optionIncludingWindow, CGWindowID(window.windowNumber)) as? [[String: Any]],
                  windows.contains(where: { ($0[kCGWindowOwnerPID as String] as? NSNumber)?.intValue == Int(getpid()) && ($0[kCGWindowIsOnscreen as String] as? Bool) == true }) else {
                throw SeededDemoWorkspace.Refusal(reason: "settled owned onscreen window required")
            }
            guard let server = windows.first(where: { ($0[kCGWindowOwnerPID as String] as? NSNumber)?.intValue == Int(getpid()) }),
                  let boundsDictionary = server[kCGWindowBounds as String] as? [String: Any],
                  let serverBounds = CGRect(dictionaryRepresentation: boundsDictionary as CFDictionary),
                  let content = window.contentView, let mainScreen = NSScreen.screens.first else {
                throw SeededDemoWorkspace.Refusal(reason: "native capture geometry unavailable")
            }
            let contentScreen = window.convertToScreen(content.convert(content.bounds, to: nil))
            let contentQuartz = CGRect(x: contentScreen.minX, y: mainScreen.frame.maxY - contentScreen.maxY,
                                       width: contentScreen.width, height: contentScreen.height)
            let captureGeometry: [String: Any] = ["server_bounds": NSStringFromRect(serverBounds),
                "content_quartz": NSStringFromRect(contentQuartz), "native_window_frame": NSStringFromRect(window.frame)]
            try JSONSerialization.data(withJSONObject: captureGeometry, options: [.prettyPrinted, .sortedKeys])
                .write(to: output.appendingPathComponent(stage.1 + "-capture-bounds.json"), options: .atomic)
            let name = "harbor-coordination-" + stage.1 + "-" + theme
            let request: [String: Any] = ["schema_version": 1, "name": name, "ordinal": index + 1,
                "process_id": Int(getpid()), "window_id": window.windowNumber]
            try JSONSerialization.data(withJSONObject: request).write(to: output.appendingPathComponent("CAPTURE_REQUEST.json"), options: .atomic)
            let deadline = ProcessInfo.processInfo.systemUptime + 40
            var acknowledged = false
            while ProcessInfo.processInfo.systemUptime < deadline {
                if let bytes = try? Data(contentsOf: output.appendingPathComponent("CAPTURE_ACK.json")), bytes.count < 2048,
                   let ack = try? JSONSerialization.jsonObject(with: bytes) as? [String: Any],
                   ack["name"] as? String == name, ack["ordinal"] as? Int == index + 1,
                   (ack["readiness_only"] as? Bool == true) == (env["COMMANDEM_HARBOR_CAPTURE_READINESS"] == "1") { acknowledged = true; break }
                try await Task.sleep(nanoseconds: 50_000_000)
            }
            guard acknowledged else { throw SeededDemoWorkspace.Refusal(reason: "capture acknowledgement missing: " + name) }
            var measured = request
            if env["COMMANDEM_HARBOR_CAPTURE_READINESS"] != "1" {
                let bytes = try Data(contentsOf: output.appendingPathComponent(name + ".png"))
                guard bytes.count <= 32 * 1024 * 1024, let bitmap = NSBitmapImageRep(data: bytes) else {
                    throw SeededDemoWorkspace.Refusal(reason: "complete composited PNG required: " + name)
                }
                measured["width"] = bitmap.pixelsWide; measured["height"] = bitmap.pixelsHigh
                let scaleX = Double(bitmap.pixelsWide) / serverBounds.width
                let scaleY = Double(bitmap.pixelsHigh) / serverBounds.height
                guard serverBounds.contains(contentQuartz), scaleX > 0,
                      abs(scaleX - scaleY) < 0.01 else {
                    throw SeededDemoWorkspace.Refusal(reason: "capture image does not match native window bounds")
                }
                let contentPixels = CGRect(x: (contentQuartz.minX - serverBounds.minX) * scaleX,
                    y: (contentQuartz.minY - serverBounds.minY) * scaleY,
                    width: contentQuartz.width * scaleX, height: contentQuartz.height * scaleY)
                measured["raw_opaque_fraction"] = WindowSelfCapture.opaqueSampleFraction(bitmap)
                measured["content_rect_pixels"] = NSStringFromRect(contentPixels)
                measured["opaque_fraction"] = HarborCaptureMeasurement.opaqueFraction(bitmap, contentPixels: contentPixels)
                measured["source"] = "external-window-composited"
                let complete = HarborCaptureMeasurement.opaqueFraction(bitmap, contentPixels: contentPixels) >= 0.95
                measured["complete"] = complete
                measured["diagnostic_only"] = index == 0
                try JSONSerialization.data(withJSONObject: measured).write(to: output.appendingPathComponent(stage.1 + "-measurement.json"), options: .atomic)
                guard index == 0 || complete else { throw SeededDemoWorkspace.Refusal(reason: "final complete composited PNG required: " + name) }
            }
            rows.append(measured)
        }
        return rows
    }

}
#endif
