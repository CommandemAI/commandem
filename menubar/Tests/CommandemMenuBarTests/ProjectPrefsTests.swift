import XCTest
@testable import CommandemMenuBar

/// Renaming a project must carry its app-side, name-keyed prefs with it.
/// The owner hit the gap directly: "after renaming a pinned project it's no
/// longer pinned." These pin the three ways the migration can go wrong.
final class ProjectPrefsTests: XCTestCase {
    private var suite: UserDefaults!
    private var suiteName: String!

    override func setUp() {
        super.setUp()
        // ISOLATION: this used to be a FIXED suite name shared by every
        // `swift test` process on the machine -- a real collision under
        // parallel/concurrent runs, not merely a style nit. UUID-qualified
        // like every other isolated suite in this target.
        suiteName = "commandem-project-prefs-test-\(UUID().uuidString)"
        suite = ScratchDefaults(suiteName: suiteName)
    }
    override func tearDown() {
        suite.removePersistentDomain(forName: suiteName)
        suite = nil
        super.tearDown()
    }

    func testPinnedProjectStaysPinnedAcrossRename() {
        suite.set("alpha\nbeta", forKey: "commandem.pinnedProjects")
        ProjectPrefs.rename(from: "beta", to: "gamma", in: suite)
        XCTAssertEqual(suite.string(forKey: "commandem.pinnedProjects"), "alpha\ngamma")
    }

    /// homeOrder is a SEQUENCE. Reusing the set-based serializer would sort it
    /// and silently rearrange the user's home layout.
    func testHomeOrderKeepsItsOrder() {
        suite.set("zeta\nalpha\nmid", forKey: "commandem.homeOrder")
        ProjectPrefs.rename(from: "alpha", to: "omega", in: suite)
        XCTAssertEqual(suite.string(forKey: "commandem.homeOrder"), "zeta\nomega\nmid")
    }

    /// Renaming onto a name already present must not leave it listed twice.
    func testRenameOntoExistingNameDeduplicates() {
        suite.set("alpha\nbeta", forKey: "commandem.pinnedProjects")
        ProjectPrefs.rename(from: "alpha", to: "beta", in: suite)
        XCTAssertEqual(suite.string(forKey: "commandem.pinnedProjects"), "beta")
    }

    func testScalarSelectionKeysFollowTheRename() {
        suite.set("alpha", forKey: "commandem.lastProject")
        suite.set("other", forKey: "commandem.lastSecondary")
        ProjectPrefs.rename(from: "alpha", to: "omega", in: suite)
        XCTAssertEqual(suite.string(forKey: "commandem.lastProject"), "omega")
        XCTAssertEqual(suite.string(forKey: "commandem.lastSecondary"), "other")
    }

    /// The Go rename verb migrates these SAME keys (internal/appprefs) for a
    /// rename typed at the CLI. Two implementations of one migration is the
    /// shape that drifts, so both sides assert contract/vocab.json: add a
    /// name-keyed pref on one side and forget the other, and a test fails
    /// instead of a user silently losing their pin.
    func testKeyListsMatchTheSharedContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let data = try Data(contentsOf: url)
        let root = try XCTUnwrap(try JSONSerialization.jsonObject(with: data) as? [String: Any])
        let prefs = try XCTUnwrap(root["project_name_prefs"] as? [String: Any])
        XCTAssertEqual(prefs["list_keys"] as? [String], ProjectPrefs.listKeys,
                       "ProjectPrefs.listKeys drifted from contract/vocab.json")
        XCTAssertEqual(prefs["scalar_keys"] as? [String], ProjectPrefs.scalarKeys,
                       "ProjectPrefs.scalarKeys drifted from contract/vocab.json")
    }

    func testUnrelatedAndNoOpRenamesLeaveStateAlone() {
        suite.set("alpha\nbeta", forKey: "commandem.pinnedProjects")
        ProjectPrefs.rename(from: "alpha", to: "alpha", in: suite)
        ProjectPrefs.rename(from: "", to: "x", in: suite)
        ProjectPrefs.rename(from: "nothere", to: "x", in: suite)
        XCTAssertEqual(suite.string(forKey: "commandem.pinnedProjects"), "alpha\nbeta")
    }
}

/// A SwiftUI Menu builds its content eagerly and each item costs an uncached
/// accessibility-label resolution. This project had 82 session files, and
/// building all of them wedged main for 5.5s (views=none -- no body evals, so
/// every render-storm tier was blind to it). Pin the bound.
final class SessionMenuBoundTests: XCTestCase {
    func testResumeMenuIsBounded() {
        XCTAssertLessThanOrEqual(ComposerControlsCluster.menuSessionCap, 20,
                                 "an eager Menu must stay small; the History tab holds the rest")
        XCTAssertGreaterThan(ComposerControlsCluster.menuSessionCap, 4,
                             "too small to be a useful resume list")
    }
}

/// The composer cluster's Equatable must ignore the session fields that TICK
/// during streaming (messages, lastActivity) -- full equality made every
/// count tick rebuild the composer's eager pop-up Menus with per-item AX
/// resolution (the 2026-08-12 idle wedge). Structure changes must still
/// re-render.
final class SessionsMenuIdentityTests: XCTestCase {
    private func info(_ id: String, title: String?, msgs: Int) -> CommandemSessions.SessionInfo {
        .init(id: id, title: title, lastActivity: "2026-08-12", messages: msgs, path: "/tmp/x")
    }
    func testTickingMessageCountDoesNotReRender() {
        let a = [info("s1", title: "fix bug", msgs: 10)]
        let b = [info("s1", title: "fix bug", msgs: 11)]
        XCTAssertTrue(ComposerControlsCluster.sessionsMenuIdentity(a, b))
    }
    func testMembershipOrderAndTitleChangesDoReRender() {
        let a = [info("s1", title: "fix bug", msgs: 10), info("s2", title: nil, msgs: 3)]
        XCTAssertFalse(ComposerControlsCluster.sessionsMenuIdentity(a, [a[1], a[0]]))
        XCTAssertFalse(ComposerControlsCluster.sessionsMenuIdentity(a, Array(a.prefix(1))))
        XCTAssertFalse(ComposerControlsCluster.sessionsMenuIdentity(
            a, [info("s1", title: "renamed", msgs: 10), a[1]]))
    }
}
