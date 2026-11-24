import Foundation
import PlanningSyncContract
import XCTest
@testable import Commandem

final class MobilePlanningSyncContractTests: XCTestCase {
    override class func setUp() {
        URLProtocol.registerClass(StubURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [StubURLProtocol.self])
    }

    override class func tearDown() {
        URLProtocol.unregisterClass(StubURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [])
    }

    @MainActor
    func testAPIConsumesAllSevenProviderNeutralSurfaces() async throws {
        StubURLProtocol.reset(body: fixtureJSON)
        let api = CommandemAPI(
            baseURL: "https://example.test",
            token: "test-token-test-token-test-token-xx",
            demo: false)

        let envelope = try await api.planningSync()
        let snapshot = try XCTUnwrap(envelope.planningSync)
        XCTAssertEqual(snapshot.availability.map(\.action), PlanningSyncAction.runtimeCases)
        XCTAssertEqual(snapshot.bindings.count, 1)
        XCTAssertEqual(snapshot.previews.count, 1)
        XCTAssertEqual(snapshot.operations.map(\.action), [.apply, .pull])
        XCTAssertEqual(snapshot.health.count, 1)
        XCTAssertEqual(snapshot.conflicts.count, 1)
        XCTAssertEqual(snapshot.receipts.count, 1)
        XCTAssertEqual(StubURLProtocol.captured.first?.request.url?.path, "/api/planning-sync")
    }

    @MainActor
    func testAPIRejectsFutureSchema() async {
        StubURLProtocol.reset(body: fixtureJSON.replacingOccurrences(
            of: "\"schema_version\":1", with: "\"schema_version\":2", maxReplacements: 1))
        let api = CommandemAPI(
            baseURL: "https://example.test",
            token: "test-token-test-token-test-token-xx",
            demo: false)
        do {
            _ = try await api.planningSync()
            XCTFail("expected unsupported schema")
        } catch let error as PlanningSyncContractError {
            XCTAssertEqual(error, .unsupportedSchema(2))
        } catch {
            XCTFail("unexpected error: \(error)")
        }
    }

    @MainActor
    func testDemoPlanningSyncMakesNoRequest() async throws {
        StubURLProtocol.reset()
        let api = CommandemAPI(baseURL: "", token: "", demo: true)
        let envelope = try await api.planningSync()
        let snapshot = try XCTUnwrap(envelope.planningSync)
        XCTAssertTrue(snapshot.bindings.isEmpty)
        XCTAssertTrue(StubURLProtocol.captured.isEmpty)
    }

    private let fixtureJSON = #"{"schema_version":1,"action":"contract","planning_sync":{"schema_version":1,"capability":"planning_sync","availability":[{"action":"bindings","available":true},{"action":"preview","available":true},{"action":"apply","available":true},{"action":"pull","available":true},{"action":"health","available":true},{"action":"conflicts","available":true},{"action":"receipts","available":true}],"bindings":[{"binding":{"id":"binding-1","connection":{"provider":"fixture","account":"work","profile":"release"},"local_project":"Commandem","remote_container":"workspace/commandem","direction":"bidirectional","authority":"local_primary","mapping":{"version":"map-v1"}},"enabled":true}],"previews":[{"source":{"kind":"mission","id":"m-1","project":"Commandem"},"source_revision":"local-1","operation":"update","remote_kind":"work_item","binding_id":"binding-1","connection":{"provider":"fixture","account":"work","profile":"release"},"remote_container":"workspace/commandem","direction":"push","authority":"local_primary","mapping_version":"map-v1","capability_evidence":"caps-1","writes":[],"relations":[],"coercions":[],"losses":[],"blocked":false,"digest":"digest-1"}],"operations":[{"schema_version":1,"action":"apply","status":"queued","binding_id":"binding-1","connection":{"provider":"fixture","account":"work","profile":"release"},"remote_container":"workspace/commandem","mapping_version":"map-v1"},{"schema_version":1,"action":"pull","status":"succeeded","binding_id":"binding-1","connection":{"provider":"fixture","account":"work","profile":"release"},"remote_container":"workspace/commandem","mapping_version":"map-v1"}],"health":[{"binding_id":"binding-1","state":"attention","detail":"review conflict"}],"conflicts":[{"id":"conflict-1","binding_id":"binding-1","source":{"kind":"mission","id":"m-1","project":"Commandem"},"base_revision":"base","local_revision":"local","remote_revision":"remote","state":"open"}],"receipts":[{"id":"receipt-1","binding_id":"binding-1","action":"apply","status":"succeeded","at":"2026-09-28T00:00:00Z"}]}}"#
}

private extension String {
    func replacingOccurrences(of target: String, with replacement: String,
                              maxReplacements: Int) -> String {
        var value = self
        for _ in 0..<maxReplacements {
            guard let range = value.range(of: target) else { break }
            value.replaceSubrange(range, with: replacement)
        }
        return value
    }
}
