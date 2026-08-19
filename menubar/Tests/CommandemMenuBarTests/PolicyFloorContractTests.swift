import XCTest
@testable import CommandemMenuBar

/// The Settings policy pane's hard-floor flags, pinned to the Go floor.
///
/// Release gate H7. `policyCatalog` is a HAND-AUTHORED second copy of the
/// floor: each command carries `hardFloor: true/false`, and that flag is what
/// the UI uses to tell you a rule is non-negotiable. The authority lives in Go
/// (`policy.HardFloor()`, mirrored to contract/vocab.json), on the other side
/// of a build-and-install boundary — so the two drift the moment either side
/// is edited alone, and the failure is silent AND user-facing in the worst
/// direction: the pane would present a genuinely non-liftable command as
/// something you can lift, or omit a floor entry entirely.
///
/// This is the same class as the `awaiting_approval` / `awaiting-approval`
/// drift that already shipped here and left a branch dead, which is why the
/// contract exists at all.
final class PolicyFloorContractTests: XCTestCase {

    /// Go writes `Bash(ssh:*)`; the pane writes the friendly `ssh`. Normalize
    /// to the command so the two vocabularies can be compared at all.
    private func command(fromFloorEntry e: String) -> String? {
        guard e.hasPrefix("Bash("), e.hasSuffix(")") else { return nil }
        let inner = e.dropFirst("Bash(".count).dropLast()
        return inner.hasSuffix(":*")
            ? String(inner.dropLast(":*".count))
            : String(inner)
    }

    private func goFloorCommands() throws -> Set<String> {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()   // CommandemMenuBarTests
            .deletingLastPathComponent()   // Tests
            .deletingLastPathComponent()   // menubar
            .deletingLastPathComponent()   // repo root
            .appendingPathComponent("contract/vocab.json")
        let data = try Data(contentsOf: url)
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        let floor = try XCTUnwrap(obj?["hard_floor"] as? [String],
                                  "contract/vocab.json lost hard_floor")
        return Set(floor.compactMap(command(fromFloorEntry:)))
    }

    private var paneFloorCommands: Set<String> {
        Set(policyCatalog.flatMap(\.commands).filter(\.hardFloor).map(\.pattern))
    }

    /// Nothing may be shown as non-negotiable that Go does not actually
    /// refuse. This direction is the dangerous one inverted: claiming a rule
    /// is unliftable when it is liftable overstates the guarantee.
    func testPaneNeverInventsAFloorEntry() throws {
        let go = try goFloorCommands()
        for p in paneFloorCommands.sorted() {
            XCTAssertTrue(go.contains(p),
                          "Settings marks \"\(p)\" as hard floor, but policy.HardFloor() does not "
                          + "contain it — the pane is overstating the guarantee")
        }
    }

    /// And nothing Go refuses may be presented as liftable. This is the
    /// direction that actually misleads: a user reading the pane would believe
    /// they can grant a command that every run will refuse.
    func testEveryGoFloorEntryIsFlaggedInThePane() throws {
        let go = try goFloorCommands()
        let pane = paneFloorCommands
        let listed = Set(policyCatalog.flatMap(\.commands).map(\.pattern))
        for cmd in go.sorted() {
            guard listed.contains(cmd) else {
                // Absent from the catalog entirely is a lesser sin than being
                // listed as liftable, but it still means the Settings editor
                // cannot show a rule the runtime enforces.
                XCTFail("policy.HardFloor() contains \"\(cmd)\" but the Settings catalog "
                        + "does not list it at all")
                continue
            }
            XCTAssertTrue(pane.contains(cmd),
                          "\"\(cmd)\" is in policy.HardFloor() but Settings shows it as liftable — "
                          + "the pane would invite a grant the runtime always refuses")
        }
    }

    /// The floor's stated CATEGORIES are part of the security claim, so a
    /// wholesale edit of both sides together still has to keep them.
    func testTheFloorKeepsItsStatedCategories() throws {
        let go = try goFloorCommands()
        for must in ["ssh", "rsync", "aws", "git reset"] {
            XCTAssertTrue(go.contains(must),
                          "the floor lost \"\(must)\" — egress, history rewrite and cloud CLIs are "
                          + "the categories the floor is documented to cover")
        }
    }
}
