import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Optional third sample, run only after the two composed images are graded.
/// Captures the real custom NSView supplied by the actual provider picker;
/// this is not native menu tracking, OS menu chrome or keyboard acceptance.
@MainActor
final class ComposerEffortSliderSampleTests: XCTestCase {
    private final class Selection { var effort = "high"; var writes = 0 }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    func testActualPickerEffortContentDarkSample() throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_COMPOSER_EFFORT_SAMPLE_DIR"],
              !path.isEmpty else {
            throw XCTSkip("optional third sample requires explicit durable output after the first two images pass")
        }
        let directory = URL(fileURLWithPath: path, isDirectory: true)
        guard path.hasPrefix("/"), !path.utf8.contains(0),
              !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }),
              directory.resolvingSymlinksInPath().path == directory.path,
              !["/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp"].contains(where: {
                  directory.path == $0 || directory.path.hasPrefix($0 + "/")
              }) else { return XCTFail("fresh canonical durable sample directory required") }
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                 attributes: [.posixPermissions: 0o700])
        let attributes = try FileManager.default.attributesOfItem(atPath: directory.path)
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              try FileManager.default.contentsOfDirectory(atPath: directory.path).isEmpty else {
            return XCTFail("capture directory must be private and empty; retained evidence is never overwritten")
        }
        _ = NSApplication.shared
        let suite = "composer-effort-sample-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = priorDefaults; defaults.removePersistentDomain(forName: suite) }
        let selection = Selection()
        let pill = ComposerProviderPill(agent: .constant("claude"), model: .constant("opus"),
            commandemPath: nil, account: "default",
            effort: Binding(get: { selection.effort }, set: {
                selection.effort = $0; selection.writes += 1
            }))
        let host = NSHostingView(rootView: pill.defaultAppStorage(defaults).preferredColorScheme(.dark))
        host.frame = NSRect(x: 0, y: 0, width: 420, height: 50)
        let pickerWindow = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 420, height: 50),
            styleMask: .borderless, backing: .buffered, defer: false)
        pickerWindow.isReleasedWhenClosed = false
        pickerWindow.contentView = host
        defer { pickerWindow.contentView = nil; pickerWindow.orderOut(nil); pickerWindow.close() }
        host.layoutSubtreeIfNeeded()
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
            $0.accessibilityLabel()?.hasPrefix("Agent, ") == true && $0.target is DeferredMenu.Coordinator
        })
        let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        // Build the same native menu as its trigger, without popUp/tracking.
        let menu = coordinator.makePrimaryMenu()
        let editors = menu.allItems.compactMap { $0.view as? ComposerEffortSliderView }
        XCTAssertEqual(editors.count, 1)
        let editor = try XCTUnwrap(editors.first)
        XCTAssertEqual(editor.levels, ["default", "low", "medium", "high", "xhigh", "max"])
        XCTAssertEqual(editor.slider.numberOfTickMarks, editor.levels.count)
        XCTAssertEqual(editor.slider.integerValue, try XCTUnwrap(editor.levels.firstIndex(of: "high")))
        XCTAssertTrue(editor.slider.allowsTickMarkValuesOnly)
        XCTAssertEqual(editor.valueLabel.stringValue, "High")
        XCTAssertEqual(editor.slider.accessibilityValueDescription(), "High")
        XCTAssertEqual(selection.effort, "high")
        XCTAssertEqual(selection.writes, 0, "opening a picker must not commit a preference")

        let appearance = try XCTUnwrap(NSAppearance(named: .darkAqua))
        let canvas = NSView(frame: NSRect(x: 0, y: 0, width: 320, height: 86))
        canvas.wantsLayer = true
        canvas.appearance = appearance
        // Default native dark backdrop only; the controls themselves are
        // the untouched NSView produced by the actual DeferredMenu factory.
        appearance.performAsCurrentDrawingAppearance {
            canvas.layer?.backgroundColor = NSColor.controlBackgroundColor.cgColor
        }
        editor.frame = canvas.bounds
        canvas.addSubview(editor)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 320, height: 86),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = appearance
        window.initialFirstResponder = nil
        window.contentView = canvas
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        window.orderFront(nil)
        window.makeFirstResponder(nil)
        canvas.layoutSubtreeIfNeeded()
        editor.layoutSubtreeIfNeeded()
        canvas.displayIfNeeded()
        let bitmap = try XCTUnwrap(canvas.bitmapImageRepForCachingDisplay(in: canvas.bounds))
        canvas.cacheDisplay(in: canvas.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        let destination = directory.appendingPathComponent("composer-refined-effort-dark.png")
        try png.write(to: destination, options: .atomic)
        let decoded = try XCTUnwrap(NSBitmapImageRep(data: Data(contentsOf: destination)))
        XCTAssertEqual(decoded.pixelsWide, bitmap.pixelsWide)
        XCTAssertEqual(decoded.pixelsHigh, bitmap.pixelsHigh)
        XCTAssertEqual(bitmap.size.width, 320, accuracy: 0.5)
        XCTAssertEqual(bitmap.size.height, 86, accuracy: 0.5)
        XCTAssertGreaterThan(png.count, 1_000)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: directory.path),
                       ["composer-refined-effort-dark.png"])
        XCTAssertEqual(selection.effort, "high")
        XCTAssertEqual(selection.writes, 0)
        withExtendedLifetime(menu) {}
    }
}
