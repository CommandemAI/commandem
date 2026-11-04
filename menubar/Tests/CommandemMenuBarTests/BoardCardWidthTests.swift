import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission m-3e8cf49c. The integrator's 980pt render of the Plan board showed
/// the Now column's card wider than its column: title cut at "Roadmap P", the
/// #142 chip clipped, task rows cut mid-word. Mechanism: the chip row was an
/// HStack of fixedSize chips whose summed ideal width exceeded the column,
/// and a flexible frame reports a too-wide child at the child's width, so the
/// card grew past the column. This probe hosts the real BoardCard in a column
/// of fixed width and reads the width the card REPORTS (its own geometry).
@MainActor
final class BoardCardWidthTests: XCTestCase {
    private struct WidthKey: PreferenceKey {
        static var defaultValue: CGFloat = -1
        static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) { value = max(value, nextValue()) }
    }

    private func reportedWidth(of card: CommandemRoadmapBoard.Mission, tasks: [RoadmapTask],
                               columnWidth: CGFloat) -> CGFloat {
        var seen: CGFloat = -1
        let root = VStack(alignment: .leading, spacing: 0) {
            BoardCard(card: card, tasks: tasks, commentCount: 3)
                .background(GeometryReader { g in
                    Color.clear.preference(key: WidthKey.self, value: g.size.width)
                })
        }
        .frame(width: columnWidth, alignment: .topLeading)
        .onPreferenceChange(WidthKey.self) { seen = $0 }
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: columnWidth, height: 600)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        host.layoutSubtreeIfNeeded()
        return seen
    }

    /// The exact card from the flagged render: every chip present (checklist,
    /// issue, comment count, due, priority, estimate) plus long task titles.
    private var crowdedCard: CommandemRoadmapBoard.Mission {
        .init(project: "commandem", workingDir: "", missionID: "m-12345678", index: 3,
              title: "Roadmap PM board", status: "now", note: "kanban + list",
              issue: 142, tasksDone: 2, tasksTotal: 3, due: "2026-08-01",
              priority: 1, estimate: "M")
    }
    private let tasks = [RoadmapTask(title: "Kanban columns by status", done: true),
                         RoadmapTask(title: "List toggle", done: true),
                         RoadmapTask(title: "Card task checklist toggles", done: false)]

    func testCrowdedCardNeverWiderThanItsColumn() {
        for width in [105, 140, 200] as [CGFloat] {
            let w = reportedWidth(of: crowdedCard, tasks: tasks, columnWidth: width)
            XCTAssertGreaterThan(w, 0, "probe did not measure at \(width)")
            XCTAssertLessThanOrEqual(w, width + 0.5, "card reported \(w) in a \(width)pt column")
        }
    }
}
