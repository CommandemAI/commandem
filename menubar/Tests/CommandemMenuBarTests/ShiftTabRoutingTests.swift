import AppKit
import CoreGraphics
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ShiftTabRoutingTests: XCTestCase {
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { true }
    }
    private var windows: [Window] = []
    private var priorMRU: [String] = []
    private var oldSnapshot: String?
    private var oldSoak: String?
    // ISOLATION: KeyBindingsPrefs has no injectable `defaults` parameter --
    // routed through TestPrefsOverride into a per-test isolated suite
    // instead of racing other `swift test` processes on the real, shared
    // UserDefaults.standard domain.
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        _ = NSApplication.shared
        suiteName = "commandem-shift-tab-routing-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        KeyBindingsPrefs.reset(.projectSwitcher)
        priorMRU = ProjectMRU.shared.snapshot()
        priorMRU.forEach { ProjectMRU.shared.remove($0) }
        ProjectSwitcherState.shared.close()
        oldSnapshot = ProcessInfo.processInfo.environment["COMMANDEM_SNAPSHOT"]
        oldSoak = ProcessInfo.processInfo.environment["COMMANDEM_SOAK"]
        setenv("COMMANDEM_SNAPSHOT", "1", 1)
        setenv("COMMANDEM_SOAK", "1", 1)
    }
    override func tearDown() {
        ProjectSwitcherState.shared.close()
        ProjectMRU.shared.snapshot().forEach { ProjectMRU.shared.remove($0) }
        priorMRU.reversed().forEach { ProjectMRU.shared.record($0) }
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        for window in windows { window.orderOut(nil); window.contentView = nil; window.close() }
        windows = []
        if let oldSnapshot { setenv("COMMANDEM_SNAPSHOT", oldSnapshot, 1) }
        else { unsetenv("COMMANDEM_SNAPSHOT") }
        if let oldSoak { setenv("COMMANDEM_SOAK", oldSoak, 1) }
        else { unsetenv("COMMANDEM_SOAK") }
        super.tearDown()
    }
    private func mount() -> Window {
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 400, height: 300),
                            styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        windows.append(window); window.orderFront(nil)
        return window
    }
    private func event(_ window: NSWindow, flags: NSEvent.ModifierFlags,
                       text: String = "\t", code: UInt16 = 48,
                       type: NSEvent.EventType = .keyDown) throws -> NSEvent {
        let event: NSEvent
        if type == .flagsChanged {
            let cg = try XCTUnwrap(CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: false),
                                   "INVALID flagsChanged factory: CG allocation failed")
            cg.type = .flagsChanged
            cg.flags = CGEventFlags(rawValue: UInt64(flags.rawValue))
            cg.setIntegerValueField(.keyboardEventKeycode, value: Int64(code))
            event = try XCTUnwrap(NSEvent(cgEvent: cg), "INVALID flagsChanged factory: NSEvent conversion failed")
        } else {
            event = try XCTUnwrap(NSEvent.keyEvent(with: type, location: .zero,
                modifierFlags: flags, timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: window.windowNumber, context: nil, characters: text,
                charactersIgnoringModifiers: text, isARepeat: false, keyCode: code),
                "INVALID key-event factory")
        }
        guard event.type == type, event.keyCode == code,
              event.modifierFlags.intersection(.deviceIndependentFlagsMask)
                == flags.intersection(.deviceIndependentFlagsMask) else {
            XCTFail("INVALID event admission: type/keyCode/modifiers differ from requested fixture")
            throw NSError(domain: "shift-tab.event-admission", code: 1)
        }
        // AppKit only supports character access for keyDown/keyUp, never flagsChanged.
        if event.type == .keyDown || event.type == .keyUp {
            print("SHIFT_TAB_DELIVERED type=\(event.type.rawValue) code=\(event.keyCode) flags=\(event.modifierFlags.rawValue) chars=\(event.characters?.unicodeScalars.map(\.value) ?? []) ignoring=\(event.charactersIgnoringModifiers?.unicodeScalars.map(\.value) ?? [])")
        } else {
            print("SHIFT_TAB_DELIVERED type=\(event.type.rawValue) code=\(event.keyCode) flags=\(event.modifierFlags.rawValue) characters=NOT_APPLICABLE")
        }
        return event
    }
    private func entries(_ names: [String]) { names.reversed().forEach { ProjectMRU.shared.record($0) } }
    private func configureSwitcher() -> CommandemModel {
        let model = CommandemModel(); ProjectSwitcherController.shared.start(model: model)
        return model
    }

    func testUnpostedCGEventConversionRecordsTabAndBacktabShape() throws {
        let variants: [CGEventFlags] = [.maskAlternate, [.maskAlternate, .maskShift], .maskControl, [.maskControl, .maskShift]]
        for flags in variants {
            let cg = try XCTUnwrap(CGEvent(keyboardEventSource: nil, virtualKey: 48, keyDown: true))
            cg.flags = flags
            let native = try XCTUnwrap(NSEvent(cgEvent: cg))
            XCTAssertEqual(native.keyCode, 48)
            print("SHIFT_TAB_UNPOSTED_CG_OBSERVATION flags=\(native.modifierFlags.rawValue) chars=\(native.characters?.unicodeScalars.map(\.value) ?? []) ignoring=\(native.charactersIgnoringModifiers?.unicodeScalars.map(\.value) ?? [])")
        }
    }
    func testPlainOptionTabHealthyForwardHandler() throws {
        let window = mount(), model = CommandemModel()
        ChatTabCycleController.shared.start(model: model)
        XCTAssertNil(ChatTabCycleController.shared.handle(try event(window, flags: .option), in: window))
        XCTAssertEqual(model.pendingWindowCommand, "chatTab:next")
    }
    func testSyntheticBacktabOptionShiftRoutesPrevious() throws {
        let window = mount(), model = CommandemModel()
        ChatTabCycleController.shared.start(model: model)
        XCTAssertNil(ChatTabCycleController.shared.handle(try event(window, flags: [.option, .shift], text: "\u{19}"), in: window))
        XCTAssertEqual(model.pendingWindowCommand, "chatTab:prev", "BACKTAB_OPTION_PREVIOUS: admitted Shift+Option+Backtab must route backward")
    }
    func testUnrelatedOptionChordsPreserveOrdinaryHandling() throws {
        let window = mount(), model = CommandemModel()
        ChatTabCycleController.shared.start(model: model)
        let variants: [(NSEvent.ModifierFlags, String, UInt16)] = [([], "\t", 48), ([.option, .command], "\t", 48), (.option, "t", 17)]
        for (flags, text, code) in variants {
            XCTAssertNotNil(ChatTabCycleController.shared.handle(try event(window, flags: flags, text: text, code: code), in: window))
            XCTAssertNil(model.pendingWindowCommand)
        }
    }
    func testControlTabHealthyForwardAndReleaseCommit() throws {
        let window = mount(); entries(["fixture-current", "fixture-previous", "fixture-oldest"])
        let model = configureSwitcher()
        XCTAssertNil(ProjectSwitcherController.shared.handle(try event(window, flags: .control)))
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-previous")
        XCTAssertNil(ProjectSwitcherController.shared.handle(try event(window, flags: [], text: "", code: 59, type: .flagsChanged)))
        XCTAssertFalse(ProjectSwitcherState.shared.isActive)
        XCTAssertEqual(model.pendingWindowCommand, "switchProject:fixture-previous")
    }
    func testInitialControlShiftBacktabChoosesLastFrozenEntry() throws {
        let window = mount(); entries(["fixture-current", "fixture-previous", "fixture-oldest"])
        let model = configureSwitcher()
        XCTAssertNil(ProjectSwitcherController.shared.handle(try event(window, flags: [.control, .shift], text: "\u{19}")))
        XCTAssertTrue(ProjectSwitcherState.shared.isActive)
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-oldest")
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: .shift, text: "", code: 59, type: .flagsChanged))
        XCTAssertEqual(model.pendingWindowCommand, "switchProject:fixture-oldest")
    }
    func testHeldControlShiftPlainTabReversesAndWrapsFrozenSnapshot() throws {
        let window = mount(); entries(["fixture-current", "fixture-previous", "fixture-oldest"])
        let model = configureSwitcher()
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: .control))
        // Plain TAB+Shift variant separately convicts existing forward-only logic.
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: [.control, .shift]))
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-current", "MRU_REVERSE: extra Shift must move from previous to current")
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: [.control, .shift]))
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-oldest")
        XCTAssertEqual(ProjectSwitcherState.shared.session.entries, ["fixture-current", "fixture-previous", "fixture-oldest"])
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: [], text: "", code: 59, type: .flagsChanged))
        XCTAssertEqual(model.pendingWindowCommand, "switchProject:fixture-oldest")
    }
    func testEscapeCancelsAndEmptyOrSingleSnapshotsStayBounded() throws {
        let window = mount(), model = configureSwitcher()
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: .control))
        XCTAssertFalse(ProjectSwitcherState.shared.isActive)
        XCTAssertNil(model.pendingWindowCommand)
        entries(["fixture-only"])
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: [.control, .shift]))
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-only")
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: .control, text: "\u{1b}", code: 53))
        XCTAssertFalse(ProjectSwitcherState.shared.isActive)
        XCTAssertNil(model.pendingWindowCommand)
    }
    func testConfiguredNonTabBindingRetainsItsExistingMatch() throws {
        let window = mount()
        KeyBindingsPrefs.set(KeyBinding(key: "j", ctrl: true), for: .projectSwitcher)
        entries(["fixture-current", "fixture-previous", "fixture-oldest"])
        let model = configureSwitcher()
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: .control, text: "j", code: 38))
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-previous")
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: [.control, .shift], text: "j", code: 38))
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-oldest",
                       "a customized non-Tab binding keeps forward behavior with extra Shift")
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: [], text: "", code: 59, type: .flagsChanged))
        XCTAssertEqual(model.pendingWindowCommand, "switchProject:fixture-oldest")
    }
    func testConfiguredShiftRequiredTabKeepsForwardAndCommitsOnControlRelease() throws {
        let window = mount()
        KeyBindingsPrefs.set(KeyBinding(key: "tab", ctrl: true, shift: true), for: .projectSwitcher)
        entries(["fixture-current", "fixture-previous", "fixture-oldest"])
        let model = configureSwitcher()
        // Shift already belongs to the configured binding; it is not an extra reverse modifier.
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: [.control, .shift]))
        XCTAssertEqual(ProjectSwitcherState.shared.currentCandidate, "fixture-previous",
                       "CUSTOM_SHIFT_BINDING: required Shift keeps configured forward behavior")
        _ = ProjectSwitcherController.shared.handle(try event(window, flags: .shift, text: "", code: 59, type: .flagsChanged))
        XCTAssertFalse(ProjectSwitcherState.shared.isActive)
        XCTAssertEqual(model.pendingWindowCommand, "switchProject:fixture-previous")
    }

}
