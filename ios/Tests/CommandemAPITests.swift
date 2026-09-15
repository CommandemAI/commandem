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

// Holds a streaming response open until URLSession cancels it. This proves the
// AsyncThrowingStream's termination reaches the underlying HTTP task instead
// of abandoning a live agent request on the Mac.
final class BlockingStreamURLProtocol: URLProtocol {
    nonisolated(unsafe) static var started: XCTestExpectation?
    nonisolated(unsafe) static var stopped: XCTestExpectation?

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let response = HTTPURLResponse(
            url: request.url!, statusCode: 200, httpVersion: "HTTP/1.1",
            headerFields: ["Content-Type": "application/x-ndjson"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(#"{"event":"delta","text":"partial"}\n"#.utf8))
        Self.started?.fulfill()
        // Deliberately no finish: cancellation must call stopLoading().
    }

    override func stopLoading() { Self.stopped?.fulfill() }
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
        api.configured = true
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

    func testApprovalsDecodeRedactedInbox() async throws {
        StubURLProtocol.reset(body: #"{"approvals":[{"id":"approval-1","project":"commandem","tool":"Bash","preview":"go test ./...","pattern":"go test","kind":"ask","created_at":"2026-09-14T12:34:56Z"}],"count":1}"#)
        let api = freshAPI()
        let approvals = try await api.approvals()
        XCTAssertEqual(approvals.count, 1)
        XCTAssertEqual(approvals[0].id, "approval-1")
        XCTAssertEqual(approvals[0].project, "commandem")
        XCTAssertEqual(approvals[0].tool, "Bash")
        XCTAssertEqual(StubURLProtocol.captured[0].request.url?.path, "/api/approvals")
        XCTAssertEqual(StubURLProtocol.captured[0].request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testApprovalDecisionCarriesAuthenticatedDurationScope() async throws {
        let api = freshAPI()
        try await api.approvalDecision(id: "approval-1", decision: "allow", scope: "project")
        XCTAssertEqual(StubURLProtocol.captured.count, 1)
        let captured = StubURLProtocol.captured[0]
        XCTAssertEqual(captured.request.url?.path, "/api/approvals/decision")
        XCTAssertEqual(captured.request.httpMethod, "POST")
        XCTAssertEqual(captured.request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
        let body = try JSONSerialization.jsonObject(with: captured.body) as! [String: String]
        XCTAssertEqual(body, ["id": "approval-1", "decision": "allow", "scope": "project"])
    }

    func testChatDecisionCarriesPatternOnlyForRememberedAllow() async throws {
        let api = freshAPI()
        try await api.chatDecision(key: "turn", confirmID: "confirm", decision: "allow",
                                   scope: "global", pattern: "go test")
        let body = try JSONSerialization.jsonObject(with: StubURLProtocol.captured[0].body) as! [String: String]
        XCTAssertEqual(body, ["key": "turn", "confirm_id": "confirm", "decision": "allow",
                              "scope": "global", "pattern": "go test"])
    }

    func testRunDiffUsesEncodedAuthenticatedQuery() async throws {
        StubURLProtocol.reset(body: #"{"project":"command em","branch":"agent/review one","stat":"1 file changed","diff":"+safe","truncated":false}"#)
        let api = freshAPI()
        let result = try await api.runDiff(project: "command em", branch: "agent/review one")
        XCTAssertEqual(result.diff, "+safe")
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/run/diff")
        let items = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)?.queryItems
        XCTAssertEqual(items?.first(where: { $0.name == "project" })?.value, "command em")
        XCTAssertEqual(items?.first(where: { $0.name == "branch" })?.value, "agent/review one")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testProjectDetailUsesEncodedAuthenticatedQueryAndDecodesChecks() async throws {
        StubURLProtocol.reset(body: #"{"name":"command em","working_dir":"/tmp/project","bucket":"attention","summary":"checks need review","suggest":"run tests","git_branch":"main","git_dirty":true,"git_ahead":2,"git_behind":1,"checks":[{"name":"unit tests","ok":false}]}"#)
        let api = freshAPI()
        let detail = try await api.project(name: "command em")
        XCTAssertEqual(detail.name, "command em")
        XCTAssertEqual(detail.checks, [ProjectCheck(name: "unit tests", ok: false)])
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/project")
        let items = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)?.queryItems
        XCTAssertEqual(items?.first(where: { $0.name == "name" })?.value, "command em")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testRoadmapDecodesRollupAndCards() async throws {
        StubURLProtocol.reset(body: #"{"projects":[{"project":"commandem","now":"Mobile hardening","phases_done":3,"phases_total":5}],"active":1,"phases_done":3,"phases_total":5,"cards":[{"project":"commandem","working_dir":"/tmp/project","index":434,"title":"Mobile hardening","status":"now","tasks_done":3,"tasks_total":5,"last_comment":"shipped one rung"}]}"#)
        let api = freshAPI()
        let roadmap = try await api.roadmap()
        XCTAssertEqual(roadmap.active, 1)
        XCTAssertEqual(roadmap.projects[0].now, "Mobile hardening")
        XCTAssertEqual(roadmap.cards[0].index, 434)
        XCTAssertEqual(roadmap.cards[0].lastComment, "shipped one rung")
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/roadmap")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testThemesUseAuthenticatedReadOnlyCatalogAndRefreshCache() async throws {
        StubURLProtocol.reset(body: """
        {"active":"paper","themes":[{"id":"paper","name":"Paper","appearance":"light",
        "background":"#f7f5ef","foreground":"#272822","accent":"#356ae6",
        "status":{"good":"#137333","warn":"#7a5d00","bad":"#b3261e","info":"#00796b"},
        "surfaces":{"base":"#f7f5ef","surface":"#eae8e2","elevated":"#deddd8","sidebar":"#efede7","inset":"#e8e7e1"},
        "source":"commandem:builtin"}]}
        """)
        let api = freshAPI()
        await api.refreshThemes()
        XCTAssertEqual(api.themeCatalog.active, "paper")
        XCTAssertEqual(api.themeCatalog.themes.first?.name, "Paper")
        XCTAssertEqual(api.mobileTheme(selection: MobileThemeSelection.followMac)?.id, "paper")
        XCTAssertNil(api.themeLoadError)
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/themes")
        XCTAssertEqual(request.httpMethod, "GET")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testStaleApprovalDecisionSurfacesServerExplanation() async {
        StubURLProtocol.reset(status: 404, body: #"{"error":"approval already answered or expired"}"#)
        let api = freshAPI()
        do {
            try await api.approvalDecision(id: "stale", decision: "deny")
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual(error.localizedDescription, "approval already answered or expired")
        }
    }

    // Demo mode must serve fixtures with ZERO network: the stub records every
    // request URLSession.shared would send, so "no captures" is proof.
    func testDemoModeNeverTouchesTheNetwork() async throws {
        let api = freshAPI()
        api.enterDemo()
        _ = try await api.status()
        _ = try await api.queue()
        _ = try await api.runDiff(project: "commandem", branch: "demo")
        _ = try await api.project(name: "commandem")
        _ = try await api.roadmap()
        _ = try await api.themes()
        try await api.dispatch(action: "kill", flags: ["all": "true"])
        let plan = try await api.conductPlan(goal: "g")
        try await api.conductExecute(goal: "g", assigns: plan)
        let approvals = try await api.approvals()
        try await api.approvalDecision(id: "demo-approval", decision: "allow")
        try await api.chatDecision(key: "demo-key", confirmID: "demo-confirm", decision: "allow")
        XCTAssertFalse(plan.isEmpty)
        XCTAssertFalse(approvals.isEmpty)
        XCTAssertTrue(StubURLProtocol.captured.isEmpty,
                      "demo mode sent \(StubURLProtocol.captured.count) network request(s)")
        api.signOut()
        XCTAssertFalse(api.demo, "sign-out exits demo")
    }

    func testCancellingChatStreamCancelsHTTPRequest() async throws {
        let started = expectation(description: "stream request started")
        let stopped = expectation(description: "stream request cancelled")
        BlockingStreamURLProtocol.started = started
        BlockingStreamURLProtocol.stopped = stopped
        defer {
            BlockingStreamURLProtocol.started = nil
            BlockingStreamURLProtocol.stopped = nil
        }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [BlockingStreamURLProtocol.self]
        let session = URLSession(configuration: config)
        defer { session.invalidateAndCancel() }

        let api = freshAPI()
        let stream = api.chatStream(
            project: "commandem", resume: "", message: "hello",
            idempotencyKey: "cancel-test", session: session)
        let consumer = Task {
            for try await _ in stream {}
        }
        await fulfillment(of: [started], timeout: 2)
        consumer.cancel()
        await fulfillment(of: [stopped], timeout: 2)
    }
}
