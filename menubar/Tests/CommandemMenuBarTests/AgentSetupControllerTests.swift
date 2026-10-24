import XCTest
@testable import CommandemMenuBar

@MainActor
final class AgentSetupControllerTests: XCTestCase {
    private struct Call: Equatable {
        let path: String
        let arguments: [String]
        let timeout: TimeInterval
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
        func finish(_ result: AgentSetupController.Result) {
            continuation?.resume(returning: result)
            continuation = nil
        }
    }

    private func identity(provider: String = "claude", profile: String = "work",
                          path: String? = "/synthetic/bin/commandem") -> AgentSetupIdentity {
        .init(provider: provider, profile: profile, commandemPath: path,
              scopeKey: "synthetic-pane", generation: 7, ownerID: "synthetic-owner")
    }

    private static func wire(provider: String = "claude", profile: String = "work",
                             state: String = "ok", reason: String = "native_status_signed_in") -> String {
        let value: [String: Any] = ["schema_version": 1, "inventory_scope": "agents", "items": [[
            "id": "agent.\(provider).\(profile)", "kind": "agent", "vendor": provider,
            "profile": profile, "state": state, "reason": reason,
            "evidence": ["probe": provider == "claude" ? "claude auth status --json" : "codex login status",
                         "free": true, "checked_at": "2026-10-23T21:00:00Z", "last_real_use_state": "unknown"]
        ]]]
        return String(decoding: try! JSONSerialization.data(withJSONObject: value), as: UTF8.self)
    }

    private static func success(_ output: String) -> AgentSetupController.Result {
        .init(stdout: output, exitCode: 0)
    }

    func testConstructionStartsNoAutomaticWorkAndDoesNotClaimReadiness() {
        var calls = 0
        let target = identity()
        let controller = AgentSetupController(identity: target, runner: { _, _, _ in
            calls += 1
            return Self.success(Self.wire())
        })
        XCTAssertEqual(calls, 0)
        XCTAssertEqual(controller.identity, target)
        XCTAssertFalse(controller.busy)
        XCTAssertNil(controller.errorMessage)
        XCTAssertEqual(controller.snapshot, .init(provider: "claude", profile: "work"))
        XCTAssertEqual(controller.dependenciesCLI, .unknown)
    }

    func testExplicitProfileCheckForwardsExactSelectedProfileWithoutCheckExitSemantics() async {
        var calls: [Call] = []
        let controller = AgentSetupController(identity: identity(provider: "codex", profile: "work.B"), runner: { path, args, timeout in
            calls.append(Call(path: path, arguments: args, timeout: timeout))
            return Self.success(Self.wire(provider: "codex", profile: "work.B"))
        })
        await controller.checkProfile()
        XCTAssertEqual(calls, [.init(path: "/synthetic/bin/commandem",
            arguments: ["setup", "--json", "--only", "agent.codex.work.B"], timeout: 15)])
        XCTAssertEqual(controller.snapshot.account, .checkPassed)
        XCTAssertEqual(controller.snapshot.cli, .available)
        XCTAssertEqual(controller.snapshot.catalog, .notChecked)
        XCTAssertFalse(controller.busy)
        XCTAssertNil(controller.errorMessage)
    }

