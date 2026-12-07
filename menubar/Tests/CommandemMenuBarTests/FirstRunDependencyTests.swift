import XCTest
@testable import CommandemMenuBar

final class FirstRunDependencyTests: XCTestCase {
    func testMissingGitOffersCommandLineTools() {
        XCTAssertTrue(FirstRunDependency.gitNeedsCommandLineTools(
            "commandem: install merge driver: xcode-select: note: No developer tools were found, requesting install."))
        XCTAssertTrue(FirstRunDependency.gitNeedsCommandLineTools(
            "commandem: install merge driver: no trusted git binary found (checked /usr/bin, /opt/homebrew/bin, /usr/local/bin)"))
        // The shim also words its note in lowercase, and the CLI now leads with its own sentence.
        XCTAssertTrue(FirstRunDependency.gitNeedsCommandLineTools(
            "commandem: install merge driver: xcode-select: note: no developer tools were found at '/Applications/Xcode.app', requesting install."))
        XCTAssertTrue(FirstRunDependency.gitNeedsCommandLineTools(
            "commandem: git is missing on this Mac. Install Apple's Command Line Tools with `xcode-select --install`."))
        XCTAssertFalse(FirstRunDependency.gitNeedsCommandLineTools("fatal: not a git repository"))
        XCTAssertFalse(FirstRunDependency.gitNeedsCommandLineTools("commandem: write manifest: permission denied"))
    }

    func testMissingNPMOffersOfficialNodeInstaller() {
        XCTAssertEqual(
            FirstRunDependency.nodeInstaller("commandem: npm not found on PATH. Install Node.js/npm first, or follow the vendor docs: https://example.invalid"),
            URL(string: "https://nodejs.org/en/download/"))
        XCTAssertNil(FirstRunDependency.nodeInstaller("commandem: npm prefix could not be determined."))
    }
}
