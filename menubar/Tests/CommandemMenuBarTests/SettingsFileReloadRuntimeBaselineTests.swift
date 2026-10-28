import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
private final class ReloadManualClock: SettingsAutosaveScheduling {
    var callbacks: [@MainActor () -> Void] = []
    func schedule(after delay: TimeInterval, _ action: @escaping @MainActor () -> Void) -> SettingsAutosaveCancellation {
        callbacks.append(action)
        return SettingsAutosaveCancellation {}
    }
}

@MainActor
private final class ReloadBaselineProbe {
    var raw = Data("old".utf8)
    var runtime = Data("{\"settings\":{}}".utf8)
    var readCount = 0, runtimeCount = 0, publishCount = 0, applyCount = 0
    var mutateDuringRuntime = false
    var failRuntime = false
    var holdRuntime = false
    var onRuntime: (() -> Void)?
    var waiter: CheckedContinuation<Data, Error>?
    var apply: ((Data) throws -> SavedSettingsAdoption)?
    var observation: SettingsFileObservation { .regular(bytes: raw, version: Data()) }
    func dependencies() -> SettingsFileAutosaveDependencies {
        .init(validate: { _ in .valid }, read: { [self] in
            readCount += 1; return observation
        }, publish: { [self] expected, bytes in
            guard expected.bytes == raw else { throw SettingsFileStoreFailure.conflict }
            publishCount += 1; raw = bytes; return observation
        }, refetchRuntime: { [self] in
            runtimeCount += 1; onRuntime?()
            if holdRuntime { return try await withCheckedThrowingContinuation { waiter = $0 } }
            if failRuntime { throw NSError(domain: "SYNTHETIC_RELOAD_SECRET_CANARY", code: 1) }
            if mutateDuringRuntime { raw = Data("external-again".utf8) }
            return runtime
        }, applyRuntimeJSON: { [self] data in
            applyCount += 1
            return try apply?(data) ?? SavedSettingsAdoption()
        })
    }
}

