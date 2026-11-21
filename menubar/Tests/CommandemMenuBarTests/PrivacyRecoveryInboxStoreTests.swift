import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Source-only controls for the reviewed privacy recovery design. These use
// owned memory and injected receipts: no provider, support root or owner App.
@MainActor
final class PrivacyRecoveryInboxStoreTests: XCTestCase {
    private final class RecoveryOffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private func episode(_ number: Int = 1, project: String = "privacy-fixture",
                         retention: PrivacyRecoveryDescriptor.Retention = .ephemeral,
                         scope: PrivacyRecoveryDescriptor.Scope = .startup) -> PrivacyRecoveryEpisode {
        .init(descriptor: .init(schemaVersion: 1, id: "pvr-" + String(format: "%024x", number),
              project: project, createdAt: "2026-11-09T12:00:00Z", kind: .blocked,
              scope: scope, auditFailed: false, retention: retention),
              publication: retention == .ephemeral ? .ephemeral : .saved, reason: .none,
              reviewState: .unreviewed, reviewedAt: nil)
    }

    private func row(_ episode: PrivacyRecoveryEpisode, detail: String = "The chat did not start. Exact chat reopening is unavailable.") -> CommandemInbox.Item {
        .init(kind: "blocked", urgency: 68, project: episode.descriptor.project,
              title: "Privacy blocked this request", detail: detail, ref: episode.descriptor.id,
              action: "", url: nil, age: nil, node: nil, notify: false,
              episode: episode.descriptor.id, recovery: episode)
    }

    private func reviewed(_ episode: PrivacyRecoveryEpisode) -> PrivacyRecoveryEpisode {
        .init(descriptor: episode.descriptor, publication: episode.publication, reason: episode.reason,
              reviewState: .reviewed, reviewedAt: "2026-11-09T12:01:00Z")
    }

    private func registration(_ store: PrivacyRecoveryInboxStore,
                              retention: PrivacyRecoveryDescriptor.Retention = .ephemeral)
        throws -> (PrivacyRecoveryInboxStore.LifetimeToken, PrivacyRecoveryInboxStore.Registration) {
        let token = store.openLifetime()
        return (token, try XCTUnwrap(store.register(token, project: "privacy-fixture", retention: retention)))
    }

    private func model(_ store: PrivacyRecoveryInboxStore, defaults: RecoveryMemoryPreferences = .init()) -> CommandemModel {
        CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                       privacyRecoveryInbox: store, synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
    }

    func testHeldMessageOverviewOpensInboxReview() {
        let item = episode()
        let wire = NextItemWire(id: item.descriptor.id, source: "inbox", kind: "blocked",
            project: item.descriptor.project, reason: "A chat input was not sent",
            ref: item.descriptor.id, privacy_recovery: item)
        let needs = NeedsYouBuilder.item(from: wire)
        let overview = OverviewNeed(live: needs)
        XCTAssertEqual(needs.primaryLabel, "Review")
        XCTAssertEqual(overview.actionLabel, "Review")
        XCTAssertEqual(overview.destination, .inboxReview(item.descriptor.id))
        XCTAssertEqual(NeedsYouRoute.route(for: needs), .inboxReview(item.descriptor.id))
    }

    func testHeldMessageNotificationCannotBecomeToolDenial() {
        let item = episode()
        let merged = NotificationCenterView.merge(inbox: [row(item)], approvals: [],
            attention: [], fleet: [], denials: [], updateAvailable: false)
        XCTAssertEqual(merged.count, 1)
        XCTAssertEqual(merged.first?.kind, .review)
        XCTAssertEqual(merged.first?.inboxBlock, .recovery)
        XCTAssertEqual(merged.first?.ref, item.descriptor.id)
        XCTAssertNil(merged.first?.pattern)
    }

    func testReviewFocusWaitsForAnExactRecoveryRow() {
        let first = episode()
        let selected = episode(2)
        let unknown = "pvr-000000000000000000000099"
        XCTAssertNil(InboxView.recoveryFocusIndex(episodeID: selected.descriptor.id, in: [row(first)]))
        XCTAssertEqual(InboxView.recoveryFocusIndex(episodeID: selected.descriptor.id,
                                                    in: [row(first), row(selected)]), 1)
        XCTAssertNil(InboxView.recoveryFocusIndex(episodeID: unknown, in: [row(first), row(selected)]))
    }

    func testHeldMessageBridgeOffersReview() {
        let item = episode()
        let input = BridgeInput(needsYou: [
            NeedsYouItem(id: item.descriptor.id, kind: .blocked, project: item.descriptor.project,
                reason: "A chat input was not sent", ref: item.descriptor.id, isPrivacyRecovery: true),
        ])
        let plan = BridgePlan.plan(input: input, scope: .all)
        let actions = BridgePlan.section(.waiting, in: plan)?.rows.first?.actions
        XCTAssertEqual(actions?.map(\.label), ["Review"])
        XCTAssertEqual(actions?.first?.targetID, item.descriptor.id)
        XCTAssertEqual(BridgeActionMap.effect(verb: .reviewPrivacyRecovery, id: item.descriptor.id, context: .init()),
                       .reviewPrivacyRecovery(item.descriptor.id))
    }

