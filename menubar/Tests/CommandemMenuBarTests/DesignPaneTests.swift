import AppKit
import XCTest
@testable import CommandemMenuBar

final class DesignPaneTests: XCTestCase {
    func testImportLoadsAndBoundsImage() throws {
        let bitmap = try XCTUnwrap(NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: 2400, pixelsHigh: 400,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        let valid = dir.appendingPathComponent("fixture.png")
        try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).write(to: valid)
        let loaded = try DesignImage.load(valid)
        XCTAssertEqual(loaded.name, "fixture.png")
        XCTAssertEqual(loaded.thumbnail.width, 1800)
        XCTAssertEqual(loaded.thumbnail.height, 300)
        XCTAssertThrowsError(try DesignImage.load(dir))
        let invalid = dir.appendingPathComponent("corrupt.png")
        try Data("corrupt".utf8).write(to: invalid)
        XCTAssertThrowsError(try DesignImage.load(invalid))
    }

    // MARK: Fixtures

    /// Left half red, right half blue; a 20 px green square at the top left.
    private func halves(width: Int = 200, height: Int = 100, marker: Bool = false) throws -> DesignImage {
        let context = try XCTUnwrap(CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        // Device-space colors: CGColor(red:...) is sRGB and would be converted on fill.
        func device(_ r: CGFloat, _ g: CGFloat, _ b: CGFloat) -> CGColor {
            CGColor(colorSpace: CGColorSpaceCreateDeviceRGB(), components: [r, g, b, 1])!
        }
        context.setFillColor(device(1, 0, 0))
        context.fill(CGRect(x: 0, y: 0, width: width / 2, height: height))
        context.setFillColor(device(0, 0, 1))
        context.fill(CGRect(x: width / 2, y: 0, width: width / 2, height: height))
        if marker {
            // CoreGraphics origin is bottom left, so this is the image's top left.
            context.setFillColor(device(0, 1, 0))
            context.fill(CGRect(x: 0, y: height - 20, width: 20, height: 20))
        }
        return DesignImage(name: marker ? "after.png" : "before.png", thumbnail: try XCTUnwrap(context.makeImage()))
    }

    private func rgb(_ image: CGImage, x: Int, y: Int) throws -> [UInt8] {
        let pixels = try XCTUnwrap(DesignPixels(image, width: image.width, height: image.height))
        let i = (y * image.width + x) * 4
        return Array(pixels.bytes[i..<i + 3])
    }

    // MARK: Regions

    func testDragBecomesAClampedUnitRectAndASlipIsIgnored() {
        let size = CGSize(width: 400, height: 200)
        let rect = DesignRegion.unitRect(from: CGPoint(x: 300, y: 150), to: CGPoint(x: 100, y: 50), in: size)
        XCTAssertEqual(rect, CGRect(x: 0.25, y: 0.25, width: 0.5, height: 0.5))
        let clamped = DesignRegion.unitRect(from: CGPoint(x: 200, y: 100), to: CGPoint(x: 900, y: -50), in: size)
        XCTAssertEqual(clamped, CGRect(x: 0.5, y: 0, width: 0.5, height: 0.5))
        XCTAssertNil(DesignRegion.unitRect(from: CGPoint(x: 10, y: 10), to: CGPoint(x: 12, y: 90), in: size))
    }

    func testCropReturnsOnlyTheMarkedRegion() throws {
        let image = try halves(marker: true)
        let right = try XCTUnwrap(DesignRegion.crop(image.thumbnail, to: CGRect(x: 0.5, y: 0, width: 0.5, height: 1)))
        XCTAssertEqual(right.width, 100)
        XCTAssertEqual(right.height, 100)
        XCTAssertEqual(try rgb(right, x: 2, y: 2), [0, 0, 255])
        XCTAssertEqual(try rgb(right, x: 97, y: 97), [0, 0, 255])
        // Unit space is top-left origin: the green marker is in the top-left tenth.
        let corner = try XCTUnwrap(DesignRegion.crop(image.thumbnail, to: CGRect(x: 0, y: 0, width: 0.1, height: 0.2)))
        XCTAssertEqual(try rgb(corner, x: 10, y: 10), [0, 255, 0])
        let bounded = try XCTUnwrap(DesignRegion.crop(image.thumbnail, to: CGRect(x: 0, y: 0, width: 1, height: 1), maxPixel: 50))
        XCTAssertEqual(bounded.width, 50)
        XCTAssertEqual(bounded.height, 25)
    }

    func testDraftBoundsRegionsAndDropsThemWithTheirImage() throws {
        let draft = DesignPaneDraft()
        XCTAssertFalse(draft.addAnnotation(slot: .reference, rect: CGRect(x: 0, y: 0, width: 0.5, height: 0.5)),
                       "a region needs an image")
        draft.setImage(try halves(), for: .reference)
        for _ in 0..<DesignRegion.limit {
            XCTAssertTrue(draft.addAnnotation(slot: .reference, rect: CGRect(x: 0, y: 0, width: 0.5, height: 0.5)))
        }
        XCTAssertFalse(draft.addAnnotation(slot: .reference, rect: CGRect(x: 0, y: 0, width: 0.5, height: 0.5)))
        XCTAssertEqual(draft.annotations.count, DesignRegion.limit)
        draft.setImage(try halves(marker: true), for: .reference)
        XCTAssertTrue(draft.annotations.isEmpty, "regions described the replaced pixels")
        XCTAssertNil(draft.selectedAnnotation)
    }

    func testReplacingTheBuildCaptureKeepsThePreviousOne() throws {
        let draft = DesignPaneDraft()
        draft.setImage(try halves(), for: .evidence)
        XCTAssertNil(draft.previousCapture)
        draft.diffBase = .previous
        XCTAssertNil(draft.diffPair)
        draft.setImage(try halves(marker: true), for: .evidence)
        XCTAssertEqual(draft.previousCapture?.name, "before.png")
        XCTAssertEqual(draft.diffPair?.before.name, "before.png")
        XCTAssertEqual(draft.diffPair?.after.name, "after.png")
    }

    // MARK: Diff

    func testDiffCountsChangedPixelsAndLocatesThem() throws {
        let before = try halves(), after = try halves(marker: true)
        let same = try XCTUnwrap(DesignDiff.compare(before: before, after: before))
        XCTAssertEqual(same.changedPixels, 0)
        XCTAssertNil(same.bounds)
        XCTAssertEqual(same.summary, "No pixel differs beyond the tolerance.")

        let diff = try XCTUnwrap(DesignDiff.compare(before: before, after: after))
        XCTAssertEqual(diff.totalPixels, 200 * 100)
        XCTAssertEqual(diff.changedPixels, 20 * 20)
        XCTAssertEqual(diff.bounds, CGRect(x: 0, y: 0, width: 0.1, height: 0.2))
        XCTAssertFalse(diff.sizeMismatch)
        XCTAssertEqual(diff.summary, "2.0% of pixels differ.")
        XCTAssertEqual(try rgb(diff.overlay, x: 5, y: 5), [255, 0, 170], "changed pixels carry the marker color")
        XCTAssertNotEqual(try rgb(diff.overlay, x: 150, y: 50), [255, 0, 170])

        let scaled = try XCTUnwrap(DesignDiff.compare(before: try halves(width: 100, height: 50), after: before))
        XCTAssertTrue(scaled.sizeMismatch)
        XCTAssertTrue(scaled.summary.contains("different sizes"))
    }

    // MARK: Handoff

    func testBriefNumbersRegionsAndAttachesOneCropEach() throws {
        let reference = try halves(), build = try halves(marker: true)
        let images: [DesignImageSlot: DesignImage] = [.reference: reference, .evidence: build]
        let annotations = [
            DesignAnnotation(slot: .evidence, rect: CGRect(x: 0, y: 0, width: 0.1, height: 0.2), note: "Stray green\nsquare"),
            DesignAnnotation(slot: .reference, rect: CGRect(x: 0.5, y: 0, width: 0.5, height: 1)),
        ]
        let diff = DesignDiff.compare(before: reference, after: build)
        let brief = try XCTUnwrap(DesignHandoff.brief(note: "  Match the reference. ", annotations: annotations,
                                                      images: images, diff: diff))
        XCTAssertEqual(brief.images.count, 2)
        XCTAssertEqual(brief.crops.map(\.width), [20, 100])
        let first = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(Data(base64Encoded: brief.images[0]))))
        XCTAssertEqual([first.pixelsWide, first.pixelsHigh], [20, 20], "the attachment is the crop, not the whole image")
        XCTAssertTrue(brief.text.contains(
            "1. Build capture \"after.png\", left 0% top 0% width 10% height 20% (20 x 20 px of 200 x 100): Stray green square"))
        XCTAssertTrue(brief.text.contains("2. Reference \"before.png\", left 50% top 0% width 50% height 100%"))
        XCTAssertTrue(brief.text.contains("(no note)"))
        XCTAssertTrue(brief.text.contains("Overall note:\nMatch the reference."))
        XCTAssertTrue(brief.text.contains("2.0% of pixels differ."))
        XCTAssertFalse(brief.text.contains("\u{2014}"), "no em-dash in owner-visible text")

