import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class MountedNamedAnnounceStartTests: XCTestCase {
    @MainActor private final class Fixture {
        let root: URL
        let named: URL
        let executable: URL
        let project = "mounted-note-" + UUID().uuidString
        var key: String { project + "\u{1}tab:1" }
        let mounts = OpenChatTabMounts()
        let lease = OpenChatTabMounts.Lease()
        let defaults: UserDefaults
        let suite = "mounted-note-" + UUID().uuidString
        let oldDefaults: UserDefaults?
        let oldNamed: URL?
        let oldDelivery: AnnounceDeliveryTraceStore?
        let delivery: AnnounceDeliveryTraceStore
        let oldJournal: URL?
        let environment: [String: String?]
        var scenario = "owned-fixture"
        var oldTabStates: [String: ChatTabState] = [:]

        init() throws {
            let raw = FileManager.default.temporaryDirectory.appendingPathComponent("mounted-note-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: raw, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            guard let ptr = Darwin.realpath(raw.path, nil) else { throw POSIXError(.EIO) }
            root = URL(fileURLWithPath: String(cString: ptr), isDirectory: true)
            free(ptr)
            named = root.appendingPathComponent("named")
            try FileManager.default.createDirectory(at: named, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            executable = root.appendingPathComponent("fake-commandem")
            let script = #"""
            #!/usr/bin/python3
            import os, sys, json, select, glob
            os.umask(0o077)
            root = os.path.dirname(os.path.realpath(__file__))
            if len(sys.argv) < 2 or sys.argv[1] != 'chat':
                print('{}'); sys.exit(0)
            with open(root+'/calls.jsonl','a') as f:
                states = []
                for path in glob.glob(root+'/named/*.json'):
                    with open(path) as claim: candidate = json.load(claim)
                    if candidate.get('recipient_address') == os.environ.get('COMMANDEM_CHAT_ADDRESS'):
                        states.append(candidate)
                if len(states) != 1: sys.exit(9)
                state = states[0]
                f.write(json.dumps({'pid':os.getpid(),'argv':sys.argv[1:],'claim':state['outcome'],
                                   'recipient':state.get('recipient_address')})+'\n')
            print(json.dumps({'event':'hello','provider':'codex','resumed':'owned-mounted-session','incognito':False}),flush=True)
            print(json.dumps({'event':'session','session_id':'owned-mounted-session'}),flush=True)
            print(json.dumps({'event':'ready'}),flush=True)
            if not select.select([sys.stdin],[],[],8)[0]: sys.exit(4)
            line = sys.stdin.readline()
            if line:
                with open(root+'/received.jsonl','a') as f: f.write(line)
                print(json.dumps({'event':'result'}),flush=True)
                select.select([sys.stdin],[],[],0.5)
            with open(root+'/child-exit','w') as f: f.write('closed')
            """#
            try script.write(to: executable, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            oldDefaults = TestPrefsOverride.active
            oldNamed = NamedAnnounceStore.dirOverride
            oldDelivery = AnnounceDeliveryTraceStore.testingOverride
            delivery = AnnounceDeliveryTraceStore(directory: root.appendingPathComponent("trace"))
            AnnounceDeliveryTraceStore.testingOverride = delivery
            oldJournal = InteractionEventJournal.pathOverride
            environment = Dictionary(uniqueKeysWithValues:
                ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_HOME", "POLARIS_SUPPORT_DIR"].map {
                    ($0, getenv($0).map { String(cString: $0) })
                })
            for name in environment.keys { setenv(name, root.path, 1) }
            TestPrefsOverride.active = defaults
            oldTabStates = ChatTabModel.shared.states
            defaults.set("{}", forKey: ChatTabStore.defaultsKey)
            ChatTabStore.reloadForTesting()
            ChatTabStore.addTab(to: project)
            NamedAnnounceStore.dirOverride = named
            InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
            InteractionEventJournal.resetForTesting()
            defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
            ChatAutoContinuePrefs.setDefaultOn(false)
            ChatAutoContinuePrefs.setArmed(false, for: project)
            defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
            ChatAgentPrefs.setAgent("codex", for: key)
            AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: key)
            PrivacyModePrefs.set(.standard, project: project, paneKey: key)
            let state = ChatRegistry.shared.viewState(project: project, key: key)
            state.chatAgent = "codex"; state.chatPick = .providerResume("codex", "owned-mounted-session"); state.chatMode = "default"
        }

        func mount(ephemeral: Bool = false, file: Bool = false) {
            mounts.update(lease, tabs: [.init(project: project, preferenceKey: key, agent: "codex",
                chatStarted: false, ephemeral: ephemeral, fileTab: file, commandemPath: executable.path)])
        }
        func record(_ id: String = "note-1", preferenceKey: String? = nil,
                    name: String = "harbor-codex") -> NamedAnnounceRecord {
            let created = Date().addingTimeInterval(-1)
            return .init(schema_version: 1, id: id, name: name, project: project,
                preference_key: preferenceKey ?? key, message: "Owned startup fixture message.", from: nil, from_project: nil,
                options: nil, created_at: NamedAnnounceRecord.stamp(created),
                expires_at: NamedAnnounceRecord.stamp(created.addingTimeInterval(7 * 24 * 3600)),
                outcome: .stored, resolved_at: nil, recipient_address: nil)
        }
        func stage(_ record: NamedAnnounceRecord) throws {
            let data = try JSONEncoder().encode(record)
            XCTAssertTrue(FileManager.default.createFile(atPath: named.appendingPathComponent(record.id + ".json").path,
                contents: data, attributes: [.posixPermissions: 0o600]))
        }
        func read(_ id: String = "note-1") throws -> NamedAnnounceRecord {
            try JSONDecoder().decode(NamedAnnounceRecord.self,
                from: Data(contentsOf: named.appendingPathComponent(id + ".json")))
        }
        func calls() -> [[String: Any]] {
            guard let data = try? Data(contentsOf: root.appendingPathComponent("calls.jsonl")) else { return [] }
            return data.split(separator: 10).compactMap { (try? JSONSerialization.jsonObject(with: Data($0))) as? [String: Any] }
        }
        func close() async {
            mounts.remove(lease)
            ChatRegistry.shared.closeChatTab(namespace: key)
            for _ in 0..<150 {
                if calls().allSatisfy({ row in
                    guard let pid = row["pid"] as? Int32 else { return false }
                    return Darwin.kill(pid, 0) != 0 && errno == ESRCH
                }) { break }
                try? await Task.sleep(for: .milliseconds(20))
            }
            for row in calls() {
                if let pid = row["pid"] as? Int32 {
                    XCTAssertTrue(Darwin.kill(pid, 0) != 0 && errno == ESRCH, "owned fake child must close before fixture removal")
                }
            }
            for _ in 0..<100 {
                if MountedNamedAnnounceStart.activeCountForTesting == 0 { break }
                try? await Task.sleep(for: .milliseconds(20))
            }
            XCTAssertEqual(MountedNamedAnnounceStart.activeCountForTesting, 0,
                           "owned startup tasks must retire before preference restoration")
            if let output = ProcessInfo.processInfo.environment["COMMANDEM_IDLE_START_PROOF_DIR"] {
                do {
                    var info = stat()
                    guard Darwin.lstat(output, &info) == 0,
                          info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
                          info.st_mode & mode_t(0o7777) == mode_t(0o700), info.st_uid == geteuid()
                    else { throw POSIXError(.EPERM) }
                    let destination = URL(fileURLWithPath: output).appendingPathComponent(project)
                    try FileManager.default.createDirectory(at: destination, withIntermediateDirectories: false,
                                                           attributes: [.posixPermissions: 0o700])
                    for relative in ["calls.jsonl", "received.jsonl", "child-exit",
                                     "named/note-1.json", "named/note-2.json", "named/note-3.json"] {
                        let source = root.appendingPathComponent(relative)
                        if FileManager.default.fileExists(atPath: source.path) {
                            XCTAssertTrue(FileManager.default.createFile(
                                atPath: destination.appendingPathComponent(source.lastPathComponent).path,
                                contents: try Data(contentsOf: source), attributes: [.posixPermissions: 0o600]))
                        }
                    }
                    let summary = try JSONSerialization.data(withJSONObject:
                        ["scenario": scenario, "calls": calls().count,
                         "pending_startups_after_cleanup": MountedNamedAnnounceStart.activeCountForTesting],
                        options: [.sortedKeys])
                    XCTAssertTrue(FileManager.default.createFile(atPath: destination.appendingPathComponent("CASE.json").path,
                        contents: summary, attributes: [.posixPermissions: 0o600]))
                } catch { XCTFail("owned synthetic evidence could not be retained: \(error)") }
            }
            XCTAssertNoThrow(try delivery.flushForTesting())
            AnnounceDeliveryTraceStore.testingOverride = oldDelivery
            NamedAnnounceStore.dirOverride = oldNamed
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = oldJournal
            InteractionEventJournal.resetForTesting()
            if let data = try? JSONEncoder().encode(oldTabStates) {
                defaults.set(String(decoding: data, as: UTF8.self), forKey: ChatTabStore.defaultsKey)
                ChatTabStore.reloadForTesting()
            } else { XCTFail("owned tab topology could not be restored") }
            TestPrefsOverride.active = oldDefaults
            defaults.removePersistentDomain(forName: suite)
            for (name, value) in environment {
                if let value { setenv(name, value, 1) } else { unsetenv(name) }
            }
            try? FileManager.default.removeItem(at: root)
        }
    }

    func testMissingExactSavedSessionRefusesBeforeClaim() async throws {
        for agent in ["claude", "codex"] {
            let picks: [SessionPick] = [.auto, .fresh, .providerResume(agent, "@latest"),
                .providerResume(agent, "latest"), .providerResume(agent, ""),
                .providerResume(agent, "bad\nidentifier")]
            for pick in picks {
                let f = try Fixture()
                f.scenario = "no-exact-session-" + agent
                do {
                    ChatAgentPrefs.setAgent(agent, for: f.key)
                    let state = ChatRegistry.shared.viewState(project: f.project, key: f.key)
                    state.chatAgent = agent; state.chatPick = pick
                    AgentAccountPrefs.set("default", agent: agent, for: f.project, preferenceKey: f.key)
                    f.mounts.update(f.lease, tabs: [.init(project: f.project, preferenceKey: f.key,
                        agent: agent, chatStarted: false, ephemeral: false, fileTab: false,
                        commandemPath: f.executable.path)])
                    let note = f.record()
                    try f.stage(note)
                    let admission = MountedNamedAnnounceStart.capture(note, mounts: f.mounts, now: Date())
                    XCTAssertNil(admission, "missing/latest/malformed session must refuse BEFORE the note claim: \(agent) \(pick)")
                    // Never execute an admitted wrong-session start in this rejection control.
                    if admission == nil { await NamedAnnounceWatch.tick(mounts: f.mounts) }
                    XCTAssertEqual(try f.read(), note, "the original pending note must remain stored")
                    XCTAssertTrue(f.calls().isEmpty)
                    XCTAssertTrue(ChatRegistry.shared.existingChat(project: f.project, key: f.key,
                        agent: agent)?.notice?.contains("exact saved session") == true,
                        "the waiting tab must explain the missing exact saved session")
                    state.chatPick = .providerResume(agent, "owned-mounted-session")
                    XCTAssertNotNil(MountedNamedAnnounceStart.capture(note, mounts: f.mounts, now: Date()),
                        "a healthy exact session must remain eligible")
                } catch { await f.close(); throw error }
                await f.close()
            }
        }
    }

    func testExactSessionChangingAfterClaimStaysUncertainAndExplainsWhy() async throws {
        let f = try Fixture()
        f.scenario = "postclaim-session-drift"
        do {
            let state = ChatRegistry.shared.viewState(project: f.project, key: f.key)
            state.chatPick = .providerResume("codex", "owned-mounted-session")
            f.mount()
            let note = f.record()
            try f.stage(note)
            let start = try XCTUnwrap(MountedNamedAnnounceStart.capture(note, mounts: f.mounts, now: Date()))
            _ = try NamedAnnounceStore.claim(note, recipient: start.chat.announceAddress,
                now: Date(), directory: f.named)
            state.chatPick = .providerResume("codex", "changed-saved-session")
            let refused = expectation(description: "changed exact session refuses after claim")
            await start.deliver(note) { ok in XCTAssertFalse(ok); refused.fulfill() }
            await fulfillment(of: [refused], timeout: 1)
            XCTAssertTrue(f.calls().isEmpty)
            XCTAssertEqual(try f.read().outcome, .uncertain)
            XCTAssertTrue(start.chat.notice?.contains("uncertain") == true)
            XCTAssertTrue(start.chat.notice?.contains("will not be retried") == true)
        } catch { await f.close(); throw error }
        await f.close()
    }

    func testActualTickStartsMountedIdleTabAndDeliversOneNoteOnce() async throws {
        let f = try Fixture()
        f.scenario = "actual-tick-once"
        do {
            f.mount()
            try f.stage(f.record())
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            for _ in 0..<100 {
                if (try f.read()).outcome == .delivered { break }
                try await Task.sleep(for: .milliseconds(20))
            }
            XCTAssertEqual(f.calls().count, 1, "actual mounted idle startup is missing")
            XCTAssertEqual(try f.read().outcome, .delivered, "the stored note never reached the ready exact tab")
            if f.calls().count == 1 {
                XCTAssertEqual(f.calls()[0]["claim"] as? String, "uncertain", "disk claim must precede actual process execution")
                XCTAssertEqual(f.calls()[0]["recipient"] as? String, try f.read().recipient_address)
                let argv = try XCTUnwrap(f.calls()[0]["argv"] as? [String])
                XCTAssertTrue(argv.contains("codex"))
                XCTAssertTrue(argv.contains(f.project))
                let resumeIndex = try XCTUnwrap(argv.firstIndex(of: "--resume"))
                XCTAssertLessThan(resumeIndex + 1, argv.count)
                XCTAssertEqual(argv[resumeIndex + 1], "owned-mounted-session")
                XCTAssertFalse(argv.contains("@latest"))
                for _ in 0..<100 {
                    if FileManager.default.fileExists(atPath: f.root.appendingPathComponent("received.jsonl").path) { break }
                    try await Task.sleep(for: .milliseconds(20))
                }
                let raw = try Data(contentsOf: f.root.appendingPathComponent("received.jsonl"))
                XCTAssertEqual(raw.split(separator: 10).count, 1)
                let trace = try XCTUnwrap(f.delivery.snapshotForTesting(id: try f.read().id))
                let observed = try XCTUnwrap(trace.receivers.first)
                XCTAssertEqual(observed.lane, try f.read().recipient_address)
                XCTAssertEqual(observed.acknowledgement, .unavailable)
                XCTAssertTrue(observed.stages.contains { $0.stage == .bytesWritten })
                XCTAssertFalse(observed.stages.contains { $0.stage == .providerAcknowledged })
                XCTAssertTrue(String(decoding: raw, as: UTF8.self).contains("Owned startup fixture message."))
                await NamedAnnounceWatch.tick(mounts: f.mounts)
                XCTAssertEqual(f.calls().count, 1)
                XCTAssertEqual(try Data(contentsOf: f.root.appendingPathComponent("received.jsonl")), raw)
            }
        } catch { await f.close(); throw error }
        await f.close()
    }

    // MARK: Open but unmounted tabs (cold start after relaunch)

    private func prepare(_ f: Fixture, key: String) {
        ChatAgentPrefs.setAgent("codex", for: key)
        AgentAccountPrefs.set("default", agent: "codex", for: f.project, preferenceKey: key)
        PrivacyModePrefs.set(.standard, project: f.project, paneKey: key)
        let state = ChatRegistry.shared.viewState(project: f.project, key: key)
        state.chatAgent = "codex"; state.chatPick = .providerResume("codex", "owned-mounted-session"); state.chatMode = "default"
    }

    func testUnmountedOpenStartedTabStartsOnceWithVisibleSystemLine() async throws {
        let f = try Fixture()
        f.scenario = "unmounted-cold-start"
        do {
            try f.stage(f.record())
            await NamedAnnounceWatch.tick(mounts: f.mounts, commandemPath: f.executable.path)
            for _ in 0..<100 {
                if (try f.read()).outcome == .delivered { break }
                try await Task.sleep(for: .milliseconds(20))
            }
            XCTAssertEqual(f.calls().count, 1, "an open, unmounted, previously started tab must be started by a note")
            XCTAssertEqual(try f.read().outcome, .delivered)
            let chat = try XCTUnwrap(ChatRegistry.shared.existingChat(project: f.project, key: f.key, agent: "codex"))
            XCTAssertEqual(chat.messages.filter { $0.role == "system" && $0.text.hasPrefix("Started by a note from") }.count, 1)
            await NamedAnnounceWatch.tick(mounts: f.mounts, commandemPath: f.executable.path)
            XCTAssertEqual(f.calls().count, 1, "the note is delivered exactly once")
        } catch { await f.close(); throw error }
        await f.close()
    }

    func testUnmountedTabWithoutPathOrRestrictionNeverStarts() async throws {
        for kind in ["nopath", "closed", "private", "file", "neverStarted", "kill", "sender", "expired"] {
            let f = try Fixture()
            f.scenario = "unmounted-refuse-" + kind
            do {
                var note = f.record()
                var path: String? = f.executable.path
                switch kind {
                case "nopath": path = nil
                case "closed": _ = ChatTabStore.closeTab(1, in: f.project)
                case "private": PrivacyModePrefs.set(.incognito, project: f.project, paneKey: f.key)
                case "file":
                    let id = try XCTUnwrap(ChatTabStore.openFile(project: f.project, path: "/tmp/x.txt", in: f.project)
                        .fileTabs?.first?.id)
                    let fileKey = f.project + "\u{1}tab:\(id)"
                    prepare(f, key: fileKey)
                    note = f.record(preferenceKey: fileKey)
                case "neverStarted":
                    ChatRegistry.shared.viewState(project: f.project, key: f.key).chatPick = .auto
                case "kill":
                    XCTAssertTrue(FileManager.default.createFile(atPath: KillSentinel.path, contents: Data()))
                case "sender": note = NamedAnnounceRecord(schema_version: 1, id: "note-1", name: "harbor-codex",
                    project: f.project, preference_key: f.key, message: "x", from: "codex",
                    from_project: nil, options: nil, created_at: note.created_at, expires_at: note.expires_at,
                    outcome: .stored, resolved_at: nil, recipient_address: nil)
                case "expired":
                    let old = Date().addingTimeInterval(-10 * 24 * 3600)
                    note = NamedAnnounceRecord(schema_version: 1, id: "note-1", name: "harbor-codex",
                        project: f.project, preference_key: f.key, message: "x", from: nil, from_project: nil,
                        options: nil, created_at: NamedAnnounceRecord.stamp(old),
                        expires_at: NamedAnnounceRecord.stamp(old.addingTimeInterval(3600)),
                        outcome: .stored, resolved_at: nil, recipient_address: nil)
                default: break
                }
                try f.stage(note)
                await NamedAnnounceWatch.tick(mounts: f.mounts, commandemPath: path)
                XCTAssertEqual(try f.read(), note, kind + " must keep the exact stored note")
                XCTAssertTrue(f.calls().isEmpty, kind + " must not start a provider")
            } catch { await f.close(); throw error }
            await f.close()
        }
    }

    func testClosedPrivateFileStoppedAndKilledTabsNeverStart() async throws {
        for kind in ["closed", "private", "strict", "file", "stopped", "kill"] {
            let f = try Fixture()
            f.scenario = "preclaim-" + kind
            do {
                if kind != "closed" { f.mount(ephemeral: kind == "private" || kind == "strict", file: kind == "file") }
                if kind == "private" { PrivacyModePrefs.set(.incognito, project: f.project, paneKey: f.key) }
                if kind == "strict" { PrivacyModePrefs.set(.strict, project: f.project, paneKey: f.key) }
                if kind == "stopped" {
                    ChatRegistry.shared.chat(project: f.project, key: f.key, agent: "codex").stop()
                }
                if kind == "kill" {
                    XCTAssertTrue(FileManager.default.createFile(atPath: KillSentinel.path, contents: Data()))
                }
                let note = f.record()
                try f.stage(note)
                await NamedAnnounceWatch.tick(mounts: f.mounts)
                XCTAssertEqual(try f.read(), note, kind + " must keep the exact stored note")
                XCTAssertTrue(f.calls().isEmpty, kind + " must not launch even an empty provider turn")
            } catch { await f.close(); throw error }
            await f.close()
        }
    }

    func testClaimedIntentRefusesUnmountConfigurationDriftAndStop() async throws {
        for kind in ["unmount", "replace", "account", "provider", "mode", "topology", "stop", "kill"] {
            let f = try Fixture()
            f.scenario = "postclaim-" + kind
            do {
                f.mount()
                let note = f.record()
                try f.stage(note)
                let start = try XCTUnwrap(MountedNamedAnnounceStart.capture(note, mounts: f.mounts, now: Date()))
                _ = try NamedAnnounceStore.claim(note, recipient: start.chat.announceAddress,
                                                now: Date(), directory: f.named)
                switch kind {
                case "unmount": f.mounts.remove(f.lease)
                case "replace":
                    f.mounts.remove(f.lease)
                    f.mounts.update(OpenChatTabMounts.Lease(), tabs: [.init(project: f.project,
                        preferenceKey: f.key, agent: "codex", chatStarted: false, ephemeral: false,
                        fileTab: false, commandemPath: f.executable.path)])
                case "account": AgentAccountPrefs.set("other", agent: "codex", for: f.project, preferenceKey: f.key)
                case "provider": ChatRegistry.shared.existingViewState(key: f.key)?.chatAgent = "claude"
                case "mode": ChatRegistry.shared.existingViewState(key: f.key)?.chatMode = "plan"
                case "topology":
                    ChatTabStore.closeTab(1, in: f.project)
                    XCTAssertFalse(ChatTabStore.isOpen(namespace: f.key))
                case "stop": start.chat.stop()
                default: XCTAssertTrue(FileManager.default.createFile(atPath: KillSentinel.path, contents: Data()))
                }
                let refused = expectation(description: kind + " refuses startup")
                await start.deliver(note) { ok in XCTAssertFalse(ok); refused.fulfill() }
                await fulfillment(of: [refused], timeout: 1)
                XCTAssertTrue(f.calls().isEmpty)
                XCTAssertEqual(try f.read().outcome, .uncertain, "a claimed refusal must not become replayable")
                await NamedAnnounceWatch.tick(mounts: f.mounts)
                XCTAssertTrue(f.calls().isEmpty)
            } catch { await f.close(); throw error }
            await f.close()
        }
    }

    func testExactResumeMismatchDoesNotRetryOrSendTheNamedBody() async throws {
        let f = try Fixture()
        f.scenario = "exact-resume-mismatch"
        do {
            f.mount()
            ChatRegistry.shared.existingViewState(key: f.key)?.chatPick = .providerResume("codex", "requested-exact-session")
            try f.stage(f.record())
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            for _ in 0..<100 {
                if ChatRegistry.shared.existingChat(project: f.project, key: f.key, agent: "codex")?.interruptedNotice == true { break }
                try await Task.sleep(for: .milliseconds(20))
            }
            XCTAssertEqual(f.calls().count, 1)
            XCTAssertEqual(try f.read().outcome, .uncertain)
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("received.jsonl").path))
            XCTAssertTrue(ChatRegistry.shared.existingChat(project: f.project, key: f.key, agent: "codex")?.interruptedNotice == true)
        } catch { await f.close(); throw error }
        await f.close()
    }

    func testQuotaEpisodeCannotAcquireGenericColdStartup() async throws {
        let f = try Fixture()
        f.scenario = "quota-episode-refused"
        do {
            f.mount()
            let original = f.record(), created = try XCTUnwrap(original.createdDate)
            let binding = ChatLimitResumeSpec.Binding(episode: "owned-episode",
                ownerAddress: "codex@11111111-1111-4111-8111-111111111111", sessionID: "owned-session",
                agent: "codex", account: "default", rejectedAt: NamedAnnounceRecord.stamp(created),
                resetAt: NamedAnnounceRecord.stamp(created.addingTimeInterval(120)))
            let record = NamedAnnounceRecord(schema_version: 2, id: original.id, name: original.name,
                project: original.project, preference_key: original.preference_key,
                message: original.message, from: nil, from_project: nil, options: nil,
                created_at: original.created_at, expires_at: original.expires_at,
                outcome: .stored, resolved_at: nil, recipient_address: nil, auto_resume: binding)
            XCTAssertTrue(record.valid())
            try f.stage(record)
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            XCTAssertEqual(try f.read(), record)
            XCTAssertTrue(f.calls().isEmpty)
        } catch { await f.close(); throw error }
        await f.close()
    }

    func testFailedReadinessStaysUncertainWithoutSendingOrRetrying() async throws {
        let f = try Fixture()
        f.scenario = "readiness-refused"
        do {
            let ready = "print(json.dumps({'event':'ready'}),flush=True)"
            let original = try String(contentsOf: f.executable, encoding: .utf8)
            XCTAssertTrue(original.contains(ready), "the actual ready boundary must be replaced")
            try original.replacingOccurrences(of: ready,
                with: "print(json.dumps({'event':'error','message':'owned account unavailable'}),flush=True)\nsys.exit(7)")
                .write(to: f.executable, atomically: false, encoding: .utf8)
            f.mount()
            try f.stage(f.record())
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            for _ in 0..<100 {
                if f.calls().count == 1,
                   ChatRegistry.shared.existingChat(project: f.project, key: f.key, agent: "codex")?.isRunning == false { break }
                try await Task.sleep(for: .milliseconds(20))
            }
            XCTAssertEqual(f.calls().count, 1)
            XCTAssertEqual(try f.read().outcome, .uncertain)
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("received.jsonl").path))
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            XCTAssertEqual(f.calls().count, 1)
        } catch { await f.close(); throw error }
        await f.close()
    }

    func testRegistryUnicodeAliasCannotRedirectAByteExactMount() async throws {
        let f = try Fixture()
        f.scenario = "registry-byte-identity"
        let nfc = f.key + "-caf\u{e9}", nfd = f.key + "-cafe\u{301}"
        XCTAssertNotEqual(Data(nfc.utf8), Data(nfd.utf8))
        let registry = ChatRegistry.shared
        let state = registry.viewState(project: f.project, key: nfc)
        state.chatAgent = "codex"; state.chatPick = .providerResume("codex", "owned-mounted-session")
        _ = registry.chat(project: f.project, key: nfc, agent: "codex")
        // Foundation/Swift equality collapses these keys in the existing
        // registry. A mount witness must not turn that alias into routing.
        XCTAssertTrue(registry.existingViewState(key: nfd) === state)
        f.mounts.update(f.lease, tabs: [.init(project: f.project, preferenceKey: nfd, agent: "codex",
            chatStarted: false, ephemeral: false, fileTab: false, commandemPath: f.executable.path)])
        XCTAssertNil(MountedNamedAnnounceStart.capture(f.record(preferenceKey: nfd),
            mounts: f.mounts, now: Date()), "a canonically equal foreign registry key must not receive the note")
        f.mounts.update(f.lease, tabs: [.init(project: f.project, preferenceKey: nfc, agent: "codex",
            chatStarted: false, ephemeral: false, fileTab: false, commandemPath: f.executable.path)])
        XCTAssertNotNil(MountedNamedAnnounceStart.capture(f.record(preferenceKey: nfc),
            mounts: f.mounts, now: Date()), "the exact key remains a healthy opposite")
        XCTAssertTrue(f.calls().isEmpty)
        registry.closeChatTab(namespace: nfc)
        registry.closeChatTab(namespace: nfd)
        await f.close()
    }

    func testTickReturnsWhileOwnedChildIsStillWaitingForReadiness() async throws {
        let f = try Fixture()
        f.scenario = "nonblocking-tick"
        do {
            let clock = ContinuousClock()
            let emptyStart = clock.now
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            let emptySeconds = Double(emptyStart.duration(to: clock.now).components.attoseconds) / 1e18
                + Double(emptyStart.duration(to: clock.now).components.seconds)
            XCTAssertLessThan(emptySeconds, 1, "healthy empty tick must discriminate a slow fixture or machine")
            let ready = "print(json.dumps({'event':'ready'}),flush=True)"
            let original = try String(contentsOf: f.executable, encoding: .utf8)
            XCTAssertTrue(original.contains(ready))
            try original.replacingOccurrences(of: ready,
                with: "select.select([sys.stdin],[],[],2)\nsys.exit(7)")
                .write(to: f.executable, atomically: false, encoding: .utf8)
            f.mount()
            try f.stage(f.record())
            let started = clock.now
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            let elapsed = started.duration(to: clock.now)
            let seconds = Double(elapsed.components.seconds) + Double(elapsed.components.attoseconds) / 1e18
            print("IDLE_NOTE_TICK empty_seconds=\(emptySeconds) waiting_seconds=\(seconds)")
            XCTAssertLessThan(seconds, 1, "an unready child must not hold the shared notification tick")
            XCTAssertTrue(ChatRegistry.shared.existingChat(project: f.project, key: f.key,
                agent: "codex")?.isRunning == true, "the tick must return before the controlled two-second child exits")
            for _ in 0..<100 {
                if f.calls().count == 1 { break }
                try await Task.sleep(for: .milliseconds(10))
            }
            XCTAssertEqual(f.calls().count, 1)
            XCTAssertEqual(try f.read().outcome, .uncertain)
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("received.jsonl").path))
        } catch { await f.close(); throw error }
        await f.close()
    }

    func testOnlyTwoUnreadySessionsStartAndAThirdNoteStaysStored() async throws {
        let f = try Fixture()
        f.scenario = "two-start-cap"
        let keys = [f.key, f.project + "\u{1}tab:2", f.project + "\u{1}tab:3"]
        do {
            let ready = "print(json.dumps({'event':'ready'}),flush=True)"
            let original = try String(contentsOf: f.executable, encoding: .utf8)
            XCTAssertTrue(original.contains(ready))
            try original.replacingOccurrences(of: ready,
                with: "select.select([sys.stdin],[],[],2)\nsys.exit(7)")
                .write(to: f.executable, atomically: false, encoding: .utf8)
            for (index, key) in keys.enumerated() {
                if index > 0 { ChatTabStore.addTab(to: f.project) }
                let state = ChatRegistry.shared.viewState(project: f.project, key: key)
                state.chatAgent = "codex"; state.chatPick = .providerResume("codex", "owned-mounted-session-\(index + 1)"); state.chatMode = "default"
                try f.stage(f.record("note-\(index + 1)", preferenceKey: key, name: "harbor-codex-\(index + 1)"))
            }
            f.mounts.update(f.lease, tabs: keys.map {
                .init(project: f.project, preferenceKey: $0, agent: "codex", chatStarted: false,
                      ephemeral: false, fileTab: false, commandemPath: f.executable.path)
            })
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            for _ in 0..<100 {
                if f.calls().count == 2 { break }
                try await Task.sleep(for: .milliseconds(10))
            }
            XCTAssertEqual(f.calls().count, 2)
            XCTAssertEqual(MountedNamedAnnounceStart.activeCountForTesting, 2)
            let outcomes = try (1...3).map { try f.read("note-\($0)").outcome }
            XCTAssertEqual(outcomes.filter { $0 == .uncertain }.count, 2)
            XCTAssertEqual(outcomes.filter { $0 == .stored }.count, 1,
                           "capacity refusal must occur before claiming the third note")
            await NamedAnnounceWatch.tick(mounts: f.mounts)
            XCTAssertEqual(f.calls().count, 2)
            XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("received.jsonl").path))
        } catch {
            for key in keys { ChatRegistry.shared.closeChatTab(namespace: key) }
            await f.close(); throw error
        }
        for key in keys { ChatRegistry.shared.closeChatTab(namespace: key) }
        await f.close()
    }

    func testClosedTopologyRefusesAStaleMountedFrameAndCachedPreferences() async throws {
        let f = try Fixture()
        f.scenario = "closed-topology-before-view-retirement"
        let previous = ChatTabModel.shared.states
        func restoreTabs() {
            if let data = try? JSONEncoder().encode(previous) {
                f.defaults.set(String(decoding: data, as: UTF8.self), forKey: ChatTabStore.defaultsKey)
                ChatTabStore.reloadForTesting()
            } else { XCTFail("owned topology fixture could not restore its cache") }
        }
        do {
            XCTAssertTrue(ChatTabStore.isOpen(namespace: f.key))
            f.mount()
            XCTAssertNotNil(MountedNamedAnnounceStart.capture(f.record(), mounts: f.mounts, now: Date()))
            ChatTabStore.closeTab(1, in: f.project)
            ChatRegistry.shared.closeChatTab(namespace: f.key)
            // Cached settings and the old SwiftUI frame may outlive the close
            // action. Neither is allowed to reopen this retired conversation.
            let stale = ChatRegistry.shared.viewState(project: f.project, key: f.key)
            stale.chatAgent = "codex"; stale.chatPick = .providerResume("codex", "owned-mounted-session"); stale.chatMode = "default"
            XCTAssertFalse(ChatTabStore.isOpen(namespace: f.key))
            XCTAssertTrue(f.mounts.isMounted(project: f.project, preferenceKey: f.key))
            XCTAssertNil(MountedNamedAnnounceStart.capture(f.record(), mounts: f.mounts, now: Date()),
                         "a closed tab must refuse even before its old view lease retires")
            XCTAssertTrue(f.calls().isEmpty)
        } catch { restoreTabs(); await f.close(); throw error }
        restoreTabs()
        await f.close()
    }
    func testClaudePickedHistoryCannotAuthorizeDeliveryToAFreshFallbackSession() async throws {
        for exact in [false, true] {
            let f = try Fixture()
            f.scenario = exact ? "claude-exact-healthy" : "claude-picked-history-fresh-fallback"
            do {
                ChatAgentPrefs.setAgent("claude", for: f.key)
                let state = ChatRegistry.shared.viewState(project: f.project, key: f.key)
                state.chatAgent = "claude"
                state.chatPick = .providerResume("claude", "owned-mounted-session")
                AgentAccountPrefs.set("default", agent: "claude", for: f.project, preferenceKey: f.key)
                let original = try String(contentsOf: f.executable, encoding: .utf8)
                var receiver = original.replacingOccurrences(of: "'provider':'codex'", with: "'provider':'claude'")
                receiver = receiver.replacingOccurrences(of: "'incognito':False",
                    with: "'incognito':False,'project':sys.argv[-1],'account':'default'")
                if exact {
                    // Real Claude emits init/session only after the first input.
                    receiver = receiver.replacingOccurrences(of: "print(json.dumps({'event':'session','session_id':'owned-mounted-session'}),flush=True)", with: "# no init/session before input")
                }
                if !exact {
                    receiver = receiver.replacingOccurrences(of: "'resumed':'owned-mounted-session'",
                        with: "'resumed':'','history_session':'owned-mounted-session'")
                    receiver = receiver.replacingOccurrences(of: "'session_id':'owned-mounted-session'",
                        with: "'session_id':'owned-fresh-fallback'")
                }
                XCTAssertNotEqual(receiver, original)
                try receiver.write(to: f.executable, atomically: false, encoding: .utf8)
                f.mounts.update(f.lease, tabs: [.init(project: f.project, preferenceKey: f.key,
                    agent: "claude", chatStarted: false, ephemeral: false, fileTab: false,
                    commandemPath: f.executable.path)])
                try f.stage(f.record(name: "harbor-claude"))
                await NamedAnnounceWatch.tick(mounts: f.mounts)
                for _ in 0..<150 {
                    if exact ? (try f.read()).outcome == .delivered
                        : ChatRegistry.shared.existingChat(project: f.project, key: f.key,
                            agent: "claude")?.interruptedNotice == true { break }
                    try await Task.sleep(for: .milliseconds(20))
                }
                XCTAssertEqual(f.calls().count, 1)
                XCTAssertEqual(try f.read().outcome, exact ? .delivered : .uncertain)
                XCTAssertEqual(FileManager.default.fileExists(atPath:
                    f.root.appendingPathComponent("received.jsonl").path), exact)
                await NamedAnnounceWatch.tick(mounts: f.mounts)
                XCTAssertEqual(f.calls().count, 1, "a display-history fallback cannot retry a claimed note")
            } catch { await f.close(); throw error }
            await f.close()
        }
    }

}
