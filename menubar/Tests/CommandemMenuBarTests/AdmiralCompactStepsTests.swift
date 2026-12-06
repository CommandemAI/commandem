import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AdmiralCompactStepsTests: XCTestCase {
    private func row(_ id: String, kind: String = "task", age: String = "",
                     status: String = "pending") -> AdmiralStepRow {
        AdmiralStepRow(id: id, project: "Demo project", taskID: id, title: "Review step \(id)",
                       kind: kind, status: status, age: age, options: [],
                       message: "[commandem owner step \(id)] Owner step from Demo project\n\n"
                           + "Private routing instruction\n\nProject: Demo project | Kind: \(kind)\n\n"
                           + "Owner-facing note for \(id)")
    }

    func testDecisionsFirstThenOldestWithinKindWithStableTies() {
        let rows = [row("unknown"), row("task-old", age: "3d"), row("new", kind: "decision", age: "<1h"),
                    row("old", kind: "decision", age: "3h"), row("task-tie", age: "72h")]
        XCTAssertEqual(AdmiralCompactSteps.ordered(rows).map(\.id),
                       ["old", "new", "task-old", "task-tie", "unknown"])
    }

    func testPageSizePersistsInPrivateDefaultsWithDefaultFive() throws {
        let suite = "admiral-steps-density-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let storage = AdmiralStepPageSize.storage(in: defaults)
        XCTAssertEqual(storage.wrappedValue, .five)
        XCTAssertNil(defaults.object(forKey: AdmiralStepPageSize.key), "Reading the preference never writes it")
        for size in AdmiralStepPageSize.allCases {
            storage.wrappedValue = size
            XCTAssertEqual(AdmiralStepPageSize.storage(in: defaults).wrappedValue, size)
            XCTAssertEqual(size.visibleCount(for: 60, showAll: true), 60)
        }
        XCTAssertEqual(AdmiralStepPageSize.three.visibleCount(for: 2, showAll: false), 2)
        XCTAssertEqual(AdmiralStepPageSize.ten.visibleCount(for: 60, showAll: false), 10)
        XCTAssertEqual(AdmiralStepPageSize.all.visibleCount(for: 60, showAll: false), 60)
    }

    func testNoteIsHiddenUntilDisclosedAndConfirmRemainsAvailable() {
        let rows = [row("fixture #&", status: "answered")]
        let compact = AdmiralCompactSteps.document(rows[...], detailID: nil)
        let compactText = String(compact.characters)
        XCTAssertTrue(compactText.contains("Demo project"))
        XCTAssertFalse(compactText.contains("Owner-facing note"))
        XCTAssertEqual(compact.runs.compactMap(\.link).compactMap(AdmiralCompactSteps.detailID).first, rows[0].id)
        XCTAssertEqual(compact.runs.compactMap(\.link).compactMap(AdmiralStepsSection.confirmID).first, rows[0].id)
        let disclosed = String(AdmiralCompactSteps.document(rows[...], detailID: rows[0].id).characters)
        XCTAssertTrue(disclosed.contains("Owner-facing note for fixture #&"))
        XCTAssertFalse(disclosed.contains("Private routing instruction"))
        XCTAssertFalse(disclosed.contains("commandem owner step"))
    }

    func testStepSnapshotsAtFiveTwentyAndSixtyInBothSchemes() throws {
        let suite = "admiral-steps-snapshot-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        for count in [5, 20, 60] {
            let rows = (1...count).map { row("step-\($0)", kind: $0 % 4 == 0 ? "decision" : "task", age: "\($0)h") }
            let store = AdmiralStepsStore()
            store.setQueueForPreview(.init(count: count, awaiting: 0, nextID: rows[0].id, rows: rows))
            for (expanded, size) in [(false, AdmiralStepPageSize.five), (true, .five), (true, .all)] {
                AdmiralStepPageSize.storage(in: defaults).wrappedValue = size
                for appearance in [ColorScheme.light, .dark] {
                    let image = ImageRenderer(content: AdmiralStepsSection(store: store, expanded: .constant(expanded))
                        .environment(\.colorScheme, appearance).frame(width: 380, height: 225))
                    XCTAssertEqual(try XCTUnwrap(image.cgImage).width, 380)
                }
            }
        }
    }

    func testSettingsRowAndStepsHeaderSharePreferenceBothWaysAndWriteOnlyOnChange() throws {
        let suite = "admiral-steps-settings-sync-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        XCTAssertEqual(AdmiralStepPageSize.read(from: defaults), .five)
        AdmiralStepPageSize.set(.five, in: defaults)
        XCTAssertNil(defaults.object(forKey: AdmiralStepPageSize.key), "Re-selecting current default must not write")

        AdmiralStepPageSize.set(.ten, in: defaults)
        XCTAssertEqual(AdmiralStepPageSize.storage(in: defaults).wrappedValue, .ten)

        var didChangeCount = 0
        let token = NotificationCenter.default.addObserver(
            forName: UserDefaults.didChangeNotification, object: defaults, queue: nil
        ) { _ in didChangeCount += 1 }
        defer { NotificationCenter.default.removeObserver(token) }
        AdmiralStepPageSize.set(.ten, in: defaults)
        XCTAssertEqual(didChangeCount, 0, "Setting unchanged value must not write UserDefaults")

        let headerStorage = AdmiralStepPageSize.storage(in: defaults)
        headerStorage.wrappedValue = .three
        XCTAssertEqual(AdmiralStepPageSize.read(from: defaults), .three)
        headerStorage.wrappedValue = .all
        XCTAssertEqual(AdmiralStepPageSize.read(from: defaults), .all)
    }

    func testStepsSettingsSnapshotInLightAndDark() throws {
        let suite = "admiral-steps-settings-snap-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        func pngBytes(_ size: AdmiralStepPageSize, scheme: ColorScheme) throws -> Data {
            AdmiralStepPageSize.set(size, in: defaults)
            let renderer = ImageRenderer(
                content: AdmiralStepsPageSizeSettingsRow(defaults: defaults)
                    .padding()
                    .frame(width: 420, alignment: .leading)
                    .environment(\.colorScheme, scheme)
            )
            renderer.scale = 1
            let cg = try XCTUnwrap(renderer.cgImage)
            XCTAssertEqual(cg.width, 420)
            let rep = NSBitmapImageRep(cgImage: cg)
            return try XCTUnwrap(rep.representation(using: .png, properties: [:]))
        }

        for scheme in [ColorScheme.light, .dark] {
            let fivePNG = try pngBytes(.five, scheme: scheme)
            let allPNG = try pngBytes(.all, scheme: scheme)
            XCTAssertFalse(fivePNG.isEmpty)
            XCTAssertNotEqual(fivePNG, allPNG, "Settings row snapshot must reflect 5 vs All in \(scheme)")
        }
        for scheme in ["light", "dark"] {
            XCTAssertTrue(AdmiralSnapshotCatalog.names.contains("admiral-steps-settings-\(scheme).png"))
        }
    }
}
