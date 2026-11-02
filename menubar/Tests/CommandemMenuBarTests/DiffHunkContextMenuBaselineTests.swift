import AppKit
import SwiftUI
import XCTest
import CryptoKit
@testable import CommandemMenuBar

/// Existing-API-only bootstrap fixture. No model, Git, clipboard, posted input,
/// popup, focus request, new context-menu API or preference domain is involved.
@MainActor
enum DiffHunkContextMenuFixture {
    enum Invalid: Error { case fixture(String) }
    static let targetKey = NSAttributedString.Key("commandem.diff.hunkContextTarget")
    static let selectedWord = "maskedSecond"

    static func healthy(_ condition: @autoclosure () -> Bool, _ cause: String) throws {
        guard condition() else { XCTFail("INSTRUMENT_INVALID: " + cause); throw Invalid.fixture(cause) }
    }
    static func hunk(_ path: String, _ body: String) -> CommandemDiff.Hunk {
        .init(filePath: path, fileHeader: "diff --git a/\(path) b/\(path)\n--- a/\(path)\n+++ b/\(path)",
              header: "@@ -1 +1 @@", body: body)
    }
    static func render(staged: Bool = false, aligned: Bool = true)
        -> (document: DiffPaneFind.HunkDocument, selection: DiffPaneFind.HunkSelection,
            originalRaw: [CommandemDiff.Hunk]) {
        let raw = [hunk("first.txt", "+PRIVATE-FIRST"), hunk("second.txt", "+PRIVATE-SECOND")]
        let shown = [hunk("first.txt", "+maskedFirst"), hunk("second.txt", "+maskedSecond")]
        let selection = DiffPaneFind.select(display: shown, raw: aligned ? raw : Array(raw.reversed()),
                                            query: "second", lens: [])
        return (DiffPaneFind.document(selection: selection, staged: staged,
                                     untracked: ["second-untracked.txt"]), selection, raw)
    }
    static func healthyRendered(_ fixture: (document: DiffPaneFind.HunkDocument,
                                selection: DiffPaneFind.HunkSelection, originalRaw: [CommandemDiff.Hunk])) throws -> NSRange {
        let text = fixture.document.text.string as NSString
        let word = text.range(of: selectedWord)
        try healthy(word.location != NSNotFound && word.length == selectedWord.utf16.count,
                    "exact second display hunk must be rendered")
        try healthy(!text.contains("PRIVATE-") && !text.contains("maskedFirst"),
                    "filter/redaction must reach the real document builder")
        try FileHandle.standardOutput.write(contentsOf: Data(("DIFF_HUNK_RENDERED_BYTES schema=1 utf8base64=\(Data(fixture.document.text.string.utf8).base64EncodedString())" + "\n").utf8))
        return word
    }
    private static func copyReceipt(_ fields: [String: Any]) throws {
        let json = try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys])
        var line = Data("DIFF_HUNK_COPY_REPRESENTATIONS schema=2 ".utf8)
        line.append(json)
        line.append(0x0A)
        try FileHandle.standardOutput.write(contentsOf: line)
    }
    private static func digest(_ bytes: Data) -> String {
        SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
    }
    // Exact-reader adapter proposal. Swift importer call shapes are compile-UNRUN.
    private enum DirectReaderKind: String, CaseIterable {
        case attributed, string
        var reader: NSPasteboardReading.Type {
            switch self {
            case .attributed: return NSAttributedString.self
            case .string: return NSString.self
            }
        }
        var initializerAvailable: Bool {
            let selector = NSSelectorFromString("initWithPasteboardPropertyList:ofType:")
            switch self {
            case .attributed: return NSAttributedString.instancesRespond(to: selector)
            case .string: return NSString.instancesRespond(to: selector)
            }
        }
    }
    private struct DirectReaderPair {
        let type: NSPasteboard.PasteboardType
        let kind: DirectReaderKind
        let declared: Bool
        let options: NSPasteboard.ReadingOptions
        let initializerAvailable: Bool
    }
    private static func supportsDirectMode(_ pair: DirectReaderPair) -> Bool {
        pair.options.rawValue == 0
            || (pair.options == .asString && pair.type.rawValue == "public.utf8-plain-text")
    }
    private static func directRead(_ bytes: Data, pair: DirectReaderPair) throws -> [Any]? {
        // No board or alternate representations are passed to this initializer.
        let propertyList: Any
        if pair.options.rawValue == 0 {
            propertyList = bytes as NSData
            try copyReceipt([
                "phase": "exactReaderPreprocess", "reader": pair.kind.rawValue,
                "type": pair.type.rawValue, "optionsRaw": pair.options.rawValue,
                "conversion": "rawNSData", "sourcePayloadSHA256": digest(bytes),
                "sourcePayloadCount": bytes.count
            ])
        } else {
            try healthy(pair.options == .asString && pair.type.rawValue == "public.utf8-plain-text",
                        "exact reader refuses unsupported string conversion")
            let decoded = String(data: bytes, encoding: .utf8)
            let roundtrip = decoded.map { Data($0.utf8) }
            try copyReceipt([
                "phase": "exactReaderPreprocess", "reader": pair.kind.rawValue,
                "type": pair.type.rawValue, "optionsRaw": pair.options.rawValue,
                "conversion": "strictUTF8String", "sourcePayloadSHA256": digest(bytes),
                "sourcePayloadCount": bytes.count, "UTF8Decodable": decoded != nil,
                "UTF8RoundtripExact": roundtrip == bytes,
                "roundtripSHA256": roundtrip.map { digest($0) } ?? "",
                "roundtripCount": roundtrip.map { $0.count } ?? -1
            ])
            let text = try XCTUnwrap(decoded,
                "INSTRUMENT_INVALID: exact UTF8 native representation must decode without replacement")
            try healthy(roundtrip == bytes,
                        "strict UTF8 conversion must roundtrip exact native payload bytes")
            propertyList = text
        }
        switch pair.kind {
        case .attributed:
            let value = NSAttributedString(pasteboardPropertyList: propertyList, ofType: pair.type)
            return value.map { [$0 as Any] }
        case .string:
            let value = NSString(pasteboardPropertyList: propertyList, ofType: pair.type)
            return value.map { [$0 as Any] }
        }
    }
    static func nativeSelectedCopy(_ text: NSTextView, expectedBody: String,
                                   forbiddenRawPatches: [String]) throws {
        let before = text.string, selection = text.selectedRange()
        let bodyBytes = Data(before.utf8)
        let expectedRange = (expectedBody as NSString).range(of: selectedWord)
        try healthy(before == expectedBody && Data(expectedBody.utf8) == bodyBytes,
                    "real native carrier must contain exactly the rendered synthetic fixture body")
        try healthy(expectedRange.location != NSNotFound && selection == expectedRange
                    && selection.length == selectedWord.utf16.count,
                    "native copy must begin with the exact selected display word and UTF16 range")
        let selected = (before as NSString).substring(with: selection)
        let selectedBytes = Data(selected.utf8)
        try healthy(selected == selectedWord && selected != before && !selected.isEmpty,
                    "copy treatment must be a proper nonempty subrange, not the full document")
        try healthy(!forbiddenRawPatches.isEmpty && forbiddenRawPatches.allSatisfy {
            !$0.isEmpty && !selected.contains($0)
        }, "selected fixture word must differ from each complete original raw patch")
        let clipboard = NSPasteboard.withUniqueName()
        defer { clipboard.releaseGlobally() }
        let formats = text.writablePasteboardTypes
        try healthy(!formats.isEmpty && Set(formats).count == formats.count,
                    "native copy must advertise a nonempty distinct format list")
        try healthy(text.writeSelection(to: clipboard, types: formats), "native selected-copy writer must succeed")
        let published = try XCTUnwrap(clipboard.types,
                                     "INSTRUMENT_INVALID: native writer must publish a type list")
        try healthy(!published.isEmpty && Set(published).count == published.count,
                    "native writer must publish a nonempty distinct format list")
        try healthy(formats.allSatisfy { published.contains($0) },
                    "every native advertised format must be published before per-format inspection")
        // Record literal actual ordered lists, native UTF16 range, and exact
        // synthetic body bytes. Root can pin baseline/candidate lists from raw.
        try copyReceipt([
            "phase": "nativeSnapshot", "advertisedTypes": formats.map(\.rawValue),
            "publishedTypes": published.map(\.rawValue),
            "selectionLocation": selection.location, "selectionLength": selection.length,
            "bodyUTF8Base64": bodyBytes.base64EncodedString(), "bodySHA256": digest(bodyBytes),
            "selectedUTF8Base64": selectedBytes.base64EncodedString(),
            "rawPatchSHA256": forbiddenRawPatches.map { digest(Data($0.utf8)) },
            "privatePasteboard": true
        ])
        // Preserve the existing aggregate attributed-object control as well.
        let objects = clipboard.readObjects(forClasses: [NSAttributedString.self], options: nil)
        let copied = try XCTUnwrap(objects?.first as? NSAttributedString,
                                  "INSTRUMENT_INVALID: actual native copy must yield attributed text")
        try healthy(objects?.count == 1 && copied.string == selectedWord && copied.string != before,
                    "private clipboard must contain only the selected synthetic word")
        var attributedDecoded = 0, stringDecoded = 0, unknownTypes: [String] = []
        var payloads: [NSPasteboard.PasteboardType: Data] = [:]
        var readerPairs: [DirectReaderPair] = []
        // Inventory EVERY native published type and both reader classes before
        // the first unsupported-mode/initializer refusal or direct decode.
        for type in published {
            let payload = try XCTUnwrap(clipboard.data(forType: type),
                "INSTRUMENT_INVALID: each published native format must materialize on its private board")
            payloads[type] = payload
            for kind in DirectReaderKind.allCases {
                let reader = kind.reader
                let readableTypes = reader.readableTypes(for: clipboard)
                let declared = readableTypes.contains(type)
                let suppliedOptions: NSPasteboard.ReadingOptions? = declared
                    ? reader.readingOptions?(forType: type, pasteboard: clipboard) : nil
                let options = suppliedOptions ?? []
                let initializerAvailable = kind.initializerAvailable
                readerPairs.append(.init(type: type, kind: kind, declared: declared,
                    options: options, initializerAvailable: initializerAvailable))
                try copyReceipt([
                    "phase": "exactReaderInventory", "type": type.rawValue,
                    "reader": kind.rawValue, "declarationContext": "actualNativeSourceBoard",
                    "readableTypes": readableTypes.map(\.rawValue), "exactTypeDeclared": declared,
                    "optionsQueried": declared,
                    "optionsMethodAvailable": suppliedOptions != nil,
                    "optionsOrigin": !declared ? "notQueriedUndeclared" :
                        (suppliedOptions == nil ? "documentedDefaultRawData" : "actualMethod"),
                    "optionsRaw": options.rawValue,
                    "initializerSelector": "initWithPasteboardPropertyList:ofType:",
                    "initializerAvailable": initializerAvailable,
                    "sourcePayloadCount": payload.count, "sourcePayloadSHA256": digest(payload)
                ])
            }
        }
        try copyReceipt([
            "phase": "exactReaderInventoryComplete", "publishedTypeCount": published.count,
            "readerPairCount": readerPairs.count,
            "declaredPairCount": readerPairs.filter { $0.declared }.count,
            "unsupportedDeclaredPairCount": readerPairs.filter {
                $0.declared && (!supportsDirectMode($0) || !$0.initializerAvailable)
            }.count
        ])
        // Fail closed only AFTER the complete inventory has been emitted.
        for pair in readerPairs where pair.declared {
            try healthy(supportsDirectMode(pair),
                "exact reader refuses unsupported readingOptions/type: " + pair.kind.rawValue + ":" + pair.type.rawValue)
            try healthy(pair.initializerAvailable,
                "exact reader requires optional initializer: " + pair.kind.rawValue + ":" + pair.type.rawValue)
        }
        for type in published {
            let payload = try XCTUnwrap(payloads[type])
            try healthy(clipboard.data(forType: type) == payload,
                        "direct decoding must begin with the pinned native source payload")
            let attributedPair = try XCTUnwrap(readerPairs.first { $0.type == type && $0.kind == .attributed })
            let stringPair = try XCTUnwrap(readerPairs.first { $0.type == type && $0.kind == .string })
            let attributedReadable = attributedPair.declared
            let stringReadable = stringPair.declared
            try copyReceipt([
                "phase": "representationBeforeDecode", "type": type.rawValue,
                "bytes": payload.count, "sha256": digest(payload),
                "attributedDecoderDeclared": attributedReadable, "stringDecoderDeclared": stringReadable
            ])
            if attributedReadable {
                let initializerPayload = payload
                try copyReceipt([
                    "phase": "exactReaderInput", "type": type.rawValue, "reader": "attributed",
                    "optionsRaw": attributedPair.options.rawValue,
                    "sourcePayloadSHA256": digest(payload), "sourcePayloadCount": payload.count,
                    "initializerPayloadSHA256": digest(initializerPayload),
                    "initializerPayloadCount": initializerPayload.count,
                    "initializerPayloadEqualsNative": initializerPayload == payload
                ])
                let values = try directRead(initializerPayload, pair: attributedPair)
                let preview = (values?.first as? NSAttributedString)?.string
                try copyReceipt([
                    "phase": "exactReaderResult", "type": type.rawValue, "reader": "attributed",
                    "resultAvailable": preview != nil,
                    "resultClass": (values?.first as? NSObject).map { NSStringFromClass(Swift.type(of: $0)) } ?? "",
                    "decodedUTF8SHA256": preview.map { digest(Data($0.utf8)) } ?? "",
                    "decodedUTF8Count": preview.map { Data($0.utf8).count } ?? -1,
                    "decodedEqualsSelected": preview.map { Data($0.utf8) == selectedBytes } ?? false,
                    "decodedEqualsPoisonSentinel": preview == "outsideSelectionSyntheticControl"
                ])
                try healthy(clipboard.data(forType: type) == payload,
                            "direct attributed decode must preserve native source payload")
                let decoded = try XCTUnwrap(values?.first as? NSAttributedString,
                    "INSTRUMENT_INVALID: declared public attributed decoder must initialize from this exact native payload")
                try healthy(values?.count == 1 && Data(decoded.string.utf8) == selectedBytes
                            && decoded.string != before
                            && forbiddenRawPatches.allSatisfy { !decoded.string.contains($0) },
                            "each publicly decoded attributed representation must contain selected bytes only")
                var metadataRanges = 0
                decoded.enumerateAttribute(targetKey, in: NSRange(location: 0, length: decoded.length)) {
                    value, _, _ in if value != nil { metadataRanges += 1 }
                }
                attributedDecoded += 1
                try copyReceipt([
                    "phase": "representationDecoded", "type": type.rawValue,
                    "decoder": "NSAttributedString.initWithPasteboardPropertyList:ofType:", "selectedBytesExact": true,
                    "decodedTargetAttributeRanges": metadataRanges,
                    "encodedMetadataRetention": "UNKNOWN: decoded projection is not an encoded-graph audit"
                ])
            }
            if stringReadable {
                try copyReceipt([
                    "phase": "exactReaderInput", "type": type.rawValue, "reader": "string",
                    "optionsRaw": stringPair.options.rawValue,
                    "sourcePayloadSHA256": digest(payload), "sourcePayloadCount": payload.count,
                    "initializerPayloadSHA256": digest(payload), "initializerPayloadCount": payload.count,
                    "initializerPayloadEqualsNative": true
                ])
                let values = try directRead(payload, pair: stringPair)
                let preview = (values?.first as? NSString).map { $0 as String }
                try copyReceipt([
                    "phase": "exactReaderResult", "type": type.rawValue, "reader": "string",
                    "resultAvailable": preview != nil,
                    "resultClass": (values?.first as? NSObject).map { NSStringFromClass(Swift.type(of: $0)) } ?? "",
                    "decodedUTF8SHA256": preview.map { digest(Data($0.utf8)) } ?? "",
                    "decodedUTF8Count": preview.map { Data($0.utf8).count } ?? -1,
                    "decodedEqualsSelected": preview.map { Data($0.utf8) == selectedBytes } ?? false
                ])
                try healthy(clipboard.data(forType: type) == payload,
                            "direct string decode must preserve native source payload")
                let decoded = try XCTUnwrap(values?.first as? NSString,
                    "INSTRUMENT_INVALID: declared public string decoder must initialize from this exact native payload")
                let value = decoded as String
                try healthy(values?.count == 1 && Data(value.utf8) == selectedBytes && value != before
                            && forbiddenRawPatches.allSatisfy { !value.contains($0) },
                            "each publicly decoded string representation must contain selected bytes only")
                stringDecoded += 1
                try copyReceipt([
                    "phase": "representationDecoded", "type": type.rawValue,
                    "decoder": "NSString.initWithPasteboardPropertyList:ofType:", "selectedBytesExact": true,
                    "encodedMetadataRetention": "UNKNOWN: string decoder does not audit attributes"
                ])
            }
            if !attributedReadable && !stringReadable {
                unknownTypes.append(type.rawValue)
                try copyReceipt([
                    "phase": "representationUndecoded", "type": type.rawValue,
                    "reason": "Neither public text-reading class declares this type",
                    "decodedText": "UNKNOWN", "encodedMetadataRetention": "UNKNOWN"
                ])
            }
            try healthy(clipboard.data(forType: type) == payload,
                        "public decoding must not alter the exact native source representation")
            try healthy(text.string == before && Data(text.string.utf8) == bodyBytes
                        && text.selectedRange() == selection,
                        "each native representation read must preserve exact body bytes and UTF16 selection")
        }
        try healthy(attributedDecoded > 0 && stringDecoded > 0,
                    "finite sample must exercise at least one attributed and one string public decoder")
        try healthy(text.writablePasteboardTypes == formats && clipboard.types == published,
                    "actual advertised and published ordered type lists must remain pinned through decoding")
        for type in published {
            try healthy(clipboard.data(forType: type) == payloads[type],
                        "source native format bytes must remain pinned through isolated decoding")
        }
        try healthy(text.string == before && text.selectedRange() == selection,
                    "native selected-copy writer must preserve body and range")
        try copyReceipt([
            "phase": "complete", "advertisedTypes": formats.map(\.rawValue),
            "publishedTypes": published.map(\.rawValue), "attributedDecoded": attributedDecoded,
            "stringDecoded": stringDecoded, "undecodedTypes": unknownTypes,
            "bodyBytesExact": true, "selectionExact": true, "privatePasteboard": true,
            "claim": "selected text only for every declared public decoder exercised; opaque metadata UNKNOWN"
        ])
    }
    final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: rect.size)
        }
    }
    static func native(in root: NSView) -> NSTextView? {
        if let text = root as? NSTextView { return text }
        return root.subviews.lazy.compactMap { self.native(in: $0) }.first
    }
    static func withHost(_ root: AnyView,
                         body: (NSHostingView<AnyView>, NSTextView) throws -> Void) throws {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 300)
        let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer {
            host.rootView = AnyView(EmptyView()); host.layoutSubtreeIfNeeded()
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        try healthy(window.isVisible && !window.isKeyWindow && !window.isMainWindow,
                    "private host must remain non-key/non-main")
        let text = try XCTUnwrap(native(in: host), "INSTRUMENT_INVALID: actual PaneTextDocument native carrier required")
        try healthy(text.delegate != nil, "actual production coordinator must be installed")
        try body(host, text)
    }
    static func event(_ text: NSTextView, at range: NSRange) throws -> NSEvent {
        let layout = try XCTUnwrap(text.layoutManager)
        let container = try XCTUnwrap(text.textContainer)
        let window = try XCTUnwrap(text.window)
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
        let rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
        try healthy(glyphs.length > 0 && rect.width > 0 && rect.height > 0
                    && rect.width.isFinite && rect.height.isFinite, "selected glyph treatment must exist")
        let point = text.convert(NSPoint(x: text.textContainerOrigin.x + rect.midX,
                                        y: text.textContainerOrigin.y + rect.midY), to: nil)
        return try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: point,
            modifierFlags: [], timestamp: 0, windowNumber: window.windowNumber, context: nil,
            eventNumber: 1, clickCount: 1, pressure: 1))
    }
    static func menu(_ text: NSTextView) throws -> NSMenu {
        let before = text.string
        let range = (before as NSString).range(of: selectedWord)
        try healthy(range.location != NSNotFound && range.length == selectedWord.utf16.count,
                    "exact display word must reach the native carrier")
        text.setSelectedRange(range)
        try healthy(text.selectedRange() == range, "selection setup must be delivered")
        let request = try event(text, at: range)
        let menu = try XCTUnwrap(text.menu(for: request), "INSTRUMENT_INVALID: actual native menu required")
        try healthy(menu.items.contains { $0.action == #selector(NSText.copy(_:)) },
                    "same native menu must retain Copy")
        try healthy(text.string == before && text.selectedRange() == range,
                    "same native menu must preserve exact body and selection")
        try FileHandle.standardOutput.write(contentsOf: Data(("DIFF_HUNK_NATIVE_HEALTHY schema=1 bodyExact=true selectionExact=true glyphTreatment=true nativeCopy=true" + "\n").utf8))
        return menu
    }
    static func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let selector = try XCTUnwrap(item.action)
        try healthy(target.responds(to: selector), "native item must retain its exact target")
        _ = target.perform(selector, with: item)
    }
}

