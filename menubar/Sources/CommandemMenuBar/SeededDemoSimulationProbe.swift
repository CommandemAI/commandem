#if DEBUG
import AppKit
import CryptoKit
import Foundation

/// Finite no-capture integration probe. All transport and mailbox work is real;
/// only the three admitted provider processes replay scripted replies.
enum SeededDemoSimulationProbe {
    static let environmentKey = "COMMANDEM_SEEDED_DEMO_SIMULATION_PROBE"
    static let tickTrace = TickTrace()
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
            "scope": "real app/proxy/watcher with simulated agents; no capture", "real_provider_turns": 0]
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
            let pane = ChatRegistry.storageKey(for: project)
            guard ChatTabStore.state(for: pane).ids == [0] else {
                throw SeededDemoWorkspace.Refusal(reason: "simulation requires a fresh three-tab fixture")
            }
            let second = ChatTabStore.addTab(to: pane).selected
            let third = ChatTabStore.addTab(to: pane).selected
            let providers = ["claude", "codex", "gemini"]
            let names = ["harbor-plan", "harbor-build", "harbor-review"]
            let ids = [0, second, third]
            model.navigate(to: project, reason: "isolated simulated coordination probe")
            for index in 0..<3 {
                let namespace = ChatTabStore.resolvedNamespace(forLocalID: ids[index], inPane: pane)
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
            result["role_rendering"] = "pending landed product contract; not measured"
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
}
#endif
