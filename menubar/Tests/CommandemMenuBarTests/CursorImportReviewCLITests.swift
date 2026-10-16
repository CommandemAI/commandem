import CryptoKit
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Opt-in producer controls. The selected fixture is synthetic, private and
/// immutable; these tests neither discover an installed CLI nor create an archive.
/// Set COMMANDEM_CURSOR_REVIEW_CLI_FIXTURE to the prepared current-cli-fixture
/// directory containing result.json, request.json, commandem-fixture, source/
/// and archive/. Its receipt must pin the executable's SHA-256.
@MainActor
final class CursorImportReviewCLITests: XCTestCase {
    func testActualCLIMixedRuleFirstRequestAdmitsGroupedItemsAndDeclaredLossVariants() async throws {
        let fixture = try CursorReviewCLIFixture.load()
        let before = try fixture.observe()
        defer { assertPreserved(fixture, before) }
        let selection = fixture.selection()
        XCTAssertEqual(selection.sources.map(\.kind), ["project_rule", "chat_markdown", "project_rule"])
        let reviewed = try await preview(fixture, selection: selection)
        let items = reviewed.envelope.preview.items
        guard items.count == 3 else { XCTFail("Actual mixed preview must contain three admitted items."); return }
        XCTAssertEqual(items.map(\.kind), ["conversation", "rule", "rule"])
        XCTAssertEqual(items.map(\.index), [0, 1, 2])
        XCTAssertEqual(items.map(\.disposition), ["create", "create", "create"])
        XCTAssertEqual(items[0].losses, conversationLosses)
        XCTAssertEqual(items[1].losses, activationOnlyLosses)
        XCTAssertEqual(items[2].losses, nestedUnknownLosses)
        let summary = reviewed.envelope.preview.summary
        XCTAssertEqual(summary.items, 3)
        XCTAssertEqual(summary.sources, 3)
        XCTAssertEqual(summary.sourceBytes, try fixture.sourceBytes(selection.sources))
        XCTAssertEqual(summary.creates, 3)
        XCTAssertEqual(summary.alreadyPresent + summary.duplicates + summary.conflicts, 0)
        XCTAssertEqual(lossSignatures(summary.losses), lossSignatures(conversationLosses + activationOnlyLosses + nestedUnknownLosses))
    }

    func testActualCLITopLevelRuleAdmitsActivationOnlyLoss() async throws {
        let fixture = try CursorReviewCLIFixture.load()
        let before = try fixture.observe()
        defer { assertPreserved(fixture, before) }
        let selection = fixture.selection(sources: [fixture.request.sources[0]])
        let reviewed = try await preview(fixture, selection: selection)
        let item = try XCTUnwrap(reviewed.envelope.preview.items.only)
        XCTAssertEqual(item.kind, "rule")
        XCTAssertEqual(item.index, 0)
        XCTAssertEqual(item.losses, activationOnlyLosses,
                       "Preserved text/scope are absent from the actual preview loss list.")
        XCTAssertEqual(reviewed.envelope.preview.summary.losses, activationOnlyLosses)
        XCTAssertEqual(reviewed.envelope.preview.summary.sourceBytes, try fixture.sourceBytes(selection.sources))
    }

    func testActualCLINestedRuleAdmitsUnknownGradesAndMultipleCodesForOneField() async throws {
        let fixture = try CursorReviewCLIFixture.load()
        let before = try fixture.observe()
        defer { assertPreserved(fixture, before) }
        let selection = fixture.selection(sources: [fixture.request.sources[2]])
        let reviewed = try await preview(fixture, selection: selection)
        let item = try XCTUnwrap(reviewed.envelope.preview.items.only)
        XCTAssertEqual(item.kind, "rule")
        XCTAssertEqual(item.losses, nestedUnknownLosses)
        XCTAssertEqual(item.losses.filter { $0.field == "activation" }.map(\.code), ["unsupported", "unverified"])
        XCTAssertEqual(item.losses.filter { $0.field == "scope" }.map(\.code), ["unsupported", "unverified"])
        XCTAssertTrue(item.losses.allSatisfy { $0.grade == "unknown" && $0.count == 1 })
        XCTAssertEqual(reviewed.envelope.preview.summary.losses, nestedUnknownLosses)
        XCTAssertEqual(reviewed.envelope.preview.summary.sourceBytes, try fixture.sourceBytes(selection.sources))
    }

