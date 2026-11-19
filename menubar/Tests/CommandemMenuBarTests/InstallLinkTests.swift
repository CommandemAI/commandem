import XCTest
@testable import CommandemMenuBar

/// commandem://install links: strict parsing, and the guarantee that opening
/// one never installs.
final class InstallLinkTests: XCTestCase {
    private func parse(_ s: String) -> Result<InstallLink, InstallLink.Failure> {
        InstallLink.parse(URL(string: s)!)
    }

    func testAcceptsEachKind() {
        XCTAssertEqual(try parse("commandem://install?kind=plugin&slug=watermark-remover").get(),
                       InstallLink(kind: .plugin, slug: "watermark-remover", project: nil))
        XCTAssertEqual(try parse("commandem://install?kind=recipe&slug=review_diff&project=Commandem").get(),
                       InstallLink(kind: .recipe, slug: "review_diff", project: "Commandem"))
        XCTAssertEqual(try parse("commandem://install/?kind=skill&slug=a1").get().kind, .skill)
        XCTAssertEqual(try parse("commandem://install?slug=playwright&kind=mcp&project=my.proj-2").get().project, "my.proj-2")
    }

    func testRejectsMalformedUnknownAndPathShaped() {
        let bad: [(String, InstallLink.Failure)] = [
            ("commandem://install", .missing("kind")),
            ("commandem://install?kind=plugin", .missing("slug")),
            ("commandem://install?kind=theme&slug=x", .unknownKind("theme")),
            ("commandem://install?kind=&slug=x", .unknownKind("")),
            ("commandem://install?kind=plugin&slug=", .badSlug("")),
            ("commandem://install?kind=plugin&slug=..%2Fetc", .badSlug("../etc")),
            ("commandem://install?kind=plugin&slug=a%2Fb", .badSlug("a/b")),
            ("commandem://install?kind=plugin&slug=a%5Cb", .badSlug("a\\b")),
            ("commandem://install?kind=plugin&slug=%2e%2e", .badSlug("..")),
            ("commandem://install?kind=plugin&slug=Upper", .badSlug("Upper")),
            ("commandem://install?kind=plugin&slug=a%20b", .badSlug("a b")),
            ("commandem://install?kind=plugin&slug=-x", .badSlug("-x")),
            ("commandem://install?kind=plugin&slug=ok&project=..%2Fx", .badProject("../x")),
            ("commandem://install?kind=plugin&slug=ok&project=a..b", .badProject("a..b")),
            ("commandem://install?kind=plugin&slug=ok&kind=mcp", .duplicate("kind")),
            ("commandem://install?kind=plugin&slug=ok&run=1", .unknownParameter("run")),
            ("commandem://install/etc?kind=plugin&slug=ok", .unexpectedPath),
            ("commandem://usage?kind=plugin&slug=ok", .notInstallLink),
            ("other://install?kind=plugin&slug=ok", .notInstallLink),
        ]
        for (url, want) in bad {
            switch parse(url) {
            case .success(let l): XCTFail("\(url) accepted as \(l)")
            case .failure(let f): XCTAssertEqual(f, want, url)
            }
        }
        XCTAssertFalse(InstallLink.isValidSlug(String(repeating: "a", count: 65)))
        XCTAssertTrue(InstallLink.isValidSlug(String(repeating: "a", count: 64)))
    }

    func testRejectionMessagesAreReadableAndFreeOfEmDashes() {
        for f in [InstallLink.Failure.unknownKind("theme"), .badSlug("../x"), .missing("slug"), .unexpectedPath] {
            XCTAssertFalse(f.message.contains("\u{2014}"), f.message)
            XCTAssertTrue(f.message.hasPrefix("Install link rejected"), f.message)
        }
    }

    // Opening a link only records the request. The model's CLI path points at a
    // script that logs every call; routing must leave that log empty.
    @MainActor func testOpeningALinkRunsNothingAndInstallsNothing() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("installlink-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let log = dir.appendingPathComponent("calls.log")
        let script = dir.appendingPathComponent("commandem")
        try "#!/bin/sh\necho \"$@\" >> '\(log.path)'\n".write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)

        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = script.path

