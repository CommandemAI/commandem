import AppKit
import CryptoKit
import Vision
import XCTest
@testable import CommandemMenuBar

/// Pure test-observer transform. The pixel rectangle uses the CGImage's
/// top-left origin; Vision boxes use a lower-left origin within that crop.
struct ProjectNewsTaskViewportGeometry {
    struct Failure: Error, CustomStringConvertible { let description: String }
    let rootBounds: NSRect
    let rootIsFlipped: Bool
    let viewportInRoot: NSRect
    let pixelRect: CGRect
    let scaleX: CGFloat
    let scaleY: CGFloat

    init(rootBounds: NSRect, rootIsFlipped: Bool, viewportInRoot: NSRect,
         pixelsWide: Int, pixelsHigh: Int) throws {
        guard rootBounds.size.width > 0, rootBounds.size.height > 0, pixelsWide > 0, pixelsHigh > 0,
              [rootBounds.minX, rootBounds.minY, rootBounds.width, rootBounds.height,
               viewportInRoot.minX, viewportInRoot.minY, viewportInRoot.width, viewportInRoot.height].allSatisfy(\.isFinite),
              viewportInRoot.size.width > 0, viewportInRoot.size.height > 0,
              rootBounds.contains(viewportInRoot) else {
            throw Failure(description: "INVALID viewport crop: nonfinite, empty, or outside root")
        }
        let sx = CGFloat(pixelsWide) / rootBounds.width
        let sy = CGFloat(pixelsHigh) / rootBounds.height
        let left = (viewportInRoot.minX - rootBounds.minX) * sx
        let right = (viewportInRoot.maxX - rootBounds.minX) * sx
        let top = (rootIsFlipped ? viewportInRoot.minY - rootBounds.minY : rootBounds.maxY - viewportInRoot.maxY) * sy
        let bottom = top + viewportInRoot.height * sy
        // Admit whole native pixels wholly inside the actual viewport. Never
        // expand into another section or interpolate/rescale rendered pixels.
        let pixelLeft = ceil(left), pixelTop = ceil(top)
        let pixelRight = floor(right), pixelBottom = floor(bottom)
        // Validate the ordered edges BEFORE constructing CGRect. An inward
        // interval containing no whole pixel can have a negative difference;
        // CGRect's derived dimensions cannot establish that edge ordering.
        guard [pixelLeft, pixelTop, pixelRight, pixelBottom].allSatisfy(\.isFinite),
              pixelRight > pixelLeft, pixelBottom > pixelTop else {
            throw Failure(description: "INVALID viewport crop: no contained integral pixels")
        }
        let crop = CGRect(x: pixelLeft, y: pixelTop,
                          width: pixelRight - pixelLeft, height: pixelBottom - pixelTop)
        guard crop.width > 0, crop.height > 0,
              CGRect(x: 0, y: 0, width: CGFloat(pixelsWide), height: CGFloat(pixelsHigh)).contains(crop) else {
            throw Failure(description: "INVALID viewport crop: no contained integral pixels")
        }
        self.rootBounds = rootBounds
        self.rootIsFlipped = rootIsFlipped
        self.viewportInRoot = viewportInRoot
        self.pixelRect = crop
        self.scaleX = sx
        self.scaleY = sy
    }

    func rootRect(forVisionBox box: CGRect) throws -> NSRect {
        guard [box.minX, box.minY, box.width, box.height].allSatisfy(\.isFinite),
              box.size.width > 0, box.size.height > 0, CGRect(x: 0, y: 0, width: 1, height: 1).contains(box) else {
            throw Failure(description: "INVALID viewport crop: Vision box outside admitted crop")
        }
        let x = rootBounds.minX + (pixelRect.minX + box.minX * pixelRect.width) / scaleX
        let top = pixelRect.minY + (1 - box.maxY) * pixelRect.height
        let y = rootIsFlipped ? rootBounds.minY + top / scaleY
            : rootBounds.maxY - (top + box.height * pixelRect.height) / scaleY
        let result = NSRect(x: x, y: y, width: box.width * pixelRect.width / scaleX,
                            height: box.height * pixelRect.height / scaleY)
        guard viewportInRoot.contains(result) else {
            throw Failure(description: "INVALID viewport crop: mapped target outside actual viewport")
        }
        return result
    }
}

