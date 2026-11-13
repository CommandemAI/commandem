import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Candidate-only opposite control through content captured from the actual
/// mounted VoiceInputButton builder and its production dispatch closure.
@MainActor
final class VoiceInputMenuRefreshTests: XCTestCase {
    private final class Probe {
        var reads = 0
        var content: DictationContextMenu.Content?
        var devices = [MicDevice(uid: "test-input-a", name: "Test Input A")]
        func catalog() -> [MicDevice] { reads += 1; return devices }
    }

    private struct Fixture: View {
        let probe: Probe
        var body: some View {
            VoiceInputButton(draft: .constant(""), spokenLoopArmed: .constant(false),
                listenTrigger: .constant(0), project: "test-project", commandemPath: nil,
                loadInputDevices: { probe.catalog() },
                onDictationMenuContentForTesting: { probe.content = $0 },
                openDictationSettings: { XCTFail("Fixture must not navigate Settings") })
        }
    }

    private func action(_ id: DictationContextMenu.Action,
                        in entries: [ContextMenuEntry<DictationContextMenu.Action>])
        -> ContextMenuAction<DictationContextMenu.Action>? {
        entries.compactMap { entry in
            if case .action(let action) = entry, action.id == id { return action }
            return nil
        }.first
    }

    private func settle(_ window: NSWindow) {
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.03))
    }

    func testActualRefreshQueriesOnceAndOldChoiceKeepsItsOriginalTarget() throws {
        let _ = NSApplication.shared
        let probe = Probe()
        let suite = "commandem-dictation-refresh-fixture-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let host = NSHostingView(rootView: Fixture(probe: probe).defaultAppStorage(defaults))
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 260, height: 80),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer {
            window.contentView = nil
            window.close()
        }
        settle(window)
        let first = try XCTUnwrap(probe.content, "INVALID_FIXTURE: actual builder did not deliver content")
        XCTAssertEqual(probe.reads, 1, "INVALID_FIXTURE: view lifecycle did not preload once")
        let oldChoice = try XCTUnwrap(action(.selectInputDevice(0), in: first.inputs),
                                     "INVALID_FIXTURE: preloaded choice absent from actual builder")
        let refresh = try XCTUnwrap(action(.refreshInputDevices, in: first.settings))
        probe.devices = [MicDevice(uid: "test-input-b", name: "Test Input B")]
        let before = probe.reads
        refresh.perform()
        settle(window)
        XCTAssertEqual(probe.reads, before + 1, "Actual idle Refresh must query exactly once")
        let updated = try XCTUnwrap(probe.content)
        XCTAssertEqual(action(.selectInputDevice(0), in: updated.inputs)?.title, "Test Input B")
        oldChoice.perform()
        settle(window)
        XCTAssertEqual(defaults.string(forKey: micDeviceUIDKey), "test-input-a",
                       "A retained menu choice must not be retargeted by a refreshed index")
        XCTAssertEqual(probe.reads, before + 1, "Selecting a cached input must not enumerate")
    }
}
