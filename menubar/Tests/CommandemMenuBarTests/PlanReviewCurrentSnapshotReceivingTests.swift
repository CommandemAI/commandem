#if DEBUG
import AppKit
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Finite owned component renderer. No installed App, provider, real state or screen capture.
final class PlanReviewCurrentSnapshotReceivingTests: XCTestCase {
    func testOwnedCurrentPlanReviewProducesExactly8PNGsAndCloses() throws {
        let explicitOutput = ProcessInfo.processInfo.environment["COMMANDEM_STORED_PLAN_CURRENT_DIR"]
        let out: URL
        if let raw = explicitOutput {
            guard raw.hasPrefix("/tmp/") || raw.hasPrefix("/private/tmp/") else {
                return XCTFail("INSTRUMENT_INVALID: explicit output is not private temporary component root")
            }
            out = URL(fileURLWithPath: raw, isDirectory: true)
        } else {
            out = FileManager.default.temporaryDirectory.appendingPathComponent(
                "stored-plan-current-native-" + UUID().uuidString, isDirectory: true)
            try FileManager.default.createDirectory(at: out, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
        }
        var rendererClosed = false
        var imageInventoryPassed = false
        defer {
            if explicitOutput == nil && imageInventoryPassed { try? FileManager.default.removeItem(at: out) }
        }
        let raw = out.path
        let attributes = try FileManager.default.attributesOfItem(atPath: raw)
        XCTAssertEqual(attributes[.type] as? FileAttributeType, .typeDirectory)
        XCTAssertEqual((attributes[.posixPermissions] as? NSNumber)?.intValue, 0o700)
        XCTAssertEqual((attributes[.ownerAccountID] as? NSNumber)?.uint32Value, getuid())
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              (attributes[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
              try FileManager.default.contentsOfDirectory(atPath: raw).isEmpty else {
            return XCTFail("INSTRUMENT_INVALID: output must be owned private empty directory")
        }
        var package = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while package.path != "/", !FileManager.default.fileExists(atPath: package.appendingPathComponent("Package.swift").path) {
            package.deleteLastPathComponent()
        }
        let executable = package.appendingPathComponent(".build/debug/CommandemMenuBar")
        guard FileManager.default.isExecutableFile(atPath: executable.path) else {
            return XCTFail("INSTRUMENT_INVALID: current SwiftPM debug renderer missing")
        }
        // A full-suite caller need not provide HOME/support overrides. Each
        // selected renderer owns fresh private state and a private defaults home.
        let stateRoot = URL(fileURLWithPath: "/tmp", isDirectory: true)
            .appendingPathComponent("stored-plan-child-state-" + UUID().uuidString, isDirectory: true)
            .resolvingSymlinksInPath()
        try FileManager.default.createDirectory(at: stateRoot, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer {
            if rendererClosed { try? FileManager.default.removeItem(at: stateRoot) }
            else { print("PLAN_REVIEW_CHILD_STATE_RETAINED \(stateRoot.path)") }
        }
        let home = stateRoot.appendingPathComponent("home", isDirectory: true)
        let support = home.appendingPathComponent("support", isDirectory: true)
        let temporary = home.appendingPathComponent("tmp", isDirectory: true)
        for directory in [home, support, temporary] {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                   attributes: [.posixPermissions: 0o700])
        }
        var env = ProcessInfo.processInfo.environment
        env["HOME"] = home.path
        env["CFFIXED_USER_HOME"] = home.path
        env["COMMANDEM_HOME"] = support.path
        env["COMMANDEM_SUPPORT_DIR"] = support.path
        env["TMPDIR"] = temporary.path
        env["COMMANDEM_NO_DOTENV"] = "1"
        env["POLARIS_SNAPSHOT"] = raw
        env["COMMANDEM_SNAPSHOT_ONLY"] = "stored-plan-review-current"
        env["COMMANDEM_SNAPSHOT_SCALE"] = "2"
        let result = try SnapshotChildLifetime.run(executable: executable, environment: env,
            repository: package.deletingLastPathComponent(),
            receiptURL: out.appendingPathComponent("renderer-lifetime.json"))
        rendererClosed = result.receipt.renderer_reaped && result.receipt.guardian_reaped
            && result.receipt.owned_group_absent && result.receipt.cleanup_status == "closed"
        XCTAssertTrue(result.receipt.renderer_reaped)
        XCTAssertTrue(result.receipt.guardian_reaped)
        XCTAssertTrue(result.receipt.owned_group_absent)
        XCTAssertEqual(result.receipt.cleanup_status, "closed")
        XCTAssertEqual(result.receipt.outcome, "child_exit")
        XCTAssertEqual(result.watchdogStatus, 0)
        XCTAssertEqual(result.receipt.renderer_returncode, 0)
        guard result.receipt.renderer_reaped, result.receipt.guardian_reaped,
              result.receipt.owned_group_absent, result.receipt.cleanup_status == "closed",
              result.receipt.outcome == "child_exit", result.watchdogStatus == 0,
              result.receipt.renderer_returncode == 0 else { return }
        let files = try FileManager.default.contentsOfDirectory(atPath: raw)
        let pngs = files.filter { $0.hasSuffix(".png") }.sorted()
        XCTAssertEqual(pngs, PlanReviewCurrentSnapshotCatalog.names.sorted())
        XCTAssertEqual(Set(files), Set(PlanReviewCurrentSnapshotCatalog.names + ["renderer-lifetime.json"]))
        for name in PlanReviewCurrentSnapshotCatalog.names {
            let file = out.appendingPathComponent(name)
            let attrs = try FileManager.default.attributesOfItem(atPath: file.path)
            let size = try XCTUnwrap(attrs[.size] as? NSNumber).intValue
            guard size > 5000, size <= 50_000_000 else { return XCTFail("INSTRUMENT_INVALID: missing/blank/oversized component PNG \(name), bytes=\(size)") }
            let image = try XCTUnwrap(NSBitmapImageRep(data: Data(contentsOf: file)))
            XCTAssertGreaterThan(image.pixelsWide, 0)
            XCTAssertGreaterThan(image.pixelsHigh, 0)
            let nominalWidth = name.contains("-700-") ? 700 : 1100
            XCTAssertTrue([700, 1100].contains(nominalWidth))
            XCTAssertEqual(image.pixelsWide, nominalWidth * 2)
            XCTAssertEqual(image.pixelsHigh, 1500)
            print("STORED_PLAN_CURRENT_PNG name=\(name) pixels=\(image.pixelsWide)x\(image.pixelsHigh) bytes=\(size) component_only=true")
        }
        imageInventoryPassed = pngs == PlanReviewCurrentSnapshotCatalog.names.sorted()
            && Set(files) == Set(PlanReviewCurrentSnapshotCatalog.names + ["renderer-lifetime.json"])
    }
}
#endif
