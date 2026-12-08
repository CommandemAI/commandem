import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mounts only the setup children with private preferences and an injected
/// runner. No chat lifecycle, provider, owner window or sign-in is started.
@MainActor
final class AgentSetupViewTests: XCTestCase {
    private func identity(provider: String = "claude") -> AgentSetupIdentity {
        AgentSetupIdentity(provider: provider, profile: "fixture-profile",
            commandemPath: nil, scopeKey: "fixture-scope", generation: 7,
            ownerID: "fixture-owner")
    }

    func testAccountStatesDistinguishEvidenceFromConfigurationAndUnknown() {
        XCTAssertEqual(AgentSetupView.accountSummary(.checkPassed), "Account check passed.")
        XCTAssertTrue(AgentSetupView.accountSummary(.notChecked).contains("not checked"))
        XCTAssertTrue(AgentSetupView.accountSummary(.signedOut).contains("Sign-in is required"))
        XCTAssertTrue(AgentSetupView.accountSummary(.authenticationFailed).contains("recorded use"))
        XCTAssertTrue(AgentSetupView.accountSummary(.configurationOnly).contains("unverified"))
        XCTAssertTrue(AgentSetupView.accountSummary(.unavailable).contains("unconfirmed"))
        let unconfirmed: [AgentSetupObservation.AccountState] = [.notChecked, .configurationOnly, .unavailable]
        for value in unconfirmed {
            XCTAssertFalse(AgentSetupView.accountSummary(value).contains("passed"))
            XCTAssertFalse(AgentSetupView.accountSummary(value).contains("Sign-in is required"))
        }
    }

    func testCLIAndCatalogGapsDoNotClaimAuthenticationFailed() {
        XCTAssertTrue(AgentSetupView.cliSummary(.unknown, checked: false).contains("not been checked"))
        XCTAssertTrue(AgentSetupView.cliSummary(.unknown, checked: true).contains("could not confirm"))
        XCTAssertTrue(AgentSetupView.cliSummary(.missing, checked: true).contains("not found"))
        XCTAssertTrue(AgentSetupView.cliSummary(.available, checked: true).contains("availability confirmed"))
        XCTAssertTrue(AgentSetupView.catalogSummary(.unavailable).contains("does not establish a sign-in failure"))
        XCTAssertNotEqual(AgentSetupView.catalogSummary(.notChecked), AgentSetupView.catalogSummary(.available))
    }

    func testProviderLimitsAndOfficialLinksStaySeparate() throws {
        XCTAssertTrue(AgentSetupView.providerNote(provider: "gemini").contains("does not prove a working connection"))
        XCTAssertTrue(AgentSetupView.providerNote(provider: "api:fixture").contains("may spend provider quota"))
        // The provider note now uses Accounts, matching the setup picker.
        XCTAssertTrue(AgentSetupView.providerNote(provider: "antigravity").contains("does not use isolated CLI Accounts"))
        for provider in ["local", "apple"] {
            XCTAssertTrue(AgentSetupView.providerNote(provider: provider).contains("Subscription sign-in is not used"))
            XCTAssertNil(AgentSetupView.installationURL(provider: provider))
        }
        XCTAssertNil(AgentSetupView.installationURL(provider: "api:fixture"))
        let hosts = ["claude": "code.claude.com", "codex": "developers.openai.com",
                     "gemini": "geminicli.com", "antigravity": "antigravity.google"]
        for (provider, host) in hosts {
            let url = try XCTUnwrap(AgentSetupView.installationURL(provider: provider))
            XCTAssertEqual(url.scheme, "https")
            XCTAssertEqual(url.host, host)
        }
    }

    func testMissingCommandemPathNamesTheAppPrerequisiteWithoutDeclaringProviderMissing() throws {
        let issue = try XCTUnwrap(AgentSetupView.commandemPathIssue(nil))
        XCTAssertTrue(issue.contains("Commandem CLI cannot be located"))
        XCTAssertTrue(issue.contains("Agents & Models in Settings"))
        XCTAssertTrue(issue.contains("Checks and sign-in are unavailable"))
        XCTAssertFalse(issue.contains("provider CLI not found"))
        XCTAssertNil(AgentSetupView.commandemPathIssue("/synthetic/bin/commandem"),
                     "A located Commandem path must not show the unavailable-path explanation")
    }

    func testMountAndDismissDoNotProbeOrChangePrivatePreferences() throws {
        _ = NSApplication.shared
        let suite = "agent-setup-view-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        defaults.set("keep-this-selection", forKey: "fixture.selection")
        let before = defaults.persistentDomain(forName: suite) ?? [:]
        let selected = identity()
        var calls = 0
        var builtTargets: [AgentSetupIdentity] = []
        let controller = AgentSetupController(identity: selected, runner: { _, _, _ in
            calls += 1
            return .init(stdout: nil, exitCode: nil)
        })
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let host = NSHostingView(rootView: AnyView(AgentSetupView(
            identity: selected, commandemModel: model, makeController: { target in
                builtTargets.append(target)
                return controller
            }).defaultAppStorage(defaults)))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 680)
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        XCTAssertFalse(host.subviews.isEmpty)
        XCTAssertEqual(builtTargets, [selected])
        XCTAssertEqual(calls, 0)
        XCTAssertEqual(controller.snapshot.account, .notChecked)
        host.rootView = AnyView(EmptyView())
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        XCTAssertEqual(calls, 0, "View disappearance must not initiate a check")
        XCTAssertEqual(defaults.persistentDomain(forName: suite) as NSDictionary?, before as NSDictionary)
        XCTAssertNil(model.commandemPath)
    }
}
