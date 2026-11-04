import AppKit
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Checks task display budgets through the formatter and attributed-document builder.
/// No window, NSApp, clipboard, defaults, provider or executable is created.
@MainActor
final class ProjectDashboardTaskBudgetTests: XCTestCase {
    private typealias Doc = ProjectDashboardDocument
    private let disclosure = "Task text is an excerpt; full stored descriptions are not shown."
    private func style() -> Doc.Style {
        .init(key: .init("synthetic-budget-style"), body: .systemFont(ofSize: 12),
              heading: .boldSystemFont(ofSize: 13), primary: .labelColor,
              secondary: .secondaryLabelColor, warning: .systemOrange, link: .linkColor)
    }
    private func boundaryTask(_ name: String) -> String {
        let suffix = " … [preview; 4096 UTF-8 bytes total]"
        // Synthetic 512-byte boundary; not a claim that Go currently emits this length.
        return name + String(repeating: "x", count: 512 - name.utf8.count - suffix.utf8.count) + suffix
    }
    private func input(_ tasks: [String?], wide: Bool = false) throws -> Doc.Input {
        precondition(tasks.count == 3)
        let other = wide ? String(repeating: "R", count: 2000) : "Synthetic saved value"
        let hint: [String: Any] = ["available": true, "reason": other]
        var row: [String: Any] = ["kind": other, "id": "synthetic-budget-lane", "agent": other,
            "model": other, "account": other, "state": other, "live_verified": false,
            "current_task": tasks[0].map { $0 as Any } ?? NSNull(),
            "recorded_task": tasks[1].map { $0 as Any } ?? NSNull(),
            "run_id": NSNull(), "session_id": NSNull(), "last_completed": NSNull(),
            "actions": ["open": hint, "steer": hint, "stop": hint]]
        if let completed = tasks[2] {
            row["last_completed"] = ["run_id": other, "task": completed, "reason": other, "finished_at": other]
        }
        func section(_ rows: [[String: Any]] = []) -> [String: Any] {
            ["status": "unavailable", "as_of": NSNull(), "reason": "Synthetic source unavailable", "rows": rows, "has_more": false]
        }
        var tracker = section([row]); tracker["status"] = "available"
        let body: [String: Any] = ["schema_version": 1,
            "project": ["name": "synthetic-project", "working_dir": "/synthetic/project"],
            "observed_at": "synthetic-collection", "tracker": tracker,
            "account_slots": ["status": "unavailable", "reason": "Synthetic unknown", "used": NSNull(), "limit": NSNull()],
            "missions": section(), "news": section(), "needs_you": section(), "usage": section(),
            "health": ["status": "unavailable", "as_of": NSNull(), "reason": "Synthetic unknown", "project": NSNull()],
            "limits": [], "sources": [:]]
        let snapshot = try ProjectDashboardSnapshot.decode(JSONSerialization.data(withJSONObject: body), expectedProject: "synthetic-project")
        return ProjectDashboardPresentation.make(snapshot, project: .init("synthetic-owner"), publication: .init("synthetic-publication"))
    }
    private func row(_ input: Doc.Input) throws -> Doc.Block {
        try XCTUnwrap(try XCTUnwrap(input.sections.first { $0.section == .tracker }).blocks.dropFirst().first)
    }
    private func occurrences(_ needle: String, in value: String) -> Int { value.components(separatedBy: needle).count - 1 }

    func testAllThreeBoundedTasksReachRealDocumentAndOnlyLegacyClipsGetOneNotice() throws {
        let tasks = [boundaryTask("Current:"), boundaryTask("Stored:"), boundaryTask("Completed:")]
        XCTAssertTrue(tasks.allSatisfy { $0.utf8.count == 512 })
        let prepared = try input(tasks.map(Optional.some), wide: true)
        let block = try row(prepared)
        XCTAssertGreaterThan(block.text.utf8.count, 1536, "Treatment must actually cross the old document cap")
        XCTAssertLessThanOrEqual(block.text.utf8.count, 2560)
        XCTAssertFalse(block.text.contains(disclosure), "Complete <=512-byte task strings are not locally clipped")
        let rendered = Doc.render(prepared, style: style())
        for task in tasks { XCTAssertTrue(rendered.text.string.contains(task), "Full prefix and exact preview suffix must reach the real document") }
        XCTAssertFalse(rendered.text.string.contains("Display excerpt; open the full destination for more"))
        // Legacy/unbounded source values get local generic disclosure; human suffix syntax is never parsed.
        for selected in [0, 1, 2, 3] {
            var legacy: [String?] = [nil, nil, nil]
            for index in 0..<3 where index == selected || selected == 3 { legacy[index] = String(repeating: "L", count: 2048) }
            let clipped = try input(legacy, wide: true), legacyRow = try row(clipped)
            XCTAssertEqual(occurrences(disclosure, in: legacyRow.text), 1)
            XCTAssertLessThanOrEqual(legacyRow.text.utf8.count, 2560)
            XCTAssertTrue(Doc.render(clipped, style: style()).text.string.contains(disclosure))
        }
        let nonTaskLong = try input([nil, nil, nil], wide: true)
        XCTAssertFalse(try row(nonTaskLong).text.contains(disclosure), "Clipped IDs/model/account/hints are not Task disclosure authority")
    }

    func testMaximumSectionShapeKeepsTrackerOnlyCapAndWholeDocumentBound() throws {
        let large = String(repeating: "é", count: 5000)
        let sections: [Doc.SectionInput] = Doc.Section.allCases.map { section in
            .init(section: section, blocks: (0..<(section.limit + 2)).map { index in
                .init(id: .init("synthetic-\(section.rawValue)-\(index)"), text: large, role: .body,
                    action: .init(id: .init("synthetic-disabled-action"), title: String(repeating: "T", count: 1000),
                                  enabled: false, unavailableReason: String(repeating: "Q", count: 1000)))
            })
        }
        let rendered = Doc.render(.init(project: .init("synthetic-owner"), publication: .init("synthetic-budget"),
                                         sections: sections), style: style())
        XCTAssertEqual(rendered.ranges.count, 25) // needsYou limit 3 to 5: three items, subtitle, overflow line; XCTAssertEqual(rendered.omittedBlocks, 10)
        XCTAssertTrue(rendered.routes.isEmpty)
        XCTAssertLessThanOrEqual(rendered.text.string.utf8.count, 64 * 1024)
        for section in Doc.Section.allCases {
            let key = Doc.BlockKey(section: section, supplied: .init("synthetic-\(section.rawValue)-0"))
            let range = try XCTUnwrap(rendered.ranges[key])
            let actual = (rendered.text.string as NSString).substring(with: range)
            let expected = section == .tracker ? 2560 : 1536
            XCTAssertTrue(actual.hasPrefix(Doc.bounded(large, bytes: expected) + "\n"))
            XCTAssertFalse(actual.hasPrefix(Doc.bounded(large, bytes: expected + 2) + "\n"), "Opposed over-cap suffix must remain outside this block")
            XCTAssertTrue(actual.contains("Display excerpt; open the full destination for more"))
            XCTAssertTrue(actual.contains("Unavailable"))
            XCTAssertFalse(actual.unicodeScalars.contains { $0.value == 0xFFFD })
        }
    }
}
