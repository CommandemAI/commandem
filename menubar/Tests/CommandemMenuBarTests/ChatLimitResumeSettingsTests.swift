import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatLimitResumeSettingsTests: XCTestCase {
    private final class CaptureProbe {
        struct Call {
            let path: String?
            let arguments: [String]
            let timeout: TimeInterval
        }
        var calls: [Call] = []
        var onStart: (() -> Void)?
        var held = false
        var succeeds = true
        private var pending: [CheckedContinuation<CommandemExec.Result, Never>] = []

        func capture(_ path: String?, _ arguments: [String], _ timeout: TimeInterval) async -> CommandemExec.Result {
            calls.append(Call(path: path, arguments: arguments, timeout: timeout))
            onStart?()
            if held { return await withCheckedContinuation { pending.append($0) } }
            return result(succeeds)
        }

        func release(_ ok: Bool) {
            guard !pending.isEmpty else { XCTFail("fixture did not hold the writer"); return }
            pending.removeFirst().resume(returning: result(ok))
        }

        func close() {
            let held = pending
            pending.removeAll()
            for continuation in held { continuation.resume(returning: result(false)) }
        }

        private func result(_ ok: Bool) -> CommandemExec.Result {
            CommandemExec.Result(ok: ok, output: "", stderr: ok ? "" : "synthetic refusal", exitCode: ok ? 0 : 1)
        }
    }

    private func withDefaults(_ body: (UserDefaults) async throws -> Void) async throws {
        let suite = "limit-resume-settings-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        try await body(defaults)
    }

    private func waitPhase(_ controller: SettingsAutosaveController<Bool>, _ phase: SettingsAutosavePhase) async {
        if controller.phase == phase { return }
        let arrived = expectation(description: "autosave reaches \(phase)")
        var fulfilled = false
        let observation = controller.$phase.sink { value in
            if value == phase && !fulfilled { fulfilled = true; arrived.fulfill() }
        }
        await fulfillment(of: [arrived], timeout: 5)
        observation.cancel()
    }

    private func waitStarted(_ probe: CaptureProbe) async {
        if !probe.calls.isEmpty { return }
        let arrived = expectation(description: "synthetic canonical writer starts")
        probe.onStart = { arrived.fulfill() }
        await fulfillment(of: [arrived], timeout: 5)
        probe.onStart = nil
    }

    func testDiscreteWriteUsesCanonicalKeyAndMirrorsOnlyAfterAcknowledgement() async throws {
        try await withDefaults { defaults in
            let probe = CaptureProbe()
            probe.held = true
            defer { probe.close() }
            let model = ChatLimitResumeSettingsModel(commandemPath: "/fixture/commandem", defaults: defaults,
                sync: PrefsSync(), capture: { await probe.capture($0, $1, $2) })
            XCTAssertTrue(model.controller.draft)
            model.controller.edit(true, kind: .discrete)
            XCTAssertTrue(probe.calls.isEmpty, "initialization must not persist")
            model.controller.edit(false, kind: .discrete)
            await waitStarted(probe)
            XCTAssertNil(defaults.object(forKey: ChatLimitResumePrefs.defaultKey))
            XCTAssertFalse(model.controller.draft)
            XCTAssertTrue(model.controller.persisted)
            XCTAssertEqual(probe.calls[0].path, "/fixture/commandem")
            XCTAssertEqual(probe.calls[0].arguments, ["prefs", "auto_resume_after_limit", "false"])
            XCTAssertEqual(probe.calls[0].timeout, 12)
            probe.release(true)
            await waitPhase(model.controller, .saved)
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, false)
            XCTAssertFalse(model.controller.persisted)
            XCTAssertFalse(model.controller.hasUnsavedChanges)
        }
    }

    func testFailureKeepsDraftAndQuietRetryUsesUpdatedPath() async throws {
        try await withDefaults { defaults in
            let probe = CaptureProbe()
            probe.succeeds = false
            let model = ChatLimitResumeSettingsModel(commandemPath: nil, defaults: defaults,
                sync: PrefsSync(), capture: { await probe.capture($0, $1, $2) })
            model.controller.edit(false, kind: .discrete)
            await waitPhase(model.controller, .failed)
            XCTAssertFalse(model.controller.draft)
            XCTAssertTrue(model.controller.persisted)
            XCTAssertNil(defaults.object(forKey: ChatLimitResumePrefs.defaultKey))
            XCTAssertNotNil(model.controller.errorMessage)
            model.controller.flush()
            XCTAssertEqual(probe.calls.count, 1, "failed saves require explicit Retry")
            model.updateCommandemPath("/fixture/resolved-commandem")
            probe.succeeds = true
            model.controller.retry()
            await waitPhase(model.controller, .saved)
            XCTAssertEqual(probe.calls.count, 2)
            XCTAssertEqual(probe.calls[1].path, "/fixture/resolved-commandem")
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, false)
        }
    }

    func testNewerSavedSettingsRetiresOlderAcknowledgementWithoutErasingDraft() async throws {
        try await withDefaults { defaults in
            let probe = CaptureProbe()
            probe.held = true
            defer { probe.close() }
            let sync = PrefsSync()
            let model = ChatLimitResumeSettingsModel(commandemPath: "/fixture/commandem", defaults: defaults,
                sync: sync, capture: { await probe.capture($0, $1, $2) })
            model.controller.edit(false, kind: .discrete)
            await waitStarted(probe)
            let unchanged = Data(#"{"settings":{}}"#.utf8)
            _ = try sync.adoptSavedSettingsJSON(unchanged, previousJSON: unchanged, defaults: defaults)
            probe.release(true)
            await waitPhase(model.controller, .failed)
            XCTAssertFalse(model.controller.draft)
            XCTAssertNil(defaults.object(forKey: ChatLimitResumePrefs.defaultKey), "stale completion must not adopt")
            probe.held = false
            model.controller.retry()
            await waitPhase(model.controller, .saved)
            XCTAssertEqual(defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool, false)
        }
    }

    func testLateLaunchHydratesOnlyAnUneditedController() async throws {
        try await withDefaults { defaults in
            let probe = CaptureProbe()
            probe.succeeds = false
            let model = ChatLimitResumeSettingsModel(commandemPath: "/fixture/commandem", defaults: defaults,
                sync: PrefsSync(), capture: { await probe.capture($0, $1, $2) })
            defaults.set(false, forKey: ChatLimitResumePrefs.defaultKey)
            model.hydrateFromAcceptedMirror()
            XCTAssertFalse(model.controller.draft)
            XCTAssertTrue(probe.calls.isEmpty)
            model.controller.edit(true, kind: .discrete)
            await waitPhase(model.controller, .failed)
            model.hydrateFromAcceptedMirror()
            XCTAssertTrue(model.controller.draft, "failed user draft must survive mirror notifications")
            XCTAssertEqual(model.controller.phase, .failed)
            XCTAssertEqual(probe.calls.count, 1)
        }
    }
}
