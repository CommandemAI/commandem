import Foundation
import XCTest
@testable import CommandemMenuBar

final class ContextDocTests: XCTestCase {
    private let fixture = Data(#"{"schema_version":1,"captured_at":"2026-09-23T12:00:00Z","run_id":"r1","turn_seq":1,"agent":"codex","request_bytes":400,"token_estimate":100,"entries":[{"id":"ctx:1","state":"delivered","kind":"task","identity":"turn:1","revision":"sha256:a","bytes":100,"token_estimate":25,"content":"ship it","permission":"allowed","precedence":"user"},{"id":"ctx:2","state":"considered","kind":"search_result","identity":"memory:m2","bytes":80,"token_estimate":20,"permission":"allowed","retrieval":{"query":"ship","ranker":"term-overlap","score":0.5,"rank":4,"candidates":7},"precedence":"mission","exclusion":"not_selected"}],"unknown":["provider_system_prompt"],"limits":[]}"#.utf8)

    func testDocumentGroupsStatesAndStatesUnknowns() throws {
        let manifest = try XCTUnwrap(ContextDoc.decode(fixture))
        let text = String(ContextDoc.docText(manifest).characters)
        XCTAssertTrue(text.contains("DELIVERED · 1"))
        XCTAssertTrue(text.contains("CONSIDERED · 1"))
        XCTAssertTrue(text.contains("provider_system_prompt"))
        XCTAssertTrue(text.contains("not_selected"))
    }

    func testInspectorShowsRetrievalAndRevision() throws {
        let manifest = try XCTUnwrap(ContextDoc.decode(fixture))
        let text = String(ContextDoc.inspectorText(manifest.entries[1]).characters)
        XCTAssertTrue(text.contains("rank 4/7"))
        XCTAssertTrue(text.contains("term-overlap"))
        XCTAssertTrue(text.contains("not_selected"))
    }

    func testScrolledRegionUsesOneDocument() throws {
        let source = try String(contentsOf: sourceRoot().appendingPathComponent("ContextDoc.swift"), encoding: .utf8)
        let start = try XCTUnwrap(source.range(of: "struct ContextInspectorView"))
        let body = source[start.lowerBound...]
        XCTAssertTrue(body.contains("ScrollView"))
        XCTAssertTrue(body.contains("Text(document)"))
        XCTAssertFalse(body.contains("ForEach"))
    }

    func testChatExposesContextInspectorAction() throws {
        let source = try String(contentsOf: sourceRoot().appendingPathComponent("ChatTranscriptViews.swift"), encoding: .utf8)
        XCTAssertTrue(source.contains("What did the model get?"))
        XCTAssertTrue(source.contains("pendingWindowCommand = \"context\""))
    }

    private func sourceRoot() -> URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
    }
}
