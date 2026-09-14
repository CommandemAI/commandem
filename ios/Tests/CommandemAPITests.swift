import XCTest
@testable import Commandem

// StubURLProtocol intercepts every request URLSession.shared would send
// (registerClass reaches the shared session's default configuration), records
// it, and serves a canned response. NOTE: URLProtocol never sees httpBody --
// the body arrives as httpBodyStream (a classic gotcha), so capture drains
// the stream.
final class StubURLProtocol: URLProtocol {
    struct Captured {
        let request: URLRequest
        let body: Data
    }
    nonisolated(unsafe) static var captured: [Captured] = []
    nonisolated(unsafe) static var responseStatus = 200
    nonisolated(unsafe) static var responseBody = Data(#"{"ok":true}"#.utf8)

    static func reset(status: Int = 200, body: String = #"{"ok":true}"#) {
        captured = []
        responseStatus = status
        responseBody = Data(body.utf8)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        var body = Data()
        if let stream = request.httpBodyStream {
            stream.open()
            defer { stream.close() }
            let bufSize = 4096
            var buf = [UInt8](repeating: 0, count: bufSize)
            while stream.hasBytesAvailable {
                let n = stream.read(&buf, maxLength: bufSize)
                if n <= 0 { break }
                body.append(buf, count: n)
            }
        }
        Self.captured.append(Captured(request: request, body: body))

        let resp = HTTPURLResponse(url: request.url!, statusCode: Self.responseStatus,
                                   httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Self.responseBody)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

@MainActor
final class CommandemAPITests: XCTestCase {

    override func setUp() {
        super.setUp()
        URLProtocol.registerClass(StubURLProtocol.self)
        StubURLProtocol.reset()
    }

    override func tearDown() {
        URLProtocol.unregisterClass(StubURLProtocol.self)
        super.tearDown()
    }

    private func freshAPI() -> CommandemAPI {
        let api = CommandemAPI()
        api.baseURL = "http://stub.test:7375"
        api.token = "test-token-test-token-test-token-xx"
        api.demo = false
        return api
    }

    // The kill carve-out on the wire: no "project" key when project is empty,
    // flags carried verbatim, bearer header set.
    func testDispatchKillBodyOmitsProject() async throws {
        let api = freshAPI()
        try await api.dispatch(action: "kill", flags: ["run": "1751-abc"])
        XCTAssertEqual(StubURLProtocol.captured.count, 1)
        let cap = StubURLProtocol.captured[0]
        XCTAssertEqual(cap.request.url?.path, "/api/dispatch")
        XCTAssertEqual(cap.request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
        let obj = try JSONSerialization.jsonObject(with: cap.body) as! [String: Any]
        XCTAssertEqual(obj["action"] as? String, "kill")
        XCTAssertNil(obj["project"], "empty project must be OMITTED (the kill carve-out)")
        XCTAssertEqual((obj["flags"] as? [String: String])?["run"], "1751-abc")
    }

    func testConductExecuteBodyCarriesAssignsVerbatim() async throws {
        let api = freshAPI()
        try await api.conductExecute(goal: "improve tests", assigns: [
            ConductAssign(project: "commandem", task: "add rules tests"),
            ConductAssign(project: "beacon", task: "fix flaky alert test"),
        ])
        let obj = try JSONSerialization.jsonObject(with: StubURLProtocol.captured[0].body) as! [String: Any]
        XCTAssertEqual(obj["goal"] as? String, "improve tests")
        let assigns = obj["assigns"] as! [[String: String]]
        XCTAssertEqual(assigns.count, 2)
        XCTAssertEqual(assigns[0], ["project": "commandem", "task": "add rules tests"])
    }

    // 403 is a CONFIG state (dispatch disabled), mapped to the friendly line --
    // never a bare status error.
    func testDispatch403MapsToFriendlyMessage() async {
        StubURLProtocol.reset(status: 403, body: #"{"error":"dispatch is disabled"}"#)
        let api = freshAPI()
        do {
            try await api.dispatch(action: "ack", project: "commandem")
            XCTFail("expected an error")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("--allow-dispatch"),
                          "got: \(error.localizedDescription)")
        }
    }

    // Demo mode must serve fixtures with ZERO network: the stub records every
    // request URLSession.shared would send, so "no captures" is proof.
    func testDemoModeNeverTouchesTheNetwork() async throws {
        let api = freshAPI()
        api.enterDemo()
        _ = try await api.status()
        _ = try await api.queue()
        try await api.dispatch(action: "kill", flags: ["all": "true"])
        let plan = try await api.conductPlan(goal: "g")
        try await api.conductExecute(goal: "g", assigns: plan)
        try await api.chatDecision(key: "demo-key", confirmID: "demo-confirm", decision: "allow")
        XCTAssertFalse(plan.isEmpty)
        XCTAssertTrue(StubURLProtocol.captured.isEmpty,
                      "demo mode sent \(StubURLProtocol.captured.count) network request(s)")
        api.signOut()
        XCTAssertFalse(api.demo, "sign-out exits demo")
    }
}
