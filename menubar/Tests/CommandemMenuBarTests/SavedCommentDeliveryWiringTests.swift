import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class SavedCommentDeliveryEntryTests: XCTestCase {
    func testTopLevelCommentOffersSavedReviewAlongsideEditAndDelete() {
        let links = links(in: LocalCommentThreadDocument.render([comment()]))
        XCTAssertTrue(links.contains { $0.host == "local-comment-edit" }, "Healthy existing Edit action")
        XCTAssertTrue(links.contains { $0.host == "local-comment-delete" }, "Healthy existing Delete action")
        XCTAssertTrue(links.contains {
            $0.host == "local-comment-saved-delivery" && $0.lastPathComponent == "comment-top"
        }, "An existing top-level Comment must offer review of its exact saved identity")
    }

    func testReplyKeepsEditAndDeleteWithoutOfferingSavedDelivery() {
        let links = links(in: LocalCommentThreadDocument.render([comment(parentID: "comment-parent")]))
        XCTAssertTrue(links.contains { $0.host == "local-comment-edit" })
        XCTAssertTrue(links.contains { $0.host == "local-comment-delete" })
        XCTAssertFalse(links.contains { $0.host == "local-comment-saved-delivery" })
    }

    func testTombstoneOffersNoEditDeleteOrSavedDelivery() {
        let rendered = LocalCommentThreadDocument.render([comment(tombstone: true)])
        XCTAssertTrue(rendered.string.contains("Deleted comment"))
        XCTAssertTrue(links(in: rendered).isEmpty)
    }

    private func comment(parentID: String? = nil, tombstone: Bool = false) -> LocalCommentEntry {
        LocalCommentEntry(id: "comment-top", threadID: "thread-fixture", parentID: parentID,
            revision: "revision-fixture", body: "Review this stored Comment.",
            author: LocalCommentAuthor(kind: "human", id: "local-owner", displayName: nil),
            createdAt: "2026-10-06T12:00:00Z", editedAt: nil, tombstone: tombstone)
    }

    private func links(in text: NSAttributedString) -> [URL] {
        var links: [URL] = []
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { value, _, _ in
            if let url = value as? URL { links.append(url) }
        }
        return links
    }
}

// Causal test-host correction: calibration 5 measured public accessibilityEnabled
// false/true control absence/presence, a genuine ordinary SwiftUI fixture press,
// its enabled/disabled opposite, and all four actual Content action identities.
// SwiftUI controls are public AX nodes, not guaranteed NSButton subviews or
// formal full-protocol adopters. Only owned host/attached-sheet descendants are
// queried by bounded exact-ID + AXButton lookup; disabled press is a no-op.
// AX labels are asserted as observed metadata, not invented visual titles.
// Callback, delivery, absence and disabled-state assertions remain required.
@MainActor
final class SavedCommentDeliveryContentTests: XCTestCase {
    func testHostedReviewAndExplicitSendInvokeDifferentNativeCallbacks() async throws {
        let driver = Driver()
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { host.button("preview") != nil }
        XCTAssertTrue(mounted)
        XCTAssertEqual(driver.previewCount, 0, "Mounting content must not preview")
        XCTAssertEqual(driver.applyCount, 0, "Mounting or selection must not apply")
        XCTAssertNil(host.button("apply"), "A destination alone is not a reviewed approval")

        let preview = try XCTUnwrap(host.button("preview"))
        XCTAssertTrue(preview.isEnabled)
        preview.publicPress()
        let reviewed = await eventually { driver.previewCount == 1 && host.button("apply") != nil }
        XCTAssertTrue(reviewed)
        XCTAssertEqual(driver.applyCount, 0, "Reviewing must not send")
        let apply = try XCTUnwrap(host.button("apply"))
        XCTAssertTrue(apply.isEnabled)
        XCTAssertEqual(apply.accessibilityLabel(), "Approve and send this exact reviewed Comment to the saved destination")
        apply.publicPress()
        let sent = await eventually { driver.applyCount == 1 }
        XCTAssertTrue(sent)
        XCTAssertEqual(driver.previewCount, 1)
        XCTAssertEqual(driver.closeCount, 0)
    }

    func testHostedCloseNeverInvokesPreviewOrApproval() async throws {
        let driver = Driver()
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { host.button("close") != nil }
        XCTAssertTrue(mounted)
        let close = try XCTUnwrap(host.button("close"))
        XCTAssertTrue(close.isEnabled)
        close.publicPress()
        let closed = await eventually { driver.closeCount == 1 }
        XCTAssertTrue(closed)
        XCTAssertEqual(driver.previewCount, 0)
        XCTAssertEqual(driver.applyCount, 0)
    }

    func testHostedDeniedReviewShowsDisabledApproval() async throws {
        let driver = Driver()
        driver.hasReview = true
        driver.allowed = false
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { host.button("apply") != nil }
        XCTAssertTrue(mounted)
        let apply = try XCTUnwrap(host.button("apply"))
        XCTAssertFalse(apply.isEnabled)
        apply.publicPress()
        XCTAssertEqual(driver.applyCount, 0)
        XCTAssertTrue(try XCTUnwrap(host.button("close")).isEnabled)
    }

    func testHostedMissingAcknowledgementAndIncognitoDisableNativeReviewAndSend() async throws {
        for privacy in ["standard", "incognito"] {
            let driver = Driver()
            driver.hasReview = true
            driver.acknowledged = privacy == "incognito"
            driver.privacyMode = privacy
            let host = ContentHost(driver: driver)
            let mounted = await eventually { host.button("apply") != nil }
            XCTAssertTrue(mounted)
            XCTAssertFalse(try XCTUnwrap(host.button("preview")).isEnabled)
            XCTAssertFalse(try XCTUnwrap(host.button("apply")).isEnabled)
            XCTAssertEqual(driver.previewCount, 0)
            XCTAssertEqual(driver.applyCount, 0)
            host.close()
        }
    }

    func testHostedApplyingLocksCloseReviewAndDuplicateApproval() async throws {
        let driver = Driver()
        driver.hasReview = true
        driver.working = true
        driver.phase = .apply
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { host.button("apply") != nil }
        XCTAssertTrue(mounted)
        for action in ["close", "preview", "apply", "refresh"] {
            let button = try XCTUnwrap(host.button(action))
            XCTAssertFalse(button.isEnabled, action)
            button.publicPress()
        }
        XCTAssertEqual(driver.previewCount, 0)
        XCTAssertEqual(driver.applyCount, 0)
        XCTAssertEqual(driver.closeCount, 0)
        XCTAssertEqual(driver.refreshCount, 0)
    }

    func testHostedUnconfirmedStateOffersOnlyExactRetryAndAllowsClose() async throws {
        let driver = Driver()
        driver.hasReview = true
        driver.unconfirmed = true
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { host.button("apply") != nil }
        XCTAssertTrue(mounted)
        XCTAssertFalse(try XCTUnwrap(host.button("preview")).isEnabled)
        XCTAssertFalse(try XCTUnwrap(host.button("refresh")).isEnabled)
        XCTAssertTrue(try XCTUnwrap(host.button("close")).isEnabled)
        let retry = try XCTUnwrap(host.button("apply"))
        XCTAssertEqual(retry.accessibilityLabel(), "Retry delivery of this exact reviewed Comment and destination")
        XCTAssertTrue(retry.isEnabled)
        retry.publicPress()
        let retried = await eventually { driver.applyCount == 1 }
        XCTAssertTrue(retried)
        XCTAssertEqual(driver.previewCount, 0)
    }

