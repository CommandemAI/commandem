import XCTest
@testable import Commandem

/// Recovery coverage (task t-4b87e364, Mission m-10ee9e67): a paired restart or
/// reconnect after a 503 or a dropped connection, and a denied (403) mutation.
/// Each has a planted-bad control proving the check can go red: a read helper
/// that swallows a failure, and a mutation helper that reports success on a 403.
@MainActor
final class RecoveryCoverageTests: XCTestCase {
    private let token = "test-token-test-token-test-token-xx"
    private let statusJSON = #"{"attention":[],"active":[],"idle":[],"ts":"2026-12-03T00:00:00Z","refresh_ms":3000}"#

    override func setUp() {
        super.setUp()
        URLProtocol.registerClass(StubURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [StubURLProtocol.self])
        StubURLProtocol.reset()
    }

    override func tearDown() {
        URLProtocol.unregisterClass(StubURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [])
        super.tearDown()
    }

    private func api() -> CommandemAPI {
        CommandemAPI(baseURL: "https://stub.test:7375", token: token, demo: false)
    }

    // MARK: restart and reconnect

    /// The outcome of one read, as the screens see it.
    private enum ReadOutcome: Equatable { case data, failed(String) }

    private func read(_ call: () async throws -> StatusResponse) async -> ReadOutcome {
        do { _ = try await call(); return .data } catch { return .failed(String(describing: error)) }
    }

    /// A planted-bad read: swallows every failure and pretends there is data.
    private func swallowingRead(_ call: () async throws -> StatusResponse) async -> ReadOutcome {
        _ = try? await call()
        return .data
    }

    /// Drives ok, 503, dropped connection, restart. Returns the failures if the
    /// reader ever reports data when the server was down (a silent drop).
    private func restartScenario(using reader: (() async throws -> StatusResponse) async -> ReadOutcome) async -> [String] {
        var problems: [String] = []
        let client = api()

        StubURLProtocol.reset(status: 200, body: statusJSON)
        if await reader({ try await client.status() }) != .data { problems.append("first read failed") }

        StubURLProtocol.reset(status: 503, body: #"{"error":"starting"}"#)
        if case .failed = await reader({ try await client.status() }) {} else { problems.append("a 503 was reported as data") }

        StubURLProtocol.reset()
        StubURLProtocol.failure = URLError(.networkConnectionLost)
        if case .failed = await reader({ try await client.status() }) {} else { problems.append("a dropped connection was reported as data") }

        StubURLProtocol.reset(status: 200, body: statusJSON)
        if await reader({ try await client.status() }) != .data { problems.append("the restart did not recover") }
        return problems
    }

    func testRestartAfter503AndADroppedConnectionRecoversWithTheSameToken() async {
        let problems = await restartScenario(using: read)
        XCTAssertEqual(problems, [])
        // Every attempt, before and after the restart, carried the one paired token:
        // no re-pair, and a 503 or a drop never signed the device out.
        let auths = StubURLProtocol.captured.compactMap { $0.request.value(forHTTPHeaderField: "Authorization") }
        XCTAssertFalse(auths.isEmpty)
        XCTAssertTrue(auths.allSatisfy { $0 == "Bearer \(token)" })
    }

    func testA503IsAServerStatusNotASignOut() async {
        StubURLProtocol.reset(status: 503, body: "{}")
        do { _ = try await api().status(); XCTFail("a 503 must throw") }
        catch let error as APIError {
            guard case .status(503) = error else { return XCTFail("want status 503, got \(error)") }
        } catch { XCTFail("unexpected \(error)") }
    }

    /// Planted-bad control: a reader that swallows failures is caught by the scenario.
    func testControlASwallowingReaderFailsTheRestartScenario() async {
        let problems = await restartScenario(using: swallowingRead)
        XCTAssertTrue(problems.contains("a 503 was reported as data"))
        XCTAssertTrue(problems.contains("a dropped connection was reported as data"))
    }

    // MARK: denied mutation

    /// True only when the mutation threw: a 403 must never return normally.
    private func wasDenied(_ call: () async throws -> Void) async -> Bool {
        do { try await call(); return false } catch { return true }
    }

    func testA403OnEveryMutationIsAnErrorNeverASuccess() async {
        let client = api()
        StubURLProtocol.reset(status: 403, body: #"{"error":"this paired device is read-only"}"#)
        let dispatchDenied = await wasDenied { try await client.dispatch(action: "ack", project: "aurora") }
        XCTAssertTrue(dispatchDenied, "dispatch must throw on a 403")
        let decisionDenied = await wasDenied { _ = try await client.approvalDecision(id: "a1", decision: "allow") }
        XCTAssertTrue(decisionDenied, "an approval decision must throw on a 403")
        let executeDenied = await wasDenied {
            try await client.conductExecute(goal: "g", assigns: [ConductAssign(project: "p", task: "t")])
        }
        XCTAssertTrue(executeDenied, "a conductor execute must throw on a 403")
    }

    func testA403ReadsAsAConfigStateNotASignOut() async {
        StubURLProtocol.reset(status: 403, body: "{}")
        do { try await api().dispatch(action: "ack", project: "aurora"); XCTFail("must throw") }
        catch let error as APIError {
            if case .status(401) = error { XCTFail("a 403 must not read as an invalid token") }
            XCTAssertTrue((error.errorDescription ?? "").contains("--allow-dispatch"), "plain words that name the fix")
        } catch { XCTFail("unexpected \(error)") }
    }

    func testAfterA403TheDeviceStillReadsWithTheSameToken() async throws {
        let client = api()
        StubURLProtocol.reset(status: 403, body: "{}")
        _ = await wasDenied { try await client.dispatch(action: "ack", project: "aurora") }
        StubURLProtocol.reset(status: 200, body: statusJSON)
        _ = try await client.status()
        XCTAssertEqual(StubURLProtocol.captured.last?.request.value(forHTTPHeaderField: "Authorization"), "Bearer \(token)")
    }

    /// Planted-bad control: a mutation that returns normally (a false success) is not "denied".
    func testControlAFalseSuccessIsNotCountedAsDenied() async {
        let denied = await wasDenied { /* swallows the 403 and returns */ }
        XCTAssertFalse(denied)
    }
}