/// Test-only opener for the admitted synthetic full Roadmap placements.
/// Each opening requires a fresh witnessed frame; this helper returns only the
/// installed field, leaving native editing and continuity assertions to callers.
/// Preregistered: each initial/afterMissionReturn opening gets ONE fresh full
/// owned raster (memory by default), qualified source-over/known2x2 controls,
/// fixed accurate en-US top1 OCR >=0.5 on the actual unscaled mission viewport,
/// exactly one fixed task-caption variant, known Campaigns AND Missions
/// positives, and SAME-size blank negative. Full originals retained; no resize,
/// source-coordinate guessing, OCR retries, key request, activation or submit.
/// Public fitting+ordering precedes capture; exact qualified ReadingState and
/// host observers must survive preparation/capture/OCR unchanged. Fresh demand
/// is measured per opening (initial1, return5 are caller states, not constants).
/// One local UP-before-DOWN pair can return a newly installed exact field only;
/// public native editing/focus qualification belongs to the strong caller.
/// Queue amendment: UP alone uses local CG metadata nonce/integer timestamp,
/// qualified by queue-only right/wrong-tag controls. No CGEvent posting/global
/// HID; DOWN remains the factory event. Those controls do not prove tracking.
@MainActor
struct ProjectNewsTaskFieldOpener {
    enum Opening: String { case initial, afterMissionReturn }
    static func open(_ fixture: ProjectNewsMountedFixture, opening: Opening,
                     captureDir: URL? = nil) async throws -> NSTextField {
        try await Self().perform(fixture, opening: opening, captureDir: captureDir)
    }
    private struct Anchors: Equatable {
        // Optional for the same reason `Demand.reader` is (Mission:
        // m-6719091c, Phase B follow-up): a task-field-only scenario with
        // no News tab ever selected has no news NSTextView to anchor at
        // all. `fixture.newsText()` throws for that case; `anchors(_:)`
        // below catches exactly that one Failure and treats it as "no
        // news anchor", never silently swallowing any other error.
        let news: ReadingState?
        let missions: [ReadingState]
        let hosts: Set<ObjectIdentifier>
    }
    private struct Demand: Equatable {
        let reader: ObjectIdentifier?
        let calls: Int
        let polls: Int
        let displayed: String?
        let staged: String?
        let unavailable: ProjectNewsReader.Unavailable?
    }
    private func invalid(_ reason: String) -> ProjectNewsMountedFixture.Failure {
        .init(description: "INVALID task-field opener: " + reason)
    }
    private func demand(_ fixture: ProjectNewsMountedFixture) throws -> Demand {
        // Mission: m-6719091c, Phase B follow-up -- News and Missions/
        // Campaigns are mutually exclusive tabs now, so a task-field-only
        // scenario (no news interaction at all, e.g.
        // ProjectNewsDraftContinuityTests.testMissionTaskDraftSurvivesSelectionRoundTripIndependentOfNews)
        // has NO reader at all. Tolerate that as a trivially-quiescent
        // "no news" demand instead of requiring exactly one -- the
        // original `fixture.readers.count == 1` requirement below is
        // still correct and unchanged for every caller that DOES have an
        // active reader (every pre-existing use of this opener).
        if fixture.readers.isEmpty {
            guard fixture.script.pendingCount == 0, fixture.clock.pendingCount == 0,
                  fixture.sessions.visibleSubscriptionCount == 0 else {
                throw invalid("no reader but news demand is not quiescent")
            }
            return Demand(reader: nil, calls: 0, polls: 0, displayed: nil, staged: nil, unavailable: nil)
        }
        guard fixture.readers.count == 1, let reader = fixture.readers.first,
              reader.visible, reader.currentTask == nil, fixture.script.pendingCount == 0,
              fixture.sessions.visibleSubscriptionCount == 1, fixture.sessions.storedSessionCount == 1,
              fixture.clock.pendingCount == 1, !fixture.script.calls.isEmpty,
              fixture.script.calls.allSatisfy({ $0.executable == fixture.pipeline.executable && $0.limit == 5
                  && $0.project.utf8.elementsEqual(fixture.project.utf8) }) else { throw invalid("reader/demand not quiescent and exact") }
        return Demand(reader: ObjectIdentifier(reader), calls: fixture.script.calls.count, polls: fixture.clock.pendingCount,
            displayed: reader.displayed?.response.snapshotId, staged: reader.staged?.response.snapshotId, unavailable: reader.unavailable)
    }
    private func anchors(_ fixture: ProjectNewsMountedFixture) throws -> Anchors {
        Anchors(news: try fixture.newsTextIfPresent().map(state), missions: fixture.missionTexts.map(state),
                hosts: hosts(in: fixture.window))
    }
    private func editor(_ fixture: ProjectNewsMountedFixture) throws -> NSScrollView {
        var links = Set<Int>(), scrolls: [ObjectIdentifier: NSScrollView] = [:]
        for text in fixture.missionTexts where text.delegate is DecoratedDocInlineView.Coordinator {
            guard let storage = text.textStorage else { continue }
            var urls: [URL] = []
            storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, _, _ in
                if let url = value as? URL, url.scheme == "commandem" { urls.append(url) }
            }
            guard urls.contains(where: { $0.host == "pdetail" }) else { continue }
            for url in urls where url.host == "mission" { if let index = Int(url.lastPathComponent) { links.insert(index) } }
            if let scroll = text.enclosingScrollView, scroll.window === fixture.window { scrolls[ObjectIdentifier(scroll)] = scroll }
        }
        guard !links.contains(0), links.contains(1), scrolls.count == 1, let scroll = scrolls.values.first else {
            throw invalid("actual selected0/editor-scroll witness missing")
        }
        return scroll
    }
    private func settle(_ fixture: ProjectNewsMountedFixture) async {
        fixture.settle()
        for _ in 0..<2 { await withCheckedContinuation { c in DispatchQueue.main.async { c.resume() } } }
        fixture.settle()
    }
    private func perform(_ fixture: ProjectNewsMountedFixture, opening: Opening, captureDir: URL?) async throws -> NSTextField {
        guard fixture.placement == .primary || fixture.placement == .companionFull else { throw invalid("task opening requires full editor") }
        // Mission: m-6719091c, Phase B follow-up -- mirrors demand(_:)'s
        // zero-reader tolerance below. A task-field-only scenario (no News
        // tab ever selected, e.g.
        // testMissionTaskDraftSurvivesSelectionRoundTripIndependentOfNews)
        // never schedules the news reader's clock work at all, so the
        // original unconditional `clock.pendingCount == 1` wait for that
        // case would spin until settleUntil's own timeout -- this was
        // missed when demand(_:) was made tolerant, and is fixed here to
        // match it exactly. Every caller WITH an active reader keeps the
        // original, unchanged wait.
        try await fixture.settleUntil {
            fixture.readers.isEmpty
                ? fixture.clock.pendingCount == 0
                : fixture.readers.first?.currentTask == nil && fixture.clock.pendingCount == 1
        }
        await settle(fixture)
        let before = try anchors(fixture), expectedDemand = try demand(fixture), window = fixture.window
        let initialFrame = window.frame, root = try XCTUnwrap(window.contentView)
        guard let visible = NSScreen.screens.map(\.visibleFrame).first(where: { $0.width >= initialFrame.width && $0.height >= initialFrame.height }) else {
            throw invalid("no existing visible screen fits unchanged window")
        }
        window.setFrameOrigin(NSPoint(x: visible.midX - initialFrame.width / 2, y: visible.midY - initialFrame.height / 2))
        window.orderFront(nil)
        await settle(fixture)
        let preparedAnchors = try anchors(fixture), preparedDemand = try demand(fixture)
        let admission: [String: Any] = ["opening": opening.rawValue, "placement": String(describing: fixture.placement),
            "news_equal": preparedAnchors.news == before.news,
            "missions_equal": preparedAnchors.missions == before.missions,
            "hosts_equal": preparedAnchors.hosts == before.hosts, "demand_equal": preparedDemand == expectedDemand,
            "fitted": visible.contains(window.frame), "visible": window.isVisible, "key": window.isKeyWindow,
            "app_hidden": NSApp.isHidden, "same_frame_size": window.frame.size == initialFrame.size,
            "root_bounds": NSStringFromRect(root.bounds), "root_visible": !root.isHiddenOrHasHiddenAncestor,
            "opaque": window.isOpaque]
        print("news_task_preparation " + String(decoding: try JSONSerialization.data(withJSONObject: admission, options: [.sortedKeys]), as: UTF8.self))
        guard preparedAnchors == before, preparedDemand == expectedDemand,
              visible.contains(window.frame), window.isVisible, !window.isKeyWindow, !NSApp.isHidden,
              window.frame.size == initialFrame.size, root.bounds.size == NSSize(width: 1200, height: 800),
              !root.isHiddenOrHasHiddenAncestor, window.isOpaque else { throw invalid("public window admission changed installed state") }
        let scroll = try editor(fixture), clip = scroll.contentView
        let frame = window.frame, bounds = root.bounds, flipped = root.isFlipped
        let missionClip = clip.convert(clip.bounds, to: nil), clipBounds = clip.bounds, backing = window.backingScaleFactor
        let background = try XCTUnwrap(window.backgroundColor), backgroundRGBA = try rgba(background)
        guard missionClip.width > 0, missionClip.height >= 96, backgroundRGBA[3] >= 0.999 else { throw invalid("mission viewport or opaque canvas missing") }
        func checkpoint() throws {
            guard window.contentView === root, window.frame == frame, root.bounds == bounds, root.isFlipped == flipped,
                  window.backingScaleFactor == backing, visible.contains(window.frame), window.isVisible, !window.isKeyWindow, !NSApp.isHidden,
                  try self.anchors(fixture) == before, try self.demand(fixture) == expectedDemand,
                  try self.editor(fixture) === scroll, clip.bounds == clipBounds, clip.convert(clip.bounds, to: nil) == missionClip,
                  try self.rgba(try XCTUnwrap(window.backgroundColor)) == backgroundRGBA else { throw self.invalid("fresh installed/capture geometry changed") }
        }
        let controls = try compositeControls(background: background)
        guard controls.values.allSatisfy({ $0 }) else { throw invalid("known2x2 source-over/wrong-blank controls failed") }
        guard backing.isFinite, backing > 0, bounds.width * backing <= 4096, bounds.height * backing <= 4096,
              bounds.width * bounds.height * backing * backing <= 16_000_000 else { throw invalid("native raster would exceed memory cap") }
        root.displayIfNeeded()
        let raw = try XCTUnwrap(root.bitmapImageRepForCachingDisplay(in: root.bounds))
        guard raw.pixelsWide > 0, raw.pixelsHigh > 0, raw.pixelsWide <= 4096, raw.pixelsHigh <= 4096,
              raw.pixelsWide * raw.pixelsHigh <= 16_000_000,
              abs(CGFloat(raw.pixelsWide) / bounds.width - backing) < 0.000001,
              abs(CGFloat(raw.pixelsHigh) / bounds.height - backing) < 0.000001 else { throw invalid("actual raw bitmap exceeds cap or native scale") }
        root.cacheDisplay(in: root.bounds, to: raw)
        try checkpoint()
        let result = try composite(raw, over: background)
        let checks = try compositeChecks(source: raw, result: result, background: background)
        print("news_task_composition " + String(decoding: try JSONSerialization.data(withJSONObject: checks, options: [.sortedKeys]), as: UTF8.self))
        guard checks.values.allSatisfy({ $0 }) else {
            try record(["stage": "composition-admission-failed-no-OCR-no-action", "checks": checks,
                        "click_performed": false, "placement": String(describing: fixture.placement)],
                identity: "composition-diagnostic-" + UUID().uuidString, captureDir: captureDir,
                raw: try raw.representation(using: .png, properties: [:]),
                image: try result.representation(using: .png, properties: [:]), blank: nil)
            throw invalid("qualified source-over observer rejected raster")
        }
        let image = try XCTUnwrap(result.cgImage)
        guard image.width <= 4096, image.height <= 4096, image.width * image.height <= 16_000_000,
              abs(CGFloat(image.width) / bounds.width - backing) < 0.000001,
              abs(CGFloat(image.height) / bounds.height - backing) < 0.000001 else { throw invalid("native full-raster scale/cap mismatch") }
        let cropGeometry = try ProjectNewsTaskViewportGeometry(rootBounds: bounds, rootIsFlipped: flipped,
            viewportInRoot: root.convert(missionClip, from: nil), pixelsWide: image.width, pixelsHigh: image.height)
        let crop = try XCTUnwrap(image.cropping(to: cropGeometry.pixelRect))
        let blank = try ocrBlankImage(width: image.width, height: image.height, background: background)
        let blankCrop = try XCTUnwrap(blank.cropping(to: cropGeometry.pixelRect))
        let observations = try Self.ocr(crop), negative = try Self.ocr(blankCrop)
        try checkpoint()
        let eligible = observations.filter { $0.confidence >= 0.5 && Self.exactTaskCaption($0.text) }
        let blankMatches = negative.filter { $0.confidence >= 0.5 && Self.exactTaskCaption($0.text) }
        // Known-positive OCR words. They used to be the Missions | Campaigns
        // picker labels, which sat INSIDE this scroll viewport; the section strip
        // that replaced the picker lives above the pane, outside it. The probe's
        // meaning is unchanged (the OCR must read real, visible text in this
        // crop), so it now names the fixture mission's own title words.
        let knownControls = Dictionary(uniqueKeysWithValues: ["Fixture", "preserve"].map { word in
            (word, observations.contains {
                $0.confidence >= 0.5 && $0.text.range(of: "\\b" + word + "\\b", options: .regularExpression) != nil
            })
        })
        let knownPositive = knownControls.values.allSatisfy { $0 }
        let rawBytes = try XCTUnwrap(raw.representation(using: .png, properties: [:]))
        let bytes = try XCTUnwrap(result.representation(using: .png, properties: [:]))
        let blankBytes = try XCTUnwrap(NSBitmapImageRep(cgImage: blank).representation(using: .png, properties: [:]))
        let cropBytes = try XCTUnwrap(NSBitmapImageRep(cgImage: crop).representation(using: .png, properties: [:]))
        let cropPixels = try canonicalRGBA(NSBitmapImageRep(cgImage: crop))
        let identity = opening.rawValue + "-" + UUID().uuidString
        let imageHash = sha(bytes)
        // Diagnostic only: preserve every actual top candidate, including
        // ineligible text, without changing recognition or admission criteria.
        func observationRows(_ values: [OCRText]) -> [[String: Any]] {
            values.map { value in
                ["text": value.text, "confidence": value.confidence,
                 "normalized_box": ["x": Double(value.box.origin.x), "y": Double(value.box.origin.y),
                                    "width": Double(value.box.width), "height": Double(value.box.height)]]
            }
        }
        var receipt: [String: Any] = ["opening": opening.rawValue, "witness": identity, "raw_sha256": sha(rawBytes),
            "image_sha256": imageHash, "blank_sha256": sha(blankBytes), "calls": expectedDemand.calls,
            "window_number": window.windowNumber, "window_frame": NSStringFromRect(frame), "root_bounds": NSStringFromRect(bounds),
            "mission_clip_window": NSStringFromRect(missionClip), "backing_scale": backing,
            "ocr_coordinate_space": "unscaled_native_mission_viewport_crop",
            "crop_pixel_rect": NSStringFromRect(cropGeometry.pixelRect), "crop_width": crop.width, "crop_height": crop.height,
            "crop_png_sha256": sha(cropBytes), "crop_pixel_sha256": sha(Data(cropPixels.bytes)),
            "crop_pixel_format": "canonical_sRGB_premultiplied_RGBA8_row_major", "viewport_root": NSStringFromRect(cropGeometry.viewportInRoot),
            "root_flipped": flipped, "crop_scale_x": cropGeometry.scaleX, "crop_scale_y": cropGeometry.scaleY,
            "composition_controls": controls, "composition_checks": checks, "eligible_count": eligible.count,
            "blank_matches": blankMatches.count, "known_ocr_controls": knownControls,
            "ocr_observations": observationRows(observations), "blank_ocr_observations": observationRows(negative),
            "known_ocr_positive": knownPositive, "click_performed": false,
            "claim": "fresh frame witness only; no UI acceptance verdict"]
        if eligible.count == 1 {
            receipt["caption"] = eligible[0].text; receipt["confidence"] = eligible[0].confidence
            receipt["target_window"] = NSStringFromRect(root.convert(try cropGeometry.rootRect(forVisionBox: eligible[0].box), to: nil))
        }
        try record(receipt, identity: identity, captureDir: captureDir, raw: rawBytes, image: bytes, blank: blankBytes)
        guard eligible.count == 1, blankMatches.isEmpty, knownPositive else { throw invalid("fresh OCR target/positive/negative admission failed") }
        let local = try cropGeometry.rootRect(forVisionBox: eligible[0].box), target = root.convert(local, to: nil)
        guard bounds.insetBy(dx: -0.5, dy: -0.5).contains(local), missionClip.contains(target) else { throw invalid("positive target is not fully inside actual mission clip") }
        let witness = LocalTaskFieldOpenWitness(evidence: .uniqueValidatedOCR(receipt: sha(bytes) + "#" + identity),
            caption: "Add task…", windowNumber: window.windowNumber, frameInWindow: target,
            revalidate: { currentWindow, currentClip in
                try checkpoint()
                return currentWindow === window && currentClip == missionClip && self.sha(bytes) == imageHash
            })
        receipt["click_performed"] = NSNull() // Helper may fail before or after its one pair; do not invent a negative.
        receipt["action_stage"] = "single pair helper entered; consult explicit event/field markers"
        try record(receipt, identity: identity, captureDir: captureDir, raw: nil, image: nil, blank: nil)
        let field: NSTextField
        do { field = try await deliverOneWitnessedTaskFieldOpen(witness, fixture: fixture, missionScroll: scroll) }
        catch {
            receipt["action_stage"] = "helper failed; pair outcome is not inferred"
            receipt["error"] = String(reflecting: error)
            try? record(receipt, identity: identity, captureDir: captureDir, raw: nil, image: nil, blank: nil)
            throw error
        }
        guard try demand(fixture) == expectedDemand else { throw invalid("field action changed news demand") }
        receipt["click_performed"] = true; receipt["new_exact_field"] = String(describing: ObjectIdentifier(field))
        try record(receipt, identity: identity, captureDir: captureDir, raw: nil, image: nil, blank: nil)
        return field
    }
    private func record(_ value: [String: Any], identity: String, captureDir: URL?, raw: Data?, image: Data?, blank: Data?) throws {
        let bytes = try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
        print("news_task_field_opener " + String(decoding: bytes, as: UTF8.self))
        guard let directory = captureDir else { return }
        guard directory.isFileURL, directory.path.hasPrefix("/"), !directory.path.utf8.contains(0),
              !directory.path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else { throw invalid("captureDir must be explicit absolute private file URL") }
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let permissions = try FileManager.default.attributesOfItem(atPath: directory.path)[.posixPermissions] as? NSNumber
        guard let permissions, permissions.intValue & 0o077 == 0 else { throw invalid("capture directory is not private") }
        for (suffix, data) in [("-raw.png", raw), (".png", image), ("-blank.png", blank), (".json", Optional(bytes))] {
            guard let data else { continue }
            let file = directory.appendingPathComponent(identity + suffix)
            if suffix != ".json", FileManager.default.fileExists(atPath: file.path) { throw invalid("witness artifact already exists") }
            try data.write(to: file, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        }
    }

    private struct ReadingState: Equatable {
        let view: ObjectIdentifier
        let storage: ObjectIdentifier?
        let document: ObjectIdentifier?
        let memoKey: Int?
        let text: String
        let range: NSRange
        let origin: NSPoint?
    }

    private func state(_ text: NSTextView) -> ReadingState {
        let news = text.delegate as? ProjectNewsDocumentView.Coordinator
        let regular = text.delegate as? DecoratedDocView.Coordinator
        let inline = text.delegate as? DecoratedDocInlineView.Coordinator
        return ReadingState(view: ObjectIdentifier(text), storage: text.textStorage.map(ObjectIdentifier.init),
            document: news?.document.map(ObjectIdentifier.init), memoKey: regular?.key ?? inline?.key,
            text: text.string, range: text.selectedRange(), origin: text.enclosingScrollView?.contentView.bounds.origin)
    }

    private func hosts(in window: NSWindow) -> Set<ObjectIdentifier> {
        var pending = window.contentView.map { [$0] } ?? [], found = Set<ObjectIdentifier>()
        while let view = pending.popLast() {
            if String(describing: type(of: view)).contains("HostingView") { found.insert(ObjectIdentifier(view)) }
            pending.append(contentsOf: view.subviews)
        }
        return found
    }

    private func composite(_ source: NSBitmapImageRep, over background: NSColor) throws -> NSBitmapImageRep {
        let image = try XCTUnwrap(source.cgImage)
        let color = try XCTUnwrap(background.usingColorSpace(.sRGB))
        let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
        let context = try XCTUnwrap(CGContext(data: nil, width: image.width, height: image.height,
            bitsPerComponent: 8, bytesPerRow: 0, space: space,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        let rect = CGRect(x: 0, y: 0, width: CGFloat(image.width), height: CGFloat(image.height))
        context.setFillColor(color.cgColor)
        context.fill(rect)
        context.setBlendMode(.normal)
        context.interpolationQuality = .none
        context.draw(image, in: rect)
        let result = NSBitmapImageRep(cgImage: try XCTUnwrap(context.makeImage()))
        result.size = source.size
        return result
    }

    private func compositeChecks(source: NSBitmapImageRep, result: NSBitmapImageRep,
                                 background: NSColor) throws -> [String: Bool] {
        guard source.pixelsWide == result.pixelsWide, source.pixelsHigh == result.pixelsHigh,
              source.size == result.size else { return ["pixel_dimensions_and_logical_scale_preserved": false] }
        let canvas = try rgba(background)
        let sourcePixels = try canonicalRGBA(source)
        let resultPixels = try canonicalRGBA(result)
        var opaque = 0, clear = 0, colored = 0
        var preserved = true, filled = true, resultOpaque = true
        for x in stride(from: 0, to: source.pixelsWide, by: max(1, source.pixelsWide / 24)) {
            for y in stride(from: 0, to: source.pixelsHigh, by: max(1, source.pixelsHigh / 18)) {
                let before = sourcePixels.rgba(x: x, y: y)
                let after = resultPixels.rgba(x: x, y: y)
                resultOpaque = resultOpaque && after[3] >= 0.999
                if before[3] >= 0.999 {
                    opaque += 1
                    preserved = preserved && zip(before.prefix(3), after.prefix(3)).allSatisfy { pair in abs(pair.0 - pair.1) <= 2.0 / 255 }
                    if zip(before.prefix(3), canvas.prefix(3)).contains(where: { pair in abs(pair.0 - pair.1) > 4.0 / 255 }) { colored += 1 }
                }
                if before[3] <= 0.000001 {
                    clear += 1
                    filled = filled && zip(after.prefix(3), canvas.prefix(3)).allSatisfy { pair in abs(pair.0 - pair.1) <= 1.0 / 255 }
                }
            }
        }
        // A sparse grid can miss every opaque foreground pixel in a real
        // half-pane raster. Retain its checks, then find one actual witness
        // within the already capped canonical buffers. Never accept a blank.
        var foregroundObserved = opaque > 0 && colored > 0
        if !foregroundObserved {
            witnessSearch: for y in 0..<sourcePixels.height {
                for x in 0..<sourcePixels.width {
                    let offset = y * sourcePixels.bytesPerRow + x * 4
                    guard sourcePixels.bytes[offset + 3] == 255,
                          (0..<3).contains(where: { abs(Double(sourcePixels.bytes[offset + $0]) / 255 - canvas[$0]) > 4.0 / 255 }) else { continue }
                    let before = sourcePixels.rgba(x: x, y: y), after = resultPixels.rgba(x: x, y: y)
                    let matching = zip(before.prefix(3), after.prefix(3)).allSatisfy { abs($0.0 - $0.1) <= 2.0 / 255 }
                    foregroundObserved = true
                    preserved = preserved && matching
                    resultOpaque = resultOpaque && after[3] >= 0.999
                    print("news_task_foreground_witness x=\(x) y=\(y) matching=\(matching) output_opaque=\(after[3] >= 0.999) scan_pixel_bound=\(sourcePixels.width * sourcePixels.height)")
                    break witnessSearch
                }
            }
        }
        return ["pixel_dimensions_and_logical_scale_preserved": true, "output_sampled_opaque": resultOpaque,
                "raw_opaque_colored_foreground_observed": foregroundObserved,
                "raw_transparent_canvas_observed": clear > 0,
                "opaque_foreground_preserved": preserved, "transparent_canvas_matches_actual_background": filled]
    }

    private func compositeControls(background: NSColor) throws -> [String: Bool] {
        func fixture(colored: Bool) throws -> NSBitmapImageRep {
            // Explicit immutable RGBA8 source samples in a labeled sRGB CGImage.
            let bytes: [UInt8] = colored
                ? [255, 0, 0, 255, 0, 0, 0, 0,
                   0, 0, 0, 0, 0, 0, 255, 255]
                : Array(repeating: 0, count: 16)
            let provider = try XCTUnwrap(CGDataProvider(data: Data(bytes) as CFData))
            let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
            let image = try XCTUnwrap(CGImage(width: 2, height: 2, bitsPerComponent: 8,
                bitsPerPixel: 32, bytesPerRow: 8, space: space,
                bitmapInfo: CGBitmapInfo(rawValue: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue),
                provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent))
            return NSBitmapImageRep(cgImage: image)
        }
        let source = try fixture(colored: true)
        let good = try compositeChecks(source: source, result: composite(source, over: background), background: background)
        let blank = try composite(fixture(colored: false), over: background)
        let bad = try compositeChecks(source: source, result: blank, background: background)
        return ["source_over_passes": good.values.allSatisfy { $0 },
                "background_only_is_opaque": bad["output_sampled_opaque"] == true,
                "background_only_rejected": bad["opaque_foreground_preserved"] == false]
    }

    private struct CanonicalRGBA {
        let width: Int
        let height: Int
        let bytesPerRow: Int
        let bytes: [UInt8]
        func rgba(x: Int, y: Int) -> [Double] {
            let offset = y * bytesPerRow + x * 4
            let alpha = Double(bytes[offset + 3]) / 255
            guard alpha > 0 else { return [0, 0, 0, 0] }
            return [Double(bytes[offset]) / 255 / alpha,
                    Double(bytes[offset + 1]) / 255 / alpha,
                    Double(bytes[offset + 2]) / 255 / alpha, alpha]
        }
    }

    private func canonicalRGBA(_ bitmap: NSBitmapImageRep) throws -> CanonicalRGBA {
        let image = try XCTUnwrap(bitmap.cgImage)
        let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
        let context = try XCTUnwrap(CGContext(data: nil, width: image.width, height: image.height,
            bitsPerComponent: 8, bytesPerRow: image.width * 4, space: space,
            bitmapInfo: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue))
        context.setBlendMode(.copy)
        context.interpolationQuality = .none
        context.draw(image, in: CGRect(x: 0, y: 0, width: CGFloat(image.width), height: CGFloat(image.height)))
        let data = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
        let bytes = Array(UnsafeBufferPointer(start: data, count: context.bytesPerRow * image.height))
        return CanonicalRGBA(width: image.width, height: image.height, bytesPerRow: context.bytesPerRow, bytes: bytes)
    }

    private func rgba(_ color: NSColor) throws -> [Double] {
        let value = try XCTUnwrap(color.usingColorSpace(.sRGB))
        return [Double(value.redComponent), Double(value.greenComponent), Double(value.blueComponent), Double(value.alphaComponent)]
    }

    private func sha(_ bytes: Data) -> String {
        SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
    }

    struct OCRText {
        let text: String
        let confidence: Double
        let box: CGRect // Vision normalized, lower-left origin.
    }

    static func ocr(_ image: CGImage) throws -> [OCRText] {
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.recognitionLanguages = ["en-US"]
        request.usesLanguageCorrection = false
        try VNImageRequestHandler(cgImage: image, orientation: .up, options: [:]).perform([request])
        return (request.results ?? []).compactMap { observation in
            guard let candidate = observation.topCandidates(1).first else { return nil }
            return OCRText(text: candidate.string, confidence: Double(candidate.confidence), box: observation.boundingBox)
        }
    }

    static func exactTaskCaption(_ text: String) -> Bool {
        var caption = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if caption.first == "+" { caption.removeFirst(); caption = caption.trimmingCharacters(in: .whitespacesAndNewlines) }
        return caption == "Add task…" || caption == "Add task..." || caption == "Add task.."
    }

    private func ocrBlankImage(width: Int, height: Int, background: NSColor) throws -> CGImage {
        let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
        let color = try XCTUnwrap(background.usingColorSpace(.sRGB))
        let context = try XCTUnwrap(CGContext(data: nil, width: width, height: height,
            bitsPerComponent: 8, bytesPerRow: 0, space: space,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.setFillColor(color.cgColor)
        context.fill(CGRect(x: 0, y: 0, width: CGFloat(width), height: CGFloat(height)))
        return try XCTUnwrap(context.makeImage())
    }
}

// Field-open27ab action route with the queue-identity amendment below.
@MainActor
struct LocalTaskFieldOpenWitness {
    enum Evidence { case exactAX(receipt: String), uniqueValidatedOCR(receipt: String) }
    let evidence: Evidence
    let caption: String
    let windowNumber: Int
    let frameInWindow: NSRect
    // This must reconstruct/check the same receipt against current geometry;
    // an unconditional true closure does not satisfy the preregistration.
    let revalidate: @MainActor (_ actualWindow: NSWindow, _ missionClipInWindow: NSRect) throws -> Bool
}

@MainActor
func deliverOneWitnessedTaskFieldOpen(_ witness: LocalTaskFieldOpenWitness,
                                  fixture: ProjectNewsMountedFixture,
                                  missionScroll: NSScrollView) async throws -> NSTextField {
    func invalid(_ reason: String) -> ProjectNewsMountedFixture.Failure {
        .init(description: "INVALID local click instrument: " + reason)
    }
    let window = fixture.window
    guard witness.caption == "Add task…" || witness.caption == "Add task...",
          witness.windowNumber == window.windowNumber else { throw invalid("inadmissible caption/window witness") }
    guard let root = window.contentView, root.window === window,
          window.isVisible, !window.isMiniaturized, !NSApp.isHidden,
          !root.isHiddenOrHasHiddenAncestor,
          NSScreen.screens.contains(where: { $0.visibleFrame.contains(window.frame) }) else {
        throw invalid("owned window is not fully admitted")
    }
    let clip = missionScroll.contentView
    let target = witness.frameInWindow
    let clipWindow = clip.convert(clip.bounds, to: nil)
    guard missionScroll.window === window, !missionScroll.isHiddenOrHasHiddenAncestor,
          target.width > 0, target.height > 0,
          [target.minX, target.minY, target.width, target.height].allSatisfy(\.isFinite),
          window.contentLayoutRect.contains(target), clipWindow.contains(target) else {
        throw invalid("witness frame is not fully inside the actual mission viewport")
    }
    var pending = [root], existing: [NSTextField] = []
    while let view = pending.popLast() {
        if let field = view as? NSTextField, field.isEditable, field.placeholderString == "Add task…" {
            existing.append(field)
        }
        pending += view.subviews
    }
    guard existing.isEmpty else { throw invalid("draft field already exists before the action") }
    let point = NSPoint(x: target.midX, y: target.midY)
    guard let hit = root.hitTest(root.convert(point, from: nil)), hit.window === window else {
        throw invalid("witness center does not hit this owned native window")
    }
    // Caller must validate the original capture/AX receipt, current window and
    // content geometry, crop/scale transform, exact target frame and actual
    // mission clip using these fresh arguments. No UI await occurs afterward.
    guard try witness.revalidate(window, clipWindow) else {
        throw invalid("capture/frame/clip receipt failed fresh revalidation")
    }
    let timestamp = ProcessInfo.processInfo.systemUptime
    let eventNumber = 9047001
    func event(_ type: NSEvent.EventType) throws -> NSEvent {
        try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
            timestamp: timestamp + (type == .leftMouseUp ? 0.01 : 0),
            windowNumber: window.windowNumber, context: nil, eventNumber: eventNumber,
            clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0))
    }
    // Preregistered amendment: queue-only controls convicted NSEvent number/
    // Double-timestamp rewriting. A LOCAL CG copy's nonce/integer timestamp
    // survived both integral/fractional controls and rejected the wrong tag.
    // This converts UP metadata only: no CGEvent.post/global HID. DOWN stays
    // the original factory event; native pair/tracking delivery remains to test.
    let down = try event(.leftMouseDown), originalUp = try event(.leftMouseUp)
    let tagged = try XCTUnwrap(originalUp.cgEvent?.copy())
    let nonce = Int64.random(in: 1...(Int64.max / 2))
    tagged.setIntegerValueField(.eventSourceUserData, value: nonce)
    let up = try XCTUnwrap(NSEvent(cgEvent: tagged)), expectedCG = try XCTUnwrap(up.cgEvent)
    let expectedStamp = expectedCG.timestamp
    guard down.windowNumber == window.windowNumber, up.windowNumber == window.windowNumber,
          down.locationInWindow == point, up.locationInWindow == point,
          down.eventNumber == eventNumber, up.type == originalUp.type,
          up.buttonNumber == originalUp.buttonNumber,
          expectedCG.getIntegerValueField(.eventSourceUserData) == nonce else {
        throw invalid("constructed event identity differs from witnessed point/window")
    }
    print("local_task_field_open admission=true window=\(window.windowNumber) caption=\(witness.caption) "
        + "target=\(NSStringFromRect(target)) missionClip=\(NSStringFromRect(clipWindow)) "
        + "point=\(NSStringFromPoint(point)) hit=\(String(describing: type(of: hit))) attempts=1")
    // Reuse ChatTabClickRoutingTests.mousePress's tracking-safe order. This is
    // this TEST PROCESS's queue and this window's dispatch, never global input.
    func exactFieldCount() -> Int {
        var pending = window.contentView.map { [$0] } ?? [], count = 0
        while let view = pending.popLast() {
            if let field = view as? NSTextField, field.isEditable, field.placeholderString == "Add task…" { count += 1 }
            pending += view.subviews
        }
        return count
    }
    let keyBeforeDown = window.isKeyWindow
    NSApplication.shared.postEvent(up, atStart: true)
    window.sendEvent(down)
    print("local_task_field_open down_returned=true key_before=\(keyBeforeDown) key_after=\(window.isKeyWindow) fields=\(exactFieldCount()) "
        + "expected_up_type=\(up.type.rawValue) window=\(up.windowNumber) eventNumber=\(up.eventNumber) "
        + "timestamp=\(String(format: "%.17g", up.timestamp)) location=\(NSStringFromPoint(up.locationInWindow)) "
        + "cg_timestamp=\(expectedStamp) cg_tag=\(nonce) button=\(up.buttonNumber) down_factory_eventNumber=\(down.eventNumber)")
    var drained = false
    if let next = NSApplication.shared.nextEvent(matching: .leftMouseUp, until: Date(),
                                                 inMode: .eventTracking, dequeue: true) {
        let observedCG = next.cgEvent
        print("local_task_field_open observed_up_type=\(next.type.rawValue) window=\(next.windowNumber) "
            + "eventNumber=\(next.eventNumber) timestamp=\(String(format: "%.17g", next.timestamp)) "
            + "location=\(NSStringFromPoint(next.locationInWindow)) current_window=\(window.windowNumber) key=\(window.isKeyWindow) "
            + "fields=\(exactFieldCount()) cg_timestamp=\(observedCG.map { String($0.timestamp) } ?? "nil") "
            + "cg_tag=\(observedCG.map { String($0.getIntegerValueField(.eventSourceUserData)) } ?? "nil") button=\(next.buttonNumber) "
            + "window_matches=\(next.windowNumber == window.windowNumber) type_matches=\(next.type == up.type) "
            + "cg_timestamp_matches=\(observedCG?.timestamp == expectedStamp) tag_matches=\(observedCG?.getIntegerValueField(.eventSourceUserData) == nonce) "
            + "location_matches=\(next.locationInWindow == point) button_matches=\(next.buttonNumber == up.buttonNumber)")
        guard next.windowNumber == window.windowNumber, next.type == up.type,
              next.locationInWindow == point, next.buttonNumber == up.buttonNumber,
              let observedCG, observedCG.timestamp == expectedStamp,
              observedCG.getIntegerValueField(.eventSourceUserData) == nonce else {
            NSApplication.shared.postEvent(next, atStart: true) // preserve foreign input
            throw invalid("unexpected pending up was preserved; no foreign event dispatched")
        }
        window.sendEvent(next)
        drained = true
    }
    print("local_task_field_open down_returned=true own_up_drained=\(drained) fields=\(exactFieldCount()) key=\(window.isKeyWindow) "
        + "up_may_have_been_consumed_by_native_tracking=\(!drained)")
    try await fixture.settleUntil {
        (try? fixture.liveDraftField(placeholder: "Add task…")) != nil
    }
    let field = try fixture.liveDraftField(placeholder: "Add task…")
    guard field.window === window,
          try fixture.liveDraftField(placeholder: "Add task…") === field else {
        throw invalid("new exact field is not uniquely installed in the owned window")
    }
    let editor = field.currentEditor() as? NSTextView
    let focused = editor.map { window.firstResponder === $0 } ?? false
    print("local_task_field_open action_delivery=true field_open=true field=\(ObjectIdentifier(field)) "
        + "actual_current_editor_present=\(editor != nil) actual_editor_first_responder=\(focused) "
        + "autofocus_required_for_delivery=false public_editing_phase_not_performed=true no_submit=true")
    return field
}