    func testHostedConfirmedResultCannotStartAnotherDelivery() async throws {
        let driver = Driver()
        driver.hasReview = true
        driver.resultText = "Operation: operation-fixture\nRemote Comment: remote-fixture\nRemote revision: revision-fixture"
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { host.button("close") != nil }
        XCTAssertTrue(mounted)
        XCTAssertEqual(try XCTUnwrap(host.button("close")).accessibilityLabel(), "Done")
        XCTAssertNil(host.button("preview"))
        XCTAssertNil(host.button("apply"))
        XCTAssertEqual(driver.applyCount, 0)
    }

    func testHostedInvalidatedUnconfirmedPlanKeepsVisibleEvidenceButDisablesRetry() async throws {
        let driver = Driver()
        driver.hasReview = true
        driver.unconfirmed = true
        driver.reviewActive = false
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { host.button("apply") != nil }
        XCTAssertTrue(mounted)
        let retry = try XCTUnwrap(host.button("apply"))
        XCTAssertEqual(retry.accessibilityLabel(), "Retry delivery of this exact reviewed Comment and destination")
        XCTAssertFalse(retry.isEnabled)
        retry.publicPress()
        XCTAssertEqual(driver.applyCount, 0)
        XCTAssertEqual(driver.previewCount, 0)
        XCTAssertTrue(try XCTUnwrap(host.button("close")).isEnabled)
    }

    // Diagnostic criteria are deliberately separate from the existing action tests:
    // prove the metadata readers discriminate a known native control, mount the
    // actual fixture document, then classify bounded view versus AX discovery.
    // This probe does not press a hosted control or relax any delivery assertion.
    func testHostedControlRepresentationProbe() async throws {
        let probe = SavedCommentControlMetadataProbe()
        let fixtureID = "fixture.probe.native"
        let unknownID = "fixture.probe.unknown"
        let fixture = NSView(frame: NSRect(x: 0, y: 0, width: 160, height: 40))
        let native = NSButton(title: "Fixture native control", target: nil, action: nil)
        native.setAccessibilityIdentifier(fixtureID)
        fixture.addSubview(native)
        fixture.setAccessibilityElement(true)
        fixture.setAccessibilityRole(.group)
        fixture.setAccessibilityChildren([native])

        for enabled in [true, false] {
            native.isEnabled = enabled
            let views = probe.viewSnapshot(fixture)
            let accessibility = probe.accessibilitySnapshot(fixture)
            try views.report("fixture-view-enabled-\(enabled)")
            try accessibility.report("fixture-accessibility-enabled-\(enabled)")
            for snapshot in [views, accessibility] {
                XCTAssertFalse(snapshot.nodeLimitReached)
                XCTAssertFalse(snapshot.depthLimitReached)
                XCTAssertEqual(snapshot.matches(fixtureID).count, 1)
                XCTAssertEqual(snapshot.matches(fixtureID).first?.enabled, enabled)
                XCTAssertEqual(snapshot.matches(unknownID).count, 0)
            }
        }

        let driver = Driver()
        driver.hasReview = true
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let mounted = await eventually { probe.hasFixtureBody(in: host.host) }
        XCTAssertTrue(mounted, "Probe validity requires the actual hosted fixture document, not a button lookup.")
        let views = probe.viewSnapshot(host.host)
        let accessibility = probe.accessibilitySnapshot(host.host)
        try views.report("host-view")
        try accessibility.report("host-accessibility")
        XCTAssertFalse(views.nodeLimitReached, "A capped tree cannot establish control absence.")
        XCTAssertFalse(views.depthLimitReached, "A capped tree cannot establish control absence.")
        XCTAssertFalse(accessibility.nodeLimitReached, "A capped tree cannot establish control absence.")
        XCTAssertFalse(accessibility.depthLimitReached, "A capped tree cannot establish control absence.")
        XCTAssertEqual(views.matches(unknownID).count, 0)
        XCTAssertEqual(accessibility.matches(unknownID).count, 0)
        for action in ["refresh", "close", "preview", "apply"] {
            let identifier = "collaboration.saved-comment." + action
            let nativeMatches = views.matches(identifier).filter(\.nativeButton)
            let axMatches = accessibility.matches(identifier)
            let axButtons = axMatches.filter { $0.role == NSAccessibility.Role.button.rawValue && $0.press }
            let classification: String
            if !nativeMatches.isEmpty {
                classification = "native-button"
            } else if axMatches.count == 1 && axButtons.count == 1 {
                classification = "unique-accessibility-button"
            } else if !views.matches(identifier).isEmpty || !axMatches.isEmpty {
                classification = "identifier-nonbutton-or-ambiguous"
            } else {
                classification = "unresolved-control-exposure"
            }
            print("[SavedCommentControlProbe] action=\(action) classification=\(classification) nativeMatches=\(nativeMatches.count) axMatches=\(axMatches.count) axPressButtons=\(axButtons.count)")
        }
        XCTAssertEqual(driver.previewCount, 0)
        XCTAssertEqual(driver.applyCount, 0)
        XCTAssertEqual(driver.closeCount, 0)
        XCTAssertEqual(driver.refreshCount, 0)
    }

