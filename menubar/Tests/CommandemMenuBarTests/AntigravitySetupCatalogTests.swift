import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Injected command responses only. These controller tests never launch a
/// provider, and asynchronous methods own no NSWindow lifetime.
@MainActor
final class AntigravitySetupCatalogTests: XCTestCase {
    private struct Call: Equatable {
        let path: String
        let arguments: [String]
        let timeout: TimeInterval
    }

    private func identity(provider: String = "antigravity", profile: String = "default") -> AgentSetupIdentity {
        .init(provider: provider, profile: profile, commandemPath: "/synthetic/commandem",
              scopeKey: "synthetic-catalog-pane", generation: 1, ownerID: "synthetic-catalog-owner")
    }

    private static func wire(status: String = "available", models: [String] = ["synthetic-agy-a", "synthetic-agy-b"]) -> String {
        let object: [String: Any] = [
            "agent": "antigravity", "catalog_status": status, "models": models,
            "model_labels": Dictionary(uniqueKeysWithValues: models.map { ($0, $0 + " label") }),
            "catalog_text": "Synthetic native catalog\n" + models.joined(separator: "\n")
        ]
        return String(decoding: try! JSONSerialization.data(withJSONObject: object), as: UTF8.self)
    }

    @MainActor private final class Pending {
        let arrived: XCTestExpectation
        private var continuation: CheckedContinuation<AgentSetupController.Result, Never>?
        init(_ arrived: XCTestExpectation) { self.arrived = arrived }
        func response() async -> AgentSetupController.Result {
            await withCheckedContinuation {
                continuation = $0
                arrived.fulfill()
            }
        }
        func finish(_ value: AgentSetupController.Result) {
            let waiting = continuation
            continuation = nil
            waiting?.resume(returning: value)
        }
    }

