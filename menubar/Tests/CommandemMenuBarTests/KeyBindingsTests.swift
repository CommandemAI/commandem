import XCTest
@testable import CommandemMenuBar

final class KeyBindingsTests: XCTestCase {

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
        UserDefaults.standard.removeObject(forKey: KeyBindingsPrefs.storeKey(.ackSelected))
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
        UserDefaults.standard.removeObject(forKey: key)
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
}
