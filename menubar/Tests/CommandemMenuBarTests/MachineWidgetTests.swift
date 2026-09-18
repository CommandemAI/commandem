import XCTest
@testable import CommandemMenuBar

final class MachineWidgetTests: XCTestCase {
    func testFixtureProcessCapOwnershipAndCLIStatus() {
        let fixture = HomeFleetFixture().machine
        var pressure = fixture.pressure!
        pressure.top!.append(MachineWidgetProcess(pid: 999, cpu_pct: 1, rss_mb: 1, command: "Excluded", ours: true))
        let doc = MachineWidgetDocument.render(MachineWidgetData(pressure: pressure, clis: fixture.clis))
        let text = String(doc.characters)
        for key in ["0.72", "68%", "comfortable", "swift-frontend", "ours", "codex", "update available", "authentication required"] { XCTAssertTrue(text.contains(key), key) }
        XCTAssertFalse(text.contains("Excluded"))
        XCTAssertTrue(doc.runs.compactMap(\.link).isEmpty)
    }
    func testMissingPressurePreservesCLIAndNullProcessesDecode() throws {
        let data = Data(#"{"pressure":{"load_per_core":2,"mem_used_pct":90,"saturated":true,"top":null}}"#.utf8)
        let pressure = try JSONDecoder().decode(MachinePressureEnvelope.self, from: data).pressure
        XCTAssertTrue(String(MachineWidgetDocument.render(.init(pressure: pressure, clis: nil)).characters).contains("SATURATED"))
        let clis = try JSONDecoder().decode(MachineCLIsEnvelope.self, from: Data(#"{"clis":[{"name":"codex","behind":false,"status":"missing"}]}"#.utf8))
        let text = String(MachineWidgetDocument.render(.init(pressure: nil, clis: clis.clis)).characters)
        XCTAssertTrue(text.contains("pressure unavailable"))
        XCTAssertTrue(text.contains("codex · not installed"))
    }
}
