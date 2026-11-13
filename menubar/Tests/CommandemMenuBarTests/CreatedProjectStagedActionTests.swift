import Foundation
import XCTest
@testable import CommandemMenuBar

/// Pure reducer/actual Model behavior, private defaults and nil CLI only.
/// Actual post-restore Window delivery is verified by the isolated App role.
@MainActor
final class CreatedProjectStagedActionTests: XCTestCase {
    func testHintSurvivesNormalizationAndPlainInputsRemainNil() throws {
        let hinted = CreatedProjectOpenTarget.successfulCreation(
            directory: "/synthetic/a/../new", name: "New", postOpenHint: .buildTaskStaged)
        let normalized = try CreatedProjectOpenResolver.normalized(hinted).get()
        XCTAssertEqual(normalized.directory, "/synthetic/new")
        XCTAssertEqual(normalized.postOpenHint, .buildTaskStaged)
        XCTAssertNil(CreatedProjectOpenTarget.successfulCreation(directory: "/synthetic/new", name: "New").postOpenHint)
        let plain = try XCTUnwrap(CreatedProjectRegistrationReceipt.target(from:
            #"{"project":{"name":"New","working_dir":"/synthetic/new"},"postOpenHint":"buildTaskStaged"}"#))
        XCTAssertNil(plain.postOpenHint, "CLI receipt payloads cannot grant app completion metadata")
        XCTAssertEqual(CreatedProjectOpenResolver.normalized(.init(directory: "relative", displayName: "Bad",
            postOpenHint: .buildTaskStaged)), .failure(.invalidDirectory))
    }

    func testOnlyMatchingConsumedRequestPublishesStagedAction() throws {
        let (model, close) = try isolatedModel()
        defer { model.cancelCreatedProjectOpen(); close() }
        let actual = try project("New", "/synthetic/new")
        model.projects = [actual]
        model.requestCreatedProjectOpen(hintedTarget(), refresh: false)
        let request = try XCTUnwrap(model.createdProjectOpenRequest)
        XCTAssertNil(model.flashAction)
        let delivery = try XCTUnwrap(model.consumeCreatedProjectOpen())
        XCTAssertNil(model.flashAction, "consumption alone has not restored Window panes")
        let toastBefore = model.toast
        model.showCreatedProjectOpenCompletion(.init(requestID: UUID(), project: actual), request: request)
        XCTAssertEqual(model.toast, toastBefore)
        model.showCreatedProjectOpenCompletion(.init(requestID: request.id,
            project: try project("New", "/synthetic/other")), request: request)
        XCTAssertEqual(model.toast, toastBefore)
        XCTAssertNil(model.flashAction)
        model.showCreatedProjectOpenCompletion(delivery, request: request)
        XCTAssertEqual(model.toast, "Build task staged. Review it in Command Center.")
        XCTAssertEqual(model.flashAction?.title, "Open Command Center")
        XCTAssertNil(model.pendingWindowCommand, "presentation never starts or approves work")
    }

    func testTimeoutRetryRetainsHintAndWaitsForMatchingDelivery() throws {
        let (model, close) = try isolatedModel()
        defer { model.cancelCreatedProjectOpen(); close() }
        model.requestCreatedProjectOpen(hintedTarget(), refresh: false)
        let first = try XCTUnwrap(model.createdProjectOpenRequest)
        model.expireCreatedProjectOpen(id: first.id, now: first.deadline)
        XCTAssertNil(model.consumeCreatedProjectOpen())
        XCTAssertEqual(model.flashAction?.title, "Open")
        let recoveryID = try XCTUnwrap(model.flashAction?.id)
        model.projects = [try project("New", "/synthetic/new")]
        XCTAssertNil(model.createdProjectOpenReady, "late arrival does not deliver the expired request")
        model.performFlashAction(id: recoveryID)
        let retried = try XCTUnwrap(model.createdProjectOpenRequest)
        XCTAssertNotEqual(retried.id, first.id)
        XCTAssertEqual(retried.target.postOpenHint, .buildTaskStaged)
        XCTAssertNil(model.flashAction)
        let delivery = try XCTUnwrap(model.consumeCreatedProjectOpen())
        model.showCreatedProjectOpenCompletion(delivery, request: first)
        XCTAssertNil(model.flashAction, "old UUID cannot publish the new delivery")
        model.showCreatedProjectOpenCompletion(delivery, request: retried)
        XCTAssertEqual(model.flashAction?.title, "Open Command Center")
        XCTAssertNil(model.commandemPath, "retry cannot spawn a real CLI in this fixture")
    }

    func testCancelledAndSupersededRequestsCannotLeakStagedHint() throws {
        let (model, close) = try isolatedModel()
        defer { model.cancelCreatedProjectOpen(); close() }
        model.requestCreatedProjectOpen(hintedTarget(), refresh: false)
        model.navigate(to: "Elsewhere")
        model.projects = [try project("New", "/synthetic/new")]
        XCTAssertNil(model.consumeCreatedProjectOpen())
        XCTAssertNil(model.flashAction)
        model.requestCreatedProjectOpen(hintedTarget(), refresh: false)
        let old = try XCTUnwrap(model.createdProjectOpenRequest)
        model.projects = [try project("Other", "/synthetic/other")]
        model.requestCreatedProjectOpen(.init(directory: "/synthetic/other", expectedName: "Other", displayName: "Other"), refresh: false)
        let current = try XCTUnwrap(model.createdProjectOpenRequest)
        let delivery = try XCTUnwrap(model.consumeCreatedProjectOpen())
        model.showCreatedProjectOpenCompletion(delivery, request: old)
        XCTAssertNil(model.flashAction)
        model.showCreatedProjectOpenCompletion(delivery, request: current)
        XCTAssertEqual(model.toast, "Opened Other (just created or registered)")
        XCTAssertNil(model.flashAction)
    }

    func testNilHintKeepsGenericOpenedAndDoesNotRoute() throws {
        let (model, close) = try isolatedModel()
        defer { model.cancelCreatedProjectOpen(); close() }
        model.projects = [try project("Plain", "/synthetic/plain")]
        model.requestCreatedProjectOpen(.init(directory: "/synthetic/plain", expectedName: "Plain", displayName: "Plain"), refresh: false)
        let request = try XCTUnwrap(model.createdProjectOpenRequest)
        let delivery = try XCTUnwrap(model.consumeCreatedProjectOpen())
        model.showCreatedProjectOpenCompletion(delivery, request: request)
        XCTAssertEqual(model.toast, "Opened Plain (just created or registered)")
        XCTAssertNil(model.flashAction)
        XCTAssertNil(model.pendingWindowCommand)
        XCTAssertNil(model.consumeCreatedProjectOpen(), "Window consumes the delivery once")
    }

    func testCommandCenterCallbackIsOneShotAndStaleIDsAreInert() throws {
        let (model, close) = try isolatedModel()
        defer { model.cancelCreatedProjectOpen(); close() }
        model.projects = [try project("New", "/synthetic/new")]
        model.requestCreatedProjectOpen(hintedTarget(), refresh: false)
        let request = try XCTUnwrap(model.createdProjectOpenRequest)
        let delivery = try XCTUnwrap(model.consumeCreatedProjectOpen())
        model.showCreatedProjectOpenCompletion(delivery, request: request)
        let actionID = try XCTUnwrap(model.flashAction?.id)
        model.performFlashAction(id: UUID())
        XCTAssertEqual(model.flashAction?.id, actionID)
        XCTAssertNil(model.pendingWindowCommand)
        model.performFlashAction(id: actionID)
        XCTAssertNil(model.flashAction)
        XCTAssertNil(model.toast)
        XCTAssertEqual(model.pendingWindowCommand, "missionControl")
        model.pendingWindowCommand = nil // Existing Window consumed the command.
        model.performFlashAction(id: actionID)
        XCTAssertNil(model.pendingWindowCommand)
        XCTAssertNil(model.commandemPath)
    }

    private func hintedTarget() -> CreatedProjectOpenTarget {
        .init(directory: "/synthetic/new", expectedName: "New", displayName: "New", postOpenHint: .buildTaskStaged)
    }
    private func isolatedModel() throws -> (CommandemModel, () -> Void) {
        let suite = "created-project-staged-unit-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.removePersistentDomain(forName: suite)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in XCTFail("INVALID_OWNER_MIRROR") })
        XCTAssertNil(model.commandemPath)
        return (model, { defaults.removePersistentDomain(forName: suite) })
    }
    private func project(_ name: String, _ directory: String) throws -> CommandemProject {
        let data = try JSONSerialization.data(withJSONObject: ["name": name, "working_dir": directory])
        return try JSONDecoder().decode(CommandemProject.self, from: data)
    }
}
