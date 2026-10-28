import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SettingsFileEditorInitialPairTests: XCTestCase {
    private final class RecordingDefaults: UserDefaults {
        var writes: [String] = []
        override func set(_ value: Any?, forKey key: String) { writes.append(key); super.set(value, forKey: key) }
        override func removeObject(forKey key: String) { writes.append(key); super.removeObject(forKey: key) }
    }
    @MainActor
    private final class Fixture {
        let root: URL, file: URL, other: URL
        let suite: String, defaults: RecordingDefaults
        let sessions = SettingsFileEditSessions()
        let sync = PrefsSync()
        var jsonRequests = 0, validations = 0, adoptions = 0
        var armed = false
        var mutateDuringPair = false, wrongPairPath = false, malformedPair = false
        var wrongLaterPath = false, equivalentPairPath = false, holdPair = false
        var onPair: (() -> Void)?
        var pairWaiter: CheckedContinuation<Void, Never>?
        init(armed: Bool = false) throws {
            self.armed = armed
            let root = FileManager.default.temporaryDirectory.appendingPathComponent(
                "settings-initial-pair-" + UUID().uuidString, isDirectory: true)
            self.root = root
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            let file = root.appendingPathComponent("settings.toml")
            self.file = file
            self.other = root.appendingPathComponent("other.toml")
            try "chat_allow_override = \(armed ? "true" : "false")\n".write(to: file, atomically: true, encoding: .utf8)
            let suite = "settings-initial-pair-" + UUID().uuidString
            self.suite = suite
            let defaults = try XCTUnwrap(RecordingDefaults(suiteName: suite))
            self.defaults = defaults
            defaults.set(false, forKey: "commandem.chatAllowOverride"); defaults.writes.removeAll()
        }
        func cleanup() {
            defaults.removePersistentDomain(forName: suite)
            try? FileManager.default.removeItem(at: root) // Only own UUID fixture.
        }
        func response(path: String, malformed: Bool = false) throws -> Data {
            let value: Any
            if malformed { value = "not-a-bool" } else { value = armed }
            let fields: [String: Any] = ["chat_allow_override": value]
            return try JSONSerialization.data(withJSONObject: ["path": path, "settings": fields], options: [.sortedKeys])
        }
        func environment() -> SettingsFileEditorEnvironment {
            .init(sessions: sessions, capture: { [self] _, args, stdin, timeout in
                XCTAssertEqual(timeout, 15)
                if args == ["prefs", "--validate-stdin", "--json"] {
                    validations += 1; XCTAssertNotNil(stdin)
                    return SettingsFileCommandResult(exitCode: 0,
                        stdout: Data("{\"schema_version\":1,\"validation\":{\"valid\":true,\"code\":\"valid\"}}".utf8))
                }
                guard args == ["prefs", "--json"], stdin == nil else {
                    XCTFail("Unexpected source or stdin"); return SettingsFileCommandResult(exitCode: 23, stdout: Data())
                }
                jsonRequests += 1
                if jsonRequests == 2 {
                    onPair?()
                    if holdPair { await withCheckedContinuation { pairWaiter = $0 } }
                    if mutateDuringPair {
                        armed = true
                        do { try "chat_allow_override = true\n".write(to: file, atomically: true, encoding: .utf8) }
                        catch { XCTFail("Private mutation fixture failed") }
                    }
                }
                let path: String
                if jsonRequests == 2 && wrongPairPath { path = other.path }
                else if jsonRequests >= 3 && wrongLaterPath { path = other.path }
                else if jsonRequests == 2 && equivalentPairPath { path = root.path + "/unused/../settings.toml" }
                else { path = file.path }
                do {
                    return SettingsFileCommandResult(exitCode: 0,
                        stdout: try response(path: path, malformed: jsonRequests == 2 && malformedPair))
                } catch { XCTFail("Synthetic JSON fixture failed"); return SettingsFileCommandResult(exitCode: 23, stdout: Data()) }
            }, adopt: { [self] next, previous in
                adoptions += 1
                return try sync.adoptSavedSettingsJSON(next, previousJSON: previous, defaults: defaults)
            })
        }
    }
    private func phase(_ adapter: SettingsFileAutosaveAdapter, _ expected: SettingsAutosavePhase) async {
        if adapter.phase == expected { return }
        let arrived = expectation(description: "Initial-pair candidate writer phase")
        var once = false
        let observation = adapter.controller.$phase.sink { value in
            if value == expected && !once { once = true; arrived.fulfill() }
        }
        await fulfillment(of: [arrived], timeout: 5)
        observation.cancel()
    }
    func testChangedRawDuringPairRefusesInitialSessionWithoutReplacingBytes() async throws {
        let f = try Fixture(); defer { f.cleanup() }; f.mutateDuringPair = true
        let state = SettingsFileEditorState(environment: f.environment())
        await state.attach(commandemPath: "/synthetic-cli")
        XCTAssertNil(state.session); XCTAssertNotNil(state.loadIssue)
        XCTAssertEqual(f.jsonRequests, 2); XCTAssertEqual(f.adoptions, 0); XCTAssertTrue(f.defaults.writes.isEmpty)
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), "chat_allow_override = true\n")
        XCTAssertEqual(f.sessions.retainedSourceCount, 0)
        state.detach()
    }
    func testStablePairThenCommentOnlySaveMakesZeroActualMirrorWrites() async throws {
        let f = try Fixture(armed: true); defer { f.cleanup() }
        let state = SettingsFileEditorState(environment: f.environment())
        await state.attach(commandemPath: "/synthetic-cli")
        let session = try XCTUnwrap(state.session)
        XCTAssertEqual(f.jsonRequests, 2); XCTAssertEqual(session.fileURL, f.file)
        XCTAssertTrue(f.defaults.writes.isEmpty); XCTAssertEqual(f.adoptions, 0)
        session.adapter.edit("# comment only\nchat_allow_override = true\n"); session.adapter.flush()
        await phase(session.adapter, .saved)
        XCTAssertEqual(f.jsonRequests, 3); XCTAssertEqual(f.validations, 1); XCTAssertEqual(f.adoptions, 1)
        XCTAssertTrue(f.defaults.writes.isEmpty)
        XCTAssertFalse(f.defaults.bool(forKey: "commandem.chatAllowOverride"))
        state.detach()
    }
    func testWrongPairedResponsePathRefusesWithoutNewSourceOrAdoption() async throws {
        let f = try Fixture(); defer { f.cleanup() }; f.wrongPairPath = true
        let state = SettingsFileEditorState(environment: f.environment())
        await state.attach(commandemPath: "/synthetic-cli")
        XCTAssertNil(state.session); XCTAssertNotNil(state.loadIssue)
        XCTAssertEqual(f.jsonRequests, 2); XCTAssertEqual(f.adoptions, 0)
        XCTAssertFalse(FileManager.default.fileExists(atPath: f.other.path))
        XCTAssertEqual(f.sessions.retainedSourceCount, 0)
        state.detach()
    }
    func testLexicallyEquivalentPairedPathAdmitsSameSourceWithoutFilesystemPolicy() async throws {
        let f = try Fixture(); defer { f.cleanup() }; f.equivalentPairPath = true
        let state = SettingsFileEditorState(environment: f.environment())
        await state.attach(commandemPath: "/synthetic-cli")
        XCTAssertEqual(try XCTUnwrap(state.session).fileURL, f.file)
        XCTAssertNil(state.loadIssue); XCTAssertEqual(f.jsonRequests, 2); XCTAssertEqual(f.adoptions, 0)
        XCTAssertFalse(FileManager.default.fileExists(atPath: f.root.appendingPathComponent("unused").path))
        state.detach()
    }
    func testMalformedPairedTypedJSONRefusesBeforeSessionOrMirrors() async throws {
        let f = try Fixture(); defer { f.cleanup() }; f.malformedPair = true
        let state = SettingsFileEditorState(environment: f.environment())
        await state.attach(commandemPath: "/synthetic-cli")
        XCTAssertNil(state.session); XCTAssertNotNil(state.loadIssue)
        XCTAssertEqual(f.adoptions, 0); XCTAssertTrue(f.defaults.writes.isEmpty)
        XCTAssertEqual(f.sessions.retainedSourceCount, 0)
        state.detach()
    }
    func testWrongRuntimePathAfterPublishRefusesApplicationAndKeepsDraftForRetry() async throws {
        let f = try Fixture(); defer { f.cleanup() }
        let state = SettingsFileEditorState(environment: f.environment())
        await state.attach(commandemPath: "/synthetic-cli")
        let session = try XCTUnwrap(state.session); f.wrongLaterPath = true
        session.adapter.edit("# comment only\nchat_allow_override = false\n"); session.adapter.flush()
        await phase(session.adapter, .failed)
        XCTAssertEqual(f.adoptions, 0); XCTAssertTrue(f.defaults.writes.isEmpty)
        XCTAssertEqual(session.adapter.draft, "# comment only\nchat_allow_override = false\n")
        XCTAssertTrue(session.adapter.hasRecoverableDraft)
        XCTAssertEqual(session.adapter.statusMessage, "Saved, but could not apply. Your draft is kept; Retry.")
        XCTAssertFalse(FileManager.default.fileExists(atPath: f.other.path))
        state.detach()
    }
    func testDetachedAttachCannotPublishStaleInitialPairIntoSessionOwner() async throws {
        let f = try Fixture(); defer { f.cleanup() }; f.holdPair = true
        let state = SettingsFileEditorState(environment: f.environment())
        let entered = expectation(description: "Paired runtime response requested")
        f.onPair = { entered.fulfill() }
        let request = Task { await state.attach(commandemPath: "/synthetic-cli") }
        await fulfillment(of: [entered], timeout: 5)
        f.onPair = nil; state.detach()
        f.pairWaiter?.resume(returning: ()); f.pairWaiter = nil
        await request.value
        XCTAssertNil(state.session); XCTAssertEqual(f.sessions.retainedSourceCount, 0)
        XCTAssertEqual(f.adoptions, 0); XCTAssertTrue(f.defaults.writes.isEmpty)
    }
}