    func testActualCLIMissingArchiveReturnsFixedRefusalWithoutContentOrDirectoryCreation() async throws {
        let fixture = try CursorReviewCLIFixture.load()
        let before = try fixture.observe()
        defer { assertPreserved(fixture, before) }
        let missing = fixture.root.appendingPathComponent("absent-archive-for-cli-test", isDirectory: true)
        try fixture.requireAbsent(missing)
        defer {
            XCTAssertNoThrow(try fixture.requireAbsent(missing), "Preview must not set up the absent archive.")
        }
        let selection = fixture.selection(archiveRoot: missing.path)
        let probe = CursorReviewCLIProbe(executable: fixture.executable.path)
        let model = CursorImportReviewModel(commandemPath: fixture.executable.path, runner: { arguments, input in
            await probe.capture(arguments, input: input)
        })
        model.setSelection(selection)
        model.setAssociationReviewed(true)
        let expected = try requestBytes(model.selection)
        await model.preview()
        let calls = await probe.calls()
        XCTAssertEqual(calls.count, 1)
        let call = try XCTUnwrap(calls.first)
        XCTAssertEqual(call.arguments, CursorReviewCLIProbe.previewArguments)
        XCTAssertEqual(call.input, expected)
        XCTAssertTrue(call.forwardedToTransport)
        XCTAssertFalse(call.result.ok)
        XCTAssertEqual(call.result.exitCode, 1)
        XCTAssertNil(call.result.failure)
        XCTAssertTrue(call.result.output.isEmpty)
        XCTAssertNil(model.reviewedPreview)
        XCTAssertFalse(model.loading)
        XCTAssertEqual(model.error, "The read-only Cursor preview failed. Check the selected files and existing archive, or update the CLI. No import or setup was applied.")
        // Production transport intentionally discards diagnostics: this proves
        // the actual nonzero/fixed UI refusal, not a newly observed stderr code.
    }

    private func preview(_ fixture: CursorReviewCLIFixture,
                         selection: CursorImportReviewSelection) async throws -> CursorImportReviewedPreview {
        let probe = CursorReviewCLIProbe(executable: fixture.executable.path)
        let model = CursorImportReviewModel(commandemPath: fixture.executable.path, runner: { arguments, input in
            await probe.capture(arguments, input: input)
        })
        model.setSelection(selection)
        model.setAssociationReviewed(true)
        let expected = try requestBytes(model.selection)
        await model.preview()
        let calls = await probe.calls()
        XCTAssertEqual(calls.count, 1)
        let call = try XCTUnwrap(calls.first)
        XCTAssertEqual(call.arguments, CursorReviewCLIProbe.previewArguments)
        XCTAssertEqual(call.input, expected, "The real stdin must contain the production makeRequest encoding.")
        XCTAssertTrue(call.forwardedToTransport)
        XCTAssertTrue(call.result.ok)
        XCTAssertEqual(call.result.exitCode, 0)
        XCTAssertNil(call.result.failure)
        XCTAssertFalse(call.result.output.isEmpty)
        XCTAssertFalse(model.loading)
        XCTAssertNil(model.error)
        let reviewed = try XCTUnwrap(model.reviewedPreview)
        XCTAssertEqual(reviewed.requestBytes, call.input)
        XCTAssertEqual(reviewed.request, try CursorImportReviewModel.makeRequest(for: model.selection))
        XCTAssertEqual(reviewed.capturedSelection, model.selection)
        let directlyAdmitted = try CursorImportReviewModel.decodePreview(call.result.output, selection: model.selection)
        XCTAssertEqual(reviewed.envelope, directlyAdmitted, "Both admissions consume actual producer stdout.")
        XCTAssertEqual(reviewed.envelope.qualification.chatSchema, "unqualified_opaque_markdown")
        XCTAssertEqual(reviewed.envelope.qualification.ruleActivation, "inactive")
        return reviewed
    }

    private func requestBytes(_ selection: CursorImportReviewSelection) throws -> Data {
        let request = try CursorImportReviewModel.makeRequest(for: selection)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return try encoder.encode(request)
    }