    func testStartupRefusalSurvivesEOFAndInternalStopStartUntilExplicitEnd() throws {
        let store = PrivacyRecoveryInboxStore()
        let (token, first) = try registration(store)
        let e = episode()
        XCTAssertTrue(store.receive(e, item: row(e), registration: first))
        store.retire(first) // EOF/failure/ordinary stop all retire, never purge.
        XCTAssertEqual(store.projection.knownCount, 1)
        let next = try XCTUnwrap(store.register(token, project: "privacy-fixture", retention: .ephemeral))
        XCTAssertEqual(store.projection.knownCount, 1)
        XCTAssertFalse(store.receive(episode(2), item: row(episode(2)), registration: first))
        XCTAssertTrue(store.receive(episode(2), item: row(episode(2)), registration: next))
        store.endLifetime(token) // close/purge/private-to-standard use this edge.
        XCTAssertEqual(store.projection.knownCount, 0)
        XCTAssertFalse(store.receive(e, item: row(e), registration: next))
        XCTAssertNil(store.register(token, project: "privacy-fixture", retention: .standard))
    }

    func testProjectAndPrivateRetentionAreCapturedBeforeStartup() throws {
        let store = PrivacyRecoveryInboxStore()
        let (token, reg) = try registration(store)
        let standard = episode(retention: .standard)
        XCTAssertFalse(store.receive(standard, item: row(standard), registration: reg))
        let other = episode(project: "another-fixture")
        XCTAssertFalse(store.receive(other, item: row(other), registration: reg))
        XCTAssertNotNil(store.coverageWarning(for: token))
        XCTAssertFalse(store.projection.isComplete)
        XCTAssertEqual(store.projection.knownCount, 0)
    }