@MainActor
final class SettingsFileReloadRuntimeBaselineTests: XCTestCase {
    private final class WeakAdapter { weak var value: SettingsFileAutosaveAdapter? }
    private final class RecordingDefaults: UserDefaults {
        var writes: [String] = []
        override func set(_ value: Any?, forKey key: String) { writes.append(key); super.set(value, forKey: key) }
        override func removeObject(forKey key: String) { writes.append(key); super.removeObject(forKey: key) }
    }
    private func phase(_ adapter: SettingsFileAutosaveAdapter, _ expected: SettingsAutosavePhase) async {
        if adapter.phase == expected { return }
        let arrived = expectation(description: "Reload baseline writer phase")
        var once = false
        let observation = adapter.controller.$phase.sink { value in
            if value == expected && !once { once = true; arrived.fulfill() }
        }
        await fulfillment(of: [arrived], timeout: 5)
        observation.cancel()
    }
    private func json(_ armed: Bool) throws -> Data {
        try JSONSerialization.data(withJSONObject: ["settings": ["chat_allow_override": armed]], options: [.sortedKeys])
    }
    func testLegacyReloadUsesOneRawReadAndNoRuntimeRefetchOrApplication() async throws {
        let p = ReloadBaselineProbe(), clock = ReloadManualClock()
        let a = try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: p.dependencies())
        p.raw = Data("new".utf8)
        let accepted = await a.reloadSaved()
        XCTAssertTrue(accepted); XCTAssertEqual(a.draft, "new")
        XCTAssertEqual(p.readCount, 1); XCTAssertEqual(p.runtimeCount, 0)
        XCTAssertEqual(p.publishCount, 0); XCTAssertEqual(p.applyCount, 0)
    }
    func testExplicitReloadCommitsBaselineAfterObservedControllerAdoptionWithoutApply() async throws {
        let p = ReloadBaselineProbe(), clock = ReloadManualClock(), weak = WeakAdapter()
        var baselines: [Data] = [], callbackDrafts: [String] = []
        let a = try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: p.dependencies(),
            acceptReloadRuntimeBaseline: { data in
                baselines.append(data); callbackDrafts.append(weak.value?.draft ?? "missing")
                XCTAssertEqual(weak.value?.phase, .saved)
                XCTAssertFalse(weak.value?.hasUnsavedChanges ?? true)
            })
        weak.value = a
        p.raw = Data("new".utf8)
        let accepted = await a.reloadSaved()
        XCTAssertTrue(accepted); XCTAssertEqual(a.draft, "new")
        XCTAssertEqual(baselines, [p.runtime]); XCTAssertEqual(callbackDrafts, ["new"])
        XCTAssertEqual(p.readCount, 2); XCTAssertEqual(p.runtimeCount, 1)
        XCTAssertEqual(p.publishCount, 0); XCTAssertEqual(p.applyCount, 0)
    }
    func testRejectedRuntimeReloadRetainsDraftAndNeverAdvancesBaseline() async throws {
        let p = ReloadBaselineProbe(), clock = ReloadManualClock(); var callbacks = 0
        let a = try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: p.dependencies(),
            acceptReloadRuntimeBaseline: { _ in callbacks += 1 })
        a.edit("mine"); p.raw = Data("external".utf8); p.failRuntime = true
        let accepted = await a.reloadSaved()
        XCTAssertFalse(accepted); XCTAssertEqual(a.draft, "mine"); XCTAssertEqual(callbacks, 0)
        XCTAssertTrue(a.hasRecoverableDraft); XCTAssertFalse(a.statusMessage.contains("SECRET_CANARY"))
        XCTAssertEqual(p.readCount, 1); XCTAssertEqual(p.publishCount, 0); XCTAssertEqual(p.applyCount, 0)
    }
    func testChangedRawDuringRuntimeReadRefusesBaselineAndDraftAdoption() async throws {
        let p = ReloadBaselineProbe(), clock = ReloadManualClock(); var callbacks = 0
        let a = try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: p.dependencies(),
            acceptReloadRuntimeBaseline: { _ in callbacks += 1 })
        a.edit("mine"); p.raw = Data("external".utf8); p.mutateDuringRuntime = true
        let accepted = await a.reloadSaved()
        XCTAssertFalse(accepted); XCTAssertEqual(a.draft, "mine"); XCTAssertEqual(callbacks, 0)
        XCTAssertEqual(p.readCount, 2); XCTAssertEqual(p.publishCount, 0); XCTAssertEqual(p.applyCount, 0)
    }
    func testTypingDuringRuntimeReadRefusesStaleReloadAndBaseline() async throws {
        let p = ReloadBaselineProbe(), clock = ReloadManualClock(); var callbacks = 0
        let a = try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: p.dependencies(),
            acceptReloadRuntimeBaseline: { _ in callbacks += 1 })
        p.raw = Data("external".utf8); p.holdRuntime = true
        let delivered = expectation(description: "Reload runtime request delivered")
        p.onRuntime = { delivered.fulfill() }
        let request = Task { await a.reloadSaved() }
        await fulfillment(of: [delivered], timeout: 5)
        p.onRuntime = nil
        a.edit("newer")
        p.waiter?.resume(returning: p.runtime); p.waiter = nil
        let accepted = await request.value
        XCTAssertFalse(accepted); XCTAssertEqual(a.draft, "newer"); XCTAssertEqual(callbacks, 0)
        XCTAssertEqual(p.readCount, 1); XCTAssertEqual(p.publishCount, 0); XCTAssertEqual(p.applyCount, 0)
    }
    func testRuntimeBaselineCallbackSkipsInFlightWriter() async throws {
        let p = ReloadBaselineProbe(), clock = ReloadManualClock(); var callbacks = 0
        var validation: CheckedContinuation<SettingsFileDraftValidation, Never>?
        let entered = expectation(description: "Writer validation entered")
        let d = p.dependencies()
        let deps = SettingsFileAutosaveDependencies(validate: { _ in
            entered.fulfill()
            return await withCheckedContinuation { validation = $0 }
        }, read: d.read, publish: d.publish, refetchRuntime: d.refetchRuntime, applyRuntimeJSON: d.applyRuntimeJSON)
        let a = try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: deps,
            acceptReloadRuntimeBaseline: { _ in callbacks += 1 })
        a.edit("pending"); a.flush()
        await fulfillment(of: [entered], timeout: 5)
        let accepted = await a.reloadSaved()
        XCTAssertFalse(accepted); XCTAssertEqual(callbacks, 0); XCTAssertEqual(p.readCount, 0)
        XCTAssertEqual(p.runtimeCount, 0); XCTAssertTrue(a.isWriterInFlight)
        validation?.resume(returning: .rejected(.invalidTOML)); validation = nil
        await phase(a, .failed)
    }
    func testExternalReloadThenCommentOnlySaveMakesZeroRealMirrorWrites() async throws {
        let suite = "reload-baseline-mirrors-" + UUID().uuidString
        let defaults = try XCTUnwrap(RecordingDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set(false, forKey: "commandem.chatAllowOverride"); defaults.writes.removeAll()
        let p = ReloadBaselineProbe(), clock = ReloadManualClock(), sync = PrefsSync()
        var acceptedJSON = try json(false)
        p.runtime = try json(true)
        p.apply = { data in
            let receipt = try sync.adoptSavedSettingsJSON(data, previousJSON: acceptedJSON, defaults: defaults)
            acceptedJSON = data
            return receipt
        }
        let initial = p.observation
        let a = try SettingsFileAutosaveAdapter(initial: initial, scheduler: clock, dependencies: p.dependencies(),
            acceptReloadRuntimeBaseline: { acceptedJSON = $0 })
        p.raw = Data("chat_allow_override = true\n".utf8)
        let reloaded = await a.reloadSaved()
        XCTAssertTrue(reloaded); XCTAssertEqual(acceptedJSON, p.runtime)
        XCTAssertTrue(defaults.writes.isEmpty); XCTAssertEqual(p.applyCount, 0)
        XCTAssertFalse(defaults.bool(forKey: "commandem.chatAllowOverride"), "Reload must not apply mirrors")
        a.edit("# comment only\nchat_allow_override = true\n"); a.flush()
        await phase(a, .saved)
        XCTAssertEqual(p.applyCount, 1); XCTAssertTrue(defaults.writes.isEmpty)
        XCTAssertFalse(defaults.bool(forKey: "commandem.chatAllowOverride"))
    }
    func testLegacyNoCallbackOppositeRetainsOldBaselineAndDetectsConfiguredChange() async throws {
        let suite = "reload-baseline-opposite-" + UUID().uuidString
        let defaults = try XCTUnwrap(RecordingDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set(false, forKey: "commandem.chatAllowOverride"); defaults.writes.removeAll()
        let p = ReloadBaselineProbe(), clock = ReloadManualClock(), sync = PrefsSync()
        var acceptedJSON = try json(false)
        p.runtime = try json(true)
        p.apply = { data in
            let receipt = try sync.adoptSavedSettingsJSON(data, previousJSON: acceptedJSON, defaults: defaults)
            acceptedJSON = data; return receipt
        }
        let a = try SettingsFileAutosaveAdapter(initial: p.observation, scheduler: clock, dependencies: p.dependencies())
        p.raw = Data("chat_allow_override = true\n".utf8)
        let reloaded = await a.reloadSaved()
        XCTAssertTrue(reloaded)
        a.edit("# comment only\nchat_allow_override = true\n"); a.flush()
        await phase(a, .saved)
        XCTAssertEqual(defaults.writes, ["commandem.chatAllowOverride"])
        XCTAssertTrue(defaults.bool(forKey: "commandem.chatAllowOverride"))
    }
}
