import Foundation
import XCTest
@testable import CommandemMenuBar

// External draft only. Actual State/controller API; no SwiftUI/AppKit/AX or App.
@MainActor
final class SettingsFileEditorReloadRetryStateTests: XCTestCase {
    @MainActor
    private final class Fixture {
        static let initial = "agent_name = \"Initial\"\n"
        static let external = "agent_name = \"External\"\n"
        let root: URL
        let file: URL
        let sessions = SettingsFileEditSessions()
        var savedName = "Initial"
        var rejectRuntime = false
        var runtimeReads = 0
        var validations = 0
        var adoptions = 0
        var unexpected = 0

        init() throws {
            let root = FileManager.default.temporaryDirectory.appendingPathComponent(
                "settings-reload-retry-state-" + UUID().uuidString, isDirectory: true)
            self.root = root
            let file = root.appendingPathComponent("settings.toml")
            self.file = file
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                     attributes: [.posixPermissions: 0o700])
            try Self.initial.write(to: file, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        }
        func replaceSavedBytes() throws {
            try Self.external.write(to: file, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
            savedName = "External"
        }
        func environment() -> SettingsFileEditorEnvironment {
            .init(sessions: sessions, capture: { [self] path, args, stdin, timeout in
                guard path == "/synthetic-cli", stdin == nil, timeout == 15,
                      args == ["prefs", "--json"] else {
                    if args == ["prefs", "--validate-stdin", "--json"] { validations += 1 }
                    else { unexpected += 1 }
                    XCTFail("Unexpected synthetic CLI operation")
                    return SettingsFileCommandResult(exitCode: 23, stdout: Data())
                }
                runtimeReads += 1
                if rejectRuntime { return SettingsFileCommandResult(exitCode: 23, stdout: Data()) }
                do {
                    let body = try JSONSerialization.data(withJSONObject: [
                        "path": file.path, "settings": ["agent_name": savedName]
                    ], options: [.sortedKeys])
                    return SettingsFileCommandResult(exitCode: 0, stdout: body)
                } catch {
                    XCTFail("Synthetic typed JSON construction failed")
                    return SettingsFileCommandResult(exitCode: 23, stdout: Data())
                }
            }, adopt: { [self] _, _ in
                adoptions += 1
                XCTFail("Reload must not apply mirrors")
                return SavedSettingsAdoption()
            })
        }
        func cleanup() { try? FileManager.default.removeItem(at: root) }
    }

    func testDirectStateReloadAdvancesNativeReseedGenerationHealthy() async throws {
        let f = try Fixture()
        let state = SettingsFileEditorState(environment: f.environment())
        defer { state.detach(); f.cleanup() }
        await state.attach(commandemPath: "/synthetic-cli")
        let session = try XCTUnwrap(state.session)
        XCTAssertEqual(f.runtimeReads, 2)
        XCTAssertEqual(session.adapter.draft, Fixture.initial)
        XCTAssertEqual(state.reloadGeneration, 0)
        let before = state.reloadGeneration
        try f.replaceSavedBytes()

        await state.reloadSaved()

        XCTAssertTrue(state.session === session)
        XCTAssertEqual(session.adapter.draft, Fixture.external)
        XCTAssertEqual(session.adapter.phase, .saved)
        XCTAssertEqual(session.adapter.statusMessage, "Loaded saved settings.")
        XCTAssertFalse(session.adapter.hasRecoverableDraft)
        XCTAssertEqual(state.reloadGeneration, before + 1)
        XCTAssertEqual(f.runtimeReads, 3)
        XCTAssertEqual(f.validations, 0); XCTAssertEqual(f.adoptions, 0); XCTAssertEqual(f.unexpected, 0)
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Fixture.external)
    }

    func testFailedReloadThenActualStateRetryAdvancesNativeReseedGeneration() async throws {
        let f = try Fixture()
        let state = SettingsFileEditorState(environment: f.environment())
        defer { state.detach(); f.cleanup() }
        await state.attach(commandemPath: "/synthetic-cli")
        let session = try XCTUnwrap(state.session)
        XCTAssertEqual(f.runtimeReads, 2)
        XCTAssertEqual(session.adapter.draft, Fixture.initial)
        let before = state.reloadGeneration
        try f.replaceSavedBytes()
        f.rejectRuntime = true

        await state.reloadSaved()

        XCTAssertTrue(state.session === session)
        XCTAssertEqual(f.runtimeReads, 3)
        XCTAssertEqual(state.reloadGeneration, before)
        XCTAssertEqual(session.adapter.draft, Fixture.initial)
        XCTAssertNotNil(session.adapter.errorMessage)
        XCTAssertTrue(session.adapter.hasRecoverableDraft)
        XCTAssertEqual(f.validations, 0); XCTAssertEqual(f.adoptions, 0); XCTAssertEqual(f.unexpected, 0)
        f.rejectRuntime = false

        await state.retry(commandemPath: "/synthetic-cli")

        XCTAssertTrue(state.session === session)
        XCTAssertEqual(f.runtimeReads, 4)
        XCTAssertEqual(session.adapter.draft, Fixture.external)
        XCTAssertEqual(session.adapter.phase, .saved)
        XCTAssertEqual(session.adapter.statusMessage, "Loaded saved settings.")
        XCTAssertNil(session.adapter.errorMessage)
        XCTAssertFalse(session.adapter.hasRecoverableDraft)
        // Current original source is expected RED only here: Retry discarded Bool.
        XCTAssertEqual(state.reloadGeneration, before + 1,
                       "Successful Reload through Retry must trigger the same native reseed as direct Reload")
        XCTAssertEqual(f.validations, 0); XCTAssertEqual(f.adoptions, 0); XCTAssertEqual(f.unexpected, 0)
        XCTAssertEqual(try String(contentsOf: f.file, encoding: .utf8), Fixture.external)
    }
}
