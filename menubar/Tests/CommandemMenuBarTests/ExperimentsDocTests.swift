import XCTest
@testable import CommandemMenuBar

final class ExperimentsDocTests: XCTestCase {
    private let fixture = Data(#"""
    {"schema_version":1,"suites":[
      {"name":"gate-design","metric":"pass","arms":["a","b"],"paired":true,
       "hypothesis":"specific gates reduce false completion","decision":"adopt",
       "threshold":"reduction >= 0.30","stopping_rule":"n=12","unit_kind":"task",
       "drift":false,"claim":"measured","protocol_hash":"sha256:x","protocol_hash_actual":"sha256:x",
       "cells":[{"id":"cell-1","run_id":"run-1","pair_id":"p1","arm":"a","model":"codex","status":"observed","value":1,"source":"data.jsonl","open_replay":"commandem://replay/run-1","compare_replay":"commandem://replay/run-1?compare=run-2"}],
       "cost_usd":1.25,"report":{"groups":[{"model":"codex","arm":"a","observed":1,"positive":1,"infrastructure_failures":0,"rate":1,"wilson95":[0.2,1]}],"comparisons":[],"limitation":"small sample"}},
      {"name":"receipt-study","metric":"triage","arms":["current","evidence"],"hypothesis":"receipts improve triage","decision":"pending","unit_kind":"human","drift":false,"claim":"descriptive","cells":[],"cost_usd":0}
    ]}
    """#.utf8)

    func testIndexAndSuiteDocumentsPreserveHonestySignals() {
        let index = ExperimentsDoc.decode(fixture)!
        XCTAssertEqual(index.suites.count, 2)
        let list = String(ExperimentsDoc.indexText(index).characters)
        XCTAssertTrue(list.contains("gate-design"))
        XCTAssertTrue(list.contains("human study"))
        let suite = String(ExperimentsDoc.suiteText(index.suites[0]).characters)
        for expected in ["MEASURED", "Protocol", "Results", "Open Replay", "Compare paired Replays", "small sample"] {
            XCTAssertTrue(suite.contains(expected), "missing \(expected) in \(suite)")
        }
        let pending = String(ExperimentsDoc.suiteText(index.suites[1]).characters)
        XCTAssertTrue(pending.contains("Not run · 0 cells"))
    }

    func testScrolledSurfaceIsOneDocumentAndLoadsOnlyOnOpenOrRefresh() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/ExperimentsView.swift"), encoding: .utf8)
        XCTAssertFalse(source.contains("ForEach("))
        XCTAssertFalse(source.contains("LazyVStack"))
        XCTAssertTrue(source.contains("Text(document)"))
        XCTAssertEqual(source.components(separatedBy: "CommandemExec.capture").count - 1, 1)
    }
}