    private func assertPreserved(_ fixture: CursorReviewCLIFixture, _ before: CursorReviewCLIFixture.Observation,
                                 file: StaticString = #filePath, line: UInt = #line) {
        do {
            XCTAssertTrue(try fixture.observe() == before,
                          "Private fixture metadata/content or entry roster changed (atime excluded).", file: file, line: line)
        } catch {
            XCTFail("Could not verify immutable private fixture preservation.", file: file, line: line)
        }
    }

    private var conversationLosses: [CursorImportReviewLoss] {
        ["attachments", "order", "role", "source_ids", "timestamps", "tool_history"].map {
            CursorImportReviewLoss(field: $0, grade: "unknown", code: "unverified", count: 1)
        }
    }

    private var activationOnlyLosses: [CursorImportReviewLoss] {
        [CursorImportReviewLoss(field: "activation", grade: "partial", code: "unsupported", count: 1)]
    }

    private var nestedUnknownLosses: [CursorImportReviewLoss] {
        ["activation", "scope"].flatMap { field in
            ["unsupported", "unverified"].map {
                CursorImportReviewLoss(field: field, grade: "unknown", code: $0, count: 1)
            }
        }
    }

    private func lossSignatures(_ values: [CursorImportReviewLoss]) -> Set<String> {
        Set(values.map { "\($0.field)|\($0.grade)|\($0.code)|\($0.count)" })
    }
}

private actor CursorReviewCLIProbe {
    static let previewArguments = ["import", "--preview-cursor", "-", "--json"]
    struct Call: Sendable {
        let arguments: [String]
        let input: Data
        let forwardedToTransport: Bool
        let result: CursorImportReviewTransport.Result
    }
    private let executable: String
    private var received: [Call] = []

    init(executable: String) { self.executable = executable }

    func capture(_ arguments: [String], input: Data) async -> CursorImportReviewTransport.Result {
        // Even a model regression cannot make this control invoke Apply/setup.
        let admitted = arguments == Self.previewArguments
        let result: CursorImportReviewTransport.Result
        if admitted {
            result = await CursorImportReviewTransport.capture(commandemPath: executable, arguments: arguments, input: input)
        } else {
            result = .init(ok: false, output: Data(), exitCode: -1, failure: .launch)
        }
        received.append(Call(arguments: arguments, input: input, forwardedToTransport: admitted, result: result))
        return result
    }

    func calls() -> [Call] { received }
}

@MainActor
private struct CursorReviewCLIFixture {
    struct Observation: Equatable {
        let rootMetadata: String
        let rootEntries: [String]
        let nodes: [String: Entry]
    }
    struct Entry: Equatable {
        let metadata: String
        let digest: String
    }
    private struct Receipt: Decodable {
        let cliSHA256: String
        let buildExit: Int
        let sourceGoUnchanged: Bool
        enum CodingKeys: String, CodingKey {
            case cliSHA256 = "cli_sha256", buildExit = "build_exit", sourceGoUnchanged = "source_go_unchanged"
        }
    }
    private enum SetupError: Error, CustomStringConvertible {
        case invalid
        var description: String { "Explicit Cursor CLI fixture is not an admitted private, immutable synthetic fixture." }
    }
    let root: URL
    let executable: URL
    let request: CursorImportReviewRequest
    private let executableDigest: String