    func testExplicitDependencyCheckUsesArgvAndDoesNotBecomeAuthenticationProof() async {
        var calls: [Call] = []
        let controller = AgentSetupController(identity: identity(), runner: { path, args, timeout in
            calls.append(Call(path: path, arguments: args, timeout: timeout))
            return Self.success(#"{"deps":[{"name":"claude","status":"ok","ok":true,"required":true,"detail":"synthetic executable"}]}"#)
        })
        await controller.checkDependencies()
        XCTAssertEqual(calls, [.init(path: "/synthetic/bin/commandem",
            arguments: ["doctor", "--deps", "--json"], timeout: 15)])
        XCTAssertEqual(controller.dependenciesCLI, .available)
        XCTAssertEqual(controller.snapshot.account, .notChecked)
        XCTAssertEqual(controller.snapshot.cli, .unknown)
        XCTAssertNil(controller.snapshot.checkedAt)
    }

    func testSignedOutRequiresSuccessfulExactNativeObservation() async {
        let controller = AgentSetupController(identity: identity(), runner: { _, _, _ in
            Self.success(Self.wire(state: "needs_setup", reason: "native_status_signed_out"))
        })
        await controller.checkProfile()
        XCTAssertEqual(controller.snapshot.account, .signedOut)
        XCTAssertEqual(controller.snapshot.cli, .available)
        XCTAssertNil(controller.errorMessage)
    }

    func testUnknownMalformedAndFailedChecksNeverBecomeSignedOutOrExposeRawOutput() async {
        let responses: [AgentSetupController.Result] = [
            Self.success("not JSON PRIVATE_FIXTURE_DIAGNOSTIC"),
            Self.success(Self.wire(state: "unknown", reason: "probe_unavailable")),
            .init(stdout: Self.wire(state: "needs_setup", reason: "native_status_signed_out"), exitCode: 1),
            .init(stdout: nil, exitCode: nil),
        ]
        for response in responses {
            let controller = AgentSetupController(identity: identity(), runner: { _, _, _ in response })
            await controller.checkProfile()
            XCTAssertEqual(controller.snapshot.account, .unavailable)
            XCTAssertEqual(controller.snapshot.cli, .unknown)
            XCTAssertEqual(controller.errorMessage, AgentSetupController.unavailableMessage)
            XCTAssertFalse(controller.errorMessage?.contains("PRIVATE_FIXTURE_DIAGNOSTIC") ?? true)
        }
    }

    func testWrongProfileResponseCannotCertifySelectedProfile() async {
        let controller = AgentSetupController(identity: identity(profile: "work.B"), runner: { _, _, _ in
            Self.success(Self.wire(profile: "work.A"))
        })
        await controller.checkProfile()
        XCTAssertEqual(controller.snapshot.profile, "work.B")
        XCTAssertEqual(controller.snapshot.account, .unavailable)
        XCTAssertEqual(controller.snapshot.cli, .unknown)
    }

    func testInvalidSelectorsAreRejectedBeforeAnyRunnerInvocation() async {
        var calls = 0
        var targets = [identity(provider: "local"), identity(provider: "codex,claude"), identity(provider: "Claude")]
        for profile in ["", ".work", "work,claude", "work/profile", "work\nother", "é", String(repeating: "a", count: 49)] {
            targets.append(identity(profile: profile))
        }
        for target in targets {
            let controller = AgentSetupController(identity: target, runner: { _, _, _ in
                calls += 1
                return Self.success(Self.wire())
            })
            await controller.checkProfile()
            await controller.checkDependencies()
            XCTAssertEqual(controller.snapshot.account, .unavailable)
            XCTAssertEqual(controller.dependenciesCLI, .unknown)
            XCTAssertFalse(controller.busy)
        }
        XCTAssertEqual(calls, 0)
    }

    func testUnresolvedCLIIsUnknownAndStartsNoRunner() async {
        var calls = 0
        for path in [nil, "relative-commandem", "/fixture\0other"] as [String?] {
            let controller = AgentSetupController(identity: identity(path: path), runner: { _, _, _ in
                calls += 1
                return Self.success(Self.wire())
            })
            await controller.checkProfile()
            await controller.checkDependencies()
            XCTAssertEqual(controller.snapshot.cli, .unknown)
            XCTAssertEqual(controller.snapshot.account, .unavailable)
            XCTAssertEqual(controller.dependenciesCLI, .unknown)
        }
        XCTAssertEqual(calls, 0)
    }

    func testDuplicateClicksAndOtherCheckShareOneInFlightRunner() async {
        let pending = Pending(expectation(description: "selected Profile check delivered"))
        var calls = 0
        let controller = AgentSetupController(identity: identity(), runner: { _, _, _ in
            calls += 1
            return await pending.response()
        })
        let first = Task { await controller.checkProfile() }
        await fulfillment(of: [pending.arrived], timeout: 2)
        XCTAssertTrue(controller.busy)
        await controller.checkProfile()
        await controller.checkDependencies()
        XCTAssertEqual(calls, 1)
        pending.finish(Self.success(Self.wire()))
        await first.value
        XCTAssertFalse(controller.busy)
        XCTAssertEqual(controller.snapshot.account, .checkPassed)
    }

    func testAlreadyCancelledExplicitCheckStartsNoRunner() async {
        var calls = 0
        let controller = AgentSetupController(identity: identity(), runner: { _, _, _ in
            calls += 1
            return Self.success(Self.wire())
        })
        let task = Task { await controller.checkProfile() }
        task.cancel()
        await task.value
        XCTAssertEqual(calls, 0)
        XCTAssertEqual(controller.snapshot.account, .notChecked)
        XCTAssertFalse(controller.busy)
    }

    func testInvalidatedLateAResultCannotPublishAndNewBRemainsIndependent() async {
        let pending = Pending(expectation(description: "old target A delivered"))
        var oldCalls = 0
        var cancellationObserved = false
        let old = AgentSetupController(identity: identity(profile: "work.A"), runner: { _, _, _ in
            oldCalls += 1
            let result = await pending.response()
            cancellationObserved = Task.isCancelled
            return result
        })
        let first = Task { await old.checkProfile() }
        await fulfillment(of: [pending.arrived], timeout: 2)
        old.invalidate()
        let current = AgentSetupController(identity: identity(profile: "work.B"), runner: { _, _, _ in
            Self.success(Self.wire(profile: "work.B", state: "needs_setup", reason: "native_status_signed_out"))
        })
        await current.checkProfile()
        pending.finish(Self.success(Self.wire(profile: "work.A")))
        await first.value
        await old.checkProfile()
        await old.checkDependencies()
        XCTAssertEqual(oldCalls, 1, "Invalidation is sticky even after the old runner returns")
        XCTAssertTrue(cancellationObserved, "The owned check receives cancellation as well as stale-result rejection")
        XCTAssertEqual(old.snapshot.account, .notChecked)
        XCTAssertFalse(old.busy)
        XCTAssertNil(old.errorMessage)
        XCTAssertEqual(current.snapshot.profile, "work.B")
        XCTAssertEqual(current.snapshot.account, .signedOut)
    }

    func testExplicitDependencyMissingAndMalformedResultsStayDistinct() async {
        let missing = AgentSetupController(identity: identity(), runner: { _, _, _ in
            Self.success(#"{"deps":[{"name":"claude","status":"missing","ok":false,"required":true,"detail":"not found on PATH"}]}"#)
        })
        await missing.checkDependencies()
        XCTAssertEqual(missing.dependenciesCLI, .missing)
        XCTAssertEqual(missing.snapshot.account, .notChecked)
        let unavailable = AgentSetupController(identity: identity(), runner: { _, _, _ in
            Self.success("malformed dependency diagnostic")
        })
        await unavailable.checkDependencies()
        XCTAssertEqual(unavailable.dependenciesCLI, .unknown)
        XCTAssertEqual(unavailable.errorMessage, AgentSetupController.unavailableMessage)
    }

    func testGeminiConfigurationDoesNotBecomeSuccessfulAccountCheck() async {
        let output = #"{"schema_version":1,"inventory_scope":"agents","items":[{"id":"agent.gemini.work","kind":"agent","vendor":"gemini","profile":"work","state":"unknown","reason":"profile_configured","configured":true,"evidence":{"probe":"selected profile settings","free":true,"checked_at":"2026-10-23T21:00:00Z","last_real_use_state":"unknown"}}]}"#
        let controller = AgentSetupController(identity: identity(provider: "gemini"), runner: { _, _, _ in
            Self.success(output)
        })
        await controller.checkProfile()
        XCTAssertEqual(controller.snapshot.account, .configurationOnly)
        XCTAssertEqual(controller.snapshot.cli, .unknown)
        XCTAssertEqual(controller.snapshot.catalog, .notChecked)
    }

    func testNewerNativeProfileSuccessRetiresOlderDisplayedMissingCLI() async {
        var arguments: [[String]] = []
        let controller = AgentSetupController(identity: identity(), runner: { _, args, _ in
            arguments.append(args)
            if args.first == "doctor" {
                return Self.success(#"{"deps":[{"name":"claude","status":"missing","ok":false,"required":true,"detail":"not found on PATH"}]}"#)
            }
            return Self.success(Self.wire())
        })
        await controller.checkDependencies()
        XCTAssertEqual(controller.cliAvailability, .missing)
        await controller.checkProfile()
        XCTAssertEqual(arguments, [["doctor", "--deps", "--json"],
                                  ["setup", "--json", "--only", "agent.claude.work"]])
        XCTAssertEqual(controller.snapshot.account, .checkPassed)
        XCTAssertEqual(controller.snapshot.cli, .available)
        XCTAssertEqual(controller.dependenciesCLI, .missing,
                       "The older raw dependency observation remains distinct from the current display")
        XCTAssertEqual(controller.cliAvailability, .available,
                       "CHRONOLOGY_RED: a newer native status response proves this CLI ran after the missing observation")
    }

    func testNewerMissingCLIResultRetiresOlderAccountPassWithoutClaimingSignedOut() async {
        var arguments: [[String]] = []
        let controller = AgentSetupController(identity: identity(), runner: { _, args, _ in
            arguments.append(args)
            if args.first == "doctor" {
                return Self.success(#"{"deps":[{"name":"claude","status":"missing","ok":false,"required":true,"detail":"not found on PATH"}]}"#)
            }
            return Self.success(Self.wire())
        })
        await controller.checkProfile()
        XCTAssertEqual(controller.snapshot.account, .checkPassed)
        await controller.checkDependencies()
        XCTAssertEqual(arguments, [["setup", "--json", "--only", "agent.claude.work"],
                                  ["doctor", "--deps", "--json"]])
        XCTAssertEqual(controller.cliAvailability, .missing)
        XCTAssertEqual(controller.dependenciesCLI, .missing)
        XCTAssertTrue([AgentSetupObservation.AccountState.notChecked, .unavailable].contains(controller.snapshot.account),
                      "CHRONOLOGY_RED: newer executable absence retires the current account-passed presentation")
        XCTAssertNotEqual(controller.snapshot.account, .signedOut,
                          "Missing executable evidence does not establish that the Profile is signed out")
    }

    func testUnknownNewerDependenciesCannotClaimMissingOrSignOut() async {
        let controller = AgentSetupController(identity: identity(), runner: { _, args, _ in
            if args.first == "doctor" { return Self.success("unavailable dependency observation") }
            return Self.success(Self.wire())
        })
        await controller.checkProfile()
        let checkedAt = controller.snapshot.checkedAt
        await controller.checkDependencies()
        XCTAssertEqual(controller.dependenciesCLI, .unknown)
        XCTAssertEqual(controller.cliAvailability, .unknown)
        XCTAssertEqual(controller.snapshot.account, .checkPassed,
                       "An unknown dependency check does not refute the earlier account observation")
        XCTAssertEqual(controller.snapshot.checkedAt, checkedAt)
        XCTAssertEqual(controller.snapshot.catalog, .notChecked)
    }

    func testDependencyAvailableAfterMissingCannotReestablishAccountPass() async {
        var dependencyChecks = 0
        let controller = AgentSetupController(identity: identity(), runner: { _, args, _ in
            guard args.first == "doctor" else { return Self.success(Self.wire()) }
            dependencyChecks += 1
            if dependencyChecks == 1 {
                return Self.success(#"{"deps":[{"name":"claude","status":"missing","ok":false,"required":true,"detail":"not found on PATH"}]}"#)
            }
            return Self.success(#"{"deps":[{"name":"claude","status":"ok","ok":true,"required":true,"detail":"synthetic executable"}]}"#)
        })
        await controller.checkProfile()
        await controller.checkDependencies()
        XCTAssertEqual(controller.snapshot.account, .notChecked)
        XCTAssertNil(controller.snapshot.checkedAt)
        await controller.checkDependencies()
        XCTAssertEqual(controller.cliAvailability, .available)
        XCTAssertEqual(controller.dependenciesCLI, .available)
        XCTAssertEqual(controller.snapshot.account, .notChecked,
                       "Executable availability supplies no new account-authentication proof")
        XCTAssertEqual(controller.snapshot.catalog, .notChecked)
        XCTAssertEqual(controller.snapshot.reason, "account_check_retired_cli_missing")
    }
}