    // Host-local accessibility calibration preregistration (written before code):
    // A/B only the owned test root's public accessibilityEnabled environment.
    // An observer must record that false/true reached the actual hosted root.
    // The ordinary SwiftUI fixture must have one exact-ID AXButton with its
    // literal title or label, enabled/disabled metadata must discriminate, an
    // unknown ID must match zero, and typed public press must call it once.
    // The unchanged delivery Content must mount its real document; true must
    // expose all four unique exact-ID AXButtons without delivery callbacks.
    // Report false/true child and navigation trees and enforce 128 visited
    // objects / depth 12 / 128 UTF-8 bytes per emitted metadata field. Caps,
    // unsupported objects or missing/ambiguous controls invalidate calibration;
    // false/true equality does not establish an environment-gating mechanism.
    // No production rewrite, title-only lookup, global AX toggle or UI input.
    // Separate public legacy adapter calibration design (before source):
    // prefer real full-protocol conformance; otherwise validate the NSObject
    // informal API's advertised attributes/actions and typed returned values.
    // Emit bounded source class and modern/legacy/unsupported adapter path.
    // Exact ID, AXButton role, known title/label, enabled opposite, unknown ID,
    // fixture callback == 1 and actual delivery callbacks == 0 remain required.
    // Legacy accessibilityPerformAction(.press) returns Void, never success;
    // only the actual hosted fixture callback establishes its measured effect.
    // Unsupported, malformed, ambiguous or capped observations reject lookup.
    // No private selector, NSObject.perform, unsafe cast, AX value or body log.
    // Separate modern-dynamic public adapter design (before source):
    // after real full-protocol conformance, use AnyObject optional references
    // only to SDK-declared Objective-C methods. Required role/enabled absence
    // or nil rejects; no fabricated role, Bool or success. Public child/nav
    // getters preserve the same bounded owned-host traversal. Typed optional
    // public press reports its actual Bool or unavailable; callback == 1
    // remains the fixture effect criterion. Legacy evidence stays retained.
    func testHostLocalAccessibilityEnvironmentCalibration() async throws {
        let probe = SavedCommentControlMetadataProbe()
        let calibration = AccessibilityCalibrationState()
        let driver = Driver()
        driver.hasReview = true
        let host = ContentHost(driver: driver)
        defer { host.close() }
        let fixtureID = "fixture.calibration.action"
        let unknownID = "fixture.calibration.unknown"

        for enabled in [false, true] {
            calibration.observedEnvironment = nil
            host.host.rootView = AnyView(AccessibilityEnvironmentObservation(
                content: OrdinaryAccessibilityFixture(state: calibration),
                observed: { calibration.observedEnvironment = $0 })
                .environment(\.accessibilityEnabled, enabled))
            let delivered = await eventually { calibration.observedEnvironment == enabled }
            XCTAssertTrue(delivered, "The public test-host environment must reach its actual hosted root.")
            if enabled {
                let discovered = await eventually {
                    let children = probe.calibrationTree(host.host, order: .children)
                    let navigation = probe.calibrationTree(host.host, order: .navigation)
                    return probe.uniqueCalibrationButton(fixtureID, in: [children, navigation]) != nil
                }
                XCTAssertTrue(discovered, "A true environment needs a real ordinary SwiftUI control before calibration is usable.")
            }
            let children = probe.calibrationTree(host.host, order: .children)
            let navigation = probe.calibrationTree(host.host, order: .navigation)
            for (name, tree) in [("children", children), ("navigation", navigation)] {
                try tree.report("fixture-env-\(enabled)-\(name)")
                XCTAssertFalse(tree.snapshot.nodeLimitReached)
                XCTAssertFalse(tree.snapshot.depthLimitReached)
                XCTAssertEqual(tree.snapshot.unsupportedObjects, 0)
            }
            XCTAssertEqual(probe.calibrationMatches(unknownID, in: [children, navigation]).count, 0)
            print("[SavedCommentControlProbe] fixtureEnvironment=\(enabled) delivered=\(calibration.observedEnvironment == enabled) exactMatches=\(probe.calibrationMatches(fixtureID, in: [children, navigation]).count)")
            if enabled {
                let button = try XCTUnwrap(probe.uniqueCalibrationButton(fixtureID, in: [children, navigation]))
                XCTAssertTrue(button.accessibilityTitle() == "Fixture SwiftUI action"
                    || button.accessibilityLabel() == "Fixture SwiftUI action")
                XCTAssertTrue(button.isAccessibilityEnabled())
                let pressReturned = button.accessibilityPerformPress()
                let called = await eventually { calibration.pressCount == 1 }
                XCTAssertTrue(called, "Public press must invoke the actual hosted fixture Button action.")
                XCTAssertEqual(calibration.pressCount, 1)
                print("[SavedCommentControlProbe] fixtureTypedPressReturn=\(pressReturned.report) fixtureCallbacks=\(calibration.pressCount)")
            } else {
                XCTAssertEqual(calibration.pressCount, 0)
            }
        }

        calibration.buttonEnabled = false
        let disabled = await eventually {
            let children = probe.calibrationTree(host.host, order: .children)
            let navigation = probe.calibrationTree(host.host, order: .navigation)
            return probe.uniqueCalibrationButton(fixtureID, in: [children, navigation])?.isAccessibilityEnabled() == false
        }
        XCTAssertTrue(disabled, "Enabled metadata must discriminate a rendered disabled SwiftUI fixture.")
        let disabledChildren = probe.calibrationTree(host.host, order: .children)
        let disabledNavigation = probe.calibrationTree(host.host, order: .navigation)
        try disabledChildren.report("fixture-disabled-children")
        try disabledNavigation.report("fixture-disabled-navigation")
        for tree in [disabledChildren, disabledNavigation] {
            XCTAssertFalse(tree.snapshot.nodeLimitReached)
            XCTAssertFalse(tree.snapshot.depthLimitReached)
            XCTAssertEqual(tree.snapshot.unsupportedObjects, 0)
        }
        XCTAssertEqual(calibration.pressCount, 1)

        let expectedMetadata: [String: [String]] = [
            "refresh": ["Refresh destinations"],
            "close": ["Close"],
            "preview": ["Preview again"],
            "apply": ["Send reviewed Comment", "Approve and send this exact reviewed Comment to the saved destination"],
        ]
        for enabled in [false, true] {
            calibration.observedEnvironment = nil
            host.host.rootView = AnyView(AccessibilityEnvironmentObservation(
                content: HostedContent(driver: driver),
                observed: { calibration.observedEnvironment = $0 })
                .environment(\.accessibilityEnabled, enabled))
            let delivered = await eventually {
                calibration.observedEnvironment == enabled && probe.hasFixtureBody(in: host.host)
            }
            XCTAssertTrue(delivered, "Delivery calibration must render unchanged Content and observe environment delivery.")
            if enabled {
                let discovered = await eventually {
                    let children = probe.calibrationTree(host.host, order: .children)
                    let navigation = probe.calibrationTree(host.host, order: .navigation)
                    return expectedMetadata.keys.allSatisfy {
                        probe.uniqueCalibrationButton("collaboration.saved-comment." + $0,
                            in: [children, navigation]) != nil
                    }
                }
                XCTAssertTrue(discovered, "All four actual delivery controls must be measured before a locator change is valid.")
            }
            let children = probe.calibrationTree(host.host, order: .children)
            let navigation = probe.calibrationTree(host.host, order: .navigation)
            for (name, tree) in [("children", children), ("navigation", navigation)] {
                try tree.report("delivery-env-\(enabled)-\(name)")
                XCTAssertFalse(tree.snapshot.nodeLimitReached)
                XCTAssertFalse(tree.snapshot.depthLimitReached)
                XCTAssertEqual(tree.snapshot.unsupportedObjects, 0)
            }
            XCTAssertEqual(probe.calibrationMatches(unknownID, in: [children, navigation]).count, 0)
            for action in expectedMetadata.keys.sorted() {
                let identifier = "collaboration.saved-comment." + action
                let matches = probe.calibrationMatches(identifier, in: [children, navigation])
                print("[SavedCommentControlProbe] deliveryEnvironment=\(enabled) action=\(action) exactMatches=\(matches.count)")
                if enabled {
                    let button = try XCTUnwrap(probe.uniqueCalibrationButton(identifier, in: [children, navigation]), action)
                    let labels = expectedMetadata[action] ?? []
                    XCTAssertTrue(labels.contains { $0 == button.accessibilityTitle() || $0 == button.accessibilityLabel() }, action)
                    XCTAssertTrue(button.isAccessibilityEnabled(), action)
                }
            }
            XCTAssertEqual(driver.previewCount, 0)
            XCTAssertEqual(driver.applyCount, 0)
            XCTAssertEqual(driver.closeCount, 0)
            XCTAssertEqual(driver.refreshCount, 0)
        }
    }