/// Compiles against baseline production APIs. The expected initial RED is
/// missing rendered target metadata, never a missing-new-API compile error.
@MainActor
final class DiffHunkContextMenuBaselineTests: XCTestCase {
    private typealias Fixture = DiffHunkContextMenuFixture

    func testAlignedProductionBodyCarriesContextTargetAfterHealthyOriginalInlineRoute() throws {
        let fixture = Fixture.render()
        let word = try Fixture.healthyRendered(fixture)
        try Fixture.healthy(fixture.selection.aligned
            && fixture.selection.patch(at: 0)?.patch == fixture.originalRaw[1].patch,
            "filtered target must retain complete original second raw patch")
        var stageLinks: [(range: NSRange, index: Int)] = []
        fixture.document.text.enumerateAttribute(.link,
            in: NSRange(location: 0, length: fixture.document.text.length)) { value, range, _ in
            if let url = value as? URL, let hit = DiffDoc.parseLink(url), hit.action == "stage" {
                stageLinks.append((range, hit.index))
            }
        }
        try Fixture.healthy(stageLinks.count == 1 && stageLinks[0].index == 0,
                            "original inline stage route must be present before new-target lookup")
        try FileHandle.standardOutput.write(contentsOf: Data(("DIFF_HUNK_RENDER_HEALTHY schema=1 filteredSecond=true alignedRaw=true originalStageLink=true rawInvisible=true" + "\n").utf8))
        try FileHandle.standardOutput.write(contentsOf: Data(("DIFF_HUNK_BASELINE_BEFORE_TARGET_LOOKUP schema=1 healthySameDocument=true" + "\n").utf8))
        // Fail fast OUTSIDE any assertion autoclosure, before successor probes.
        let bodyTarget = try XCTUnwrap(fixture.document.text.attribute(Fixture.targetKey,
            at: word.location, effectiveRange: nil) as? NSObject,
            "production rendered hunk body must carry its immutable context target")
        let linkTarget = try XCTUnwrap(fixture.document.text.attribute(Fixture.targetKey,
            at: stageLinks[0].range.location, effectiveRange: nil) as? NSObject)
        XCTAssertTrue(bodyTarget === linkTarget, "whole admitted hunk has one captured target")
    }

