import XCTest
@testable import CommandemMenuBar

@MainActor
final class SettingsFileEditSessionsTests: XCTestCase {
    @MainActor private final class Session: SettingsFileRetainedSession {
        var hasRecoverableDraft = false
        var text = "synthetic saved"
        var error: String?
    }
    private var first: SettingsFileEditSource { SettingsFileEditSource(admittedPath: "/synthetic/settings.toml")! }
    private var second: SettingsFileEditSource { SettingsFileEditSource(admittedPath: "/synthetic-other/settings.toml")! }
    func testDirtyDraftAndFailureSurviveCloseReopenWithoutCLI() throws {
        let owner = SettingsFileEditSessions(), session = Session()
        let lease = try owner.acquire(source: first) { session }
        session.text = "unpublished draft"; session.error = "Synthetic failure"; session.hasRecoverableDraft = true
        lease.release()
        XCTAssertEqual(owner.retainedSourceCount, 1)
        let reopened: SettingsFileEditSessions.Lease<Session>? = try owner.resumeRetained()
        XCTAssertTrue(reopened?.session === session)
        XCTAssertEqual(reopened?.session?.text, "unpublished draft")
        XCTAssertEqual(reopened?.session?.error, "Synthetic failure")
        reopened?.release()
    }
    func testSameSourceSharesExactSessionAndTwoOwnersAreIsolated() throws {
        let owner = SettingsFileEditSessions(), other = SettingsFileEditSessions()
        let original = Session()
        let a = try owner.acquire(source: first) { original }
        let b: SettingsFileEditSessions.Lease<Session> = try owner.acquire(source: first) { XCTFail("Must reuse"); return Session() }
        XCTAssertTrue(a.session === b.session)
        let isolated = try other.acquire(source: first) { Session() }
        XCTAssertFalse(a.session === isolated.session)
        a.release(); b.release(); isolated.release()
        XCTAssertEqual(owner.retainedSourceCount, 0)
    }
    func testDifferentSourceCannotEvictDirtyOrMountedSession() throws {
        let owner = SettingsFileEditSessions(), original = Session()
        let lease = try owner.acquire(source: first) { original }
        XCTAssertThrowsError(try owner.acquire(source: second) { Session() })
        original.hasRecoverableDraft = true; lease.release()
        XCTAssertThrowsError(try owner.acquire(source: second) { Session() })
        let resumed: SettingsFileEditSessions.Lease<Session>? = try owner.resumeRetained()
        XCTAssertTrue(resumed?.session === original); XCTAssertEqual(owner.retainedSourceCount, 1)
        resumed?.release()
    }
    func testCleanClosedSessionCanReleaseAndRepeatedReleaseIsHarmless() throws {
        let owner = SettingsFileEditSessions()
        let old = try owner.acquire(source: first) { Session() }
        old.release(); old.release()
        XCTAssertEqual(owner.retainedSourceCount, 0); XCTAssertNil(old.session)
        let fresh = try owner.acquire(source: second) { Session() }
        old.release()
        XCTAssertEqual(owner.retainedSourceCount, 1); XCTAssertNotNil(fresh.session)
        fresh.release()
    }
    func testResumeRetiresSessionThatBecameCleanAfterLastRelease() throws {
        let owner = SettingsFileEditSessions(), original = Session()
        original.hasRecoverableDraft = true // Writer remains in flight at close.
        let closed = try owner.acquire(source: first) { original }
        closed.release()
        XCTAssertEqual(owner.retainedSourceCount, 1)
        original.hasRecoverableDraft = false // Controlled late completion.
        let resumed: SettingsFileEditSessions.Lease<Session>? = try owner.resumeRetained()
        XCTAssertNil(resumed, "CLEAN_UNMOUNTED_CACHE_REUSED: loader must refetch instead")
        XCTAssertEqual(owner.retainedSourceCount, 0)
    }
    func testAcquireSameSourceRefetchesAfterLateWriterCompletion() throws {
        let owner = SettingsFileEditSessions(), original = Session(), fresh = Session()
        original.hasRecoverableDraft = true
        let closed = try owner.acquire(source: first) { original }
        closed.release()
        original.hasRecoverableDraft = false
        var factories = 0
        let reopened = try owner.acquire(source: first) { factories += 1; return fresh }
        XCTAssertEqual(factories, 1, "CLEAN_UNMOUNTED_CACHE_REUSED: new source load must run")
        XCTAssertTrue(reopened.session === fresh)
        XCTAssertFalse(reopened.session === original)
        reopened.release()
    }
    func testMountedCleanSessionStillSharesExactInstalledOwner() throws {
        let owner = SettingsFileEditSessions(), original = Session()
        original.hasRecoverableDraft = true
        let mounted = try owner.acquire(source: first) { original }
        original.hasRecoverableDraft = false
        let resumed: SettingsFileEditSessions.Lease<Session>? = try owner.resumeRetained()
        XCTAssertTrue(resumed?.session === original)
        let acquired: SettingsFileEditSessions.Lease<Session> = try owner.acquire(source: first) {
            XCTFail("A mounted installed owner must not be replaced"); return Session()
        }
        XCTAssertTrue(acquired.session === original)
        mounted.release(); resumed?.release(); acquired.release()
        XCTAssertEqual(owner.retainedSourceCount, 0)
    }

    private enum FactoryFailure: Error { case synthetic }
    func testLateCleanRetirementThenFactoryFailureLeavesNoOldCache() throws {
        let owner = SettingsFileEditSessions(), original = Session()
        original.hasRecoverableDraft = true
        let closed = try owner.acquire(source: first) { original }
        closed.release()
        original.hasRecoverableDraft = false
        var factories = 0
        XCTAssertThrowsError(try owner.acquire(source: first, make: { () throws -> Session in
            factories += 1; throw FactoryFailure.synthetic
        })) { XCTAssertTrue($0 is FactoryFailure) }
        XCTAssertEqual(factories, 1)
        XCTAssertEqual(owner.retainedSourceCount, 0, "Failed fresh load must not fall back to stale clean cache")
        let resumed: SettingsFileEditSessions.Lease<Session>? = try owner.resumeRetained()
        XCTAssertNil(resumed)
    }
    func testDirtyRetainedSourceRefusesReplacementBeforeFactoryFailureAndPreservesDraft() throws {
        let owner = SettingsFileEditSessions(), original = Session()
        original.hasRecoverableDraft = true; original.text = "unpublished draft"
        let closed = try owner.acquire(source: first) { original }
        closed.release()
        var factories = 0
        XCTAssertThrowsError(try owner.acquire(source: second, make: { () throws -> Session in
            factories += 1; throw FactoryFailure.synthetic
        })) {
            guard case SettingsFileEditSessions.AdmissionFailure.retainedDifferentSource = $0 else {
                return XCTFail("Dirty source must refuse before evaluating replacement factory")
            }
        }
        XCTAssertEqual(factories, 0); XCTAssertEqual(owner.retainedSourceCount, 1)
        let resumed: SettingsFileEditSessions.Lease<Session>? = try owner.resumeRetained()
        XCTAssertTrue(resumed?.session === original); XCTAssertEqual(resumed?.session?.text, "unpublished draft")
        resumed?.release()
    }

}
