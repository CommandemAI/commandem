import AppKit
import SwiftUI
import Vision
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SidebarGitReadHonestyTests: XCTestCase {
    override func setUp() async throws { try await OCRWarmupFixture.prepare() }

    func testFailedGitReadDoesNotRenderClean() async throws {
        _ = NSApplication.shared
        let suite = "audit-fleet-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        for kind in ["empty", "failed"] {
            let dir = FileManager.default.temporaryDirectory.appendingPathComponent("audit-fleet-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            defer { try? FileManager.default.removeItem(at: dir) }
            let git = Process()
            git.executableURL = URL(fileURLWithPath: "/usr/bin/git")
            git.arguments = ["init", "-q", dir.path]
            try git.run(); git.waitUntilExit(); XCTAssertEqual(git.terminationStatus, 0)
            if kind == "failed" {
                try Data("broken-index".utf8).write(to: dir.appendingPathComponent(".git/index"))
            }
            let probe = CommandemDiff()
            await probe.loadFileList(workingDir: dir.path)
            if kind == "failed" { XCTAssertNotNil(probe.lastError, "the real Git failure must reach the producer") }
            else { XCTAssertNil(probe.lastError) }
            let mountedStart = ProcessInfo.processInfo.systemUptime
            var mountedReceipts = 0
            let previousReadObserver = SidebarChangesReadDiagnostics.sink
            SidebarChangesReadDiagnostics.sink = { observedDir, observation in
                guard observedDir == dir.path, mountedReceipts < 16 else { return }
                mountedReceipts += 1
                print("SIDEBAR-MOUNTED kind=\(kind) phase=\(observation.phase) controller=\(observation.controller) direct_probe=\(observation.controller == ObjectIdentifier(probe)) cancelled=\(observation.cancelled) loading=\(observation.loading) error=\(observation.errorPresent) rows=\(observation.rows) elapsed=\(ProcessInfo.processInfo.systemUptime - mountedStart)")
            }
            defer { SidebarChangesReadDiagnostics.sink = previousReadObserver }
            let host = NSHostingView(rootView: AnyView(SidebarChangesPanel(project: "fixture", workingDir: dir.path, onOpenDiff: {})
                .defaultAppStorage(defaults).environment(\.colorScheme, .light).background(Color.white)))
            host.frame = NSRect(x: 0, y: 0, width: 920, height: 700)
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 920, height: 700), styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none; window.contentView = host; window.orderFront(nil)
            defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
            var captured = ""
            var lastBitmap: NSBitmapImageRep?
            defer {
                let appAppearance = NSApp.appearance?.name.rawValue ?? "inherited"
                let windowAppearance = window.appearance?.name.rawValue ?? "inherited"
                print("SIDEBAR-NATIVE kind=\(kind) app=\(appAppearance) app_effective=\(NSApp.effectiveAppearance.name.rawValue) window=\(windowAppearance) window_effective=\(window.effectiveAppearance.name.rawValue) host_effective=\(host.effectiveAppearance.name.rawValue) theme_active=\(ThemeStore.current != nil) theme_dark=\(String(describing: ThemeStore.current?.isDark)) host_frame=\(NSStringFromRect(host.frame)) host_bounds=\(NSStringFromRect(host.bounds)) window_frame=\(NSStringFromRect(window.frame)) mounted_receipts=\(mountedReceipts)")
                if let root = ProcessInfo.processInfo.environment["COMMANDEM_AUDIT_SNAPSHOT_DIR"], let lastBitmap {
                    do {
                        try FileManager.default.createDirectory(atPath: root, withIntermediateDirectories: true,
                            attributes: [.posixPermissions: 0o700])
                        try XCTUnwrap(lastBitmap.representation(using: .png, properties: [:]))
                            .write(to: URL(fileURLWithPath: root).appendingPathComponent("sidebar-" + kind + "-last.png"))
                        print("SIDEBAR-LAST-BITMAP kind=\(kind) retained=true")
                    } catch { print("SIDEBAR-LAST-BITMAP kind=\(kind) retained=false") }
                }
            }
            let observationStart = ProcessInfo.processInfo.systemUptime
            var observationStages: [String] = []
            var observationCount = 0
            func stage(_ name: String) {
                guard observationStages.count < 64 else { return }
                observationStages.append("\(observationCount):\(name):\(ProcessInfo.processInfo.systemUptime - observationStart)")
            }
            defer { print("SIDEBAR-RECEIVER kind=\(kind) samples=\(observationCount) clean=\(captured.contains("working tree is clean")) warning=\(captured.contains("Changes unavailable")) elapsed=\(ProcessInfo.processInfo.systemUptime - observationStart) stages=\(observationStages.joined(separator: ","))") }
            let rendered = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                guard Thread.isMainThread else { return false }
                return MainActor.assumeIsolated {
                    do {
                        observationCount += 1
                        stage("layout-start")
                        host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                        stage("layout-end")
                        let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 920, pixelsHigh: 700, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 920 * 4, bitsPerPixel: 32))
                        bitmap.size = NSSize(width: 920, height: 700); host.cacheDisplay(in: host.bounds, to: bitmap)
                        lastBitmap = bitmap
                        stage("bitmap-end")
                        let request = VNRecognizeTextRequest(); request.recognitionLevel = .accurate
                        stage("ocr-start")
                        try VNImageRequestHandler(cgImage: XCTUnwrap(bitmap.cgImage)).perform([request])
                        stage("ocr-end")
                        captured = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " ")
                        let settled = kind == "empty" ? captured.contains("working tree is clean") : captured.contains("Changes unavailable")
                        if settled, let root = ProcessInfo.processInfo.environment["COMMANDEM_AUDIT_SNAPSHOT_DIR"] {
                            try FileManager.default.createDirectory(atPath: root, withIntermediateDirectories: true)
                            try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).write(to: URL(fileURLWithPath: root).appendingPathComponent(kind + ".png"))
                        }
                        return settled
                    } catch { stage("observation-threw"); return false }
                }
            }, object: nil)
            await fulfillment(of: [rendered], timeout: 10)
            if kind == "empty" { XCTAssertTrue(captured.contains("working tree is clean"), captured) }
            else {
                XCTAssertTrue(captured.contains("Changes unavailable"), captured)
                XCTAssertFalse(captured.contains("working tree is clean"), captured)
            }
        }
    }
    func testFailedRefreshRetainsKnownRowsAndFreshRecoveryClearsError() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("audit-git-retain-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let git = Process(); git.executableURL = URL(fileURLWithPath: "/usr/bin/git"); git.arguments = ["init", "-q", dir.path]
        try git.run(); git.waitUntilExit(); XCTAssertEqual(git.terminationStatus, 0)
        let file = dir.appendingPathComponent("fixture.txt")
        try Data("change".utf8).write(to: file)
        let model = CommandemDiff()
        await model.loadFileList(workingDir: dir.path)
        XCTAssertEqual(model.changedFiles.map(\.path), ["fixture.txt"])
        let index = dir.appendingPathComponent(".git/index")
        try Data("broken-index".utf8).write(to: index)
        await model.loadFileList(workingDir: dir.path)
        XCTAssertEqual(model.changedFiles.map(\.path), ["fixture.txt"])
        XCTAssertNotNil(model.fileListError)
        try FileManager.default.removeItem(at: index); try FileManager.default.removeItem(at: file)
        await model.loadFileList(workingDir: dir.path)
        XCTAssertTrue(model.changedFiles.isEmpty)
        XCTAssertNil(model.fileListError)
        XCTAssertNil(model.lastError)
    }
}