    func testDocumentBoundsSourceWithoutChangingInputAndKeepsProofRoleVisible() {
        let source = String(repeating: "é", count: 40 * 1024)
        let review = String(repeating: "metadata ", count: 12 * 1024)
        let digest = "sha256:" + String(repeating: "a", count: 64)
        let shown = SavedCommentDeliveryDocument.make(selectionLabel: "fixture-project",
            commentID: "comment-fixture", revision: "revision-fixture", sourceBody: source,
            reviewText: review, deliveryDigest: digest, resultText: nil)
        XCTAssertTrue(shown.bounded)
        XCTAssertLessThanOrEqual(shown.text.string.utf8.count, SavedCommentDeliveryDocument.byteLimit)
        XCTAssertTrue(shown.text.string.contains("Complete delivery approval: " + digest))
        XCTAssertTrue(shown.text.string.contains("separate from delivery approval"))
        XCTAssertEqual(source.utf8.count, 80 * 1024)
        let healthy = SavedCommentDeliveryDocument.make(selectionLabel: "fixture-project",
            commentID: "comment-fixture", revision: "revision-fixture", sourceBody: "Exact body",
            reviewText: "Source proof: capture-fixture", deliveryDigest: digest, resultText: nil)
        XCTAssertFalse(healthy.bounded)
        XCTAssertTrue(healthy.text.string.contains("Exact body"))
        XCTAssertTrue(healthy.text.string.contains("Source proof: capture-fixture"))
    }

    func testDocumentScalarBudgetAndControlEscapesDiscriminate() {
        XCTAssertEqual(SavedCommentDeliveryDocument.display("é", limit: 2).text, "é")
        XCTAssertFalse(SavedCommentDeliveryDocument.display("é", limit: 2).bounded)
        XCTAssertEqual(SavedCommentDeliveryDocument.display("é", limit: 1).text, "")
        XCTAssertTrue(SavedCommentDeliveryDocument.display("é", limit: 1).bounded)
        let controls = SavedCommentDeliveryDocument.display("left\u{202e}right\u{0000}\nline", limit: 100)
        XCTAssertEqual(controls.text, "left\\u{202e}right\\u{0}\nline")
        XCTAssertFalse(controls.bounded)
    }

    func testWrapperKeepsApprovalExplicitAndObservesCurrentProjectPrivacy() throws {
        let source = try sheetSource()
        XCTAssertTrue(source.contains("@State private var acknowledged = false"))
        XCTAssertTrue(source.contains("@State private var privateSyncEnabled = false"))
        XCTAssertTrue(source.contains("PrivacyModePrefs.effective(project: selection.target.project)"))
        XCTAssertTrue(source.contains(".commandemPrivacyModeChanged"))
        XCTAssertTrue(source.contains(".onChange(of: acknowledged)"))
        XCTAssertTrue(source.contains(".onChange(of: privateSyncEnabled)"))
        XCTAssertTrue(source.contains(".interactiveDismissDisabled(model.phase == .apply)"))
        XCTAssertTrue(source.contains("model.plan?.approvalDigest"))
        XCTAssertTrue(source.contains("reviewActive: model.reviewActive"))
        for forbidden in ["prepareLocalMarkdown", "applyLocalMarkdown", "LocalMarkdownDesktopRequest", "NSOpenPanel", "UserDefaults.standard.set"] {
            XCTAssertFalse(source.contains(forbidden), forbidden)
        }
        let task = try XCTUnwrap(source.range(of: ".task {"))
        let change = try XCTUnwrap(source.range(of: ".onChange(of: acknowledged)"))
        let mounted = String(source[task.lowerBound..<change.lowerBound])
        XCTAssertTrue(mounted.contains("loadCatalog"))
        XCTAssertFalse(mounted.contains("model.preview"))
        XCTAssertFalse(mounted.contains("model.apply"))
    }

    private func sheetSource() throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/SavedCommentDeliverySheet.swift"), encoding: .utf8)
    }

    private func eventually(_ predicate: () -> Bool) async -> Bool {
        for _ in 0..<100 {
            if predicate() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return predicate()
    }

    private final class Driver: ObservableObject {
        let choice = SavedCommentDeliveryChoice(bindingID: "markdown:fixture",
            contractDigest: "sha256:" + String(repeating: "b", count: 64), project: "fixture-project",
            provider: "local_markdown", account: "local-folder", profile: "fixture-profile",
            directory: "/private/tmp/fixture-markdown")
        @Published var hasReview = false
        @Published var allowed = true
        @Published var reviewActive = true
        @Published var acknowledged = true
        @Published var privateSyncEnabled = false
        @Published var privacyMode = "standard"
        @Published var working = false
        @Published var phase = SavedCommentDeliveryPhase.idle
        @Published var unconfirmed = false
        @Published var resultText: String?
        var previewCount = 0
        var applyCount = 0
        var closeCount = 0
        var refreshCount = 0
    }

    private final class AccessibilityCalibrationState: ObservableObject {
        @Published var buttonEnabled = true
        var observedEnvironment: Bool?
        var pressCount = 0
    }

    private struct OrdinaryAccessibilityFixture: View {
        @ObservedObject var state: AccessibilityCalibrationState
        var body: some View {
            Button("Fixture SwiftUI action") { state.pressCount += 1 }
                .disabled(!state.buttonEnabled)
                .accessibilityIdentifier("fixture.calibration.action")
        }
    }

    private struct AccessibilityEnvironmentObservation<Content: View>: View {
        @Environment(\.accessibilityEnabled) private var enabled
        let content: Content
        let observed: (Bool) -> Void
        var body: some View {
            content.onAppear { observed(enabled) }
                .onChange(of: enabled) { _, value in observed(value) }
        }
    }

    private struct HostedContent: View {
        @ObservedObject var driver: Driver
        var body: some View {
            SavedCommentDeliveryContent(selectionLabel: "fixture-project", commentID: "comment-fixture",
                revision: "revision-fixture", choices: [driver.choice], selectedChoiceID: driver.choice.id,
                sourceBody: driver.hasReview ? "Authoritative fixture Comment" : nil,
                reviewText: driver.hasReview ? "Profile: fixture-profile\nDirection: push\nAuthority: local_primary\nSource proof: capture-fixture\nNative state proof: state-fixture" : nil,
                deliveryDigest: driver.hasReview ? "sha256:" + String(repeating: "a", count: 64) : nil,
                allowed: driver.allowed, reviewActive: driver.reviewActive, resultText: driver.resultText,
                privacyMode: driver.privacyMode, acknowledged: $driver.acknowledged,
                privateSyncEnabled: $driver.privateSyncEnabled, working: driver.working,
                phase: driver.phase, error: nil, unconfirmed: driver.unconfirmed,
                reload: { driver.refreshCount += 1 }, select: { _ in },
                preview: { driver.previewCount += 1; driver.hasReview = true },
                apply: { driver.applyCount += 1 }, close: { driver.closeCount += 1 })
        }
    }

    @MainActor
    private final class ContentHost {
        let host: NSHostingView<AnyView>
        let window: NSWindow
        private let controls = SavedCommentControlMetadataProbe()
        init(driver: Driver) {
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(HostedContent(driver: driver)
                .environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 700, height: 640)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 700, height: 640),
                styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            host.layoutSubtreeIfNeeded()
        }
        func button(_ action: String) -> SavedCommentControlMetadataProbe.CalibrationControl? {
            host.layoutSubtreeIfNeeded()
            let children = controls.calibrationTree(host, order: .children)
            let navigation = controls.calibrationTree(host, order: .navigation)
            return controls.uniqueCalibrationButton("collaboration.saved-comment." + action,
                in: [children, navigation])
        }
        private func views(_ root: NSView) -> [NSView] {
            [root] + root.subviews.flatMap { views($0) }
        }
        func close() {
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }
}

