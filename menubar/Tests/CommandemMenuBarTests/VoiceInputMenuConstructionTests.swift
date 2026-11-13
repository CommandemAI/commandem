import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Requires baseline-catalog-seam.patch first. This hosts the actual existing
/// VoiceInputButton and counts its actual dictationMenu evaluations; it never
/// opens a menu, starts dictation, changes listenTrigger or queries real inputs.
@MainActor
final class VoiceInputMenuConstructionTests: XCTestCase {
    private final class Probe {
        var builds = 0
        var reads = 0
        func catalog() -> [MicDevice] {
            reads += 1
            return [MicDevice(uid: "test-input-a", name: "Test Input A")]
        }
    }

    private final class Driver: ObservableObject {
        @Published var spokenLoopArmed = false
    }

    private struct Fixture: View {
        @ObservedObject var driver: Driver
        let probe: Probe
        var body: some View {
            VoiceInputButton(draft: .constant(""), spokenLoopArmed: $driver.spokenLoopArmed,
                listenTrigger: .constant(0), project: "test-project", commandemPath: nil,
                loadInputDevices: { probe.catalog() },
                onDictationMenuBuildForTesting: { probe.builds += 1 },
                openDictationSettings: { XCTFail("Fixture must not navigate Settings") })
        }
    }

    private func settle(_ window: NSWindow) {
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.03))
    }

    func testRepeatedActualClosedMenuBuildsDoNotReadDeviceCatalog() throws {
        let _ = NSApplication.shared
        let probe = Probe(), driver = Driver()
        let suite = "commandem-dictation-menu-fixture-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let host = NSHostingView(rootView: Fixture(driver: driver, probe: probe).defaultAppStorage(defaults))
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 260, height: 80),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer {
            window.contentView = nil
            window.close()
        }
        // The owned window stays hidden and never becomes key/front.
        settle(window)
        let beforeBuilds = probe.builds, beforeReads = probe.reads
        for armed in [true, false, true, false] {
            driver.spokenLoopArmed = armed
            settle(window)
        }
        print("DICTATION_MENU_COUNTS buildsBefore=\(beforeBuilds) buildsAfter=\(probe.builds) readsBefore=\(beforeReads) readsAfter=\(probe.reads)")
        guard probe.builds - beforeBuilds >= 2 else {
            XCTFail("INVALID_FIXTURE: the actual closed dictationMenu did not rebuild at least twice")
            return
        }
        XCTAssertEqual(probe.reads, beforeReads,
            "Closed actual menu builders must use cached inputs, never read the injected catalog")
        XCTAssertEqual(beforeReads, 1,
            "The actual view lifecycle must preload exactly once; zero is an invalid unmounted fixture")
    }

    func testInjectedCatalogCounterHasAnOppositeControl() {
        let probe = Probe()
        XCTAssertEqual(probe.reads, 0)
        _ = probe.catalog()
        XCTAssertEqual(probe.reads, 1)
        XCTAssertEqual(probe.builds, 0)
        // This validates counter sensitivity only. It does not prove production
        // laziness; the preceding mounted real-builder test supplies that gate.
    }
}
