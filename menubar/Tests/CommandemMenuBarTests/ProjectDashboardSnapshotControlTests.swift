import AppKit
import CryptoKit
import Darwin
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectDashboardSnapshotControlTests: XCTestCase {
    private typealias Samples = ProjectDashboardSnapshotFixtures
    private struct Invalid: Error { let code: String }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private struct Pixels: Equatable {
        let width: Int
        let height: Int
        let rawHash: String
        let gridHash: String
        let buckets: Int
    }
    private struct Stable {
        let pixels: Pixels
        let samples: Int
        let quietSeconds: Double
    }
    private func require(_ value: Bool, _ code: String) throws {
        guard value else { throw Invalid(code: code) }
    }
    private func digest(_ bytes: Data) -> String {
        SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
    }
    /// No environment changes. This is necessary admission, not independent
    /// proof that HOME redirects Foundation's standard write domain.
    private func admittedRoot() throws -> URL {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["COMMANDEM_DASHBOARD_SNAPSHOT_CONTROL_ROOT"] else {
            throw XCTSkip("Snapshot controls require a root-bound private native process")
        }
        let root = URL(fileURLWithPath: raw, isDirectory: true)
        for path in [raw, raw + "/home", raw + "/support", raw + "/tmp"] {
            var st = stat()
            try require(path.hasPrefix("/") && Darwin.lstat(path, &st) == 0
                && st.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR)
                && st.st_uid == geteuid() && st.st_mode & 0o7777 == 0o700
                && URL(fileURLWithPath: path).resolvingSymlinksInPath().path == path,
                "physical-private-owned-directory-required")
        }
        try require(env["HOME"] == raw + "/home" && env["CFFIXED_USER_HOME"] == raw + "/home"
            && NSHomeDirectory() == raw + "/home", "private-foundation-home-required")
        try require(env["COMMANDEM_HOME"] == raw + "/support"
            && env["COMMANDEM_SUPPORT_DIR"] == raw + "/support", "private-support-required")
        for key in ["POLARIS_HOME", "POLARIS_SUPPORT_DIR"] {
            try require(env[key] == nil || env[key] == raw + "/support", "foreign-legacy-support-refused")
        }
        try require(env["TMPDIR"] == raw + "/tmp/" && env["COMMANDEM_TRACE_RENDERS"] == "0"
            && env["POLARIS_PERF"] == nil && env["COMMANDEM_TRACE_CHANGES"] != "1"
            && env["POLARIS_TRACE_CHANGES"] != "1", "private-nontracing-context-required")
        try require(!FileManager.default.fileExists(atPath: raw + "/home/.commandem-perf-on"), "private-perf-marker-absent")
        for key in ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                    "COMMANDEM_SOAK", "POLARIS_SOAK", "COMMANDEM_SNAPSHOT_SCALE", "POLARIS_SNAPSHOT_SCALE"] {
            try require(env[key] == nil, "conflicting-app-capture-or-scale-switch-refused")
        }
        try require(!PrivateDemoLaunch.requested(env) && TestPrefsOverride.active == nil,
                    "foreign-private-or-preference-owner-refused")
        return root // Before suite, NSApplication, view or helper construction.
    }
    @MainActor
    private final class Fixture {
        let root: URL
        let suiteName: String
        let defaults: UserDefaults
        var samples: [Samples.Sample] = []
        var selected: Samples.Sample?
        var capturedPNGNames: [String] = []
        var host: NSHostingView<AnyView>?
        var window: Window?
        weak var hostWitness: NSHostingView<AnyView>?
        weak var windowWitness: Window?
        init(root: URL) throws {
            self.root = root.appendingPathComponent("snapshot-control-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: self.root, withIntermediateDirectories: false,
                attributes: [.posixPermissions: 0o700])
            suiteName = "dashboard-snapshot-control-" + UUID().uuidString
            defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
            TestPrefsOverride.active = defaults
        }
        func prepare(_ name: String, size: CGSize, state: Samples.State) async throws {
            guard samples.isEmpty, selected == nil, host == nil, window == nil else { throw Invalid(code: "one-prewarm-per-fixture") }
            samples = try await Samples.makeSamplesCooperatively() // Same six logical prewarms, not two.
            guard samples.count == 6, samples.filter({ $0.name.utf8.elementsEqual(name.utf8) }).count == 1,
                  let sample = samples.first(where: { $0.name.utf8.elementsEqual(name.utf8) }),
                  sample.size == size, sample.dark, sample.state == state else { throw Invalid(code: "canonical-case-not-delivered") }
            selected = sample
            for other in samples where !other.name.utf8.elementsEqual(name.utf8) { other.retire() }
            for item in samples {
                guard item.controller.currentTask == nil, item.controller.inFlightRequest == nil,
                      item.controller.counts.loaderCalls == 1, item.controller.counts.returnedLoads == 1,
                      item.controller.counts.valuePublications == 1 else { throw Invalid(code: "helper-prewarm-receipt-invalid") }
            }
            _ = NSApplication.shared // Test component only; never CommandemApp.main().
            let next = Window(contentRect: NSRect(x: -10000, y: -10000, width: size.width, height: size.height),
                styleMask: [.borderless], backing: .buffered, defer: false)
            next.isReleasedWhenClosed = false; next.animationBehavior = .none
            next.appearance = NSAppearance(named: .darkAqua)
            let view = NSHostingView(rootView: AnyView(EmptyView()))
            view.frame = CGRect(origin: .zero, size: size)
            window = next; host = view; windowWitness = next; hostWitness = view
            next.contentView = view
            // Intentionally never ordered or made visible. No fallback may change this.
        }
        func mountSample() throws {
            guard let sample = selected, let host else { throw Invalid(code: "missing-selected-sample") }
            host.rootView = AnyView(sample.view.frame(width: sample.size.width, height: sample.size.height)
                .background(Color(nsColor: .windowBackgroundColor)).defaultAppStorage(defaults)
                .environment(\.accessibilityEnabled, true))
        }
        func mountFlatControl() throws {
            guard let sample = selected, let host else { throw Invalid(code: "missing-selected-sample") }
            host.rootView = AnyView(Color.black.frame(width: sample.size.width, height: sample.size.height)
                .defaultAppStorage(defaults))
        }
        func documents() throws -> [ProjectDashboardDocument.TextView] {
            guard let host, let window else { throw Invalid(code: "missing-owned-host") }
            var queue: [NSView] = [host], result: [ProjectDashboardDocument.TextView] = [], count = 0
            while let view = queue.popLast() {
                count += 1
                guard count <= 512, view.window === window else { throw Invalid(code: "foreign-or-oversize-native-tree") }
                if let text = view as? ProjectDashboardDocument.TextView { result.append(text) }
                queue.append(contentsOf: view.subviews)
            }
            return result
        }
        func hasText(_ needle: String) throws -> Bool {
            guard let host, let window else { throw Invalid(code: "missing-owned-host") }
            var queue: [NSObject] = [host], seen: Set<ObjectIdentifier> = []
            while let node = queue.popLast() {
                guard seen.count < 1024 else { throw Invalid(code: "ax-tree-budget") }
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                if let view = node as? NSView {
                    guard view.window === window else { throw Invalid(code: "foreign-native-tree") }
                    queue.append(contentsOf: view.subviews)
                }
                for key in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                    let selector = NSSelectorFromString(key)
                    if node.responds(to: selector), let value = node.perform(selector)?.takeUnretainedValue() as? String,
                       value.contains(needle) { return true }
                }
                if let ax = node as? any NSAccessibilityProtocol {
                    let children = ax.accessibilityChildren() ?? []
                    guard children.count <= 128 else { throw Invalid(code: "ax-child-budget") }
                    queue.append(contentsOf: children.compactMap { $0 as? NSObject })
                }
            }
            return false
        }
    }
    private func ownedHidden(_ f: Fixture) throws {
        let window = try XCTUnwrap(f.window), host = try XCTUnwrap(f.host), sample = try XCTUnwrap(f.selected)
        try require(window.contentView === host && host.window === window && !window.isVisible
            && !window.isKeyWindow && !window.isMainWindow && host.bounds.size == sample.size,
            "exact-owned-hidden-native-canvas-required")
    }
    /// Local measurement only; all file capture uses the existing shared primitive.
    private func pixels(_ bitmap: NSBitmapImageRep) throws -> Pixels {
        try require(bitmap.pixelsWide > 1 && bitmap.pixelsHigh > 1 && bitmap.pixelsWide <= 4096
            && bitmap.pixelsHigh <= 4096 && bitmap.bytesPerRow > 0 && bitmap.bytesPerRow <= 65536,
            "bitmap-canvas-budget")
        let byteCount = bitmap.bytesPerRow * bitmap.pixelsHigh
        try require(byteCount <= 32 * 1024 * 1024, "bitmap-byte-budget")
        let plane = try XCTUnwrap(bitmap.bitmapData)
        var grid = Data(), buckets = Set<UInt32>()
        for row in 0..<64 {
            for column in 0..<96 {
                let x = min(bitmap.pixelsWide - 1, ((column * 2 + 1) * bitmap.pixelsWide) / 192)
                let y = min(bitmap.pixelsHigh - 1, ((row * 2 + 1) * bitmap.pixelsHigh) / 128)
                let color = try XCTUnwrap(bitmap.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB))
                let rgba = [color.redComponent, color.greenComponent, color.blueComponent, color.alphaComponent]
                    .map { UInt8(max(0, min(255, Int(($0 * 255).rounded())))) }
                grid.append(contentsOf: rgba)
                buckets.insert((UInt32(rgba[0] / 16) << 8) | (UInt32(rgba[1] / 16) << 4) | UInt32(rgba[2] / 16))
            }
        }
        return .init(width: bitmap.pixelsWide, height: bitmap.pixelsHigh,
            rawHash: digest(Data(bytes: plane, count: byteCount)), gridHash: digest(grid), buckets: buckets.count)
    }
    private func comparison(_ f: Fixture) throws -> Pixels {
        try ownedHidden(f)
        let host = try XCTUnwrap(f.host), window = try XCTUnwrap(f.window)
        host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        cacheDisplayCorrectly(host, in: host.bounds, to: bitmap, window: window)
        try ownedHidden(f)
        return try pixels(bitmap)
    }
    /// Predicate and real pixel stability, never a fixed sleep followed by success.
    private func settle(_ f: Fixture, ready: () throws -> Bool) async throws -> Stable {
        let start = ProcessInfo.processInfo.systemUptime, deadline = start + 3
        var previous: Pixels?, lastChange = start, count = 0
        while ProcessInfo.processInfo.systemUptime < deadline {
            f.host?.layoutSubtreeIfNeeded()
            if try ready() {
                let next = try comparison(f)
                let now = ProcessInfo.processInfo.systemUptime
                if next != previous { previous = next; lastChange = now; count = 1 }
                else { count += 1 }
                if now - lastChange >= 0.4 && count >= 3 {
                    return .init(pixels: next, samples: count, quietSeconds: now - lastChange)
                }
            } else { previous = nil; lastChange = ProcessInfo.processInfo.systemUptime; count = 0 }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        throw Invalid(code: "hidden-native-treatment-or-pixel-settle-unresolved-no-visible-fallback")
    }
    private func capture(_ f: Fixture, name: String, stable: Stable, expectDocument: Bool) throws {
        try ownedHidden(f)
        let window = try XCTUnwrap(f.window), sample = try XCTUnwrap(f.selected)
        let allowedNames = sample.state == .unknown
            ? ["control-flat-opaque", "21-dashboard-region-unknown-wide-dark"]
            : ["21-dashboard-region-stale-narrow-dark"]
        try require(allowedNames.contains(name) && !f.capturedPNGNames.contains(name)
            && f.capturedPNGNames.count < allowedNames.count, "unexpected-or-duplicate-png-write-refused")
        let destination = f.root.appendingPathComponent(name + ".png")
        try require(!FileManager.default.fileExists(atPath: destination.path), "fresh-output-required")
        // No captureLatest default support path, no new exporter, no compositor/input.
        let opaque = try WindowSelfCapture.captureViewHierarchy(window: window, to: destination)
        try ownedHidden(f)
        f.capturedPNGNames.append(name) // This exact capture call is the only PNG writer.
        var st = stat()
        try require(Darwin.lstat(destination.path, &st) == 0 && st.st_uid == geteuid()
            && st.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG) && st.st_mode & 0o7777 == 0o600
            && st.st_nlink == 1 && st.st_size > 0 && st.st_size <= 16 * 1024 * 1024,
            "owned-capture-artifact-shape")
        let bytes = try Data(contentsOf: destination), bitmap = try XCTUnwrap(NSBitmapImageRep(data: bytes))
        let final = try pixels(bitmap)
        try require(final.width == stable.pixels.width && final.height == stable.pixels.height
            && final.gridHash == stable.pixels.gridHash, "final-capture-differs-from-settled-canvas")
        let scaleX = Double(final.width) / Double(sample.size.width)
        let scaleY = Double(final.height) / Double(sample.size.height)
        try require(scaleX >= 1 && scaleX <= 4 && abs(scaleX - scaleY) < 0.000001, "measured-scale-or-aspect-invalid")
        // This same oracle must reject the actual flat-control capture.
        let nonblank = final.buckets >= 4 && bytes.count > 5000
        XCTAssertEqual(nonblank, expectDocument, "Actual flat image opposes Region artifact oracle")
        try require(nonblank == expectDocument, "nonblank-artifact-opposition-failed")
        let receipt: [String: Any] = ["sample": name, "synthetic": true, "logical_prewarms_in_this_fixture": 6,
            "prewarm_fixture_id": f.suiteName, "png_writes_in_this_fixture_so_far": f.capturedPNGNames,
            "prewarm_count_is_per_fixture_not_per_png": true,
            "point_width": Double(sample.size.width), "point_height": Double(sample.size.height),
            "pixel_width": final.width, "pixel_height": final.height, "measured_scale_x": scaleX,
            "measured_scale_y": scaleY, "window_backing_scale": window.backingScaleFactor,
            "png_sha256": digest(bytes), "grid_sha256": final.gridHash, "opaque_fraction": opaque,
            "quantized_color_buckets": final.buckets, "nonblank_oracle": nonblank,
            "expected_document": expectDocument, "native_comparisons": stable.samples,
            "quiet_seconds": stable.quietSeconds, "window_visible": false, "key": false, "main": false,
            "snapshot_scale_env_used": false, "capture_api": "WindowSelfCapture.captureViewHierarchy"]
        let receiptURL = f.root.appendingPathComponent(name + ".json")
        try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys])
            .write(to: receiptURL, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: receiptURL.path)
    }
    private func fixture(_ name: String, size: CGSize, state: Samples.State) async throws -> Fixture {
        let f = try Fixture(root: admittedRoot())
        addTeardownBlock { @MainActor in
            f.samples.forEach { $0.retire() }
            if let window = f.window, let host = f.host {
                try self.ownedHidden(f)
                host.rootView = AnyView(EmptyView()); window.contentView = nil; window.close()
                f.host = nil; f.window = nil
            }
            let deadline = ProcessInfo.processInfo.systemUptime + 3
            while (f.hostWitness != nil || f.windowWitness != nil) && ProcessInfo.processInfo.systemUptime < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            try self.require(f.hostWitness == nil && f.windowWitness == nil
                && f.samples.allSatisfy { $0.controller.currentTask == nil && $0.controller.inFlightRequest == nil }
                && TestPrefsOverride.active === f.defaults,
                "private-owned-native-retirement-unresolved-retain-override-and-evidence")
            TestPrefsOverride.active = nil
            f.defaults.removePersistentDomain(forName: f.suiteName)
            // Retain only this explicit owned artifact root. No broad cleanup.
        }
        try await f.prepare(name, size: size, state: state)
        return f
    }
    private func ready(_ f: Fixture, contains: [String], absent: [String], header: String) throws -> Bool {
        try ownedHidden(f)
        let sample = try XCTUnwrap(f.selected), controller = sample.controller
        try require(controller.currentTask == nil && controller.inFlightRequest == nil
            && controller.isVisible && controller.phase == .idle && controller.failure == nil
            && controller.context?.project.utf8.elementsEqual(sample.project.utf8) == true,
            "injected-logical-publication-not-ready")
        let docs = try f.documents()
        guard docs.count == 1, let doc = docs.first, doc.accessibilityIdentifier() == "project.dashboard.document",
              doc.bounds.width > 0, doc.bounds.height > 0, try f.hasText(header),
              try f.hasText("Saved observations; liveness is not verified") else { return false }
        return contains.allSatisfy { doc.string.contains($0) } && absent.allSatisfy { !doc.string.contains($0) }
    }

    func testUnknownWideDarkHiddenCaptureRejectsFlatArtifactAndRetainsUnknownFacts() async throws {
        let f = try await fixture("21-dashboard-region-unknown-wide-dark", size: .init(width: 900, height: 760), state: .unknown)
        try f.mountFlatControl()
        let flat = try await settle(f) { try f.documents().isEmpty }
        try capture(f, name: "control-flat-opaque", stable: flat, expectDocument: false)
        try f.mountSample()
        let unknown = try await settle(f) {
            try self.ready(f, contains: ["Agent tracker", "Source status: unavailable", "Source as of: Unknown (not supplied)",
                "Account slots: used Unknown; limit Unknown", "empty rows are not an all-clear"],
                absent: ["Source status: stale", "Reported state: queued"], header: "Saved Git: Unknown")
        }
        try capture(f, name: "21-dashboard-region-unknown-wide-dark", stable: unknown, expectDocument: true)
        XCTAssertEqual(f.capturedPNGNames, ["control-flat-opaque", "21-dashboard-region-unknown-wide-dark"])
    }

    func testStaleNarrowDarkHiddenCaptureRetainsSavedFactsWithoutLiveClaim() async throws {
        let f = try await fixture("21-dashboard-region-stale-narrow-dark", size: .init(width: 420, height: 760), state: .stale)
        try f.mountSample()
        let stale = try await settle(f) {
            try self.ready(f, contains: ["Agent tracker", "Source status: stale", "Source as of: 2026-11-01T12:00:00Z",
                "Reported state: queued", "Liveness: Unverified", "Reported current task: Unknown (not supplied)",
                "Queued synthetic review; not current execution", "Account slots: used Unknown; limit Unknown"],
                absent: ["Liveness verification reported: true"], header: "Saved health source: stale")
        }
        try capture(f, name: "21-dashboard-region-stale-narrow-dark", stable: stale, expectDocument: true)
        XCTAssertEqual(f.capturedPNGNames, ["21-dashboard-region-stale-narrow-dark"])
        // Source facts can be below the initial viewport; this does not claim
        // Task/action pixels, scroll/input, root routing or physical UX delivery.
    }
}