    func testUnalignedProductionBodyKeepsDisplayAndOmitsActionTarget() throws {
        let fixture = Fixture.render(aligned: false)
        let word = try Fixture.healthyRendered(fixture)
        XCTAssertFalse(fixture.selection.aligned)
        XCTAssertNil(fixture.selection.patch(at: 0))
        XCTAssertFalse(fixture.document.text.string.contains("[Stage hunk]"))
        XCTAssertNil(fixture.document.text.attribute(Fixture.targetKey, at: word.location, effectiveRange: nil))
    }

    func testActualUnconfiguredNativeCarrierPreservesCopySelectionAndBody() throws {
        let fixture = Fixture.render()
        _ = try Fixture.healthyRendered(fixture)
        var effects = 0
        let root = AnyView(PaneTextDocument(text: fixture.document.text, identifier: "diff.hunk.baseline") { _ in
            effects += 1
        }.frame(width: 640, height: 300))
        try Fixture.withHost(root) { _, text in
            let menu = try Fixture.menu(text)
            try Fixture.nativeSelectedCopy(text, expectedBody: fixture.document.text.string,
                forbiddenRawPatches: fixture.originalRaw.map { $0.patch })
            XCTAssertFalse(menu.items.contains { $0.identifier?.rawValue.hasPrefix("diff.hunk.") == true })
            XCTAssertEqual(effects, 0, "native construction must not click an inline route")
        }
    }
}
