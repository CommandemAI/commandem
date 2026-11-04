import XCTest
@testable import CommandemMenuBar

final class WeekCheckpointTests: XCTestCase {
    private func snapshot(checkpoints: String?) throws -> CommandemWeek.Snapshot {
        let key = checkpoints.map { #""checkpoints":\#($0),"# } ?? ""
        let json = #"""
        {"schema_version":1,"week":"2026-W45","generated_at":"2026-11-03T12:00:00Z","needs_you":[],
         "committed":[],\#(key)"candidates":[],"finished":[],"reminders":[],"usage":{"rows":[]},
         "digest":{"projects":[],"total_commits":0,"active_count":0},"source_ms":{}}
        """#
        return try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: Data(json.utf8))
    }

    func testCheckpointsDecodeAndAbsentKeyMeansNone() throws {
        let with = try snapshot(checkpoints: #"[{"ref":"Commandem@m-11111111","project":"Commandem","mission":3,"title":"Demo","due":"2026-11-05","state":"upcoming","days":2}]"#)
        XCTAssertEqual(with.checkpointList.count, 1)
        XCTAssertEqual(with.checkpointList[0].state, "upcoming")
        XCTAssertEqual(with.checkpointList[0].days, 2)
        XCTAssertTrue(try snapshot(checkpoints: nil).checkpointList.isEmpty)
        XCTAssertTrue(try snapshot(checkpoints: "[]").checkpointList.isEmpty)
    }

    func testCheckpointLabelsMatchGoTextForm() {
        func cp(_ state: String, _ days: Int) -> CommandemWeek.Checkpoint {
            .init(ref: "P@m-1", project: "P", mission: 1, title: "Demo", due: "2026-11-03", state: state, days: days)
        }
        XCTAssertEqual(cp("overdue", -1).label, "Nov 3 overdue 1d")
        XCTAssertEqual(cp("due_today", 0).label, "Nov 3 due today")
        XCTAssertEqual(cp("upcoming", 2).label, "Nov 3 in 2d")
        XCTAssertEqual(cp("done", 0).label, "Nov 3 done")
        XCTAssertEqual(cp("mystery", 0).label, "Nov 3 mystery", "unknown future state is shown verbatim, not hidden")
    }

    func testUnparseableDateIsShownVerbatim() {
        let c = CommandemWeek.Checkpoint(ref: "P@m-1", project: "P", mission: 1, title: "T", due: "soon", state: "upcoming", days: 3)
        XCTAssertEqual(c.label, "soon in 3d")
    }

    func testVisibleRowsAreCappedWithHonestRemainder() {
        let rows = (1...9).map {
            CommandemWeek.Checkpoint(ref: "P@m-\($0)", project: "P", mission: $0, title: "T\($0)", due: "2026-11-05", state: "upcoming", days: 2)
        }
        let split = CommandemWeek.Checkpoint.visible(rows)
        XCTAssertEqual(split.shown.count, 6)
        XCTAssertEqual(split.hidden, 3)
    }
}