final class SavedCommentDeliveryLinkTests: XCTestCase {
    func testGeneratedLinksRoundTripReservedAndUnicodeCommentIdentitiesExactly() throws {
        let target = LocalCommentTarget.project("fixture-project")
        for id in ["slash/segment", "percent%id", "query?value", "fragment#value", "space value",
                   "unicode-\u{e9}", "unicode-e\u{301}", "emoji-🙂"] {
            let comment = entry(id: id)
            let url = try XCTUnwrap(LocalCommentThreadDocument.savedDeliveryURL(commentID: id))
            let selection = try XCTUnwrap(LocalCommentThreadDocument.savedDeliverySelection(
                url: url, target: target, displayedComments: [comment]))
            XCTAssertTrue(selection.commentID.utf8.elementsEqual(id.utf8), id)
            XCTAssertTrue(selection.revision.utf8.elementsEqual(comment.revision.utf8), id)
            XCTAssertTrue(selection.target.project.utf8.elementsEqual(target.project.utf8), id)
            XCTAssertTrue(selection.target.objectID.utf8.elementsEqual(target.objectID.utf8), id)
            XCTAssertEqual(selection.target.kind, target.kind)
            XCTAssertNil(url.query)
            XCTAssertNil(url.fragment)
        }
    }

    func testCanonicallyEquivalentCommentIDsRemainDistinctLinkSelections() throws {
        let composed = "comment-\u{e9}", decomposed = "comment-e\u{301}"
        XCTAssertEqual(composed, decomposed)
        let target = LocalCommentTarget.project("fixture-project")
        let comments = [entry(id: composed, revision: "revision-composed"),
                        entry(id: decomposed, revision: "revision-decomposed")]
        for comment in comments {
            let url = try XCTUnwrap(LocalCommentThreadDocument.savedDeliveryURL(commentID: comment.id))
            let selection = try XCTUnwrap(LocalCommentThreadDocument.savedDeliverySelection(
                url: url, target: target, displayedComments: comments))
            XCTAssertTrue(selection.commentID.utf8.elementsEqual(comment.id.utf8))
            XCTAssertTrue(selection.revision.utf8.elementsEqual(comment.revision.utf8))
        }
    }

    func testDuplicateReplyTombstoneAndMissingStoredRevisionRefuseSelection() throws {
        let target = LocalCommentTarget.project("fixture-project")
        let healthy = entry(id: "comment-top")
        let url = try XCTUnwrap(LocalCommentThreadDocument.savedDeliveryURL(commentID: healthy.id))
        XCTAssertNotNil(LocalCommentThreadDocument.savedDeliverySelection(
            url: url, target: target, displayedComments: [healthy]))
        let invalid: [[LocalCommentEntry]] = [
            [healthy, entry(id: healthy.id, revision: "duplicate-revision")],
            [healthy, entry(id: healthy.id, parentID: "comment-parent")],
            [entry(id: healthy.id, parentID: "comment-parent")],
            [entry(id: healthy.id, tombstone: true)],
            [entry(id: healthy.id, revision: "")],
            [],
        ]
        for comments in invalid {
            XCTAssertNil(LocalCommentThreadDocument.savedDeliverySelection(
                url: url, target: target, displayedComments: comments))
        }
    }

    func testForeignMalformedAndUnmatchedLinksRefuseWithHealthyOpposite() throws {
        let target = LocalCommentTarget.project("fixture-project")
        let comment = entry(id: "comment-top")
        let healthy = try XCTUnwrap(LocalCommentThreadDocument.savedDeliveryURL(commentID: comment.id))
        XCTAssertNotNil(LocalCommentThreadDocument.savedDeliverySelection(
            url: healthy, target: target, displayedComments: [comment]))
        for raw in [
            "https://local-comment-saved-delivery/comment-top",
            "commandem://local-comment-edit/comment-top",
            "commandem://foreign-host/comment-top",
            "commandem://local-comment-saved-delivery/unknown-comment",
            "commandem://local-comment-saved-delivery/",
            "commandem://local-comment-saved-delivery/comment-top/extra",
            "commandem://local-comment-saved-delivery/comment-top?substitute=1",
            "commandem://local-comment-saved-delivery/comment-top#fragment",
            "commandem://user@local-comment-saved-delivery/comment-top",
            "commandem://local-comment-saved-delivery:7374/comment-top",
            "commandem://local-comment-saved-delivery/%FF",
        ] {
            let url = try XCTUnwrap(URL(string: raw), raw)
            XCTAssertNil(LocalCommentThreadDocument.savedDeliverySelection(
                url: url, target: target, displayedComments: [comment]), raw)
        }
    }

    private func entry(id: String, revision: String = "stored-revision",
                       parentID: String? = nil, tombstone: Bool = false) -> LocalCommentEntry {
        LocalCommentEntry(id: id, threadID: "thread-fixture", parentID: parentID,
            revision: revision, body: "Stored thread display only.",
            author: LocalCommentAuthor(kind: "human", id: "fixture-owner", displayName: nil),
            createdAt: "2026-10-06T12:00:00Z", editedAt: nil, tombstone: tombstone)
    }
}

