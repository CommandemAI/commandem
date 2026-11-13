import XCTest
@testable import CommandemMenuBar

final class WindowPlacementTests: XCTestCase {
    private let wide = WindowPlacementScreen(frame: CGRect(x: 0, y: 0, width: 3000, height: 1200),
                                             visibleFrame: CGRect(x: 0, y: 0, width: 3000, height: 1175))
    private let second = WindowPlacementScreen(frame: CGRect(x: 3000, y: 0, width: 1920, height: 1080),
                                               visibleFrame: CGRect(x: 3000, y: 0, width: 1920, height: 1055))
    private let size = CGSize(width: 760, height: 480)

    /// What the old code did: centre on the main screen, ignoring the parent.
    private func oldCentre(on s: WindowPlacementScreen) -> CGRect {
        CGRect(x: s.visibleFrame.midX - size.width / 2, y: s.visibleFrame.midY - size.height / 2, width: size.width, height: size.height)
    }

    func testParentOnTheRightThirdGetsTheWindowOverTheParent() {
        let parent = CGRect(x: 2000, y: 100, width: 1000, height: 900)
        let f = WindowPlacementRule.frame(size: size, parent: parent, screens: [wide], saved: nil)
        XCTAssertTrue(wide.frame.intersects(f))
        XCTAssertTrue(parent.contains(CGPoint(x: f.midX, y: f.midY)), "centre within the parent")
        XCTAssertGreaterThan(f.minX, 1900, "not the old screen-centre")
        // The old rule fails the same assertion: the instrument can be red.
        XCTAssertFalse(parent.contains(CGPoint(x: oldCentre(on: wide).midX, y: oldCentre(on: wide).midY)))
    }

    func testParentOnTheSecondaryScreenStaysThere() {
        let parent = CGRect(x: 3300, y: 100, width: 1200, height: 800)
        let f = WindowPlacementRule.frame(size: size, parent: parent, screens: [wide, second], saved: nil)
        XCTAssertTrue(second.visibleFrame.contains(f))
        XCTAssertFalse(wide.visibleFrame.intersects(f))
    }

    func testBigWindowCascadesFromParentTopLeftAndIsClamped() {
        let parent = CGRect(x: 2500, y: 600, width: 500, height: 570)   // smaller than the window
        let f = WindowPlacementRule.frame(size: size, parent: parent, screens: [wide], saved: nil)
        XCTAssertTrue(wide.visibleFrame.contains(f), "clamped inside visibleFrame: \(f)")
        XCTAssertLessThanOrEqual(f.maxX, 3000)
    }

    func testParentNearTheScreenEdgeIsClamped() {
        let parent = CGRect(x: 2900, y: 1100, width: 1000, height: 400)
        let f = WindowPlacementRule.frame(size: size, parent: parent, screens: [wide], saved: nil)
        XCTAssertTrue(wide.visibleFrame.contains(f), "\(f)")
    }

    func testStaleSavedFrameOnADisconnectedScreenIsIgnored() {
        let saved = CGRect(x: 6000, y: 100, width: 760, height: 480)          // monitor unplugged
        let parent = CGRect(x: 2000, y: 100, width: 1000, height: 900)
        let f = WindowPlacementRule.frame(size: size, parent: parent, screens: [wide], saved: saved)
        XCTAssertTrue(wide.visibleFrame.contains(f))
        XCTAssertTrue(parent.contains(CGPoint(x: f.midX, y: f.midY)))
    }

    func testSavedFrameOnAnotherConnectedScreenIsIgnoredSoTheWindowFollowsTheParent() {
        let saved = CGRect(x: 3100, y: 100, width: 760, height: 480)           // on the second screen
        let parent = CGRect(x: 2000, y: 100, width: 1000, height: 900)         // parent on the first
        let f = WindowPlacementRule.frame(size: size, parent: parent, screens: [wide, second], saved: saved)
        XCTAssertTrue(wide.visibleFrame.contains(f))
    }

    func testSavedFrameOnTheParentsScreenIsRestored() {
        let saved = CGRect(x: 100, y: 100, width: 760, height: 480)
        let parent = CGRect(x: 2000, y: 100, width: 1000, height: 900)
        XCTAssertEqual(WindowPlacementRule.frame(size: size, parent: parent, screens: [wide], saved: saved), saved)
    }

