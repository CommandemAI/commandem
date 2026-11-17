import XCTest
@testable import CommandemMenuBar

@MainActor
final class StreamSnapshotFreshnessTests: XCTestCase {
    private func fixture() -> (CommandemModel, CommandemStream) {
        let suite = "audit-freshness-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        return (model, CommandemStream(model: model, diagnosticsSink: { _ in }))
    }

    func testCachedSourceTimeAndFreshRecovery() throws {
        let (model, stream) = fixture()
        model.streamConnected = true
        model.lastError = "source unavailable"
        let cached = Data(#"{"event":"snapshot","projects":[],"stale":true,"as_of":"2026-01-02T03:04:05.123456789Z"}"#.utf8)
        stream.handle(line: cached)
        XCTAssertTrue(model.lastError?.contains("cached") == true)
        let expected = Date(timeIntervalSince1970: 1767323045.123456789)
        XCTAssertEqual(try XCTUnwrap(model.lastUpdated).timeIntervalSince1970, expected.timeIntervalSince1970, accuracy: 0.001)
        let stamp = model.lastUpdated
        stream.handle(line: cached)
        XCTAssertEqual(model.lastUpdated, stamp, "identical cached keepalive must not churn")
        stream.handle(line: Data(#"{"event":"snapshot","projects":[]}"#.utf8))
        XCTAssertNil(model.lastError, "fresh recovery must clear the cached warning")
        XCTAssertGreaterThan(try XCTUnwrap(model.lastUpdated), expected)
        let freshStamp = model.lastUpdated
        stream.handle(line: Data(#"{"event":"snapshot","projects":[]}"#.utf8))
        XCTAssertEqual(model.lastUpdated, freshStamp, "fresh keepalive must not churn")
    }

    func testUnknownCacheTimeNeverClaimsCurrent() {
        for metadata in [#""stale":true"#, #""stale":true,"as_of":"invalid""#, #""stale":"unknown""#] {
            let (model, stream) = fixture()
            model.lastUpdated = Date()
            stream.handle(line: Data("{\"event\":\"snapshot\",\"projects\":[],\(metadata)}".utf8))
            XCTAssertNotNil(model.lastError, "unknown freshness must be disclosed: \(metadata)")
            XCTAssertNil(model.lastUpdated, "unknown source time must not look current: \(metadata)")
        }
    }

    func testChangedCachedTimestampIsNotLostOnIdenticalProjects() throws {
        let (model, stream) = fixture()
        for day in [2, 3] {
            stream.handle(line: Data("{\"event\":\"snapshot\",\"projects\":[],\"stale\":true,\"as_of\":\"2026-01-0\(day)T03:04:05Z\"}".utf8))
            let expected = Date(timeIntervalSince1970: 1767323045 + Double(day - 2) * 86400)
            XCTAssertEqual(model.lastUpdated, expected)
        }
    }
}