        InstallLinkRouter.route(URL(string: "commandem://install?kind=recipe&slug=review-diff")!, model: model)
        XCTAssertEqual(model.pendingInstallLink, InstallLink(kind: .recipe, slug: "review-diff", project: nil))
        XCTAssertEqual(model.pendingWindowCommand, "discover")
        XCTAssertNil(model.installLinkNotice)

        InstallLinkRouter.route(URL(string: "commandem://install?kind=plugin&slug=..%2Fx")!, model: model)
        XCTAssertNil(model.pendingInstallLink, "a rejected link must not leave a pending request")
        XCTAssertTrue(model.installLinkNotice?.hasPrefix("Install link rejected") == true)
        XCTAssertEqual(model.pendingWindowCommand, "discover", "the owner still lands where the message is shown")

        XCTAssertFalse(FileManager.default.fileExists(atPath: log.path), "routing a link invoked the CLI")
    }

    func testLinkLookupsAreReadOnly() {
        for args in InstallLinkLookup.all {
            XCTAssertFalse(args.contains("install"), "\(args)")
            XCTAssertFalse(args.contains("add"), "\(args)")
            XCTAssertFalse(args.contains("--yes"), "\(args)")
        }
        XCTAssertEqual(InstallLinkLookup.recipeArgs(slug: "s", registry: "r").prefix(2), ["recipe", "search"])
    }

    func testPreviewsListWhatTheItemAdds() {
        let recipe = InstallPreview.recipe(slug: "r1", description: "d", prompt: "Do the thing {{project}}")
        XCTAssertTrue(recipe.sections.contains { $0.body.contains("Do the thing {{project}}") })

        let skill = InstallPreview.skill(slug: "s1", description: nil, skillMD: "# S", eval: "[eval]")
        let files = skill.sections.first { $0.title == "Files" }?.body ?? ""
        XCTAssertTrue(files.contains("~/.claude/skills/s1/SKILL.md") && files.contains("~/.claude/skills/s1/eval.toml"))
        XCTAssertFalse(InstallPreview.skill(slug: "s1", description: nil, skillMD: "x", eval: " ")
            .sections.first { $0.title == "Files" }!.body.contains("eval.toml"))

        let plugin = InstallPreview.plugin(slug: "p1", version: "1.2.0", sha256: "abc123",
                                           description: nil, capabilities: ["network: no"], official: false, mcpTool: nil)
        let all = plugin.sections.map(\.body).joined(separator: "\n")
        XCTAssertTrue(all.contains("abc123") && all.contains("v1.2.0") && all.contains("commandem p1") && all.contains("MCP tool"))
        XCTAssertTrue(plugin.sections.contains { $0.title == "Hooks" })

        let mcp = InstallPreview.mcp(slug: "slack", title: "Slack", description: nil, remote: false,
                                     command: ["npx", "-y", "@zencoderai/slack-mcp-server@0.0.1"], url: nil,
                                     envVars: ["SLACK_BOT_TOKEN"], needsToken: false, project: "Proj")
        let mcpText = mcp.sections.map(\.body).joined(separator: "\n")
        XCTAssertTrue(mcpText.contains("npx -y @zencoderai/slack-mcp-server@0.0.1"))
        XCTAssertTrue(mcpText.contains("Version: 0.0.1") && mcpText.contains("SLACK_BOT_TOKEN") && mcpText.contains("Proj/.mcp.json"))
    }

    func testPinnedVersionReadsNpxAndUvx() {
        XCTAssertEqual(InstallPreview.pinnedVersion(command: ["npx", "-y", "@playwright/mcp@0.0.86"]), "0.0.86")
        XCTAssertEqual(InstallPreview.pinnedVersion(command: ["uvx", "mcp-server-fetch==2026.11.18"]), "2026.11.18")
        XCTAssertNil(InstallPreview.pinnedVersion(command: ["npx", "@scope/pkg"]), "a scope is not a version")
        XCTAssertNil(InstallPreview.pinnedVersion(command: ["node", "x.js"]))
    }
}