    func testOnlyAUserMoveIsRemembered() {
        let placed = CGRect(x: 2100, y: 300, width: 760, height: 480)
        XCTAssertFalse(WindowPlacementRule.shouldRemember(placed: placed, final: placed))
        XCTAssertFalse(WindowPlacementRule.shouldRemember(placed: placed, final: placed.offsetBy(dx: 0.4, dy: -0.4)))
        XCTAssertTrue(WindowPlacementRule.shouldRemember(placed: placed, final: placed.offsetBy(dx: 120, dy: 0)))
    }

    /// The real placement call on a real (off-screen, never shown) NSWindow, with a throwaway
    /// defaults suite: close without moving writes nothing; close after a move writes the frame.
    @MainActor
    func testRememberOnCloseOnlyAfterAMove() throws {
        let suite = "WindowPlacementTests.\(UUID().uuidString)"
        let d = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { d.removePersistentDomain(forName: suite) }
        func make() -> NSWindow {
            let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 300, height: 200), styleMask: [.titled, .closable],
                             backing: .buffered, defer: true)
            w.isReleasedWhenClosed = false   // ARC owns it; the default would over-release on close()
            return w
        }
        let parent = make()
        parent.setFrame(NSRect(x: 100, y: 100, width: 900, height: 700), display: false)
        let still = make()
        WindowPlacement.place(still, name: "t-still", relativeTo: parent, defaults: d)
        still.close()
        XCTAssertNil(d.string(forKey: "commandem.auxWindowFrame.t-still"), "an unmoved window must not be remembered")
        let moved = make()
        WindowPlacement.place(moved, name: "t-moved", relativeTo: parent, defaults: d)
        moved.setFrameOrigin(NSPoint(x: moved.frame.origin.x + 40, y: moved.frame.origin.y + 10))
        moved.close()
        XCTAssertNotNil(d.string(forKey: "commandem.auxWindowFrame.t-moved"), "a moved window is remembered")
    }

    func testOversizeWindowIsShrunkToTheVisibleFrame() {
        let big = CGSize(width: 5000, height: 3000)
        let parent = CGRect(x: 2000, y: 100, width: 1000, height: 900)
        let f = WindowPlacementRule.frame(size: big, parent: parent, screens: [wide], saved: nil)
        XCTAssertTrue(wide.visibleFrame.contains(f), "\(f)")
        XCTAssertEqual(f.width, wide.visibleFrame.width)
        XCTAssertEqual(f.height, wide.visibleFrame.height)
    }

    func testSavedFrameOnAMissingDisplayFallsBackToTheParentsScreen() {
        let saved = CGRect(x: 6100, y: 100, width: 760, height: 480)           // third display, now unplugged
        let parent = CGRect(x: 3300, y: 100, width: 1200, height: 800)         // main window on the second
        let f = WindowPlacementRule.frame(size: size, parent: parent, screens: [wide, second], saved: saved)
        XCTAssertTrue(second.visibleFrame.contains(f), "\(f)")
        XCTAssertTrue(parent.contains(CGPoint(x: f.midX, y: f.midY)))
    }

    /// Re-placing a hidden window (the full-table reopen) refreshes the baseline, so closing it
    /// unmoved afterwards is not saved as a user move.
    @MainActor
    func testReplaceThenCloseUnmovedSavesNothing() throws {
        let suite = "WindowPlacementTests.\(UUID().uuidString)"
        let d = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { d.removePersistentDomain(forName: suite) }
        func make() -> NSWindow {
            let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 300, height: 200), styleMask: [.titled, .closable],
                             backing: .buffered, defer: true)
            w.isReleasedWhenClosed = false
            return w
        }
        let parent = make()
        parent.setFrame(NSRect(x: 100, y: 100, width: 900, height: 700), display: false)
        let screens = [WindowPlacementScreen(frame: CGRect(x: 0, y: 0, width: 3000, height: 1200),
                                             visibleFrame: CGRect(x: 0, y: 0, width: 3000, height: 1175))]
        let w = make()
        WindowPlacement.place(w, name: "t-replace", relativeTo: parent, screens: screens, defaults: d)
        // The main window moves, the table is hidden and shown again: it is placed over the new spot.
        parent.setFrame(NSRect(x: 1900, y: 300, width: 900, height: 700), display: false)
        WindowPlacement.place(w, name: "t-replace", relativeTo: parent, screens: screens, defaults: d)
        w.close()
        XCTAssertNil(d.string(forKey: "commandem.auxWindowFrame.t-replace"),
                     "an unmoved close after a re-place must not be remembered (stale baseline)")
    }

    func testNoParentCentresOnTheFirstScreen() {
        let f = WindowPlacementRule.frame(size: size, parent: nil, screens: [wide], saved: nil)
        XCTAssertEqual(f.midX, wide.visibleFrame.midX, accuracy: 1)
    }
}

