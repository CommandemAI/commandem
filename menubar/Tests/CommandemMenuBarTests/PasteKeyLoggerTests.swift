import XCTest
@testable import CommandemMenuBar

final class PasteKeyLoggerTests: XCTestCase {
    func testLineNamesResponderMenuTargetAndPasteboardTypesOnly() {
        let snap = PasteKeyLogger.Snapshot(
            responder: "ComposerTextView", keyWindow: "CommandemWindow",
            menuItem: "Paste", menuAction: "paste:", menuTarget: "nil",
            actionTarget: "ComposerTextView", validated: true,
            changeCount: 42, types: ["public.png", "public.tiff"])
        XCTAssertEqual(PasteKeyLogger.line(snap),
            "PASTE-KEY responder=ComposerTextView key_window=CommandemWindow menu_item=\"Paste\" menu_action=paste: "
            + "menu_target=nil paste_target=ComposerTextView paste_valid=true change=42 types=[public.png,public.tiff]")
    }

    func testMissingPiecesReadAsNone() {
        let snap = PasteKeyLogger.Snapshot(
            responder: nil, keyWindow: nil, menuItem: nil, menuAction: nil, menuTarget: nil,
            actionTarget: nil, validated: nil, changeCount: 0, types: [])
        XCTAssertEqual(PasteKeyLogger.line(snap),
            "PASTE-KEY responder=none key_window=none menu_item=none menu_action=none "
            + "menu_target=none paste_target=none paste_valid=- change=0 types=[]")
    }
}