    func testFailedRefreshKeepsPersistentLastKnownAndEphemeralWithLowerBound() throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        let persistent = row(episode(2, retention: .standard))
        XCTAssertTrue(store.accept(.report(.init(items: [persistent], total: 1))))
        XCTAssertTrue(store.receive(episode(), item: row(episode()), registration: reg))
        XCTAssertEqual(store.projection.knownCount, 2)
        XCTAssertFalse(store.accept(.unavailable))
        XCTAssertEqual(store.projection.knownCount, 2)
        XCTAssertEqual(store.projection.countLabel, "2+")
        XCTAssertNotNil(store.projection.statusText)
        XCTAssertFalse(store.accept(.report(.init(items: [], total: 0, complete: false))))
        XCTAssertEqual(store.projection.items.count, 2)
    }

    func testWireAndPolledStandardEpisodeCountOnceAndConflictsNeverReplace() throws {
        let store = PrivacyRecoveryInboxStore()
        let (token, reg) = try registration(store, retention: .standard)
        let e = episode(retention: .standard)
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        XCTAssertTrue(store.accept(.report(.init(items: [row(e)], total: 1))))
        XCTAssertEqual(store.projection.knownCount, 1)
        let conflict = episode(retention: .standard, scope: .turn)
        XCTAssertFalse(store.receive(conflict, item: row(conflict), registration: reg))
        XCTAssertEqual(store.projection.items.first?.recovery, e)
        XCTAssertEqual(store.coverageWarning(for: token), PrivacyRecoveryInboxStore.conflictWarning)
    }

    func testUnknownStandardReviewSurvivesEmptyCanonicalPollUntilExactStatusReceipt() async throws {
        for wireFirst in [true, false] {
            let store = PrivacyRecoveryInboxStore()
            let (token, reg) = try registration(store, retention: .standard)
            let e = episode(retention: .standard)
            if wireFirst { XCTAssertTrue(store.receive(e, item: row(e), registration: reg)) }
            XCTAssertTrue(store.accept(.report(.init(items: [row(e)], total: 1))))
            let mutation = await store.review(e.descriptor.id) { _ in
                // The worker may have committed before its response is known.
                XCTAssertTrue(store.accept(.report(.init(items: [], total: 0))))
                XCTAssertEqual(store.projection.knownCount, 1, "in-flight review cannot optimistically disappear")
                store.endLifetime(token)
                XCTAssertEqual(store.projection.knownCount, 1, "closing a Standard chat cannot acknowledge an in-flight store mutation")
                return .unresolved
            }
            XCTAssertFalse(mutation)
            XCTAssertTrue(store.accept(.report(.init(items: [], total: 0))))
            XCTAssertEqual(store.projection.items.map(\.ref), [e.descriptor.id],
                           "Inbox omission is not an exact Reviewed receipt, including canonical-only input")
            let unchanged = await store.checkReviewStatus { _ in .confirmed(e) }
            XCTAssertTrue(unchanged)
            XCTAssertFalse(store.mutationUnresolved)
            XCTAssertEqual(store.projection.knownCount, 1, "a newer canonical unreviewed receipt overrides the stale empty Inbox poll")
            _ = await store.review(e.descriptor.id) { _ in .unresolved }
            let status = await store.checkReviewStatus { _ in .confirmed(self.reviewed(e)) }
            XCTAssertTrue(status)
            XCTAssertEqual(store.projection.knownCount, 0)
        }
    }

    func testPersistentRecoveryBindingOppositesKeepLastKnownSnapshotUnavailable() throws {
        let e = episode(retention: .standard)
        let unavailable = PrivacyRecoveryEpisode(descriptor: e.descriptor, publication: .unavailable,
            reason: .busy, reviewState: .unreviewed, reviewedAt: nil)
        var wrongNotify = row(e); wrongNotify.notify = true
        var wrongEpisode = row(e); wrongEpisode.episode = "unbound-identity"
        let wrongKind = CommandemInbox.Item(kind: "run", urgency: 68, project: e.descriptor.project,
            title: "Fixture", detail: nil, ref: e.descriptor.id, action: "", url: nil, age: nil,
            node: nil, notify: false, episode: e.descriptor.id, recovery: e)
        for invalid in [wrongKind, wrongNotify, wrongEpisode, row(unavailable)] {
            let store = PrivacyRecoveryInboxStore()
            let known = row(episode(2, retention: .standard))
            XCTAssertTrue(store.accept(.report(.init(items: [known], total: 1))))
            XCTAssertFalse(store.accept(.report(.init(items: [invalid], total: 1))))
            XCTAssertEqual(store.projection.items, [known])
            XCTAssertEqual(store.projection.health, .unavailable)
        }
    }

    func testReviewedOnlyAcceptsExactGoTransitionAndTombstoneBlocksResurrection() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        let e = episode()
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        let failed = await store.review(e.descriptor.id) { _ in .unavailable }
        XCTAssertFalse(failed)
        XCTAssertEqual(store.projection.knownCount, 1)
        let wrong = await store.review(e.descriptor.id) { _ in .confirmed(self.reviewed(self.episode(2))) }
        XCTAssertFalse(wrong)
        XCTAssertEqual(store.projection.knownCount, 1)
        var supplied: PrivacyRecoveryEpisode?
        let accepted = await store.review(e.descriptor.id) { original in
            supplied = original
            return .confirmed(self.reviewed(original))
        }
        XCTAssertTrue(accepted)
        XCTAssertEqual(supplied, e)
        XCTAssertEqual(store.projection.knownCount, 0)
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        XCTAssertEqual(store.projection.knownCount, 0)
    }

    func testClosingLifetimeWhileReviewIsInFlightCannotResurrect() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (token, reg) = try registration(store)
        let e = episode()
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        let result = await store.review(e.descriptor.id) { original in
            store.endLifetime(token)
            return .confirmed(self.reviewed(original))
        }
        XCTAssertFalse(result)
        XCTAssertEqual(store.projection.knownCount, 0)
        XCTAssertFalse(store.receive(e, item: row(e), registration: reg))
    }

    func testUnknownReviewBlocksDifferentIDsUntilExactExplicitReconciliation() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        for i in 1...2 { XCTAssertTrue(store.receive(episode(i), item: row(episode(i)), registration: reg)) }
        let first = await store.review(episode().descriptor.id) { _ in .unresolved }
        XCTAssertFalse(first)
        var invoked = false
        let second = await store.review(episode(2).descriptor.id) { original in
            invoked = true; return .confirmed(self.reviewed(original))
        }
        XCTAssertFalse(second)
        XCTAssertFalse(invoked)
        XCTAssertFalse(store.reconcileReview(reviewed(episode(2)), workerTerminal: true))
        XCTAssertFalse(store.reconcileReview(reviewed(episode()), workerTerminal: false))
        XCTAssertTrue(store.reconcileReview(reviewed(episode()), workerTerminal: true))
        XCTAssertFalse(store.mutationUnresolved)
        XCTAssertEqual(store.projection.knownCount, 1)
    }

    func testExplicitStatusCheckOfUnchangedCanonicalRecordKeepsNoticeAndAllowsLaterReviewed() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store, retention: .standard)
        let e = episode(retention: .standard)
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        _ = await store.review(e.descriptor.id) { _ in .unresolved }
        let wrong = await store.checkReviewStatus { _ in .confirmed(self.episode(2, retention: .standard)) }
        XCTAssertFalse(wrong)
        XCTAssertTrue(store.mutationUnresolved)
        let stillRunning = await store.checkReviewStatus { _ in .unresolved }
        XCTAssertFalse(stillRunning)
        XCTAssertTrue(store.mutationUnresolved)
        let canonical = await store.checkReviewStatus { original in
            XCTAssertEqual(original, e)
            return .confirmed(e)
        }
        XCTAssertTrue(canonical)
        XCTAssertFalse(store.mutationUnresolved)
        XCTAssertEqual(store.projection.knownCount, 1, "unreviewed confirmation never dismisses the notice")
        let acknowledged = await store.review(e.descriptor.id) { original in .confirmed(self.reviewed(original)) }
        XCTAssertTrue(acknowledged)
        XCTAssertEqual(store.projection.knownCount, 0)
    }

    func testExplicitStatusCheckForClosedPrivateEpochUsesNoDescriptorAndCannotResurrect() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (token, reg) = try registration(store)
        let e = episode()
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        _ = await store.review(e.descriptor.id) { _ in .unresolved }
        store.endLifetime(token)
        XCTAssertNil(store.pendingReviewEpisode)
        let unresolved = await store.checkReviewStatus { _ in .unresolved }
        XCTAssertFalse(unresolved)
        XCTAssertTrue(store.mutationUnresolved)
        let terminal = await store.checkReviewStatus { descriptor in
            XCTAssertNil(descriptor)
            return .closed
        }
        XCTAssertTrue(terminal)
        XCTAssertFalse(store.mutationUnresolved)
        XCTAssertEqual(store.projection.knownCount, 0)
        XCTAssertFalse(store.receive(e, item: row(e), registration: reg))
    }

    func testPerChatAndAppCapsPreserveExistingBlockersAndWarn() throws {
        let store = PrivacyRecoveryInboxStore()
        var tokens: [PrivacyRecoveryInboxStore.LifetimeToken] = []
        for chat in 0..<4 {
            let (token, reg) = try registration(store); tokens.append(token)
            for i in 1...64 {
                let e = episode(chat * 64 + i)
                XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
            }
            let extra = episode(1000 + chat)
            XCTAssertFalse(store.receive(extra, item: row(extra), registration: reg))
            XCTAssertEqual(store.coverageWarning(for: token), PrivacyRecoveryInboxStore.capacityWarning)
        }
        XCTAssertEqual(store.projection.knownCount, 256)
        let (fifth, reg) = try registration(store)
        let e = episode(2000)
        XCTAssertFalse(store.receive(e, item: row(e), registration: reg))
        XCTAssertEqual(store.coverageWarning(for: fifth), PrivacyRecoveryInboxStore.capacityWarning)
        XCTAssertEqual(store.projection.knownCount, 256)
        store.endLifetime(tokens[0])
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        XCTAssertEqual(store.projection.knownCount, 193)
    }

    func testTotalByteCapPreservesEarlierRowsAndDisclosure() throws {
        let store = PrivacyRecoveryInboxStore()
        var admitted = 0
        var nextID = 10000
        var warned = false
        for _ in 0..<5 {
            let (token, reg) = try registration(store)
            for _ in 1...64 {
                let e = episode(nextID); nextID += 1
                if store.receive(e, item: row(e, detail: String(repeating: "d", count: 3700)), registration: reg) { admitted += 1 }
                else { warned = true; break }
            }
            if warned { XCTAssertNotNil(store.coverageWarning(for: token)); break }
        }
        XCTAssertTrue(warned)
        XCTAssertGreaterThan(admitted, 0)
        XCTAssertLessThan(admitted, 256)
        XCTAssertEqual(store.projection.knownCount, admitted)
        XCTAssertFalse(store.projection.isComplete)
    }

    func testInvalidDescriptorAndUnboundPresentationAreNotAdmitted() throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        let invalid = episode(project: String(repeating: "🟢", count: 65))
        XCTAssertFalse(invalid.isValid)
        XCTAssertFalse(episode(project: String(repeating: "<", count: 256)).isValid,
                       "the 1 KiB descriptor cap includes Go's canonical JSON escapes")
        XCTAssertFalse(store.receive(invalid, item: row(invalid), registration: reg))
        XCTAssertFalse(store.receive(episode(), item: nil, registration: reg))
        XCTAssertFalse(store.receive(episode(), item: row(episode(2)), registration: reg))
        XCTAssertEqual(store.projection.knownCount, 0)
    }

    func testReadHealthRejectsNonzeroUnavailableMalformedAndInvalidTotals() {
        for (ok, output) in [(false, #"{"items":[],"total":0}"#),
                             (true, #"{"items":[],"total":0,"complete":false}"#),
                             (true, #"{"items":[],"total":0,"source_health":{"privacy_recovery":"unavailable"}}"#),
                             (true, #"{"items":[],"total":1}"#), (true, "invalid")] {
            let result = CommandemInbox.read(.init(ok: ok, output: output, stderr: "", exitCode: ok ? 0 : 1))
            XCTAssertFalse(result.isComplete)
        }
        XCTAssertTrue(CommandemInbox.read(.init(ok: true, output: #"{"items":[],"total":0}"#,
                                                 stderr: "", exitCode: 0)).isComplete)
    }

    func testIntentSummaryRejectsIncompletePersistentOnlyReports() {
        XCTAssertNil(decodeInboxSummary(Data(#"{"items":[],"total":0,"complete":false}"#.utf8)))
        XCTAssertNil(decodeInboxSummary(Data(#"{"items":[],"total":0,"source_health":{"privacy_recovery":"unavailable"}}"#.utf8)))
        XCTAssertNotNil(decodeInboxSummary(Data(#"{"items":[],"total":0,"complete":true}"#.utf8)))
    }

    func testClosingStandardChatDropsItsOverlayButPreservesCanonicalSavedRow() throws {
        let store = PrivacyRecoveryInboxStore()
        let (token, reg) = try registration(store, retention: .standard)
        let saved = episode(retention: .standard)
        XCTAssertTrue(store.receive(saved, item: row(saved), registration: reg))
        XCTAssertTrue(store.accept(.report(.init(items: [row(saved)], total: 1))))
        store.endLifetime(token)
        XCTAssertEqual(store.projection.items.map(\.ref), [saved.descriptor.id])
        XCTAssertFalse(store.receive(saved, item: row(saved), registration: reg))
    }

    func testWireMirrorRejectsUnknownFieldsAndEncodesRequiredNull() throws {
        let encoded = try JSONEncoder().encode(episode())
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        XCTAssertTrue(object["reviewed_at"] is NSNull)
        XCTAssertEqual(try JSONDecoder().decode(PrivacyRecoveryEpisode.self, from: encoded), episode())
        object["prompt"] = "forbidden"
        XCTAssertThrowsError(try JSONDecoder().decode(PrivacyRecoveryEpisode.self,
            from: JSONSerialization.data(withJSONObject: object)))
    }

    func testOnlyTypedRecoveryGetsReviewedAndDefaultTabUsesMergedCount() throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        let m = model(store); m.reviewTotal = 0
        XCTAssertTrue(store.receive(episode(), item: row(episode()), registration: reg))
        XCTAssertEqual(m.reviewTotal, 0, "Go count retains its persistent-only domain")
        XCTAssertEqual(m.effectiveReviewTotal, 1)
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 0, reviewTotal: m.effectiveReviewTotal,
                                             notificationCount: 0), .inbox)
        let ordinary = InboxFocusedActions.actions(kind: "blocked", isCurrent: { true }, perform: { _ in })
        XCTAssertFalse(ordinary.contains { $0.action.id == .reviewed })
        let typed = InboxFocusedActions.actions(kind: "blocked", recovery: true, isCurrent: { true }, perform: { _ in })
        XCTAssertEqual(typed.map(\.action.id), [.openProject, .reviewed])
        XCTAssertNotEqual(CommandemWindowView.titlebarNotificationKey(count: 1, active: false, complete: true),
                          CommandemWindowView.titlebarNotificationKey(count: 1, active: false, complete: false))
    }

    func testPrivateActivityCannotReachPreferencesNativeAlertsOrNotificationBadge() throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        let defaults = RecoveryMemoryPreferences()
        let m = model(store, defaults: defaults)
        XCTAssertTrue(store.receive(episode(), item: row(episode()), registration: reg))
        let raw = m.notificationCenter.rawItems(model: m)
        XCTAssertEqual(raw.count, 1)
        XCTAssertTrue(raw[0].ephemeralRecovery)
        XCTAssertFalse(raw[0].notify)
        XCTAssertTrue(m.notificationCenter.markSeen(raw).isEmpty)
        m.notificationCenter.reconcileActive(raw)
        XCTAssertTrue(defaults.writes.isEmpty)
        XCTAssertTrue(NotificationCenterStore.nativeAnnouncementCandidates(raw, known: []).isEmpty)
        XCTAssertEqual(m.notificationCenter.count(model: m), 0)
        XCTAssertEqual(m.effectiveReviewTotal, 1)
    }

    func testPrivateProjectionImmediatelyRefreshesModelNotificationCountWithoutPersistence() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        store.accept(.report(.init(items: [], total: 0)))
        let defaults = RecoveryMemoryPreferences()
        let m = model(store, defaults: defaults)
        m.projects = [NotificationCenterTests.attn("privacy-fixture", urgency: 68, suggest: "Fixture needs attention")]
        m.refreshNotificationCount()
        XCTAssertEqual(m.notificationCount, 1, "control: ordinary attention has an actionable notification")
        let e = episode()
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        XCTAssertEqual(m.notificationCount, 0, "private precise row replaces the generic duplicate immediately")
        XCTAssertEqual(m.effectiveReviewTotal, 1)
        let acknowledged = await store.review(e.descriptor.id) { original in .confirmed(self.reviewed(original)) }
        XCTAssertTrue(acknowledged)
        XCTAssertEqual(m.notificationCount, 1, "Reviewed restores the still-live generic attention notification immediately")
        XCTAssertEqual(m.effectiveReviewTotal, 0)
        XCTAssertTrue(defaults.writes.isEmpty)
        XCTAssertTrue(m.notificationCenter.seenObservationKeys.isEmpty)
        XCTAssertTrue(NotificationCenterStore.nativeAnnouncementCandidates(
            [NotifItem(id: e.descriptor.id, kind: .blocked, urgency: 68, project: "privacy-fixture",
                       title: "Fixture", detail: "", age: "", ref: e.descriptor.id, url: nil,
                       node: nil, pattern: nil, notify: false, ephemeralRecovery: true)], known: []).isEmpty)
    }

    func testMountedInboxShowsRefusalReviewedActionAndIncompleteCoverage() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        XCTAssertTrue(store.receive(episode(), item: row(episode()), registration: reg))
        let m = model(store)
        let text = try await mountedText(InboxView(model: m, embedded: true, refreshOnMount: false),
                                         capture: "inbox", realizeLazyContent: true)
        XCTAssertTrue(text.contains("Privacy blocked this request"))
        XCTAssertTrue(text.contains("Reviewed"))
        XCTAssertTrue(text.contains("lower bound"))
        XCTAssertFalse(text.contains("Review inbox is clear"))
    }

    func testRealChatDecoderCapturesStartupRefusalBeforeHelloAndSurvivesStop() throws {
        let store = PrivacyRecoveryInboxStore()
        let chat = CommandemChat()
        chat.bindPrivacyRecoveryInbox(store)
        chat.beginRecoveryStream(project: "privacy-fixture", privacyMode: .incognito)
        XCTAssertFalse(chat.incognitoActive, "startup refusal precedes a successful private hello")
        let old = try XCTUnwrap(chat.recoveryRegistrationForTesting)
        let wire = try event(episode())
        chat.handle(wire, recoveryRegistration: old)
        XCTAssertNotNil(chat.privacyIssue)
        XCTAssertEqual(store.projection.items.map(\.ref), [episode().descriptor.id])
        chat.stop()
        XCTAssertEqual(store.projection.knownCount, 1)
        chat.beginRecoveryStream(project: "privacy-fixture", privacyMode: .incognito)
        chat.handle(try event(episode(2)), recoveryRegistration: old)
        XCTAssertEqual(store.projection.knownCount, 1, "retired reader cannot add a late occurrence")
        chat.handle(try event(episode(2)))
        XCTAssertEqual(store.projection.knownCount, 2)
        chat.beginRecoveryStream(project: "privacy-fixture", privacyMode: .standard)
        XCTAssertEqual(store.projection.knownCount, 0, "private-to-standard closes the private epoch")
        chat.endRecoveryLifetime(reason: "fixture-end")
    }

    func testMalformedOptionalRecoveryPreservesOriginalPrivacyRefusalAndWarns() throws {
        let store = PrivacyRecoveryInboxStore()
        let chat = CommandemChat()
        chat.bindPrivacyRecoveryInbox(store)
        chat.beginRecoveryStream(project: "privacy-fixture", privacyMode: .incognito)
        let bytes = Data(#"{"event":"error","privacy":{"kind":"blocked","phase":"startup","audit_failed":false},"privacy_recovery":"invalid"}"#.utf8)
        chat.handle(bytes)
        XCTAssertNotNil(chat.privacyIssue)
        XCTAssertNil(chat.lastError)
        XCTAssertNotNil(chat.recoveryCoverageWarning)
        XCTAssertEqual(store.projection.knownCount, 0)
        XCTAssertFalse(store.projection.isComplete)
        chat.endRecoveryLifetime(reason: "fixture-end")
    }

    func testOmittedRecoveryAfterIdentityFailureCannotProduceAllClear() throws {
        let store = PrivacyRecoveryInboxStore()
        store.accept(.report(.init(items: [], total: 0)))
        let chat = CommandemChat()
        chat.bindPrivacyRecoveryInbox(store)
        chat.beginRecoveryStream(project: "privacy-fixture", privacyMode: .incognito)
        chat.handle(Data(#"{"event":"error","privacy":{"kind":"blocked","phase":"startup","audit_failed":false}}"#.utf8))
        XCTAssertNotNil(chat.privacyIssue)
        XCTAssertNotNil(chat.recoveryCoverageWarning)
        XCTAssertFalse(store.projection.isComplete)
        chat.endRecoveryLifetime(reason: "fixture-end")
    }

    func testMountedUnknownReviewOffersExplicitStatusCheckWithoutDismissing() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        let e = episode()
        XCTAssertTrue(store.receive(e, item: row(e), registration: reg))
        _ = await store.review(e.descriptor.id) { _ in .unresolved }
        let m = model(store)
        let text = try await mountedText(InboxView(model: m, embedded: true, refreshOnMount: false), capture: "unknown-review")
        XCTAssertTrue(text.contains("Check review status"))
        XCTAssertTrue(text.contains("unknown outcome"))
        XCTAssertEqual(store.projection.knownCount, 1)
    }

    func testMixedOriginEventsUseOneImmutableRecoveryRegardlessOfOrder() throws {
        for phases in [["turn", "steer"], ["steer", "turn"]] {
            let store = PrivacyRecoveryInboxStore()
            let chat = CommandemChat()
            chat.bindPrivacyRecoveryInbox(store)
            chat.beginRecoveryStream(project: "privacy-fixture", privacyMode: .strict)
            let e = episode(scope: .mixed)
            for phase in phases { chat.handle(try event(e, phase: phase)) }
            XCTAssertEqual(store.projection.knownCount, 1)
            XCTAssertEqual(store.projection.items.first?.recovery?.descriptor.scope, .mixed)
            chat.endRecoveryLifetime(reason: "fixture-end")
        }
    }

    func testMountedHomeSummaryAndTabsUseSameMergedLowerBound() async throws {
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        store.accept(.report(.init(items: [row(episode(2, retention: .standard))], total: 1)))
        XCTAssertTrue(store.receive(episode(), item: row(episode()), registration: reg))
        store.accept(.unavailable)
        let m = model(store)
        let text = try await mountedText(VStack {
            InboxWidget(rows: m.effectiveReviewProjection.items, onOpen: {}, onAction: { _ in })
            PrivacyRecoveryReviewSummary(countLabel: m.effectiveReviewCountLabel,
                status: m.effectiveReviewProjection.statusText, onOpen: {})
            NeedsYouTabBar(tab: .constant(.inbox), counts: [.inbox: m.effectiveReviewTotal ?? 0], incomplete: [.inbox])
        }, capture: "home")
        XCTAssertEqual(m.effectiveReviewTotal, 2)
        XCTAssertEqual(NeedsYouCount.badge(pendingApprovals: 0, reviewTotal: m.effectiveReviewTotal), 2)
        XCTAssertEqual(m.notificationCenter.rawItems(model: m).filter { $0.ref.hasPrefix("pvr-") }.count, 2)
        XCTAssertTrue(text.contains("2+"))
        XCTAssertTrue(text.contains("lower bound"))
    }

    // Canonical-shaped synthetic text transcribed from Go ProjectItem's
    // review-required/private branches. This is not an actual producer wire receipt.
    func testMountedLongRecoveryDetailReadabilityCapture() async throws {
        let detail = "Privacy prevented this input from being sent."
            + " Review the project's Privacy settings before choosing how to continue."
            + " This notice lasts only for this private chat."
            + " The exact chat is unavailable here; Open project to continue."
            + " Reviewed only dismisses this notice and grants no permission."
        let e = PrivacyRecoveryEpisode(descriptor: .init(schemaVersion: 1,
            id: "pvr-000000000000000000000001", project: "privacy-fixture",
            createdAt: "2026-11-09T12:00:00Z", kind: .reviewRequired, scope: .startup,
            auditFailed: false, retention: .ephemeral), publication: .ephemeral,
            reason: .none, reviewState: .unreviewed, reviewedAt: nil)
        let store = PrivacyRecoveryInboxStore()
        let (_, reg) = try registration(store)
        // The identical long string on an untyped row is the one-line opposite.
        let ordinary = CommandemInbox.Item(kind: "run", urgency: 45, project: "ordinary-fixture",
            title: "Ordinary row layout control", detail: detail, ref: "ordinary-detail-control",
            action: "", url: nil, age: nil, node: nil, notify: false)
        XCTAssertTrue(store.accept(.report(.init(items: [ordinary], total: 1))))
        XCTAssertTrue(store.receive(e, item: row(e, detail: detail), registration: reg))
        XCTAssertEqual(store.projection.items.count, 2)
        // Pixel receipts grade readability separately. AX text cannot prove pixels.
        _ = try await mountedText(InboxView(model: model(store), embedded: true, refreshOnMount: false),
                                  capture: "long-detail")
    }

    private func event(_ episode: PrivacyRecoveryEpisode, phase: String = "startup") throws -> Data {
        let object = try JSONSerialization.jsonObject(with: JSONEncoder().encode(episode))
        return try JSONSerialization.data(withJSONObject: [
            "event": phase == "steer" ? "steer_failed" : "error",
            "privacy": ["kind": "blocked", "phase": phase, "audit_failed": false],
            "privacy_recovery": object,
            "privacy_recovery_item": ["kind": "blocked", "urgency": 68,
                "project": episode.descriptor.project, "title": "Privacy blocked this request",
                "detail": "The input was not sent. Exact chat reopening is unavailable.",
                "ref": episode.descriptor.id, "action": "", "notify": false,
                "episode": episode.descriptor.id, "privacy_recovery": object]
        ])
    }

    // The completed stock comparison reached ScrollView fields through the
    // owned host's public hit-test route after drawing; traversal still missed
    // them. This supplements only the fixed Inbox fixture, with no UI input.
    private func scopedInboxHitText(host: NSView, window: NSWindow) throws -> String {
        func invalid(_ detail: String) throws -> Never {
            XCTFail("INSTRUMENT_INVALID: scoped Inbox AX " + detail)
            throw NSError(domain: "PrivacyRecoveryScopedAX", code: 1)
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        func check() throws {
            guard ProcessInfo.processInfo.systemUptime <= deadline else { try invalid("deadline") }
            guard host.window === window, window.contentView === host,
                  host.bounds == NSRect(x: 0, y: 0, width: 720, height: 600),
                  window.frame == NSRect(x: -10000, y: -10000, width: 720, height: 600),
                  window.isVisible, !window.canBecomeKey, !window.canBecomeMain,
                  !window.isKeyWindow, !window.isMainWindow else { try invalid("owned host posture") }
            let screens = NSScreen.screens
            guard !screens.isEmpty, screens.count <= 32,
                  screens.allSatisfy({ !window.frame.intersects($0.frame) }) else {
                try invalid("host must remain outside every display")
            }
        }
        try check()
        // Keep ordinary hooks independent of the optional capture directory.
        // Draw into an owned in-memory bitmap before sampling the same host.
        host.layoutSubtreeIfNeeded()
        host.displayIfNeeded()
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        try check()
        var pending: [(NSObject, String)] = [], queries = 0, edges = 0
        for row in 0..<60 {
            for column in 0..<20 {
                try check()
                let local = NSPoint(x: CGFloat(18 + 36 * column), y: CGFloat(5 + 10 * row))
                let screen = NSAccessibility.screenPoint(fromView: host, point: local)
                let screenRect = NSAccessibility.screenRect(fromView: host, rect: host.bounds)
                guard host.bounds.contains(local), screenRect.size == host.bounds.size,
                      screenRect.contains(screen) else { try invalid("point escaped owned viewport") }
                let hit = host.accessibilityHitTest(screen)
                queries += 1
                if let hit = hit as? NSObject { pending.append((hit, "hit(\(column),\(row))")) }
                try check()
            }
        }
        edges = pending.count
        var seen = Set<ObjectIdentifier>(), fields: [String] = [], bytes = 0
        var getters = queries, logged = 0
        func append(_ array: NSArray, from origin: String) throws {
            try check()
            guard array.count <= 4096 - edges else { try invalid("aggregate edge budget") }
            edges += array.count
            for index in 0..<array.count {
                if let child = array.object(at: index) as? NSObject { pending.append((child, origin)) }
            }
            guard pending.count <= 4096 else { try invalid("pending budget") }
        }
        while let (node, origin) = pending.popLast() {
            try check()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            guard seen.count <= 512 else { try invalid("node budget") }
            if let view = node as? NSView, view.window !== window { try invalid("foreign native view") }
            for name in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                try check()
                let selector = NSSelectorFromString(name)
                guard node.responds(to: selector) else { continue }
                getters += 1
                guard getters <= 8192 else { try invalid("getter budget") }
                let raw = node.perform(selector)?.takeUnretainedValue()
                let text = (raw as? String) ?? (raw as? NSAttributedString)?.string
                if let text {
                    guard text.utf8.count <= 4096, bytes + text.utf8.count <= 65536,
                          fields.count < 2048 else { try invalid("text budget") }
                    bytes += text.utf8.count
                    fields.append(text)
                    if logged < 64 {
                        print("PRIVACY_RECOVERY_SCOPED_AX origin=\(origin) class=\(type(of: node)) getter=\(name) type=\(raw.map { String(describing: type(of: $0)) } ?? "nil") text=\(String(text.prefix(160)))")
                        logged += 1
                    }
                }
            }
            for name in ["accessibilityChildren", "accessibilityContents", "accessibilityChildrenInNavigationOrder"] {
                try check()
                let selector = NSSelectorFromString(name)
                guard node.responds(to: selector) else { continue }
                getters += 1
                guard getters <= 8192 else { try invalid("getter budget") }
                let raw = node.perform(selector)?.takeUnretainedValue()
                guard raw == nil || raw is NSArray else { try invalid("array shape") }
                if let children = raw as? NSArray { try append(children, from: String((origin + "/" + name).prefix(160))) }
            }
            if let view = node as? NSView { try append(view.subviews as NSArray, from: String((origin + "/subviews").prefix(160))) }
        }
        try check()
        let result = fields.joined(separator: "\n")
        guard queries == 1200, fields.contains("1+"), result.contains("lower bound"),
              !result.contains("PRIVACY_RECOVERY_ABSENT_SCOPED_SENTINEL_9E4A") else {
            try invalid("count/status positive or absent-sentinel control")
        }
        print("PRIVACY_RECOVERY_SCOPED_AX_SUMMARY queries=\(queries) nodes=\(seen.count) edges=\(edges) getters=\(getters) fields=\(fields.count) bytes=\(bytes) controls=pass")
        return result
    }

    private func mountedText<V: View>(_ view: V, capture: String? = nil,
                                      realizeLazyContent: Bool = false) async throws -> String {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: view.environment(\.accessibilityEnabled, true)
            .background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 720, height: 600)
        let window = RecoveryOffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 720, height: 600),
                                             styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        if realizeLazyContent {
            // Allow the owned host's lazy ScrollView AX children to realize.
            // The non-key/non-main subclass pins visibility far offscreen;
            // this never orders, activates or focuses an owner window.
            guard window.frame.origin == NSPoint(x: -10000, y: -10000),
                  !window.canBecomeKey, !window.canBecomeMain else {
                XCTFail("INSTRUMENT_INVALID: lazy AX host must remain nonactivating and far offscreen")
                throw NSError(domain: "PrivacyRecoveryFixture", code: 1)
            }
            window.setIsVisible(true)
        }
        host.layoutSubtreeIfNeeded()
        // One bounded actor yield lets AppKit/SwiftUI process the visibility
        // change. No condition polling or repeated sleep/retry is performed.
        try await Task.sleep(nanoseconds: 100_000_000)
        host.layoutSubtreeIfNeeded()
        var pending: [NSObject] = [host], seen: Set<ObjectIdentifier> = [], text: [String] = []
        while !pending.isEmpty, seen.count < 4096 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            // SwiftUI virtual AX elements need modern getters; the legacy
            // value/children API alone can omit visibly rendered content.
            // Match the existing ChatPrivacyIssueBannerTests observer pattern.
            if let accessible = node as? any NSAccessibilityProtocol {
                text += [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                         accessible.accessibilityValue() as? String].compactMap { $0 }
                for children in [accessible.accessibilityChildren(), accessible.accessibilityContents(),
                                 accessible.accessibilityChildrenInNavigationOrder()] {
                    pending += (children ?? []).prefix(4096).compactMap { $0 as? NSObject }
                }
            } else {
                let dynamic: AnyObject = node
                text += [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()].compactMap { $0 }
                let selector = NSSelectorFromString("accessibilityValue")
                let value = node.responds(to: selector)
                    ? node.perform(selector)?.takeUnretainedValue() : nil
                if let value = value as? String { text.append(value) }
                if let value = value as? NSAttributedString { text.append(value.string) }
                pending += (dynamic.accessibilityChildren?() ?? []).prefix(4096).compactMap { $0 as? NSObject }
            }
            // Retain legacy/native routes alongside the modern virtual tree.
            for key in [NSAccessibility.Attribute.value, .title, .description] {
                if let value = node.accessibilityAttributeValue(key) as? String { text.append(value) }
            }
            if let field = node as? NSTextField { text.append(field.stringValue) }
            if let field = node as? NSTextView { text.append(field.string) }
            for key in [NSAccessibility.Attribute.children, .contents] {
                if let children = node.accessibilityAttributeValue(key) as? NSArray {
                    for index in 0..<min(children.count, 4096) {
                        if let child = children.object(at: index) as? NSObject { pending.append(child) }
                    }
                }
            }
            if let view = node as? NSView { pending += view.subviews }
        }
        let observedText = text.joined(separator: "\n")
        print("PRIVACY_RECOVERY_AX capture=\(capture ?? "unnamed") nodes=\(seen.count) fields=\(text.count) pending=\(pending.count) text=\(String(observedText.prefix(2048)))")
        XCTAssertTrue(pending.isEmpty)
        if realizeLazyContent {
            XCTAssertTrue(window.isVisible)
            XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
            XCTAssertEqual(host.bounds.size, NSSize(width: 720, height: 600))
        } else {
            XCTAssertFalse(window.isVisible)
        }
        XCTAssertFalse(window.canBecomeKey)
        XCTAssertFalse(window.canBecomeMain)
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertFalse(window.isMainWindow)
        print("PRIVACY_RECOVERY_HOST capture=\(capture ?? "unnamed") visible=\(window.isVisible) key=\(window.isKeyWindow) main=\(window.isMainWindow) frame=\(window.frame) bounds=\(host.bounds)")
        if let capture, let directory = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_RECOVERY_RENDER_DIR"] {
            // Explicit opt-in only. The owning harness creates this private
            // directory; tests neither create it nor follow a substituted leaf.
            let root = URL(fileURLWithPath: directory)
            var info = stat()
            guard directory.hasPrefix("/"), root.standardizedFileURL.path == directory,
                  lstat(directory, &info) == 0, (info.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR),
                  info.st_uid == getuid(), (info.st_mode & 0o077) == 0 else {
                XCTFail("Render output requires an existing private owned directory")
                throw CocoaError(.fileWriteNoPermission)
            }
            for (name, appearance) in [("light", NSAppearance.Name.aqua), ("dark", .darkAqua)] {
                host.appearance = NSAppearance(named: appearance)
                try await Task.sleep(nanoseconds: 50_000_000)
                host.layoutSubtreeIfNeeded()
                host.displayIfNeeded()
                let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                host.cacheDisplay(in: host.bounds, to: bitmap)
                let bytes = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                XCTAssertGreaterThan(bytes.count, 100)
                try bytes.write(to: root.appendingPathComponent("privacy-recovery-\(capture)-\(name).png"), options: .withoutOverwriting)
            }
        }
        var supplementalText = ""
        if realizeLazyContent { supplementalText = try scopedInboxHitText(host: host, window: window) }
        return [observedText, supplementalText].joined(separator: "\n")
    }
}

private final class RecoveryMemoryPreferences: NotificationPreferenceStore {
    private var values: [String: Any] = [:]
    private(set) var writes: [String] = []
    func object(forKey key: String) -> Any? { values[key] }
    func string(forKey key: String) -> String? { values[key] as? String }
    func bool(forKey key: String) -> Bool { values[key] as? Bool ?? false }
    func set(_ value: Any?, forKey key: String) { writes.append(key); values[key] = value }
}