/// Every window the app shows must be placed through WindowPlacement, or be named here with a reason.
/// `violations` is a pure function so a test can show it fails on bad input.
enum WindowPlacementSourceScan {
    /// file -> why it may create a window or panel without WindowPlacement.
    static let allowed: [String: String] = [
        "WindowPlacement.swift": "the helper itself",
        "ChatTabHoverCard.swift": "hover card panel anchored to a tab, not an auxiliary window",
        "SidebarHoverCard.swift": "hover card panel anchored to a row",
        "MentionSuggestions.swift": "suggestion popup anchored to the composer",
        "PrivateDemoLaunch.swift": "demo window, no parent window exists",
        "GuidedAppTestDriverSlice.swift": "test driver decoy window",
        "RawSettingsAppTestDriverScenario.swift": "test driver scenario windows",
        "SnippetTestDriverScenario.swift": "test driver scenario windows",
        "LiveSnapshot.swift": "dev-only capture harness",
        "Snapshot.swift": "dev-only capture harness",
        "LiveSoak.swift": "dev-only soak harness",
    ]

    static func violations(name: String, source src: String) -> [String] {
        var out: [String] = []
        let creates = src.contains("NSWindow(") || src.contains("NSPanel(")
        if creates && !src.contains("WindowPlacement.place(") {
            out.append("\(name) shows a window without WindowPlacement.place")
        }
        if src.contains(".center()") {
            out.append("\(name) calls .center(), which centres on the main screen instead of the opening window's screen")
        }
        // SwiftUI scenes create their own NSWindow: a Settings scene must carry the placement hook.
        let declaresSettingsScene = src.range(of: #"(^|\n)\s*Settings\s*\{"#, options: .regularExpression) != nil
        if declaresSettingsScene && !src.contains("WindowPlacementHook(") {
            out.append("\(name) declares a Settings scene without WindowPlacementHook")
        }
        return out
    }
}

final class WindowPlacementSourceScanTests: XCTestCase {
    func testEveryWindowCreationGoesThroughTheHelperOrIsAllowlisted() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 100)
        for f in files.sorted(by: { $0.path < $1.path }) {
            let name = f.lastPathComponent
            if WindowPlacementSourceScan.allowed[name] != nil || name.contains("Probe") || name.contains("Fixture") { continue }
            let src = ScreenNameGuardTests.stripComments(try String(contentsOf: f, encoding: .utf8))
            for v in WindowPlacementSourceScan.violations(name: name, source: src) {
                XCTFail("\(v). Use WindowPlacement, or allowlist the file with a reason.")
            }
        }
    }

    /// The scan must report each kind of violation on bad input and nothing on good input.
    func testTheScanReportsViolationsOnBadSourceAndNothingOnGood() {
        XCTAssertEqual(WindowPlacementSourceScan.violations(name: "A.swift", source:
            "let w = NSWindow(contentRect: .zero, styleMask: [], backing: .buffered, defer: false)").count, 1)
        XCTAssertEqual(WindowPlacementSourceScan.violations(name: "B.swift", source: "w.center()").count, 1)
        XCTAssertEqual(WindowPlacementSourceScan.violations(name: "C.swift", source: "Settings { SettingsView() }").count, 1)
        XCTAssertTrue(WindowPlacementSourceScan.violations(name: "D.swift", source:
            "let w = NSWindow(contentRect: .zero, styleMask: [], backing: .buffered, defer: false)\nWindowPlacement.place(w, name: \"x\")").isEmpty)
        XCTAssertTrue(WindowPlacementSourceScan.violations(name: "E.swift", source:
            "Settings { SettingsView().background(WindowPlacementHook(name: \"settings\")) }").isEmpty)
    }
}
