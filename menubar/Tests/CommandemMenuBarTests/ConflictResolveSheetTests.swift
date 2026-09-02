import XCTest
@testable import CommandemMenuBar

// Unit tests for the "Both" (union) merge resolution -- the new whole-file
// choice alongside Ours/Theirs. unionResolve is pure + static so the marker
// stripping is tested without a working tree; the atomic write around it is
// exercised by the sheet, not here (Foundation owns temp+rename).
final class ConflictResolveSheetTests: XCTestCase {

    func testUnionKeepsBothSides() {
        let conflicted = """
        line one
        <<<<<<< HEAD
        our change
        =======
        their change
        >>>>>>> polaris/fix
        line four
        """
        let resolved = ConflictResolveSheet.unionResolve(conflicted)
        XCTAssertEqual(resolved, """
        line one
        our change
        their change
        line four
        """)
        // No marker survives -- a leftover marker would break the build the
        // check gate then runs.
        XCTAssertFalse(resolved.contains("<<<<<<<"))
        XCTAssertFalse(resolved.contains("======="))
        XCTAssertFalse(resolved.contains(">>>>>>>"))
    }

    func testUnionDropsDiff3Base() {
        // diff3 conflict style adds a ||||||| base window between ours and the
        // separator; "both" keeps ours + theirs, never the common ancestor.
        let conflicted = """
        <<<<<<< HEAD
        ours
        ||||||| base
        original
        =======
        theirs
        >>>>>>> branch
        """
        XCTAssertEqual(ConflictResolveSheet.unionResolve(conflicted), "ours\ntheirs")
    }

    func testUnionHandlesMultipleHunks() {
        let two = """
        <<<<<<< HEAD
        A1
        =======
        B1
        >>>>>>> x
        mid
        <<<<<<< HEAD
        A2
        =======
        B2
        >>>>>>> x
        """
        XCTAssertEqual(ConflictResolveSheet.unionResolve(two), "A1\nB1\nmid\nA2\nB2")
    }

    func testUnionLeavesCleanContentUntouched() {
        // A file with no markers (e.g. the button pressed on an
        // already-resolved file) round-trips byte-for-byte.
        let clean = "package main\n\nfunc main() {}\n"
        XCTAssertEqual(ConflictResolveSheet.unionResolve(clean), clean)
    }
}
