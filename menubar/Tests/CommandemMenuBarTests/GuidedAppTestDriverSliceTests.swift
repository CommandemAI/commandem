#if DEBUG
import AppKit
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Closed observation predicates plus one production component PNG check.
/// These do not claim assembled Window installation or action delivery.
@MainActor
final class GuidedAppTestDriverSliceTests: XCTestCase {
    private typealias State = GuidedAppTestDriverSlice.StateSnapshot
    private let generation = UUID()

    private func state(selected: State.Identity = .fixture, resolved: State.Identity = .fixture,
                       home: Bool = false, week: Bool = false, settings: Bool = false,
                       notifications: Bool = false, projects: Bool = true,
                       expanded: Bool = true, tab: String? = "Roadmap",
                       add: Bool = false, guided: Bool = false) -> State {
        State(generation: generation, windowNumber: 42, selected: selected, resolved: resolved,
              home: home, week: week, settings: settings, notifications: notifications,
              projectsSidebar: projects, sidebarExpanded: expanded, primaryTab: tab,
              addSheet: add, guidedSheet: guided)
    }

    func testHealthyHomeIsSeparateFromDeliveredDestination() {
        let actual = state(selected: .none, resolved: .none, home: true, tab: nil)
        XCTAssertTrue(actual.isHome)
        XCTAssertFalse(actual.isDestination)
    }

    func testHealthyDestinationQualifiesPinnedDefault() {
        XCTAssertTrue(state().isDestination)
        XCTAssertFalse(state().isHome)
    }

    func testCoveringPaneCannotQualifyDestination() {
        XCTAssertFalse(state(home: true).isDestination)
        XCTAssertFalse(state(week: true).isDestination)
        XCTAssertFalse(state(settings: true).isDestination)
        XCTAssertFalse(state(notifications: true).isDestination)
    }

    func testWrongSelectionOrResolvedProjectCannotQualifyDestination() {
        XCTAssertFalse(state(selected: .other).isDestination)
        XCTAssertFalse(state(resolved: .other).isDestination)
        XCTAssertFalse(state(resolved: .none).isDestination)
    }

    func testWrongTabSidebarOrPendingSheetCannotQualifyDestination() {
        XCTAssertFalse(state(tab: "Chat").isDestination)
        XCTAssertFalse(state(tab: nil).isDestination)
        XCTAssertFalse(state(projects: false).isDestination)
        XCTAssertFalse(state(expanded: false).isDestination)
        XCTAssertFalse(state(add: true).isDestination)
        XCTAssertFalse(state(guided: true).isDestination)
    }

    /// Component renderer only. The isolated live case separately proves Window delivery.
    func testCreatedDestinationComponentRendersWithPinnedDefault() throws {
        let files = FileManager.default
        let supplied = ProcessInfo.processInfo.environment["COMMANDEM_GUIDED_COMPONENT_DIR"]
        let output: URL
        let createdByTest: Bool
        if let supplied {
            guard supplied.hasPrefix("/") else {
                XCTFail("INVALID: component output must be an absolute private directory"); return
            }
            output = URL(fileURLWithPath: supplied, isDirectory: true).standardizedFileURL
            createdByTest = false
        } else {
            output = files.temporaryDirectory.resolvingSymlinksInPath()
                .appendingPathComponent("commandem-guided-component-\(UUID().uuidString)", isDirectory: true)
            try files.createDirectory(at: output, withIntermediateDirectories: false,
                                      attributes: [.posixPermissions: 0o700])
            createdByTest = true
        }
        defer {
            // A caller-owned output is retained unchanged for original-image review.
            if createdByTest { try? files.removeItem(at: output) }
        }
        var rootInfo = stat()
        guard lstat(output.path, &rootInfo) == 0,
              (rootInfo.st_mode & S_IFMT) == S_IFDIR,
              rootInfo.st_uid == getuid(), (rootInfo.st_mode & 0o777) == 0o700,
              output.resolvingSymlinksInPath().standardizedFileURL.path == output.path,
              try files.contentsOfDirectory(atPath: output.path).isEmpty else {
            XCTFail("INVALID: component output must be fresh, physical, owned and mode 0700"); return
        }
        _ = NSApplication.shared
        let previousDefaults = TestPrefsOverride.active
        Snapshot.renderGuidedCreatedDestination(into: output.path)
        XCTAssertTrue(TestPrefsOverride.active === previousDefaults,
                      "Component renderer must restore its prior preference override")
        let png = output.appendingPathComponent("03g-created-project-default-destination.png")
        var imageInfo = stat()
        guard lstat(png.path, &imageInfo) == 0,
              (imageInfo.st_mode & S_IFMT) == S_IFREG,
              imageInfo.st_uid == getuid(), imageInfo.st_nlink == 1,
              imageInfo.st_size > 0 else {
            XCTFail("Component renderer must produce its actual nonempty owned PNG"); return
        }
        let image = try XCTUnwrap(NSImage(contentsOf: png), "Component PNG must decode")
        XCTAssertTrue(image.isValid)
        // NSImage.size is in logical points; backing pixels may be scaled.
        XCTAssertEqual(image.size.width, 860, accuracy: 0.01)
        XCTAssertEqual(image.size.height, 720, accuracy: 0.01)
    }
}
#endif
