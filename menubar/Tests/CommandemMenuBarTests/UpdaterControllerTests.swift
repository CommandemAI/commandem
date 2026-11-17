import Sparkle
import XCTest
@testable import CommandemMenuBar

/// The Sparkle configuration gate. Nothing here reads the real Info.plist or
/// the real defaults: the configuration is an injected dictionary, and the one
/// defaults check uses a throwaway suite.
final class UpdaterControllerTests: XCTestCase {
    private let feed = "https://example.invalid/commandem/appcast.xml"
    private let key = "dGVzdC1rZXktbm90LXJlYWw="

    func testNeitherKeyIsOffWithNoMenuItem() {
        let c = UpdaterConfiguration.read(from: ["CFBundleVersion": "1"])
        XCTAssertEqual(c, .off)
        XCTAssertFalse(c.isReady)
        XCTAssertNil(c.menuTitle)
        XCTAssertNil(c.diagnostic, "a developer build is silent, not an error")
    }

    func testBothKeysIsConfiguredWithMenuItem() {
        let c = UpdaterConfiguration.read(from: ["SUFeedURL": feed, "SUPublicEDKey": key])
        XCTAssertEqual(c, .ready(feedURL: URL(string: feed)!, publicKey: key))
        XCTAssertEqual(c.menuTitle, "Check for Updates\u{2026}")
    }

    func testOnlyOneKeyIsNotConfiguredAndNamesTheMissingKey() {
        let onlyFeed = UpdaterConfiguration.read(from: ["SUFeedURL": feed])
        XCTAssertFalse(onlyFeed.isReady)
        XCTAssertNil(onlyFeed.menuTitle)
        XCTAssertTrue(onlyFeed.diagnostic?.contains("SUPublicEDKey") == true, "\(String(describing: onlyFeed.diagnostic))")
        let onlyKey = UpdaterConfiguration.read(from: ["SUPublicEDKey": key])
        XCTAssertFalse(onlyKey.isReady)
        XCTAssertNil(onlyKey.menuTitle)
        XCTAssertTrue(onlyKey.diagnostic?.contains("SUFeedURL") == true, "\(String(describing: onlyKey.diagnostic))")
    }

    func testBlankValuesCountAsMissingAndNonHTTPSFeedIsRejected() {
        XCTAssertFalse(UpdaterConfiguration.read(from: ["SUFeedURL": "  ", "SUPublicEDKey": key]).isReady)
        let http = UpdaterConfiguration.read(from: ["SUFeedURL": "http://example.invalid/a.xml", "SUPublicEDKey": key])
        XCTAssertFalse(http.isReady)
        XCTAssertTrue(http.diagnostic?.contains("https") == true)
    }

    @MainActor func testUpdaterIsOnlyCreatedWhenConfigured() {
        var made = 0
        let factory: (SPUUpdaterDelegate) -> SPUStandardUpdaterController? = { _ in made += 1; return nil }
        for info in [[String: Any](), ["SUFeedURL": feed], ["SUPublicEDKey": key]] {
            let off = UpdaterController(info: info, makeUpdater: factory)
            XCTAssertFalse(off.start())
        }
        XCTAssertEqual(made, 0, "no updater may be built for an unconfigured bundle")
        let on = UpdaterController(info: ["SUFeedURL": feed, "SUPublicEDKey": key], makeUpdater: factory)
        _ = on.start()
        XCTAssertEqual(made, 1)
    }

    @MainActor func testConfigurationComesOnlyFromTheInjectedDictionaryNotDefaults() throws {
        let name = "commandem-updater-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        defaults.set(feed, forKey: "SUFeedURL")
        defaults.set(key, forKey: "SUPublicEDKey")
        let c = UpdaterController(info: [:], makeUpdater: { _ in nil })
        XCTAssertEqual(c.configuration, .off)
    }

    @MainActor func testSparkleInstallSuppressesTheDeveloperRelaunchBanner() {
        let c = UpdaterController(info: [:], makeUpdater: { _ in nil })
        XCTAssertTrue(AppUpdateWatch.shouldSurfaceBundleChange(sparkleInstalling: c.installInProgress))
        c.markInstalling()
        XCTAssertTrue(c.installInProgress)
        XCTAssertFalse(AppUpdateWatch.shouldSurfaceBundleChange(sparkleInstalling: c.installInProgress))
    }

    // MARK: relaunch guard seam

    @MainActor private final class FakeGuard: UpdateRelaunchGuard {
        var events: [String] = []
        var held: [@MainActor () -> Void] = []
        var completeImmediately = true
        func prepareForRelaunch(proceed: @escaping @MainActor () -> Void) {
            events.append("guard")
            if completeImmediately { proceed() } else { held.append(proceed) }
        }
    }

    @MainActor func testSparkleRelaunchRunsTheGuardFirstThenTheInstallHandler() {
        let c = UpdaterController(info: [:], makeUpdater: { _ in nil })
        let fake = FakeGuard()
        c.relaunchGuard = fake
        let postponed = c.requestRelaunch(installHandler: { fake.events.append("handler") })
        XCTAssertTrue(postponed, "Sparkle must be told to wait for the guard")
        XCTAssertEqual(fake.events, ["guard", "handler"])
    }

    @MainActor func testGuardRefusalKeepsTheRelaunchPostponed() {
        let c = UpdaterController(info: [:], makeUpdater: { _ in nil })
        let fake = FakeGuard()
        fake.completeImmediately = false
        c.relaunchGuard = fake
        var handled = 0
        XCTAssertTrue(c.requestRelaunch(installHandler: { handled += 1 }))
        XCTAssertEqual(handled, 0, "no relaunch while the guard is undecided or refused")
        // the user declined: the guard never calls proceed
        XCTAssertEqual(handled, 0)
        // approval later: runs once, even if the guard double-fires
        fake.held[0](); fake.held[0]()
        XCTAssertEqual(handled, 1)
    }

    @MainActor func testWithoutAGuardSparkleIsNotPostponed() {
        let c = UpdaterController(info: [:], makeUpdater: { _ in nil })
        var handled = 0
        XCTAssertFalse(c.requestRelaunch(installHandler: { handled += 1 }))
        XCTAssertEqual(handled, 0)
    }

    /// The production adapter enters the real admission check (descendant census
    /// of running chats) before it proceeds, and never launches the app's own
    /// relaunch helper: Sparkle does the relaunch.
    @MainActor func testProductionAdapterGoesThroughAdmissionAndNeverLaunchesTheHelper() async {
        var descendantCalls = 0, launches = 0, proceeded = 0
        AppUpdateWatch.resetGuardForTesting()
        RelaunchProgress.shared.inProgress = false
        AppUpdateWatch.guardEffectsForTesting = RelaunchGuardEffects(
            descendants: { _ in descendantCalls += 1; return [:] },
            confirm: { _, done in done(true) },
            launch: { launches += 1; return true },
            log: { _ in })
        defer {
            AppUpdateWatch.guardEffectsForTesting = nil
            AppUpdateWatch.resetGuardForTesting()
            RelaunchProgress.shared.inProgress = false
        }
        AppUpdateRelaunchGuard.shared.prepareForRelaunch { proceeded += 1 }
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        while proceeded == 0 && ProcessInfo.processInfo.systemUptime < deadline {
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTAssertEqual(proceeded, 1)
        XCTAssertGreaterThan(descendantCalls, 0, "admission must run before Sparkle proceeds")
        XCTAssertEqual(launches, 0, "Sparkle relaunches; the app's own helper must not")
    }
}
