import XCTest
@testable import Commandem

// Owner steps on the phone (Mission m-2504fcf6): GET /api/steps decoded from a
// payload built out of contract/schema/owner_steps.v1.json, and the answer and
// done writes. An answer names an option by index plus the server's hash, never
// by text. A 409 means the options changed; a 403 carries the server's own words.
@MainActor
final class MobileOwnerStepsTests: XCTestCase {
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
        CommandemAPI(baseURL: "https://stub.test:7375", token: "test-token-test-token-test-token-xx", demo: false)
    }

    private static func schema() throws -> [String: Any] {
        let url = IOSSourceTree.root.deletingLastPathComponent().appendingPathComponent("contract/schema/owner_steps.v1.json")
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    private static func sample(_ node: [String: Any], path: String) -> Any {
        let types = (node["type"] as? [String]) ?? [node["type"] as? String ?? "object"]
        if types.contains("array"), let items = node["items"] as? [String: Any] { return [sample(items, path: path + "[]")] }
        if types.contains("object"), let props = node["properties"] as? [String: [String: Any]] {
            return Dictionary(uniqueKeysWithValues: props.map { ($0.key, sample($0.value, path: path + "." + $0.key)) })
        }
        if types.contains("boolean") { return true }
        if types.contains("integer") { return 7 }
        return path
    }

    func testSchemaFilledPayloadDecodesEveryField() throws {
        let payload = try XCTUnwrap(Self.sample(try Self.schema(), path: "$") as? [String: Any])
        let r = try JSONDecoder().decode(OwnerStepsResponse.self, from: JSONSerialization.data(withJSONObject: payload))
        XCTAssertEqual(r.count, 7)
        XCTAssertEqual(r.awaiting, 7)
        XCTAssertEqual(r.nextId, "$.next_id")
        let s = try XCTUnwrap(r.steps.first)
        XCTAssertEqual(s.id, "$.steps[].id")
        XCTAssertEqual(s.project, "$.steps[].project")
        XCTAssertEqual(s.missionTitle, "$.steps[].mission_title")
        XCTAssertEqual(s.title, "$.steps[].title")
        XCTAssertEqual(s.note, "$.steps[].note")
        XCTAssertEqual(s.options, ["$.steps[].options[]"])
        XCTAssertEqual(s.optionsHash, "$.steps[].options_hash")
        XCTAssertEqual(s.kind, "$.steps[].kind")
        XCTAssertEqual(s.status, "$.steps[].status")
        XCTAssertEqual(s.age, "$.steps[].age")
        XCTAssertEqual(s.askedBy, "$.steps[].asked_by")
        XCTAssertEqual(s.answeredAt, "$.steps[].answered_at")
    }

    func testMissingOptionalFieldsAndNullOptionsDecode() throws {
        let json = #"{"count":1,"awaiting":1,"steps":[{"id":"s1","project":"P","task_id":"t","mission_id":"m","title":"T","options":null,"options_hash":"h","kind":"task","status":"pending"}]}"#
        let r = try JSONDecoder().decode(OwnerStepsResponse.self, from: Data(json.utf8))
        XCTAssertNil(r.nextId)
        XCTAssertEqual(r.steps[0].options, [])
        XCTAssertNil(r.steps[0].note)
    }

    private func step() -> OwnerStep {
        OwnerStep(id: "s1", project: "P", title: "T", note: "n", options: ["A", "B"], optionsHash: "hash-1",
                  kind: "decision", status: "asked")
    }

    func testAnswerSendsIndexAndHashNeverText() async throws {
        StubURLProtocol.reset(body: #"{"ok":true,"id":"s1","recorded":true,"relay":"staged"}"#)
        let r = try await api().answerOwnerStep(step(), optionIndex: 2)
        XCTAssertTrue(r.recorded)
        XCTAssertEqual(r.relay, "staged")
        let c = try XCTUnwrap(StubURLProtocol.captured.last)
        XCTAssertEqual(c.request.url?.path, "/api/steps/answer")
        XCTAssertEqual(c.request.httpMethod, "POST")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: c.body) as? [String: Any])
        XCTAssertEqual(Set(body.keys), ["id", "option_index", "options_hash"])
        XCTAssertEqual(body["option_index"] as? Int, 2)
        XCTAssertEqual(body["options_hash"] as? String, "hash-1")
    }

    func testConflictIsOptionsChangedWithServerMessage() async {
        StubURLProtocol.reset(status: 409, body: #"{"ok":false,"error":"the options changed; reload the step and choose again"}"#)
        do { _ = try await api().answerOwnerStep(step(), optionIndex: 1); XCTFail("409 must throw") }
        catch OwnerStepError.optionsChanged(let message) {
            XCTAssertEqual(message, "the options changed; reload the step and choose again")
        } catch { XCTFail("wrong error \(error)") }
    }

    func testDispatchRefusalShowsServerMessage() async {
        let words = "answering owner steps is disabled; start `commandem web` with --allow-dispatch to enable it"
        StubURLProtocol.reset(status: 403, body: #"{"ok":false,"error":"\#(words)"}"#)
        do { _ = try await api().answerOwnerStep(step(), optionIndex: 1); XCTFail("403 must throw") }
        catch OwnerStepError.refused(let message) { XCTAssertEqual(message, words) }
        catch { XCTFail("wrong error \(error)") }
    }

    func testDonePostsOnlyTheId() async throws {
        StubURLProtocol.reset(body: #"{"ok":true,"id":"s2","closed":true}"#)
        let r = try await api().markOwnerStepDone(id: "s2")
        XCTAssertTrue(r.closed)
        let c = try XCTUnwrap(StubURLProtocol.captured.last)
        XCTAssertEqual(c.request.url?.path, "/api/steps/done")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: c.body) as? [String: Any])
        XCTAssertEqual(body as? [String: String], ["id": "s2"])
    }

    func testReadsStepsFromTheStepsPath() async throws {
        StubURLProtocol.reset(body: #"{"count":0,"awaiting":0,"steps":[]}"#)
        let r = try await api().ownerSteps()
        XCTAssertEqual(r.steps.count, 0)
        XCTAssertEqual(StubURLProtocol.captured.last?.request.url?.path, "/api/steps")
    }

    // MARK: the model

    @MainActor
    private final class FakeService: MobileOwnerStepsServing {
        var response = OwnerStepsResponse(steps: [])
        var listError: Error?
        var answerError: Error?
        var answers: [(String, Int)] = []
        var dones: [String] = []
        func ownerSteps() async throws -> OwnerStepsResponse {
            if let listError { throw listError }
            return response
        }
        func answerOwnerStep(_ step: OwnerStep, optionIndex: Int) async throws -> OwnerStepActionResult {
            answers.append((step.id, optionIndex))
            if let answerError { throw answerError }
            return OwnerStepActionResult(id: step.id, recorded: true)
        }
        func markOwnerStepDone(id: String) async throws -> OwnerStepActionResult {
            dones.append(id)
            return OwnerStepActionResult(id: id, closed: true)
        }
    }

    func testModelAnswerMarksAnsweredAndCountsPending() async {
        let svc = FakeService()
        let task = OwnerStep(id: "t1", project: "P", title: "Sign in", kind: "task", status: "pending")
        svc.response = OwnerStepsResponse(steps: [step(), task])
        let model = MobileOwnerStepsModel()
        await model.refresh(svc)
        XCTAssertEqual(model.pendingCount, 2)
        await model.answer(step(), optionIndex: 2, service: svc)
        XCTAssertEqual(svc.answers.count, 1)
        XCTAssertEqual(svc.answers[0].1, 2)
        XCTAssertEqual(model.answered["s1"], "Answered: B")
        XCTAssertEqual(model.pendingCount, 1)
        await model.done(task, service: svc)
        XCTAssertEqual(svc.dones, ["t1"])
        XCTAssertEqual(model.pendingCount, 0)
    }

    func testModelConflictReloadsTheStepAndSaysSo() async {
        let svc = FakeService()
        svc.answerError = OwnerStepError.optionsChanged("the options changed; reload the step and choose again")
        let model = MobileOwnerStepsModel()
        svc.response = OwnerStepsResponse(steps: [step()])
        await model.refresh(svc)
        let fresh = OwnerStep(id: "s1", project: "P", title: "T", options: ["A", "C"], optionsHash: "hash-2",
                              kind: "decision", status: "asked")
        svc.response = OwnerStepsResponse(steps: [fresh])
        await model.answer(step(), optionIndex: 1, service: svc)
        XCTAssertNil(model.answered["s1"], "a 409 never counts as answered")
        XCTAssertEqual(model.notices["s1"], "the options changed; reload the step and choose again")
        XCTAssertEqual(model.steps.first?.optionsHash, "hash-2", "the step reloaded with the new options")
    }

    func testModelDispatchRefusalShowsServerMessageAndKeepsStepOpen() async {
        let svc = FakeService()
        svc.answerError = OwnerStepError.refused("answering owner steps is disabled")
        let model = MobileOwnerStepsModel()
        svc.response = OwnerStepsResponse(steps: [step()])
        await model.refresh(svc)
        await model.answer(step(), optionIndex: 1, service: svc)
        XCTAssertEqual(model.notices["s1"], "answering owner steps is disabled")
        XCTAssertEqual(model.pendingCount, 1)
    }

    func testModelFailedReadKeepsPreviousStepsAndNamesTheError() async {
        let svc = FakeService()
        let model = MobileOwnerStepsModel()
        svc.response = OwnerStepsResponse(steps: [step()])
        await model.refresh(svc)
        svc.listError = APIError.status(500)
        await model.refresh(svc)
        XCTAssertEqual(model.steps.count, 1)
        XCTAssertNotNil(model.loadError)
    }

    func testAnsweredStepsDropOutOnTheNextRead() async {
        let svc = FakeService()
        let model = MobileOwnerStepsModel()
        svc.response = OwnerStepsResponse(steps: [step()])
        await model.refresh(svc)
        await model.answer(step(), optionIndex: 1, service: svc)
        svc.response = OwnerStepsResponse(steps: [])
        await model.refresh(svc)
        XCTAssertTrue(model.steps.isEmpty)
        XCTAssertTrue(model.answered.isEmpty)
    }

    func testNeedsYouBadgeAddsPendingSteps() {
        XCTAssertEqual(MobileRootTab.needsYouBadge(reviews: 2, steps: 3), 5)
        XCTAssertEqual(MobileRootTab.needsYouBadge(reviews: 0, steps: 0), 0)
    }

    // MARK: answered on the Mac, kind-driven action

    /// The server keeps a step open after the owner answered it elsewhere
    /// (internal/admiral/steps.go: status "answered", answered_at set).
    private func answeredOnMac() -> OwnerStep {
        let json = #"{"id":"s9","project":"P","task_id":"t","mission_id":"m","title":"T","note":"n","options":["A","B"],"options_hash":"h","kind":"decision","status":"answered","answered_at":"2026-12-10T10:00:00Z"}"#
        return try! JSONDecoder().decode(OwnerStep.self, from: Data(json.utf8))
    }

    func testStepAnsweredOnTheMacIsAnsweredAndOffersNoChips() {
        let s = answeredOnMac()
        XCTAssertTrue(s.isAnswered)
        XCTAssertEqual(s.action, .none)
        let byTimestampOnly = OwnerStep(id: "x", project: "P", title: "T", options: ["A"], optionsHash: "h",
                                        kind: "decision", status: "asked", answeredAt: "2026-12-10T10:00:00Z")
        XCTAssertTrue(byTimestampOnly.isAnswered)
        XCTAssertFalse(step().isAnswered)
    }

    func testPendingCountSkipsStepsAnsweredOnTheMac() async {
        let svc = FakeService()
        svc.response = OwnerStepsResponse(steps: [step(), answeredOnMac()])
        let model = MobileOwnerStepsModel()
        await model.refresh(svc)
        XCTAssertEqual(model.steps.count, 2)
        XCTAssertEqual(model.pendingCount, 1)
    }

    func testActionFollowsKindNotTheOptionList() {
        XCTAssertEqual(step().action, .options)
        let malformed = OwnerStep(id: "m", project: "P", title: "T", options: [], optionsHash: "h",
                                  kind: "decision", status: "pending")
        XCTAssertEqual(malformed.action, .unreadableOptions, "a decision with no readable options never gets Mark done")
        let task = OwnerStep(id: "t", project: "P", title: "T", options: ["stray"], optionsHash: "h",
                             kind: "task", status: "pending")
        XCTAssertEqual(task.action, .done)
    }
}
