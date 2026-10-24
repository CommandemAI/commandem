import Foundation
import XCTest
@testable import CommandemMenuBar

final class AgentSetupObservationTests: XCTestCase {
    // Recorded wire shape from setupstate.Inventory, with synthetic identities.
    private func item(provider: String = "claude", profile: String = "work",
                      state: String = "ok", reason: String = "native_status_signed_in",
                      lastUse: String = "unknown", configured: Bool? = nil) -> [String: Any] {
        let probes = ["claude": "claude auth status --json", "codex": "codex login status",
                      "gemini": "selected profile settings"]
        var value: [String: Any] = [
            "id": "agent.\(provider).\(profile)", "kind": "agent", "vendor": provider,
            "profile": profile, "state": state, "reason": reason,
            "billing_kind": "unknown", "posture": "unknown",
            "evidence": ["probe": probes[provider] ?? "unknown", "free": true,
                         "checked_at": "2026-10-23T21:00:00Z", "last_real_use_state": lastUse],
        ]
        if let configured { value["configured"] = configured }
        return value
    }

    private func report(_ items: [[String: Any]], schema: Int = 1,
                        scope: String = "agents") throws -> String {
        try json(["schema_version": schema, "inventory_scope": scope,
                  "omitted_kinds": ["api", "local", "permission"], "items": items])
    }

