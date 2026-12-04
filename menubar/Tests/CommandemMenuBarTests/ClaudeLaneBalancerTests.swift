import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ClaudeLaneBalancerTests: XCTestCase {
    private func sub(_ name: String) -> AgentAccountProfiles.Account {
        .init(name: name, managed: true, productFamily: "consumer")
    }
    private func credits(_ name: String) -> AgentAccountProfiles.Account {
        .init(name: name, managed: true, productFamily: "commercial")
    }

    /// An API-credit account is never a candidate, whatever its name or how
    /// few lanes it carries.
    func testACreditsAccountIsNeverRoutedTo() {
        let loads = [load("A", 3), load("B", 1), load("console", 0)]
        let accounts = [sub("A"), sub("B"), credits("console")]
        let candidates = ClaudeLaneBalancer.subscriptionCandidates(loads: loads, accounts: accounts)
        XCTAssertEqual(candidates, ["A", "B"])
        XCTAssertEqual(ClaudeLaneBalancer.pick(candidates: candidates, loads: loads), "B")
        // Control: the family decides, not the name. A subscription account
        // called "console" is a candidate, and a credits account called "A" is not.
        let swapped = ClaudeLaneBalancer.subscriptionCandidates(
            loads: [load("A", 0), load("console", 1)], accounts: [credits("A"), sub("console")])
        XCTAssertEqual(swapped, ["console"])
    }

    func testAnAccountWithUnknownFamilyIsNotACandidate() {
        let loads = [load("A", 3), load("B", 0)]
        let accounts: [AgentAccountProfiles.Account] = [sub("A"), .init(name: "B", managed: true)]
        XCTAssertEqual(ClaudeLaneBalancer.subscriptionCandidates(loads: loads, accounts: accounts), ["A"])
    }

    private func load(_ name: String, _ lanes: Int?, login: String? = nil, billing: String? = nil) -> AccountLaneLoad {
        AccountLaneLoad(name: name, liveLanes: lanes, sameLogin: login, billingKind: billing)
    }

    /// The sign-in's billing_kind outranks stale product_family metadata:
    /// console still says "consumer" there, but its fleet row says api_credits.
    func testAnApiCreditsBillingKindExcludesAnAccountWhoseMetadataSaysConsumer() {
        let loads = [load("A", 3, billing: "subscription"), load("B", 2, billing: "subscription"),
                     load("console", 0, billing: "api_credits")]
        let accounts = [sub("A"), sub("B"), sub("console")]
        let candidates = ClaudeLaneBalancer.subscriptionCandidates(loads: loads, accounts: accounts)
        XCTAssertEqual(candidates, ["A", "B"])
        XCTAssertEqual(ClaudeLaneBalancer.pick(candidates: candidates, loads: loads), "B")
    }

    /// No billing_kind: a candidate only when the metadata says consumer.
    func testAMissingBillingKindFallsBackToProductFamily() {
        let loads = [load("A", 3), load("B", 0), load("C", 0)]
        let accounts: [AgentAccountProfiles.Account] = [sub("A"), credits("B"), .init(name: "C", managed: true)]
        XCTAssertEqual(ClaudeLaneBalancer.subscriptionCandidates(loads: loads, accounts: accounts), ["A"])
    }

    /// A reported subscription is a candidate even before metadata says so.
    func testASubscriptionBillingKindIsACandidateWithoutMetadata() {
        let loads = [load("A", 3, billing: "subscription"), load("B", 0, billing: "subscription")]
        let accounts: [AgentAccountProfiles.Account] = [.init(name: "A", managed: true), .init(name: "B", managed: true)]
        XCTAssertEqual(ClaudeLaneBalancer.subscriptionCandidates(loads: loads, accounts: accounts), ["A", "B"])
    }

    func testReadsBillingKindsFromTheFleetRows() {
        let fleet = #"{"rows":[{"provider":"claude","account":"A","kind":"subscription","billing_kind":"subscription"},{"provider":"anthropic","account":"console","kind":"api","billing_kind":"api_credits"},{"provider":"claude","account":"B","kind":"subscription"},{"provider":"codex","account":"X","billing_kind":"subscription"}]}"#
        let kinds = ClaudeLaneBalancer.billingKinds(fromFleetJSON: Data(fleet.utf8))
        XCTAssertEqual(kinds, ["A": "subscription", "console": "api_credits"])
        let labeled = ClaudeLaneBalancer.labeled([load("A", 1), load("B", 1), load("console", 0)], groups: [], billing: kinds)
        XCTAssertEqual(labeled.map(\.billingKind), ["subscription", nil, "api_credits"])
    }

    func testThreeLanesOnAAndOneOnBPicksB() {
        let loads = [load("A", 3), load("B", 1)]
        XCTAssertEqual(ClaudeLaneBalancer.pick(candidates: ["A", "B"], loads: loads), "B")
    }

    func testTiesKeepTheEarlierCandidate() {
        let loads = [load("A", 2), load("B", 2)]
        XCTAssertEqual(ClaudeLaneBalancer.pick(candidates: ["A", "B"], loads: loads), "A")
    }

    func testADuplicateLoginCountsAsOneAccount() {
        // default and console are one login with 3 lanes in all; share has 2.
        // Counted separately, console (0 lanes) would win and the new lane
        // would land on the login that already carries 3.
        let loads = [load("default", 3, login: "f1"), load("console", 0, login: "f1"), load("share", 2)]
        XCTAssertEqual(ClaudeLaneBalancer.pick(candidates: ["default", "console", "share"], loads: loads), "share")
    }

    func testADuplicatePairIsRepresentedByItsFirstMember() {
        let loads = [load("default", 1, login: "f1"), load("console", 0, login: "f1"), load("share", 5)]
        XCTAssertEqual(ClaudeLaneBalancer.pick(candidates: ["default", "console", "share"], loads: loads), "default")
    }

    func testAnUnknownLaneCountDeclinesToBalance() {
        XCTAssertNil(ClaudeLaneBalancer.pick(candidates: ["A", "B"], loads: [load("A", 3), load("B", nil)]))
        XCTAssertNil(ClaudeLaneBalancer.pick(candidates: [], loads: []))
    }

    func testDecodesTheCapacityReport() throws {
        let json = #"{"capacity":{"accounts":[{"provider":"claude","account":"A","live_lanes":3},{"provider":"claude","account":"B","live_lanes":1},{"provider":"codex","account":"X","live_lanes":0}]}}"#
        let got = try XCTUnwrap(ClaudeLaneBalancer.loads(fromCapacityJSON: Data(json.utf8), provider: "claude"))
        XCTAssertEqual(got, [load("A", 3), load("B", 1)])
        let fleet = #"{"same_account":[{"provider":"claude","accounts":["B","console"],"fingerprint":"x"},{"provider":"codex","accounts":["A","B"]}]}"#
        let groups = ClaudeLaneBalancer.sameLoginGroups(fromFleetJSON: Data(fleet.utf8), provider: "claude")
        XCTAssertEqual(groups, [["B", "console"]])
        let labeled = ClaudeLaneBalancer.labeled([load("A", 3), load("B", 1), load("console", 0)], groups: groups)
        XCTAssertEqual(labeled.map(\.sameLogin), [nil, "group0", "group0"])
    }

    // MARK: the account a new chat actually resolves to

    @MainActor private final class Scene {
        let suite = "lane-balance-" + UUID().uuidString
        let defaults: UserDefaults
        let previous: UserDefaults?
        let project = "lane-balance-" + UUID().uuidString
        init() {
            defaults = ScratchDefaults(suiteName: suite)!
            previous = TestPrefsOverride.active
            TestPrefsOverride.active = defaults
            ProfileDefaultAccountSwitch.resetBalancedPicksForTesting()
            ClaudeLaneBalanceCache.set([])
            AgentAccountProfiles.installForTesting(["claude": [
                .init(name: "A", managed: true, productFamily: "consumer"),
                .init(name: "B", managed: true, productFamily: "consumer"),
                .init(name: "console", managed: true, productFamily: "commercial")]])
        }
        func close() {
            AgentAccountProfiles.installForTesting([:])
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
            ProfileDefaultAccountSwitch.resetBalancedPicksForTesting()
            ClaudeLaneBalanceCache.set([])
        }
    }

    func testANewClaudeChatStartsOnTheAccountWithFewerLiveLanes() {
        let scene = Scene(); defer { scene.close() }
        ClaudeLaneBalanceCache.set([load("A", 3), load("B", 1)])
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: scene.project, preferenceKey: scene.project + "\u{1}tab:1"), "B")
    }

    func testAPICreditsAccountWithNoLanesIsNotChosenForANewChat() {
        let scene = Scene(); defer { scene.close() }
        ClaudeLaneBalanceCache.set([load("A", 3), load("B", 1), load("console", 0)])
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: scene.project, preferenceKey: scene.project + "\u{1}tab:1"), "B")
    }

    func testTheBalancedPickIsStableForOneChatEvenAsCountsMove() {
        let scene = Scene(); defer { scene.close() }
        let key = scene.project + "\u{1}tab:1"
        ClaudeLaneBalanceCache.set([load("A", 3), load("B", 1)])
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: scene.project, preferenceKey: key), "B")
        ClaudeLaneBalanceCache.set([load("A", 0), load("B", 4)])
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: scene.project, preferenceKey: key), "B", "a chosen account does not flip under a chat")
    }

    func testAnExplicitChoiceWinsOverBalancing() {
        let scene = Scene(); defer { scene.close() }
        ClaudeLaneBalanceCache.set([load("A", 3), load("B", 1)])
        let key = scene.project + "\u{1}tab:1"
        AgentAccountPrefs.set("A", agent: "claude", for: scene.project, preferenceKey: key)
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: scene.project, preferenceKey: key), "A", "a saved choice for this chat")
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: scene.project, preferenceKey: scene.project + "\u{1}tab:2"), "B", "another new chat still balances")
        AgentAccountPrefs.setGlobal("A", agent: "claude")
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: scene.project, preferenceKey: scene.project + "\u{1}tab:3"), "A", "the owner's default for new chats")
    }

    func testOtherAgentsAreNeverBalanced() {
        let scene = Scene(); defer { scene.close() }
        ClaudeLaneBalanceCache.set([load("A", 3), load("B", 1)])
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "codex", for: scene.project, preferenceKey: scene.project + "\u{1}tab:1"), "default")
    }

    func testRefreshReadsTheCapacityVerbOffTheRenderPath() async {
        let scene = Scene(); defer { scene.close() }
        let previous = ClaudeLaneBalanceCache.runner
        defer { ClaudeLaneBalanceCache.runner = previous }
        var asked: [[String]] = []
        ClaudeLaneBalanceCache.runner = { _, args in
            asked.append(args)
            if args.first == "usage" { return .init(ok: true, output: #"{"same_account":[]}"#, stderr: "", exitCode: 0) }
            return .init(ok: true, output: #"{"capacity":{"accounts":[{"provider":"claude","account":"A","live_lanes":3},{"provider":"claude","account":"B","live_lanes":1}]}}"#, stderr: "", exitCode: 0)
        }
        await ClaudeLaneBalanceCache.refresh(commandemPath: "/unused")
        XCTAssertEqual(asked, [["capacity", "--json"], ["usage", "--fleet", "--cached", "--json"]])
        XCTAssertEqual(ClaudeLaneBalanceCache.pick(accounts: [sub("A"), sub("B")]), "B")
    }
}
