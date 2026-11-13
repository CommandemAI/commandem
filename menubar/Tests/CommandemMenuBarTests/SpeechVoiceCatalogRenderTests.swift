import AppKit
import AVFoundation
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Production-body delivery, not a helper-only call. The injected supplier
/// returns no AVSpeech objects and never enumerates or synthesizes OS voices.
@MainActor
final class SpeechVoiceCatalogRenderTests: XCTestCase {
    private final class Supplier: @unchecked Sendable {
        private let lock = NSLock()
        private var threads: [Bool] = []

        func produce() -> [AVSpeechSynthesisVoice] {
            lock.lock()
            threads.append(Thread.isMainThread)
            lock.unlock()
            return []
        }

        var mainFlags: [Bool] {
            lock.lock()
            defer { lock.unlock() }
            return threads
        }
    }

    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ proposed: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: proposed.size)
        }
    }

    private struct PrivatePreferences {
        let name: String
        let defaults: UserDefaults
        let savedID = "fixture.saved.voice-unverified"

        init() throws {
            name = "commandem.audio-render-fixture." + UUID().uuidString
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
            defaults.set(savedID, forKey: SpeechPlaybackPrefs.voiceKey)
            defaults.set(0.42, forKey: SpeechPlaybackPrefs.rateKey)
            defaults.set(0.61, forKey: SpeechPlaybackPrefs.volumeKey)
            defaults.set(false, forKey: SpeechPlaybackPrefs.autoReadKey)
        }
        func remove() { defaults.removePersistentDomain(forName: name) }
    }

    func testUnmountedProductionSectionDoesNotReadInjectedSupplier() throws {
        let supplier = Supplier()
        _ = SpeechPlaybackSettingsSection(voiceSupplier: { supplier.produce() })
        XCTAssertTrue(supplier.mainFlags.isEmpty,
                      "Constructing a section is not a delivered render and must not read its supplier.")
        print("AUDIO_RENDER_CONTROL phase=unmounted supplier_calls=\(supplier.mainFlags.count) catalog_supplier=fake")
    }

    func testMountedProductionSectionInvokesSupplierOffMain() async throws {
        // The shipped snapshot guard correctly returns zero; it cannot be
        // disabled silently to manufacture a normal-render observation.
        XCTAssertFalse(isSnapshotting, "instrument_invalid: this is the ordinary production render arm")
        guard !isSnapshotting else { return }
        _ = NSApplication.shared
        let supplier = Supplier()
        let preferences = try PrivatePreferences()
        defer { preferences.remove() }
        let content = SpeechPlaybackSettingsSection(voiceSupplier: { supplier.produce() })
            .defaultAppStorage(preferences.defaults)
            .frame(width: 720, height: 560)
            .background(Color(nsColor: .windowBackgroundColor))
        XCTAssertTrue(supplier.mainFlags.isEmpty, "Mount must deliver the first supplier call, not construction.")
        let host = NSHostingView(rootView: content)
        host.frame = NSRect(x: 0, y: 0, width: 720, height: 560)
        let window = OffscreenWindow(contentRect:
            NSRect(x: -10000, y: -10000, width: 720, height: 560),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        // Never order or expose the window. Local hosting layout alone must
        // deliver the body; absence is instrument-invalid, never repaired by
        // activation, focus, a desktop event or an AX action.
        XCTAssertFalse(window.isVisible)
        defer {
            window.contentView = nil
            window.close()
            XCTAssertNil(window.contentView)
            XCTAssertFalse(window.isVisible)
        }
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
        XCTAssertTrue(host.window === window)
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertFalse(window.isMainWindow)
        let began = ProcessInfo.processInfo.systemUptime
        repeat {
            host.layoutSubtreeIfNeeded()
            if !supplier.mainFlags.isEmpty { break }
            try await Task.sleep(for: .milliseconds(20))
        } while ProcessInfo.processInfo.systemUptime - began < 2
        let flags = supplier.mainFlags
        guard !flags.isEmpty else {
            XCTFail("instrument_invalid: production body supplier callback was not delivered")
            return
        }
        print("AUDIO_RENDER_CONTROL phase=mounted supplier_calls=\(flags.count) "
            + "main_thread_calls=\(flags.filter { $0 }.count) catalog_supplier=fake")
        // The expected unchanged-source RED is precisely this assertion after
        // genuine production body delivery. Do not count a setup error as RED.
        XCTAssertFalse(flags.contains(true),
            "The synchronous voice supplier must not execute on the Settings render/main thread.")
        XCTAssertEqual(preferences.defaults.string(forKey: SpeechPlaybackPrefs.voiceKey), preferences.savedID)
        XCTAssertEqual(preferences.defaults.double(forKey: SpeechPlaybackPrefs.rateKey), 0.42)
        XCTAssertEqual(preferences.defaults.double(forKey: SpeechPlaybackPrefs.volumeKey), 0.61)
        XCTAssertFalse(preferences.defaults.bool(forKey: SpeechPlaybackPrefs.autoReadKey))
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertFalse(window.isMainWindow)
    }
}