    private func json(_ value: [String: Any]) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), as: UTF8.self)
    }

    func testNativeSignedInAndSignedOutAreDifferentFromUnavailable() throws {
        for provider in ["claude", "codex"] {
            let healthy = AgentSetupObservation.setup(try report([item(provider: provider)]),
                                                       provider: provider, profile: "work")
            XCTAssertEqual(healthy.account, .checkPassed)
            XCTAssertEqual(healthy.cli, .available)
            XCTAssertNotNil(healthy.checkedAt)
            let signedOut = AgentSetupObservation.setup(try report([item(provider: provider,
                state: "needs_setup", reason: "native_status_signed_out")]), provider: provider, profile: "work")
            XCTAssertEqual(signedOut.account, .signedOut)
            XCTAssertEqual(signedOut.cli, .available, "A signed-out status response proves the CLI ran")
            for reason in ["probe_timeout", "probe_failed", "probe_unavailable", "probe_output_invalid", "probe_cancelled"] {
                let unknown = AgentSetupObservation.setup(try report([item(provider: provider,
                    state: "unknown", reason: reason)]), provider: provider, profile: "work")
                XCTAssertEqual(unknown.account, .unavailable)
                XCTAssertEqual(unknown.cli, .unknown)
                XCTAssertEqual(unknown.reason, reason)
            }
        }
    }

    func testLastRealUseFailureIsNotAClaimOfCurrentCLIAvailability() throws {
        for provider in ["claude", "codex", "gemini"] {
            let observed = AgentSetupObservation.setup(try report([item(provider: provider,
                state: "needs_attention", reason: "last_real_use_auth_failed", lastUse: "auth_failed")]),
                provider: provider, profile: "work")
            XCTAssertEqual(observed.account, .authenticationFailed)
            XCTAssertEqual(observed.cli, .unknown)
        }
        let contradictory = AgentSetupObservation.setup(try report([item(lastUse: "auth_failed")]),
                                                         provider: "claude", profile: "work")
        XCTAssertEqual(contradictory.account, .unavailable)
    }

    func testGeminiConfigurationCannotBecomeNativeAccountProof() throws {
        let configured = AgentSetupObservation.setup(try report([item(provider: "gemini",
            state: "unknown", reason: "profile_configured", configured: true)]), provider: "gemini", profile: "work")
        XCTAssertEqual(configured.account, .configurationOnly)
        XCTAssertEqual(configured.cli, .unknown)
        let unconfigured = AgentSetupObservation.setup(try report([item(provider: "gemini",
            state: "unknown", reason: "profile_configuration_unknown", configured: false)]),
            provider: "gemini", profile: "work")
        XCTAssertEqual(unconfigured.account, .unavailable)
        let invented = AgentSetupObservation.setup(try report([item(provider: "gemini")]),
                                                    provider: "gemini", profile: "work")
        XCTAssertEqual(invented.account, .unavailable)
    }

    func testExactTargetAndSingletonObservationAreRequired() throws {
        let healthy = item()
        var mismatches: [[String: Any]] = []
        for (key, value) in [("id", "agent.claude.other"), ("profile", "other"),
                             ("vendor", "codex"), ("kind", "api")] {
            var wrong = healthy
            wrong[key] = value
            mismatches.append(wrong)
        }
        for rows in [[], [healthy, healthy], [healthy, item(profile: "other")]] + mismatches.map({ [$0] }) {
            let observed = AgentSetupObservation.setup(try report(rows), provider: "claude", profile: "work")
            XCTAssertEqual(observed.account, .unavailable)
            XCTAssertEqual(observed.cli, .unknown)
        }
        let inherited = AgentSetupObservation.setup(try report([item(profile: "default")]),
                                                     provider: "claude", profile: "default")
        XCTAssertEqual(inherited.profile, "default")
        XCTAssertEqual(inherited.account, .checkPassed)
    }

    func testMalformedFutureAndContradictoryEvidenceRemainUnknown() throws {
        var badEvidence = item()
        badEvidence["evidence"] = ["probe": "codex login status", "free": true,
                                   "checked_at": "2026-10-23T21:00:00Z", "last_real_use_state": "unknown"]
        var badDate = item()
        badDate["evidence"] = ["probe": "claude auth status --json", "free": true,
                               "checked_at": "invalid", "last_real_use_state": "unknown"]
        var paid = item()
        paid["evidence"] = ["probe": "claude auth status --json", "free": false,
                            "checked_at": "2026-10-23T21:00:00Z", "last_real_use_state": "unknown"]
        var wrongType = item()
        wrongType["state"] = true
        for output in ["", "not JSON", try report([item()], schema: 2),
                       try report([item()], scope: "all"), try report([badEvidence]),
                       try report([badDate]), try report([paid]), try report([wrongType]),
                       try report([item(state: "ready", reason: "future_reason")])] {
            let observed = AgentSetupObservation.setup(output, provider: "claude", profile: "work")
            XCTAssertEqual(observed.account, .unavailable)
            XCTAssertEqual(observed.cli, .unknown)
        }
    }

    func testUnsupportedProvidersNeverBorrowNativeProfileProof() throws {
        let output = try report([item()])
        for provider in ["antigravity", "api:team", "local", "apple", "unknown"] {
            let observed = AgentSetupObservation.setup(output, provider: provider, profile: "work")
            XCTAssertEqual(observed.account, .unavailable)
            XCTAssertEqual(observed.cli, .unknown)
        }
    }

    func testInvalidProfileNamesCannotAcquireMatchingProof() throws {
        for profile in ["", "work\n", "work/other", ".work", String(repeating: "a", count: 49)] {
            let observed = AgentSetupObservation.setup(try report([item(profile: profile)]),
                                                        provider: "claude", profile: profile)
            XCTAssertEqual(observed.account, .unavailable)
            XCTAssertEqual(observed.cli, .unknown)
        }
    }

    func testFractionalGoTimestampAndAmbiguousLastUseStayDistinct() throws {
        var value = item()
        value["evidence"] = ["probe": "claude auth status --json", "free": true,
                             "checked_at": "2026-10-23T21:00:00.123456789Z", "last_real_use_state": "ok"]
        let observed = AgentSetupObservation.setup(try report([value]), provider: "claude", profile: "work")
        XCTAssertEqual(observed.account, .checkPassed)
        XCTAssertNotNil(observed.checkedAt)
        let ambiguous = AgentSetupObservation.setup(try report([item(state: "unknown",
            reason: "last_real_use_ambiguous", lastUse: "ambiguous")]), provider: "claude", profile: "work")
        XCTAssertEqual(ambiguous.account, .unavailable)
        XCTAssertEqual(ambiguous.cli, .unknown)
    }

    func testSetupDoesNotDiscoverCatalogOrRetainExecutableFixes() throws {
        var injected = item()
        injected["fix"] = "$(touch /synthetic/never-execute) fixture-secret-canary"
        injected["models"] = ["invented-model"]
        injected["native_output"] = "fixture-secret-canary"
        let observed = AgentSetupObservation.setup(try report([injected]), provider: "claude", profile: "work")
        XCTAssertEqual(observed.account, .checkPassed)
        XCTAssertEqual(observed.catalog, .notChecked)
        XCTAssertFalse(String(describing: observed).contains("fixture-secret-canary"))
        XCTAssertFalse(String(describing: observed).contains("invented-model"))
    }

    func testDoctorMissingAndAvailableClaudeAreDistinctFromUnknown() throws {
        func dependency(status: String, ok: Bool, required: Bool = true) -> [String: Any] {
            ["name": "claude", "ok": ok, "status": status, "required": required,
             "detail": "synthetic dependency observation", "fix": "never execute this"]
        }
        XCTAssertEqual(AgentSetupObservation.dependencies(try json(["deps": [dependency(status: "missing", ok: false)]]),
                                                          provider: "claude"), .missing)
        XCTAssertEqual(AgentSetupObservation.dependencies(try json(["deps": [dependency(status: "ok", ok: true)]]),
                                                          provider: "claude"), .available)
        for rows in [[], [dependency(status: "ok", ok: true), dependency(status: "missing", ok: false)],
                     [dependency(status: "ok", ok: false)], [dependency(status: "missing", ok: true)],
                     [dependency(status: "missing", ok: false, required: false)],
                     [dependency(status: "warn", ok: false)], [dependency(status: "skip", ok: false)]] {
            XCTAssertEqual(AgentSetupObservation.dependencies(try json(["deps": rows]), provider: "claude"), .unknown)
        }
        XCTAssertEqual(AgentSetupObservation.dependencies("invalid", provider: "claude"), .unknown)
    }

    func testMixedAPIDependencyRowsNeverProveNativeCLIAvailability() throws {
        let output = try json(["deps": [
            ["name": "openai", "ok": true, "status": "ok", "required": false, "detail": "OPENAI_API_KEY set"],
            ["name": "gemini", "ok": true, "status": "ok", "required": false, "detail": "key set"],
        ]])
        for provider in ["codex", "gemini", "antigravity", "api:team", "local", "apple"] {
            XCTAssertEqual(AgentSetupObservation.dependencies(output, provider: provider), .unknown)
        }
    }

    func testUnavailableTransportSnapshotDoesNotInventAReasonToSignIn() {
        let observed = AgentSetupObservation.unavailable(provider: "codex", profile: "work")
        XCTAssertEqual(observed.account, .unavailable)
        XCTAssertEqual(observed.cli, .unknown)
        XCTAssertEqual(observed.catalog, .notChecked)
        XCTAssertNil(observed.checkedAt)
        XCTAssertEqual(observed.reason, "check_unavailable")
    }
}