    static func load() throws -> Self {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_CURSOR_REVIEW_CLI_FIXTURE"] else {
            throw XCTSkip("Actual CLI producer control requires an explicitly prepared private fixture via COMMANDEM_CURSOR_REVIEW_CLI_FIXTURE; no installed CLI is used.")
        }
        // Fixture note: Foundation standardization rewrites the physical
        // /private/var alias. Admit exact lexical bytes instead; the fixed
        // parent shape and lstat walk below still refuse /var and symlinks.
        let components = path.split(separator: "/", omittingEmptySubsequences: false)
        guard path.utf8.first == 47, !path.utf8.contains(where: { [0, 10, 13, 92].contains($0) }),
              components.dropFirst().allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." }) else { throw SetupError.invalid }
        let root = URL(fileURLWithPath: path, isDirectory: true)
        guard root.path.utf8.elementsEqual(path.utf8),
              root.lastPathComponent == "current-cli-fixture",
              root.deletingLastPathComponent().deletingLastPathComponent().path == "/private/var/tmp",
              root.deletingLastPathComponent().lastPathComponent.hasPrefix("cm-752-cursor-resume-") else { throw SetupError.invalid }
        var ancestor = URL(fileURLWithPath: "/", isDirectory: true)
        for component in root.path.split(separator: "/") {
            ancestor.appendPathComponent(String(component), isDirectory: true)
            guard try statAt(ancestor).st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR) else { throw SetupError.invalid }
        }
        for directory in [root.deletingLastPathComponent(), root] {
            let info = try statAt(directory)
            guard info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR), info.st_uid == getuid(), info.st_mode & 0o777 == 0o700 else { throw SetupError.invalid }
        }
        for name in ["result.json", "request.json"] {
            guard try statAt(root.appendingPathComponent(name)).st_mode & 0o777 == 0o600 else { throw SetupError.invalid }
        }
        let result = try regular(root.appendingPathComponent("result.json"), maximum: 64 * 1024, retaining: true)
        let requestFile = try regular(root.appendingPathComponent("request.json"), maximum: CursorImportReviewModel.requestLimit, retaining: true)
        let receipt: Receipt
        let request: CursorImportReviewRequest
        do {
            receipt = try JSONDecoder().decode(Receipt.self, from: result.data)
            request = try JSONDecoder().decode(CursorImportReviewRequest.self, from: requestFile.data)
        } catch { throw SetupError.invalid }
        guard receipt.buildExit == 0, receipt.sourceGoUnchanged,
              receipt.cliSHA256.utf8.count == 64,
              receipt.cliSHA256.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
              request.sourceRoot == root.appendingPathComponent("source").path,
              request.archiveRoot == root.appendingPathComponent("archive").path,
              request.ownerID == "synthetic-owner", request.workspaceID == "synthetic-workspace",
              request.projectID == "synthetic-project", request.reviewed,
              request.sources == [CursorImportReviewSource(kind: "project_rule", path: ".cursor/rules/top.mdc"),
                                  CursorImportReviewSource(kind: "chat_markdown", path: "exports/chat.md"),
                                  CursorImportReviewSource(kind: "project_rule", path: "nested/.cursor/rules/unknown.mdc")] else { throw SetupError.invalid }
        let executable = root.appendingPathComponent("commandem-fixture")
        let binary = try regular(executable, maximum: 256 * 1024 * 1024, retaining: false)
        guard binary.entry.digest == receipt.cliSHA256,
              try statAt(executable).st_mode & 0o111 != 0 else { throw SetupError.invalid }
        let fixture = Self(root: root, executable: executable, request: request, executableDigest: receipt.cliSHA256)
        guard try CursorImportReviewModel.makeRequest(for: fixture.selection()) == request else { throw SetupError.invalid }
        return fixture
    }

    func selection(sources: [CursorImportReviewSource]? = nil, archiveRoot: String? = nil) -> CursorImportReviewSelection {
        CursorImportReviewSelection(sourceRoot: request.sourceRoot, archiveRoot: archiveRoot ?? request.archiveRoot,
                                    ownerID: request.ownerID, workspaceID: request.workspaceID, projectID: request.projectID,
                                    reviewedAssociation: true, sources: sources ?? request.sources, privacyContext: .standard)
    }

    func sourceBytes(_ sources: [CursorImportReviewSource]) throws -> Int {
        try sources.reduce(0) { total, source in
            let info = try Self.statAt(URL(fileURLWithPath: request.sourceRoot).appendingPathComponent(source.path))
            guard info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG), info.st_size > 0 else { throw SetupError.invalid }
            return total + Int(info.st_size)
        }
    }

    func requireAbsent(_ url: URL) throws {
        var info = stat()
        guard url.path.withCString({ Darwin.lstat($0, &info) }) == -1, errno == ENOENT else { throw SetupError.invalid }
    }

    func observe() throws -> Observation {
        var nodes: [String: Entry] = [:]
        for name in ["source", "archive"] {
            let url = root.appendingPathComponent(name, isDirectory: true)
            guard try Self.statAt(url).st_mode & 0o777 == 0o700 else { throw SetupError.invalid }
            try walk(url, relative: name, nodes: &nodes)
        }
        for name in ["result.json", "request.json", "commandem-fixture"] {
            let value = try Self.regular(root.appendingPathComponent(name), maximum: name == "commandem-fixture" ? 256 * 1024 * 1024 : CursorImportReviewModel.requestLimit, retaining: false)
            if name == "commandem-fixture", value.entry.digest != executableDigest { throw SetupError.invalid }
            nodes[name] = value.entry
        }
        return Observation(rootMetadata: Self.metadata(try Self.statAt(root)),
                           rootEntries: try FileManager.default.contentsOfDirectory(atPath: root.path).sorted(), nodes: nodes)
    }

    private func walk(_ url: URL, relative: String, nodes: inout [String: Entry]) throws {
        guard nodes.count < 256 else { throw SetupError.invalid }
        let info = try Self.statAt(url)
        guard info.st_uid == getuid(), info.st_mode & 0o022 == 0 else { throw SetupError.invalid }
        switch info.st_mode & mode_t(S_IFMT) {
        case mode_t(S_IFDIR):
            let before = Self.metadata(info)
            nodes[relative] = Entry(metadata: before, digest: "")
            let names = try FileManager.default.contentsOfDirectory(atPath: url.path).sorted()
            guard names.count <= 256 else { throw SetupError.invalid }
            for name in names { try walk(url.appendingPathComponent(name), relative: relative + "/" + name, nodes: &nodes) }
            guard Self.metadata(try Self.statAt(url)) == before else { throw SetupError.invalid }
        case mode_t(S_IFREG):
            nodes[relative] = try Self.regular(url, maximum: 8 * 1024 * 1024, retaining: false).entry
        default: throw SetupError.invalid
        }
    }

    private static func statAt(_ url: URL) throws -> stat {
        var info = stat()
        guard url.path.withCString({ Darwin.lstat($0, &info) }) == 0 else { throw SetupError.invalid }
        return info
    }

    /// lstat/fstat plus O_NOFOLLOW binds every hashed regular file to the
    /// observed inode. Atime is deliberately absent from the fingerprint.
    private static func regular(_ url: URL, maximum: Int, retaining: Bool) throws -> (data: Data, entry: Entry) {
        let before = try statAt(url)
        guard before.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG), before.st_uid == getuid(), before.st_nlink == 1,
              before.st_mode & 0o022 == 0, before.st_size >= 0, before.st_size <= Int64(maximum) else { throw SetupError.invalid }
        let descriptor = url.path.withCString { Darwin.open($0, O_RDONLY | O_NOFOLLOW | O_CLOEXEC) }
        guard descriptor >= 0 else { throw SetupError.invalid }
        defer { Darwin.close(descriptor) }
        var opened = stat()
        guard Darwin.fstat(descriptor, &opened) == 0, metadata(opened) == metadata(before) else { throw SetupError.invalid }
        var data = Data()
        var digest = SHA256()
        var total = 0
        var buffer = [UInt8](repeating: 0, count: 64 * 1024)
        while true {
            let amount = buffer.withUnsafeMutableBytes { Darwin.read(descriptor, $0.baseAddress!, $0.count) }
            if amount < 0 {
                if errno == EINTR { continue }
                throw SetupError.invalid
            }
            if amount == 0 { break }
            guard amount <= maximum - total else { throw SetupError.invalid }
            let chunk = Data(buffer.prefix(amount))
            digest.update(data: chunk)
            if retaining { data.append(chunk) }
            total += amount
        }
        guard Int64(total) == before.st_size, Darwin.fstat(descriptor, &opened) == 0,
              metadata(opened) == metadata(before), metadata(try statAt(url)) == metadata(before) else { throw SetupError.invalid }
        return (data, Entry(metadata: metadata(before), digest: digest.finalize().map { String(format: "%02x", $0) }.joined()))
    }

    private static func metadata(_ info: stat) -> String {
        "\(info.st_dev)|\(info.st_ino)|\(info.st_mode)|\(info.st_nlink)|\(info.st_uid)|\(info.st_gid)|\(info.st_size)|" +
        "\(info.st_mtimespec.tv_sec):\(info.st_mtimespec.tv_nsec)|\(info.st_ctimespec.tv_sec):\(info.st_ctimespec.tv_nsec)|" +
        "\(info.st_birthtimespec.tv_sec):\(info.st_birthtimespec.tv_nsec)|\(info.st_flags)"
    }
}

private extension Array {
    var only: Element? { count == 1 ? first : nil }
}
