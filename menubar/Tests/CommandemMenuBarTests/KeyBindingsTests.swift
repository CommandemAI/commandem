import XCTest
@testable import CommandemMenuBar

// ISOLATION: KeyBindingsPrefs/KBCommandPrefs have no injectable `defaults`
// parameter -- routed through TestPrefsOverride into a per-test isolated
// suite instead of racing other `swift test` processes on the real, shared
// defaults domain (these are GLOBAL keys, e.g. .ackSelected's
// own shortcut, not per-project).
final class KeyBindingsTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-key-bindings-test-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testSerializeParseRoundTrip() {
        let b = KeyBinding(key: "d", cmd: true, opt: true)
        XCTAssertEqual(b.serialized, "cmd+opt+d")
        let parsed = KeyBinding.parse(b.serialized)
        XCTAssertEqual(parsed, b)
    }

    func testParseHandlesAllModifiers() {
        let b = KeyBinding.parse("cmd+opt+ctrl+shift+x")
        XCTAssertEqual(b, KeyBinding(key: "x", cmd: true, opt: true, ctrl: true, shift: true))
    }

    func testParseRejectsEmpty() {
        XCTAssertNil(KeyBinding.parse(""))
        XCTAssertNil(KeyBinding.parse("cmd+"))
    }

    func testDisplayGlyphs() {
        XCTAssertEqual(KeyBinding(key: "o", cmd: true).display, "⌘O")
        XCTAssertEqual(KeyBinding(key: "return", cmd: true).display, "⌘⏎")
        XCTAssertEqual(KeyBinding(key: "d", cmd: true, shift: true).display, "⇧⌘D")
    }

    func testHasModifierFlagsBareKeys() {
        XCTAssertFalse(KeyBinding(key: "j").hasModifier)
        XCTAssertTrue(KeyBinding(key: "j", ctrl: true).hasModifier)
    }

    func testDefaultsAreModifierGuarded() {
        // Every default must carry a modifier so it can't fire while
        // typing in a text field.
        for a in KBAction.allCases {
            XCTAssertTrue(a.defaultBinding.hasModifier, "\(a.rawValue) default has no modifier")
        }
    }

    func testPrefsFallBackToDefaultWhenUnset() {
        // With nothing stored, the binding is the action's default.
        defaults.removeObject(forKey: KeyBindingsPrefs.storeKey(.ackSelected))
        XCTAssertEqual(KeyBindingsPrefs.binding(for: .ackSelected), KBAction.ackSelected.defaultBinding)
    }

    func testEveryCommandDefaultUsesAModifier() {
        for action in KBCommandAction.all {
            if let binding = action.defaultBinding {
                XCTAssertTrue(binding.hasModifier, "\(action.id) default has no modifier")
            }
        }
    }

    func testUnassignedCommandCanBeEnabledDisabledAndReset() {
        let action = try! XCTUnwrap(KBCommandAction.palette.first { $0.id == "usage" })
        let key = KBCommandPrefs.storeKey(action)
        defaults.removeObject(forKey: key)
        XCTAssertNil(KBCommandPrefs.binding(for: action))
        let assigned = KeyBinding(key: "u", cmd: true, opt: true)
        KBCommandPrefs.set(assigned, for: action)
        XCTAssertEqual(KBCommandPrefs.binding(for: action), assigned)
        KBCommandPrefs.set(nil, for: action)
        XCTAssertNil(KBCommandPrefs.binding(for: action))
        KBCommandPrefs.reset(action)
        XCTAssertNil(KBCommandPrefs.binding(for: action))
    }

    func testAllDetailTabsHaveShortcutEntries() {
        XCTAssertEqual(KBCommandAction.tabs.map(\.command),
                       ProjectDetailView.Tab.allCases.map { "tab:\($0.rawValue)" })
    }

    func testShortcutHintForUnknownCommandIDReturnsNil() {
        XCTAssertNil(KBShortcutHint.display(forCommandID: "not-a-real-command"))
    }

    func testShortcutHintForUnassignedCommandReturnsSentinel() {
        let action = try! XCTUnwrap(KBCommandAction.palette.first { $0.id == "usage" })
        let key = KBCommandPrefs.storeKey(action)
        defaults.removeObject(forKey: key)
        defer { defaults.removeObject(forKey: key) }
        XCTAssertEqual(KBShortcutHint.display(forCommandID: action.id), KBShortcutHint.unassigned)
    }

    func testShortcutHintForAssignedCommandReturnsItsGlyph() {
        let action = try! XCTUnwrap(KBCommandAction.palette.first { $0.id == "usage" })
        let key = KBCommandPrefs.storeKey(action)
        defer { defaults.removeObject(forKey: key) }
        let binding = KeyBinding(key: "u", cmd: true, opt: true)
        KBCommandPrefs.set(binding, for: action)
        XCTAssertEqual(KBShortcutHint.display(forCommandID: action.id), binding.display)
    }

    func testShortcutHintForUnknownActionIDReturnsNil() {
        XCTAssertNil(KBShortcutHint.display(forActionID: "not-a-real-action"))
    }

    func testShortcutHintForActionIDReturnsItsCurrentBinding() {
        let key = KeyBindingsPrefs.storeKey(.ackSelected)
        defaults.removeObject(forKey: key)
        defer { defaults.removeObject(forKey: key) }
        XCTAssertEqual(KBShortcutHint.display(forActionID: KBAction.ackSelected.rawValue),
                       KBAction.ackSelected.defaultBinding.display)
    }
}