        XCTAssertNil(DesignHandoff.brief(note: " \n", annotations: [], images: images, diff: nil))
        // A region whose image is gone is not listed and attaches nothing.
        let orphan = try XCTUnwrap(DesignHandoff.brief(note: "note", annotations: annotations,
                                                       images: [.reference: reference], diff: nil))
        XCTAssertEqual(orphan.images.count, 1)
        XCTAssertTrue(orphan.text.contains("1. Reference"))
    }

    @MainActor
    func testStagingFillsTheComposerAndSendsNothing() throws {
        let chat = CommandemChat()
        chat.pendingDraft = "existing draft"
        let brief = try XCTUnwrap(DesignHandoff.brief(
            note: "note", annotations: [DesignAnnotation(slot: .reference, rect: CGRect(x: 0, y: 0, width: 1, height: 1))],
            images: [.reference: try halves()], diff: nil))
        DesignHandoff.stage(brief, in: chat)
        XCTAssertEqual(chat.pendingImages, brief.images)
        XCTAssertEqual(chat.pendingDraft, "existing draft\n" + brief.text)
        XCTAssertTrue(chat.messages.isEmpty, "staging must not add a turn")
        XCTAssertFalse(chat.isRunning, "staging must not start a chat process")
        XCTAssertFalse(chat.busy)
        // The only route to a chat from the pane is the staging call above.
        var dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while dir.path != "/", !FileManager.default.fileExists(atPath: dir.appendingPathComponent("Package.swift").path) {
            dir.deleteLastPathComponent()
        }
        for file in ["DesignPane.swift", "DesignPaneLogic.swift"] {
            let source = try String(contentsOf: dir.appendingPathComponent("Sources/CommandemMenuBar/\(file)"), encoding: .utf8)
            for forbidden in [".send(", "sendOwnerMessage", ".start(", "CommandemExec", "CommandemDispatch"] {
                XCTAssertFalse(source.contains(forbidden), "\(file) must not contain \(forbidden)")
            }
        }
    }

    // MARK: Capture

    @MainActor
    func testWindowCaptureClosesThePaneCapturesAndAlwaysReopens() async throws {
        struct Refused: Error {}
        let image = try halves()
        var steps: [String] = []
        let ok = await DesignCapture.windowBehindPane(
            close: { steps.append("close") }, settle: { steps.append("settle") },
            capture: { steps.append("capture"); return URL(fileURLWithPath: "/nonexistent/capture.png") },
            load: { url in DesignImage(name: url.lastPathComponent, thumbnail: image.thumbnail) },
            reopen: { steps.append("reopen") })
        XCTAssertEqual(steps, ["close", "settle", "capture", "reopen"])
        XCTAssertEqual(try ok.get().name, "capture.png")

        steps = []
        let failed = await DesignCapture.windowBehindPane(
            close: { steps.append("close") }, settle: {},
            capture: { steps.append("capture"); throw Refused() },
            load: { _ in XCTFail("no load after a failed capture"); return image },
            reopen: { steps.append("reopen") })
        XCTAssertEqual(steps, ["close", "capture", "reopen"], "a failed capture still reopens the pane")
        XCTAssertThrowsError(try failed.get())

        let unreadable = await DesignCapture.windowBehindPane(
            close: {}, settle: {}, capture: { URL(fileURLWithPath: "/nonexistent/capture.png") },
            load: { try DesignImage.load($0) }, reopen: { steps.append("reopen-2") })
        XCTAssertThrowsError(try unreadable.get())
        XCTAssertEqual(steps.last, "reopen-2")
    }

    func testRegionListIsOneDocumentWithANumberPerRegion() throws {
        let draft = DesignPaneDraft()
        draft.setImage(try halves(), for: .reference)
        draft.addAnnotation(slot: .reference, rect: CGRect(x: 0, y: 0, width: 0.5, height: 0.5))
        draft.setNote("Too wide", for: try XCTUnwrap(draft.selectedAnnotation))
        draft.addAnnotation(slot: .reference, rect: CGRect(x: 0.5, y: 0, width: 0.5, height: 0.5))
        XCTAssertEqual(String(draft.regionList.characters), "1  Reference: Too wide\n2  Reference: no note yet")
        draft.brief = DesignHandoff.brief(note: "n", annotations: draft.annotations, images: [:], diff: nil)
        XCTAssertNotNil(draft.brief)
        draft.setNote("Too narrow", for: try XCTUnwrap(draft.selectedAnnotation))
        XCTAssertNil(draft.brief, "an edit after the preview clears it, so staged text is always the reviewed text")
    }
}