@MainActor
final class SavedCommentDeliveryThreadRoutingTests: XCTestCase {
    func testActualThreadDocumentDelegateOpensSavedSheetWithoutPreviewOrDelivery() async throws {
        let selection = SavedCommentDeliveryFixtures.selection
        let privacy = PrivacyModePrefs.effective(project: selection.target.project)
        let probe = SavedCommentEntryRoutingProbe(catalog: try catalogFixture())
        let comment = LocalCommentEntry(id: selection.commentID, threadID: "thread-fixture", parentID: nil,
            revision: selection.revision, body: "Thread display summary, not a native Source reconstruction.",
            author: LocalCommentAuthor(kind: "human", id: "fixture-owner", displayName: nil),
            createdAt: "2026-10-06T12:00:00Z", editedAt: nil, tombstone: false)
        let content = LocalCommentThreadSheet(target: selection.target, commandemPath: "/fixture/commandem",
            preview: LocalCommentThreadView(exists: true, comments: [comment], revisions: nil),
            savedDeliveryRunner: { arguments, input in await probe.run(arguments, input) })
        let host = ThreadHost(content: content)
        defer { host.close() }
        let mounted = await waitFor { host.savedLink() != nil }
        XCTAssertTrue(mounted)
        let rendered = try XCTUnwrap(host.savedLink())
        let consumed = rendered.textView.delegate?.textView?(
            rendered.textView, clickedOnLink: rendered.url, at: rendered.range.location)
        XCTAssertEqual(consumed, true, "Invoke the actual rendered NSTextView delegate route.")

        let routed = await waitFor { host.deliveryButton("preview") != nil && host.deliveryButton("close") != nil }
        XCTAssertTrue(routed, "The actual thread action must present native controls in its attached sheet.")
        XCTAssertNotNil(host.window.attachedSheet)
        XCTAssertNil(host.deliveryButton("apply"), "Opening a saved destination is not a reviewed approval.")
        XCTAssertFalse(try XCTUnwrap(host.deliveryButton("preview")).isEnabled,
                       "Acknowledgement starts false; mounting cannot preview.")
        XCTAssertTrue(host.deliveryDocument().contains("Comment: " + selection.commentID))
        XCTAssertTrue(host.deliveryDocument().contains("Selected revision: " + selection.revision))
        XCTAssertFalse(host.deliveryDocument().contains("Authoritative captured Comment"))

        if privacy == .incognito {
            let refused = await waitFor {
                host.deliveryButton("refresh")?.isEnabled == false
                    && host.deliveryDocument().contains("Source capture and native-state proofs")
            }
            XCTAssertTrue(refused)
        } else {
            let read = await waitFor { await probe.calls.count == 1 }
            XCTAssertTrue(read, "Standard and Strict mount only the read-only local destination catalog.")
        }
        let beforeClose = await probe.calls
        XCTAssertEqual(beforeClose.count, privacy == .incognito ? 0 : 1)
        for call in beforeClose {
            XCTAssertEqual(call.arguments, ["sync", "collaboration", "--json"])
            XCTAssertNil(call.input)
        }
        let close = try XCTUnwrap(host.deliveryButton("close"))
        XCTAssertTrue(close.isEnabled)
        close.publicPress()
        let dismissed = await waitFor { host.window.attachedSheet == nil }
        XCTAssertTrue(dismissed)
        let afterClose = await probe.calls
        XCTAssertEqual(afterClose.count, beforeClose.count)
        XCTAssertFalse(afterClose.contains { call in
            call.arguments.contains { $0.hasPrefix("--preview-") || $0.hasPrefix("--apply-")
                || $0 == "--save-binding" }
        }, "The native entry and Close cannot preview, apply, save bindings or invoke legacy delivery.")
    }

    private func catalogFixture() throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"), encoding: .utf8)
    }

    private func waitFor(_ predicate: () async -> Bool) async -> Bool {
        for _ in 0..<150 {
            if await predicate() { return true }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        return await predicate()
    }

    @MainActor
    private final class ThreadHost {
        struct RenderedLink {
            let textView: NSTextView
            let url: URL
            let range: NSRange
        }
        let host: NSHostingView<AnyView>
        let window: NSWindow
        private let controls = SavedCommentControlMetadataProbe()

        init(content: LocalCommentThreadSheet) {
            _ = NSApplication.shared
            host = NSHostingView(rootView: AnyView(content.environment(\.accessibilityEnabled, true)))
            host.frame = NSRect(x: 0, y: 0, width: 620, height: 590)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 620, height: 590),
                styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            host.layoutSubtreeIfNeeded()
        }

        func savedLink() -> RenderedLink? {
            host.layoutSubtreeIfNeeded()
            for textView in views(host).compactMap({ $0 as? NSTextView }) {
                guard let storage = textView.textStorage else { continue }
                var match: RenderedLink?
                storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, stop in
                    guard let url = value as? URL, url.host == "local-comment-saved-delivery" else { return }
                    match = RenderedLink(textView: textView, url: url, range: range)
                    stop.pointee = true
                }
                if let match { return match }
            }
            return nil
        }

        func deliveryButton(_ action: String) -> SavedCommentControlMetadataProbe.CalibrationControl? {
            guard let content = window.attachedSheet?.contentView else { return nil }
            content.layoutSubtreeIfNeeded()
            let children = controls.calibrationTree(content, order: .children)
            let navigation = controls.calibrationTree(content, order: .navigation)
            return controls.uniqueCalibrationButton("collaboration.saved-comment." + action,
                in: [children, navigation])
        }

        func deliveryDocument() -> String {
            guard let content = window.attachedSheet?.contentView else { return "" }
            content.layoutSubtreeIfNeeded()
            return views(content).compactMap { $0 as? NSTextView }.map(\.string).joined(separator: "\n")
        }

        private func views(_ root: NSView) -> [NSView] {
            [root] + root.subviews.flatMap { views($0) }
        }

        func close() {
            if let sheet = window.attachedSheet {
                window.endSheet(sheet)
                sheet.orderOut(nil)
                sheet.contentView = nil
                sheet.close()
            }
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }
}

private actor SavedCommentEntryRoutingProbe {
    struct Call {
        let arguments: [String]
        let input: String?
    }
    private(set) var calls: [Call] = []
    private let catalog: String

    init(catalog: String) { self.catalog = catalog }

    func run(_ arguments: [String], _ input: String?) -> CommandemExec.Result {
        calls.append(Call(arguments: arguments, input: input))
        guard arguments == ["sync", "collaboration", "--json"], input == nil else {
            return .init(ok: false, output: "", stderr: "Unexpected fixture operation", exitCode: 1)
        }
        return .init(ok: true, output: catalog, stderr: "", exitCode: 0)
    }
}

/// Test-only observation of public metadata below one explicitly owned fixture
/// host. It never follows parents, queries application windows, reads AX values,
/// emits a document body, or performs a hosted action.
///
/// Internal (not file-private): MissionCampaignDetailAccessibilityTests is a
/// second consumer (Mission 608's Comment-vs-Chat accessibility-label proof),
/// and re-deriving this walker naively would re-risk the exact SwiftUI AX
/// fragility ("calibration 5") this type was hardened against.
@MainActor
final class SavedCommentControlMetadataProbe {
    private let nodeLimit = 128
    private let depthLimit = 12
    private let fieldByteLimit = 128

    struct Record: Encodable {
        let className: String
        let role: String?
        let identifier: String?
        let title: String?
        let label: String?
        let enabled: Bool?
        let hidden: Bool?
        let press: Bool
        let nativeButton: Bool

        enum CodingKeys: String, CodingKey {
            case className = "class"
            case role, identifier, title, label, enabled, hidden, press
        }
    }

    struct Snapshot {
        var records: [Record] = []
        var nodeLimitReached = false
        var depthLimitReached = false
        var fieldLimitsReached = 0
        var repeatedObjects = 0
        var unsupportedObjects = 0

        func matches(_ identifier: String) -> [Record] {
            records.filter { $0.identifier?.utf8.elementsEqual(identifier.utf8) == true }
        }