    func testExplicitCatalogCheckPublishesModelsWithoutAccountStatusClaim() async {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        var calls: [Call] = []
        let controller = AgentSetupController(identity: identity(), runner: { path, arguments, timeout in
            calls.append(Call(path: path, arguments: arguments, timeout: timeout))
            return .init(stdout: Self.wire(), exitCode: 0)
        })
        XCTAssertTrue(calls.isEmpty)
        await controller.checkCatalog()
        XCTAssertEqual(calls, [Call(path: "/synthetic/commandem", arguments: ["model", "--agent", "antigravity", "--json"], timeout: 35)])
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models, ["synthetic-agy-a", "synthetic-agy-b"])
        XCTAssertEqual(controller.snapshot.catalog, .available)
        XCTAssertEqual(controller.snapshot.account, .notChecked)
        XCTAssertEqual(controller.cliAvailability, .unknown)
        XCTAssertNil(controller.errorMessage)
        XCTAssertTrue(controller.catalogNotice?.contains("model picker") ?? false)
    }

    func testEmptyAndUnrecognizedCatalogsDoNotClaimSignInFailure() async {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        for status in ["empty", "unrecognized"] {
            let controller = AgentSetupController(identity: identity(), runner: { _, _, _ in
                .init(stdout: Self.wire(status: status, models: []), exitCode: 0)
            })
            await controller.checkCatalog()
            XCTAssertEqual(controller.snapshot.account, .notChecked)
            XCTAssertEqual(controller.snapshot.catalog, .unavailable)
            XCTAssertTrue(ChatProviderModels.antigravityCatalog.models.isEmpty)
            XCTAssertFalse(controller.catalogNotice?.contains("Sign-in is required") ?? true)
            XCTAssertNil(controller.errorMessage)
        }
    }

    func testFailedAndMalformedChecksClearDiscoveryWithoutInventingAuthenticationFailure() async {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        let responses: [AgentSetupController.Result] = [
            .init(stdout: nil, exitCode: 1),
            .init(stdout: "not JSON", exitCode: 0),
            .init(stdout: Self.wire(), exitCode: 1),
        ]
        for response in responses {
            XCTAssertTrue(ChatProviderModels.acceptAntigravityCatalog(Data(Self.wire().utf8)))
            let controller = AgentSetupController(identity: identity(), runner: { _, _, _ in response })
            await controller.checkCatalog()
            XCTAssertEqual(controller.snapshot.account, .notChecked)
            XCTAssertEqual(controller.snapshot.catalog, .unavailable)
            XCTAssertTrue(ChatProviderModels.antigravityCatalog.models.isEmpty)
            XCTAssertNotNil(controller.errorMessage)
        }
    }

    func testUnsupportedProfileAndProviderDoNotDispatchOrRetireOtherCatalog() async {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        XCTAssertTrue(ChatProviderModels.acceptAntigravityCatalog(Data(Self.wire().utf8)))
        var calls = 0
        for target in [identity(profile: "bad name"), identity(provider: "local"), identity(provider: "codex")] {
            let controller = AgentSetupController(identity: target, runner: { _, _, _ in
                calls += 1
                return .init(stdout: Self.wire(), exitCode: 0)
            })
            await controller.checkCatalog()
            XCTAssertEqual(controller.snapshot.catalog, .unavailable)
            XCTAssertEqual(controller.snapshot.account, .notChecked)
        }
        XCTAssertEqual(calls, 0)
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models, ["synthetic-agy-a", "synthetic-agy-b"])
    }

    func testCancelledCatalogCheckCannotPublishLateSuccess() async {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        XCTAssertTrue(ChatProviderModels.acceptAntigravityCatalog(Data(Self.wire(models: ["current-model"]).utf8)))
        let pending = Pending(expectation(description: "catalog check reached injected runner"))
        let controller = AgentSetupController(identity: identity(), runner: { _, _, _ in await pending.response() })
        let task = Task { await controller.checkCatalog() }
        await fulfillment(of: [pending.arrived], timeout: 2)
        task.cancel()
        pending.finish(.init(stdout: Self.wire(models: ["late-cancelled-model"]), exitCode: 0))
        await task.value
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models, ["current-model"])
        XCTAssertEqual(controller.snapshot.catalog, .notChecked)
        XCTAssertEqual(controller.snapshot.account, .notChecked)
    }

    func testRetiredSetupCannotReplaceNewPresentationCatalog() async {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        let pending = Pending(expectation(description: "old setup check reached injected runner"))
        let old = AgentSetupController(identity: identity(), runner: { _, _, _ in await pending.response() })
        let task = Task { await old.checkCatalog() }
        await fulfillment(of: [pending.arrived], timeout: 2)
        old.invalidate()
        let current = AgentSetupController(identity: identity(), runner: { _, _, _ in
            .init(stdout: Self.wire(models: ["new-presentation-model"]), exitCode: 0)
        })
        await current.checkCatalog()
        pending.finish(.init(stdout: Self.wire(models: ["retired-presentation-model"]), exitCode: 0))
        await task.value
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models, ["new-presentation-model"])
        XCTAssertEqual(old.snapshot.catalog, .notChecked)
        XCTAssertEqual(current.snapshot.catalog, .available)
    }

    func testOlderSharedObservationCannotOverwriteOrClearNewerCatalog() async {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        let oldResponses: [AgentSetupController.Result] = [
            .init(stdout: Self.wire(models: ["outdated-model"]), exitCode: 0),
            .init(stdout: nil, exitCode: 1),
        ]
        for response in oldResponses {
            let pending = Pending(expectation(description: "older observation reached injected runner"))
            let old = AgentSetupController(identity: identity(), runner: { _, _, _ in await pending.response() })
            let task = Task { await old.checkCatalog() }
            await fulfillment(of: [pending.arrived], timeout: 2)
            // Both presentations remain valid. Global request order, rather
            // than disappearance or completion order, must arbitrate this.
            let newer = AgentSetupController(identity: identity(), runner: { _, _, _ in
                .init(stdout: Self.wire(models: ["newer-shared-model"]), exitCode: 0)
            })
            await newer.checkCatalog()
            pending.finish(response)
            await task.value
            XCTAssertEqual(ChatProviderModels.antigravityCatalog.models, ["newer-shared-model"])
            XCTAssertEqual(old.snapshot.catalog, .notChecked)
            XCTAssertNil(old.errorMessage)
            XCTAssertFalse(old.busy)
        }
    }

    func testCatalogRefusalPreservesIndependentCLIAndAccountObservations() async {
        let dependency = #"{"deps":[{"name":"claude","ok":true,"status":"ok","required":true,"detail":"synthetic observation"}]}"#
        let account = #"{"schema_version":1,"inventory_scope":"agents","items":[{"id":"agent.claude.default","kind":"agent","vendor":"claude","profile":"default","state":"ok","reason":"native_status_signed_in","evidence":{"probe":"claude auth status --json","free":true,"checked_at":"2026-10-25T00:00:00Z","last_real_use_state":"unknown"}}]}"#
        var calls = 0
        let controller = AgentSetupController(identity: identity(provider: "claude"), runner: { _, arguments, _ in
            calls += 1
            return .init(stdout: arguments.first == "doctor" ? dependency : account, exitCode: 0)
        })
        await controller.checkDependencies()
        await controller.checkProfile()
        XCTAssertEqual(controller.cliAvailability, .available)
        XCTAssertEqual(controller.snapshot.account, .checkPassed)
        await controller.checkCatalog()
        XCTAssertEqual(calls, 2, "Unsupported provider catalog must not make a third command")
        XCTAssertEqual(controller.cliAvailability, .available)
        XCTAssertEqual(controller.snapshot.account, .checkPassed)
        XCTAssertEqual(controller.snapshot.catalog, .unavailable)
    }

    func testReopenedSetupReadsPublishedCatalogThroughItsRenderedTextModel() throws {
        let publishedCatalog = AntigravityCatalogState()
        XCTAssertTrue(publishedCatalog.accept(Data(Self.wire().utf8)))
        let suite = "antigravity-catalog-setup-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        let before = defaults.persistentDomain(forName: suite) ?? [:]
        var calls = 0
        let selected = identity()
        let controller = AgentSetupController(identity: selected, runner: { _, _, _ in
            calls += 1
            return .init(stdout: nil, exitCode: nil)
        })
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let first = AgentSetupView(identity: selected, commandemModel: model, catalogState: publishedCatalog, makeController: { _ in controller })
        XCTAssertEqual(first.antigravityModelText,
                       "synthetic-agy-a label · synthetic-agy-a\nsynthetic-agy-b label · synthetic-agy-b")
        // A different explicit account-dialog check publishes before setup
        // is reconstructed. Both the retained and new presentation use the
        // shared model; no auth inference or extra check is needed.
        XCTAssertTrue(publishedCatalog.accept(Data(Self.wire(models: ["later-model"]).utf8)))
        let reopened = AgentSetupView(identity: selected, commandemModel: model, catalogState: publishedCatalog, makeController: { _ in controller })
        XCTAssertEqual(reopened.antigravityModelText, "later-model label · later-model")
        XCTAssertEqual(first.antigravityModelText, "later-model label · later-model")
        XCTAssertEqual(calls, 0)
        XCTAssertEqual(controller.snapshot.account, .notChecked)
        XCTAssertEqual((defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary, before as NSDictionary)
    }

#if DEBUG
    func testReadyAccountCatalogFixtureFitsBoundedPresentation() throws {
        _ = NSApplication.shared
        let suite = "antigravity-catalog-ready-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        let before = defaults.persistentDomain(forName: suite) ?? [:]
        let text = (1...14).map { "synthetic-model-\($0)\tSynthetic model \($0)" }.joined(separator: "\n")
        let host = NSHostingView(rootView: ProviderAccountView(antigravityCatalogFixture: text)
            .defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 760)
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        XCTAssertFalse(host.subviews.isEmpty)
        XCTAssertLessThanOrEqual(host.fittingSize.height, 760)
        XCTAssertGreaterThan(host.fittingSize.height, 250)
        XCTAssertEqual((defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary, before as NSDictionary)
    }
#endif
}
