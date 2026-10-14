import XCTest
@testable import CommandemMenuBar

// DirectiveSyncCheck parses `commandem brief`'s (dry-run) trailing summary
// line -- `cmd/commandem/brief.go`'s
// `"commandem: dry run - %d file(s) would change. Re-run ..."` -- the real
// text contract BriefDialog's dry-run already depends on, reused here
// rather than duplicated (docs/design-notification-center.md, deferred
// Phase 4 item 5).
final class DirectiveSyncCheckTests: XCTestCase {
    func testParsesTheDryRunSummaryLine() {
        let output = """
          write     API Server (CLAUDE.md)  (would write /tmp/CLAUDE.md)
          in-sync   Mobile App (CLAUDE.md)

        commandem: dry run - 2 file(s) would change. Re-run `commandem brief --apply` to write.
        """
        XCTAssertEqual(DirectiveSyncCheck.parseOutOfDateCount(output), 2)
    }

    func testParsesZeroWhenEverythingIsInSync() {
        let output = """
          in-sync   API Server (CLAUDE.md)

        commandem: dry run - 0 file(s) would change. Re-run `commandem brief --apply` to write.
        """
        XCTAssertEqual(DirectiveSyncCheck.parseOutOfDateCount(output), 0)
    }

    func testReturnsNilOnUnparseableOutput() {
        XCTAssertNil(DirectiveSyncCheck.parseOutOfDateCount("commandem: no registered projects."))
        XCTAssertNil(DirectiveSyncCheck.parseOutOfDateCount(""))
    }
}