        func report(_ name: String) throws {
            print("[SavedCommentControlProbe] tree=\(name) nodes=\(records.count) nodeLimit=\(nodeLimitReached) depthLimit=\(depthLimitReached) fieldLimits=\(fieldLimitsReached) repeats=\(repeatedObjects) unsupported=\(unsupportedObjects)")
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.sortedKeys]
            for record in records {
                let encoded = try encoder.encode(record)
                print("[SavedCommentControlProbe] \(name) \(String(decoding: encoded, as: UTF8.self))")
            }
        }
    }

    func viewSnapshot(_ root: NSView) -> Snapshot {
        var snapshot = Snapshot()
        var seen: Set<ObjectIdentifier> = []
        var visitedCount = 0
        func visit(_ view: NSView, depth: Int) {
            guard visitedCount < nodeLimit else {
                snapshot.nodeLimitReached = true
                return
            }
            visitedCount += 1
            guard seen.insert(ObjectIdentifier(view)).inserted else {
                snapshot.repeatedObjects += 1
                return
            }
            append(view, to: &snapshot)
            guard !view.subviews.isEmpty else { return }
            guard depth < depthLimit else {
                snapshot.depthLimitReached = true
                return
            }
            for child in view.subviews {
                guard visitedCount < nodeLimit else {
                    snapshot.nodeLimitReached = true
                    break
                }
                visit(child, depth: depth + 1)
            }
        }
        visit(root, depth: 0)
        return snapshot
    }

    func accessibilitySnapshot(_ root: NSView) -> Snapshot {
        var snapshot = Snapshot()
        var seen: Set<ObjectIdentifier> = []
        var visitedCount = 0
        func visit(_ value: Any, depth: Int) {
            guard visitedCount < nodeLimit else {
                snapshot.nodeLimitReached = true
                return
            }
            visitedCount += 1
            guard let object = value as? NSObject else {
                snapshot.unsupportedObjects += 1
                return
            }
            guard seen.insert(ObjectIdentifier(object)).inserted else {
                snapshot.repeatedObjects += 1
                return
            }
            append(object, to: &snapshot)
            guard let accessible = object as? any NSAccessibilityProtocol,
                  let children = accessible.accessibilityChildren(), !children.isEmpty else { return }
            guard depth < depthLimit else {
                snapshot.depthLimitReached = true
                return
            }
            for child in children {
                guard visitedCount < nodeLimit else {
                    snapshot.nodeLimitReached = true
                    break
                }
                visit(child, depth: depth + 1)
            }
        }
        visit(root, depth: 0)
        return snapshot
    }

    enum CalibrationChildOrder: Equatable { case children, navigation }

    enum CalibrationPressReturn {
        case modern(Bool), dynamicPublic(Bool), dynamicUnavailable, legacyVoid, actionNotAdvertised
        var report: String {
            switch self {
            case .modern(let returned): return "modern-Bool-\(returned)"
            case .dynamicPublic(let returned): return "modern-dynamic-Bool-\(returned)"
            case .dynamicUnavailable: return "modern-dynamic-public-press-unavailable"
            case .legacyVoid: return "legacy-Void-no-return-value"
            case .actionNotAdvertised: return "public-action-not-advertised"
            }
        }
    }

    struct CalibrationControl {
        enum Backing {
            case modern(any NSAccessibilityProtocol)
            case dynamicPublic(AnyObject)
            case legacy(NSObject)
        }
        let identity: AnyObject
        let backing: Backing
        let identifier: String?
        let role: String?
        let title: String?
        let label: String?
        let enabled: Bool?
        let press: Bool
        let metadataBounded: Bool
        let children: [Any]

        func accessibilityTitle() -> String? { title }
        func accessibilityLabel() -> String? { label }
        func isAccessibilityEnabled() -> Bool { enabled == true }
        var isEnabled: Bool { enabled == true }
        func publicPress() {
            guard isEnabled else { return }
            _ = accessibilityPerformPress()
        }
        func accessibilityPerformPress() -> CalibrationPressReturn {
            guard press else { return .actionNotAdvertised }
            switch backing {
            case .modern(let accessible): return .modern(accessible.accessibilityPerformPress())
            case .dynamicPublic(let object):
                guard let invoke = object.accessibilityPerformPress else { return .dynamicUnavailable }
                return .dynamicPublic(invoke())
            case .legacy(let object):
                object.accessibilityPerformAction(.press)
                return .legacyVoid
            }
        }
    }

    struct CalibrationAdapterRecord: Encodable {
        let className: String
        let adapter: String
        enum CodingKeys: String, CodingKey {
            case className = "class"
            case adapter
        }
    }

    struct CalibrationTree {
        let snapshot: Snapshot
        let controls: [CalibrationControl]
        let adapters: [CalibrationAdapterRecord]
        func report(_ name: String) throws {
            try snapshot.report(name)
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.sortedKeys]
            for adapter in adapters {
                let encoded = try encoder.encode(adapter)
                print("[SavedCommentControlProbe] \(name)-adapter \(String(decoding: encoded, as: UTF8.self))")
            }
        }
    }

    func calibrationTree(_ root: NSView, order: CalibrationChildOrder) -> CalibrationTree {
        var snapshot = Snapshot()
        var controls: [CalibrationControl] = []
        var adapters: [CalibrationAdapterRecord] = []
        var seen: Set<ObjectIdentifier> = []
        var visitedCount = 0
        func visit(_ value: Any, depth: Int) {
            guard visitedCount < nodeLimit else {
                snapshot.nodeLimitReached = true
                return
            }
            visitedCount += 1
            let identity: AnyObject
            if let accessible = value as? any NSAccessibilityProtocol {
                identity = accessible as AnyObject
            } else if let object = value as? NSObject {
                identity = object
            } else {
                appendUnsupportedCalibration(value, to: &snapshot, adapters: &adapters)
                return
            }
            guard seen.insert(ObjectIdentifier(identity)).inserted else {
                snapshot.repeatedObjects += 1
                return
            }
            guard let control = appendCalibration(value, identity: identity, order: order,
                to: &snapshot, adapters: &adapters) else { return }
            controls.append(control)
            guard !control.children.isEmpty else { return }
            guard depth < depthLimit else {
                snapshot.depthLimitReached = true
                return
            }
            for child in control.children {
                guard visitedCount < nodeLimit else {
                    snapshot.nodeLimitReached = true
                    break
                }
                visit(child, depth: depth + 1)
            }
        }
        visit(root, depth: 0)
        return CalibrationTree(snapshot: snapshot, controls: controls, adapters: adapters)
    }

    func calibrationMatches(_ identifier: String, in trees: [CalibrationTree]) -> [CalibrationControl] {
        var seen: Set<ObjectIdentifier> = []
        return trees.flatMap(\.controls).filter { control in
            seen.insert(ObjectIdentifier(control.identity)).inserted
                && control.identifier?.utf8.elementsEqual(identifier.utf8) == true
        }
    }

    func uniqueCalibrationButton(_ identifier: String, in trees: [CalibrationTree]) -> CalibrationControl? {
        guard trees.allSatisfy({ !$0.snapshot.nodeLimitReached && !$0.snapshot.depthLimitReached
            && $0.snapshot.unsupportedObjects == 0 }) else { return nil }
        let matches = calibrationMatches(identifier, in: trees)
        guard matches.count == 1, let button = matches.first,
              button.role == NSAccessibility.Role.button.rawValue, button.enabled != nil,
              !button.metadataBounded, button.press || button.enabled == false else { return nil }
        return button
    }

    private func calibrationField(_ value: String?, snapshot: inout Snapshot) -> (text: String?, bounded: Bool) {
        guard let value else { return (nil, false) }
        var output = "", bytes = 0
        for scalar in value.unicodeScalars {
            let part = String(scalar)
            guard bytes + part.utf8.count <= fieldByteLimit else {
                snapshot.fieldLimitsReached += 1
                return (output, true)
            }
            output += part
            bytes += part.utf8.count
        }
        return (output, false)
    }

    private func appendUnsupportedCalibration(_ value: Any, to snapshot: inout Snapshot,
                                             adapters: inout [CalibrationAdapterRecord]) {
        let source = calibrationField(String(reflecting: type(of: value)), snapshot: &snapshot)
        snapshot.records.append(Record(className: source.text ?? "", role: nil, identifier: nil,
            title: nil, label: nil, enabled: nil, hidden: nil, press: false, nativeButton: false))
        snapshot.unsupportedObjects += 1
        adapters.append(CalibrationAdapterRecord(className: source.text ?? "", adapter: "unsupported-public-api"))
    }

    private func appendCalibration(_ value: Any, identity: AnyObject, order: CalibrationChildOrder,
                                   to snapshot: inout Snapshot,
                                   adapters: inout [CalibrationAdapterRecord]) -> CalibrationControl? {
        let source = calibrationField(String(reflecting: type(of: value)), snapshot: &snapshot)
        let backing: CalibrationControl.Backing
        var adapter: String
        var identifier: String?, role: String?, title: String?, label: String?, enabled: Bool?
        var press = false, children: [Any] = [], malformed = false
        if let accessible = value as? any NSAccessibilityProtocol {
            backing = .modern(accessible)
            adapter = "modern-full-protocol"
            identifier = accessible.accessibilityIdentifier()
            role = accessible.accessibilityRole()?.rawValue
            title = accessible.accessibilityTitle()
            label = accessible.accessibilityLabel()
            enabled = accessible.isAccessibilityEnabled()
            press = true
            switch order {
            case .children: children = accessible.accessibilityChildren() ?? []
            case .navigation:
                children = accessible.accessibilityChildrenInNavigationOrder()?.map { $0 as Any } ?? []
            }
        } else if let object = value as? NSObject, (object as AnyObject).accessibilityRole != nil {
            let dynamic: AnyObject = object
            backing = .dynamicPublic(dynamic)
            adapter = "modern-dynamic-public-methods"
            let publicRole: NSAccessibility.Role? = dynamic.accessibilityRole?()
            role = publicRole?.rawValue
            identifier = dynamic.accessibilityIdentifier?()
            title = dynamic.accessibilityTitle?()
            label = dynamic.accessibilityLabel?()
            enabled = dynamic.isAccessibilityEnabled?()
            if role?.isEmpty != false || enabled == nil { malformed = true }
            press = dynamic.accessibilityPerformPress != nil
            if order == .navigation, let navigation = dynamic.accessibilityChildrenInNavigationOrder {
                children = navigation()?.map { $0 as Any } ?? []
            } else if let descendants = dynamic.accessibilityChildren {
                children = descendants() ?? []
                if order == .navigation { adapter = "modern-dynamic-public-children-fallback" }
            } else { malformed = true }
        } else if let object = value as? NSObject {
            backing = .legacy(object)
            adapter = "legacy-public-informal"
            let advertised = object.accessibilityAttributeNames()
            guard advertised.contains(.role), advertised.count <= nodeLimit else {
                appendUnsupportedCalibration(value, to: &snapshot, adapters: &adapters)
                return nil
            }
            func string(_ attribute: NSAccessibility.Attribute) -> String? {
                guard advertised.contains(attribute), let raw = object.accessibilityAttributeValue(attribute) else { return nil }
                guard let text = raw as? String else { malformed = true; return nil }
                return text
            }
            identifier = string(.identifier)
            role = string(.role)
            title = string(.title)
            label = string(.description)
            if role?.isEmpty != false { malformed = true }
            if advertised.contains(.enabled) {
                if let number = object.accessibilityAttributeValue(.enabled) as? NSNumber,
                   number.doubleValue == 0 || number.doubleValue == 1 {
                    enabled = number.boolValue
                } else { malformed = true }
            }
            let actions = object.accessibilityActionNames()
            if actions.count > nodeLimit { malformed = true }
            press = actions.contains(.press)
            let childAttribute: NSAccessibility.Attribute = .children
            if order == .navigation { adapter = "legacy-public-children-fallback" }
            if advertised.contains(childAttribute), let raw = object.accessibilityAttributeValue(childAttribute) {
                if let array = raw as? [Any] { children = array }
                else { malformed = true }
            }
        } else {
            appendUnsupportedCalibration(value, to: &snapshot, adapters: &adapters)
            return nil
        }
        let clippedID = calibrationField(identifier, snapshot: &snapshot)
        let clippedRole = calibrationField(role, snapshot: &snapshot)
        let clippedTitle = calibrationField(title, snapshot: &snapshot)
        let clippedLabel = calibrationField(label, snapshot: &snapshot)
        snapshot.records.append(Record(className: source.text ?? "", role: clippedRole.text,
            identifier: clippedID.text, title: clippedTitle.text, label: clippedLabel.text, enabled: enabled,
            hidden: (value as? NSView)?.isHiddenOrHasHiddenAncestor, press: press, nativeButton: value is NSButton))
        if malformed { snapshot.unsupportedObjects += 1; adapter += "-malformed" }
        adapters.append(CalibrationAdapterRecord(className: source.text ?? "", adapter: adapter))
        guard !malformed else { return nil }
        return CalibrationControl(identity: identity, backing: backing, identifier: clippedID.text,
            role: clippedRole.text, title: clippedTitle.text, label: clippedLabel.text, enabled: enabled,
            press: press, metadataBounded: source.bounded || clippedID.bounded || clippedRole.bounded
                || clippedTitle.bounded || clippedLabel.bounded, children: children)
    }

    func hasFixtureBody(in root: NSView) -> Bool {
        var count = 0
        func visit(_ view: NSView, depth: Int) -> Bool {
            guard count < nodeLimit else { return false }
            count += 1
            if let text = view as? NSTextView, text.string.contains("Authoritative fixture Comment") {
                return true
            }
            guard depth < depthLimit else { return false }
            return view.subviews.contains { visit($0, depth: depth + 1) }
        }
        return visit(root, depth: 0)
    }

    private func append(_ object: NSObject, to snapshot: inout Snapshot) {
        let accessible = object as? any NSAccessibilityProtocol
        if accessible == nil { snapshot.unsupportedObjects += 1 }
        func bounded(_ value: String?) -> String? {
            guard let value else { return nil }
            var output = "", bytes = 0
            for scalar in value.unicodeScalars {
                let part = String(scalar)
                guard bytes + part.utf8.count <= fieldByteLimit else {
                    snapshot.fieldLimitsReached += 1
                    return output
                }
                output += part
                bytes += part.utf8.count
            }
            return output
        }
        let record = Record(className: bounded(String(reflecting: type(of: object))) ?? "",
            role: bounded(accessible?.accessibilityRole()?.rawValue),
            identifier: bounded(accessible?.accessibilityIdentifier()),
            title: bounded(accessible?.accessibilityTitle()),
            label: bounded(accessible?.accessibilityLabel()),
            enabled: accessible?.isAccessibilityEnabled(),
            hidden: (object as? NSView)?.isHiddenOrHasHiddenAncestor,
            press: object.responds(to: NSSelectorFromString("accessibilityPerformPress")),
            nativeButton: object is NSButton)
        snapshot.records.append(record)
    }
}
