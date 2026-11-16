import AppKit
import Foundation
import Sparkle
import XCTest
@testable import CommandemMenuBar

@MainActor
final class UpdaterTerminalLifecycleReceivingTests: XCTestCase {
    private func withStoppedPrivateUpdater(_ body: (UpdaterController, SPUUpdater) throws -> Void) throws {
        let identifier = "com.commandem.tests.updater." + UUID().uuidString
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(identifier+".bundle", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let contents = root.appendingPathComponent("Contents", isDirectory: true)
        try FileManager.default.createDirectory(at: contents, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        let info: [String: Any] = ["CFBundleIdentifier": identifier, "CFBundleName": "UpdaterFixture",
            "CFBundlePackageType": "BNDL", "CFBundleVersion": "1"]
        try PropertyListSerialization.data(fromPropertyList: info, format: .xml, options: 0)
            .write(to: contents.appendingPathComponent("Info.plist"), options: .withoutOverwriting)
        let bundle = try XCTUnwrap(Bundle(url: root))
        XCTAssertEqual(bundle.bundleIdentifier, identifier)
        let controller = UpdaterController(info: [:], makeUpdater: { _ in
            XCTFail("Stopped fixture must never start/create the standard updater"); return nil
        })
        // Sparkle2.10.1 constructors only; neither startUpdater nor any check
        // is invoked. Host/application are the private bundle, not the owner app.
        let driver = SPUStandardUserDriver(hostBundle: bundle, delegate: nil)
        let updater = SPUUpdater(hostBundle: bundle, applicationBundle: bundle, userDriver: driver, delegate: controller)
        XCTAssertNil(controller.standardController)
        try body(controller, updater)
        XCTAssertNil(controller.standardController)
    }
    func testProductionWatchBindsItsGuardBeforeSparkleCanStart() throws {
        let repo = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: repo.appendingPathComponent("menubar/Sources/CommandemMenuBar/AppUpdateWatch.swift"), encoding: .utf8)
        let start = try XCTUnwrap(source.range(of: "static func start(onStale:"))
        let body = String(source[start.lowerBound...])
        let guardBinding = try XCTUnwrap(body.range(of: "UpdaterController.shared.relaunchGuard ="))
        let updaterStart = try XCTUnwrap(body.range(of: "UpdaterController.shared.start()"))
        XCTAssertLessThan(guardBinding.lowerBound, updaterStart.lowerBound,
            "Production relaunch guard must already exist when the updater factory starts Sparkle")
    }
    func testActualAbortDelegateRestoresBannerForFailedAndCancelledInstallation() throws {
        try withStoppedPrivateUpdater { controller, updater in
            let delegate: SPUUpdaterDelegate = controller
            //4007 is SUInstallationCanceledError in the pinned Sparkle header.
            for code in [1, 4007] {
                controller.markInstalling()
                XCTAssertFalse(AppUpdateWatch.shouldSurfaceBundleChange(sparkleInstalling: controller.installInProgress))
                XCTAssertTrue(controller.responds(to: Selector(("updater:didAbortWithError:"))))
                delegate.updater?(updater, didAbortWithError: NSError(domain: SUSparkleErrorDomain, code: code))
                XCTAssertFalse(controller.installInProgress, "A terminal error/cancel must not suppress relaunch notices for the remaining session")
                XCTAssertTrue(AppUpdateWatch.shouldSurfaceBundleChange(sparkleInstalling: controller.installInProgress))
            }
        }
    }
    func testActualDownloadCancellationDelegateRestoresBanner() throws {
        try withStoppedPrivateUpdater { controller, updater in
            let delegate: SPUUpdaterDelegate = controller
            controller.markInstalling()
            XCTAssertTrue(controller.responds(to: Selector(("userDidCancelDownload:"))))
            delegate.userDidCancelDownload?(updater)
            XCTAssertFalse(controller.installInProgress)
            XCTAssertTrue(AppUpdateWatch.shouldSurfaceBundleChange(sparkleInstalling: controller.installInProgress))
        }
    }
}
