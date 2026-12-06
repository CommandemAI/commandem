import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class FirstRunAccountsStepTests: XCTestCase {
    private let first = FirstRunAccountTarget(provider: "claude", profile: "default")
    private let second = FirstRunAccountTarget(provider: "claude", profile: "work")

    func testSecondProfileUsesItsOwnLoginAndProof() async {
        let first = self.first
        let second = self.second
        var profiles = ["default"]
        var launches: [FirstRunAccountTarget] = []
        var receipt: FirstRunAccountTarget?
        var evidence = FirstRunAccountEvidence(target: first, identity: "fixture-one", billing: .subscription)
        let model = FirstRunAccountsModel(
            selectedProviderIDs: ["claude", "gemini", "codex", "claude"],
            installedProviderIDs: ["claude", "codex"],
            operations: .init(
                list: { _ in profiles },
                add: { target in profiles.append(target.profile); return true },
                launch: { target in
                    XCTAssertEqual(receipt, target)
                    launches.append(target)
                    return true
                },
                probe: { _ in .verified(evidence) }
            ),
            saveOutstanding: { receipt = $0 }
        )

        await model.prepare()
        await model.check(first)
        XCTAssertEqual(model.status[first], .verified(evidence))
        await model.addAndSignIn("DEFAULT")
        XCTAssertEqual(profiles, ["default"])
        XCTAssertTrue(launches.isEmpty)
        await model.addAndSignIn("work")
        XCTAssertEqual(launches, [second])
        XCTAssertEqual(model.profiles, [first, second])
        XCTAssertEqual(model.status[second], .pending)

        await model.check(second)
        XCTAssertEqual(model.status[second], .pending)
        XCTAssertEqual(receipt, second)
        evidence = .init(target: second, identity: "fixture-two", billing: .apiCredits)
        await model.check(second)
        XCTAssertEqual(model.status[second], .verified(evidence))
        XCTAssertEqual(model.status[first]?.verifiedIdentity, "fixture-one")
        XCTAssertNil(receipt)
        model.advance()
        XCTAssertEqual(model.currentProvider, "codex")
    }

    func testResumeChecksOutstandingProfileWithoutLaunchingAgain() async {
        let second = self.second
        var checks: [FirstRunAccountTarget] = []
        var receipt: FirstRunAccountTarget? = second
        let model = FirstRunAccountsModel(
            selectedProviderIDs: ["claude"], installedProviderIDs: ["claude"], outstanding: second,
            operations: .init(
                list: { _ in ["default", "work"] },
                add: { _ in XCTFail("Unexpected creation"); return false },
                launch: { _ in XCTFail("Unexpected login launch"); return false },
                probe: { checks.append($0); return .unverified }
            ),
            saveOutstanding: { receipt = $0 }
        )

        await model.prepare()
        XCTAssertEqual(checks, [second])
        XCTAssertEqual(model.status[second], .pending)
        model.cancelPending()
        XCTAssertEqual(model.status[second], .canceled)
        XCTAssertNil(receipt)
    }

    func testFailedHandoffCanBeRetried() async {
        let first = self.first
        var launches = 0
        let model = FirstRunAccountsModel(
            selectedProviderIDs: ["claude"], installedProviderIDs: ["claude"],
            operations: .init(
                list: { _ in ["default"] }, add: { _ in false },
                launch: { _ in launches += 1; return launches == 2 },
                probe: { _ in .unverified }
            ),
            saveOutstanding: { _ in }
        )
        await model.prepare()
        await model.signIn(first)
        XCTAssertEqual(model.status[first], .launchFailed)
        await model.signIn(first)
        XCTAssertEqual(model.status[first], .pending)
    }

    func testSavedProviderResumesWithoutOpeningSignInAndCanComplete() async {
        var providerChanges: [String?] = []
        var checkedProviders: [String] = []
        var launched = false
        let model = FirstRunAccountsModel(
            selectedProviderIDs: ["claude", "codex"], installedProviderIDs: ["claude", "codex"],
            resumeProvider: "codex",
            operations: .init(
                list: { provider in checkedProviders.append(provider); return ["default"] },
                add: { _ in false },
                launch: { _ in launched = true; return true },
                probe: { _ in .unverified }),
            saveOutstanding: { _ in },
            saveProvider: { providerChanges.append($0) })

        await model.prepare()
        XCTAssertEqual(checkedProviders, ["codex"])
        XCTAssertFalse(launched)
        model.advance()
        XCTAssertNil(model.currentProvider)
        XCTAssertEqual(providerChanges, [nil])
    }

    func testWizardProgressPreservesExactProviderAndPendingProfile() throws {
        let progress = FirstRunSetupProgress(step: .accounts, providers: ["claude", "codex"],
            accountProvider: "claude", outstanding: second)
        let restored = try JSONDecoder().decode(FirstRunSetupProgress.self, from: JSONEncoder().encode(progress))
        XCTAssertEqual(restored, progress)
        XCTAssertEqual(restored.outstanding, second)
    }

    func testReadinessOnlyCannotVerifyEvenAnExactProfile() async {
        let second = self.second
        var items = """
            {"id":"agent.claude.work","kind":"agent","vendor":"claude","profile":"work",
             "state":"ok","reason":"native_status_signed_in","billing_kind":"subscription",
             "evidence":{"probe":"claude auth status --json","free":true,
                         "checked_at":"2026-01-01T00:00:00Z","last_real_use_state":"unknown"}}
            """
        let operations = FirstRunAccountOperations.live(commandemPath: "/fixture/commandem",
                                                         readinessRunner: { _, args, _ in
            XCTAssertEqual(args, ["setup", "--json", "--only", "agent.claude.work"])
            return .init(stdout: """
                {"schema_version":1,"inventory_scope":"agents","items":[\(items)]}
                """, exitCode: 0)
        })
        let exact = await operations.probe(second)
        XCTAssertEqual(exact, .unverified)
        items = items.replacingOccurrences(of: #""state":"ok","reason":"native_status_signed_in""#,
                                           with: #""state":"needs_setup","reason":"native_status_signed_out""#)
        let signedOut = await operations.probe(second)
        XCTAssertEqual(signedOut, .signedOut)
        let other = items.replacingOccurrences(of: "work", with: "default")
        items += "," + other
        let aggregate = await operations.probe(second)
        XCTAssertEqual(aggregate, .unverified)
    }
}
