import XCTest
@testable import CommandemMenuBar

final class SecondaryPanePreviewTests: XCTestCase {
    private func layout(_ content: PaneContent?, follows: Bool = false,
                        hidden: Bool = false) -> SecondaryPanePreview.Layout {
        .init(content: content, followsSelection: follows,
              companionHidden: hidden, durableContent: content?.encoded ?? "")
    }

    func testPreviewReturnsToExplicitPaneWithoutRecreatingItsState() {
        var preview = SecondaryPanePreview()
        let original = layout(.project("B"), hidden: true)
        XCTAssertEqual(preview.open(.file("A", "docs/report.md"), from: original),
                       .file("A", "docs/report.md"))
        XCTAssertEqual(preview.close(), original)
        XCTAssertEqual(preview.observe(original.content), original)
        XCTAssertNil(preview.observe(original.content), "Only the restore echo bypasses persistence")
    }

    func testImplicitCompanionAndHiddenSlotRemainDifferentOrigins() {
        for hidden in [false, true] {
            var preview = SecondaryPanePreview()
            let original = layout(nil, follows: true, hidden: hidden)
            _ = preview.open(.file("A", "report.md"), from: original)
            XCTAssertNotNil(preview.origin, "A captured nil pane is still a valid origin")
            XCTAssertEqual(preview.close(), original)
            XCTAssertEqual(preview.observe(nil), original)
        }
    }

    func testReplacementFilesAndImageReturnToFirstOrigin() {
        var preview = SecondaryPanePreview()
        let original = layout(.project("B"))
        _ = preview.open(.file("A", "one.md"), from: original)
        _ = preview.open(.file("A", "two.md"), from: layout(.file("A", "one.md")))
        _ = preview.open(.image(URL(fileURLWithPath: "/tmp/fixture.png")),
                         from: layout(.file("A", "two.md")))
        XCTAssertEqual(preview.close(), original)
    }

    func testReopeningAnIntentionalFileDoesNotCreateASelfReturn() {
        var preview = SecondaryPanePreview()
        let original = layout(.file("A", "report.md"))
        _ = preview.open(.file("A", "report.md"), from: original)
        XCTAssertNil(preview.close(), "An unchanged explicit file still closes as a whole pane")
    }

    func testFollowingOriginTracksSelectionWhilePreviewIsVisible() {
        var preview = SecondaryPanePreview()
        _ = preview.open(.file("A", "report.md"),
                         from: layout(.project("A"), follows: true))
        preview.followSelection("B", previous: "A")
        preview.followSelection("C", previous: "B")
        XCTAssertEqual(preview.close(), layout(.project("C"), follows: true))
    }

    func testPinnedOriginDoesNotFollowPrimarySelection() {
        var preview = SecondaryPanePreview()
        let original = layout(.project("B"))
        _ = preview.open(.file("A", "report.md"), from: original)
        preview.followSelection("C", previous: "A")
        XCTAssertEqual(preview.close(), original)
    }

    func testFollowFlagDoesNotConvertAnUnrelatedPinIntoACompanion() {
        var preview = SecondaryPanePreview()
        let original = layout(.project("B"), follows: true)
        _ = preview.open(.file("A", "report.md"), from: original)
        preview.followSelection("C", previous: "A")
        XCTAssertEqual(preview.close(), original)
    }

    func testExplicitPaneChoiceInvalidatesOldPreviewOrigin() {
        var preview = SecondaryPanePreview()
        _ = preview.open(.file("A", "report.md"), from: layout(.project("B")))
        XCTAssertNil(preview.observe(.project("C")))
        XCTAssertNil(preview.close())
    }

    func testWholePaneHideDiscardsOriginAndPendingRestore() {
        var preview = SecondaryPanePreview()
        _ = preview.open(.file("A", "report.md"), from: layout(.project("B")))
        _ = preview.close()
        preview.discard()
        XCTAssertNil(preview.observe(.project("B")))
        XCTAssertNil(preview.close())
        _ = preview.open(.file("A", "new.md"), from: layout(nil, hidden: true))
        XCTAssertEqual(preview.close(), layout(nil, hidden: true))
    }
}
