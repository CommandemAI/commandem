import AppKit
import CryptoKit
import SwiftUI
import XCTest
import Vision
@testable import CommandemMenuBar

/// Opt-in initial two images plus one separately admitted task-caption image. CacheDisplay observes this fixture's owned
/// content; image review and completeness remain separate from state checks.
@MainActor
final class ProjectNewsSampleTests: XCTestCase {
    private struct Geometry {
        let content: NSRect
        let pane: NSRect
        let news: NSRect
        let mission: NSRect
        let available: CGFloat
        let missionScroll: NSScrollView
        let hosts: [NSView]
    }

    func testNormalPrimaryFullLightInitialCapture() async throws {
        try await sample(name: "normal-primary-full-light", placement: .primary,
                         width: 920, height: 700, dark: false)
    }

    func testShortGlanceDarkInitialCapture() async throws {
        // Real split geometry: (649 - 9pt divider) / 2 = 320pt companion.
        try await sample(name: "short-glance-dark", placement: .companionGlance,
                         width: 649, height: 380, dark: true)
    }

    /// One extra image only: admit caption pixels and mapping, never perform an action.
    func testFittedPrimaryPaperTaskCaptionOCRAdmissionCaptureOnly() async throws {
        let env = ProcessInfo.processInfo.environment
        guard env["COMMANDEM_NEWS_TASK_OCR_CAPTURE"] == "1",
              let path = env["COMMANDEM_NEWS_CAPTURE_DIR"], !path.isEmpty else {
            throw XCTSkip("One extra task-caption image requires explicit capture directory and OCR opt-in")
        }
        guard env["COMMANDEM_NEWS_GEOMETRY_ONLY"] != "1", path.hasPrefix("/"),
              !path.utf8.contains(0), !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
            throw ProjectNewsMountedFixture.Failure(description: "OCR admission needs an unambiguous full-image output directory")
        }
        let output = URL(fileURLWithPath: path, isDirectory: true)
        let name = "primary-paper-task-caption-ocr"
        let png = output.appendingPathComponent(name + ".png")
        let rawPNG = output.appendingPathComponent(name + "-raw-alpha.png")
        let blankPNG = output.appendingPathComponent(name + "-blank-control.png")
        let receipt = output.appendingPathComponent(name + ".json")
        guard [png, rawPNG, blankPNG, receipt].allSatisfy({ !FileManager.default.fileExists(atPath: $0.path) }) else {
            throw ProjectNewsMountedFixture.Failure(description: "Preserve previous OCR sample; use fresh output paths")
        }
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let priorTheme = ThemeStore.verificationOverride, priorDensity = ControlDensityPrefs.override
        let theme = try palette(dark: false)
        ThemeStore.verificationOverride = theme
        ControlDensityPrefs.override = "regular"
        defer { ThemeStore.verificationOverride = priorTheme; ControlDensityPrefs.override = priorDensity }
        let fixture = try ProjectNewsMountedFixture(placement: .primary, width: 1200, height: 800,
            project: "synthetic-task-caption-ocr", colorScheme: .light)
        var value: [String: Any] = ["case": name, "stage": "fixture-created", "click_performed": false,
            "claim": "One owned-content caption/OCR mapping sample only; root must view and grade before any action",
            "requested_content_points": [1200, 800], "theme": theme.name,
            "capture_limit": "Explicit opaque canvas; no claim every CALayer was captured"]
        var primaryError: Error?
        do {
            applyAppearance(dark: false, theme: theme, fixture: fixture)
            let first = try await fixture.call(number: 1)
            try await fixture.answer(first, snapshot: "ocr-shown", titles: (0..<5).map { "Recorded synthetic update \($0)" })
            let reader = try XCTUnwrap(fixture.readers.first)
            try await fixture.settleUntil { reader.currentTask == nil && reader.displayed?.response.snapshotId == "ocr-shown" }
            let initialFrame = fixture.window.frame
            guard let visible = NSScreen.screens.map(\.visibleFrame).first(where: {
                $0.width >= initialFrame.width && $0.height >= initialFrame.height
            }) else { throw ProjectNewsMountedFixture.Failure(description: "INVALID: no existing visible screen fits unchanged OCR fixture") }
            fixture.window.setFrameOrigin(NSPoint(x: visible.midX - initialFrame.width / 2,
                                                 y: visible.midY - initialFrame.height / 2))
            fixture.window.orderFront(nil) // Deliberately no key request or application activation.
            try await fixture.settleUntil {
                self.applyAppearance(dark: false, theme: theme, fixture: fixture)
                return fixture.window.isVisible && !fixture.window.isKeyWindow && visible.contains(fixture.window.frame)
                    && (try? self.geometry(fixture)) != nil && fixture.clock.pendingCount == 1
            }
            let root = try XCTUnwrap(fixture.window.contentView), observed = try geometry(fixture)
            let background = try XCTUnwrap(fixture.window.backgroundColor)
            let backgroundRGBA = try rgba(background)
            let declaredRGBA = try rgba(try XCTUnwrap(NSColor(hex: theme.background)))
            let control = try compositeControls(background: background)
            let paneHosts = observed.hosts.filter { host in
                let frame = host.convert(host.bounds, to: nil)
                return frame.width > 0 && frame.height > 0
                    && frame.insetBy(dx: -0.5, dy: -0.5).contains(observed.news)
                    && frame.insetBy(dx: -0.5, dy: -0.5).contains(observed.mission)
            }
            var checks: [String: Bool] = [
                "unchanged_1200_by_800_content": root.bounds.size == NSSize(width: 1200, height: 800),
                "unchanged_native_frame_size": fixture.window.frame.size == initialFrame.size,
                "actual_window_fully_fitted_visible_nonkey": visible.contains(fixture.window.frame)
                    && fixture.window.isVisible && !fixture.window.isKeyWindow,
                "actual_all_host_appearances_light": !observed.hosts.isEmpty && observed.hosts.allSatisfy {
                    $0.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .aqua
                },
                "actual_root_and_containing_pane_hosts_visible": paneHosts.count >= 2
                    && !root.isHiddenOrHasHiddenAncestor && paneHosts.allSatisfy { !$0.isHiddenOrHasHiddenAncestor },
                "actual_news_and_mission_scroll_visible": !(try fixture.newsText()).isHiddenOrHasHiddenAncestor
                    && !observed.missionScroll.isHiddenOrHasHiddenAncestor,
                "one_reader_one_completed_exact_request": fixture.readers.count == 1 && fixture.script.calls.count == 1
                    && first.limit == 5 && first.executable == fixture.pipeline.executable
                    && first.project.utf8.elementsEqual(fixture.project.utf8)
                    && fixture.script.pendingCount == 0 && reader.currentTask == nil,
                "shown_five_rows_without_staging_or_error": reader.displayed?.response.snapshotId == "ocr-shown"
                    && reader.displayed?.rows.count == 5 && reader.staged == nil && reader.unavailable == nil,
                "one_visible_subscription": fixture.sessions.visibleSubscriptionCount == 1,
                "one_stored_session_and_held_poll": fixture.sessions.storedSessionCount == 1 && fixture.clock.pendingCount == 1,
                "mission_clip_at_least_96": observed.mission.height >= 96,
                "actual_news_allocation_matches_mode": abs(observed.news.height - ProjectNewsAllocation.height(available: observed.available)) <= 0.5,
                "actual_opaque_window_matches_paper": fixture.window.isOpaque && backgroundRGBA[3] >= 0.999
                    && zip(backgroundRGBA, declaredRGBA).allSatisfy { abs($0.0 - $0.1) < 0.000001 },
                "qualified_source_over_positive": control["source_over_passes"] == true,
                "qualified_background_only_wrong_control_rejected": control["background_only_rejected"] == true,
            ]
            value["stage"] = "admission-before-capture"
            value["initial_frame"] = ocrRect(initialFrame)
            value["actual_frame"] = ocrRect(fixture.window.frame)
            value["screen_visible_frame"] = ocrRect(visible)
            value["host_admission_records"] = observed.hosts.map { host -> [String: Any] in
                ["identity": String(describing: ObjectIdentifier(host)),
                 "type": String(describing: type(of: host)), "bounds": ocrRect(host.bounds),
                 "frame_window": ocrRect(host.convert(host.bounds, to: nil)),
                 "is_hidden": host.isHidden, "hidden_ancestor": host.isHiddenOrHasHiddenAncestor,
                 "appearance": host.effectiveAppearance.name.rawValue,
                 "best_match": host.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua])?.rawValue ?? "none"]
            }
            value["root_bounds"] = ocrRect(root.bounds)
            value["root_is_flipped"] = root.isFlipped
            value["mission_clip_window"] = ocrRect(observed.mission)
            value["news_rect_window"] = ocrRect(observed.news)
            value["available_height"] = observed.available
            value["window_backing_scale"] = fixture.window.backingScaleFactor
            value["actual_background_rgba_srgb"] = backgroundRGBA
            value["composite_controls"] = control
            value["delivered_calls"] = fixture.script.calls.map {
                ["id": $0.id, "limit": $0.limit, "executable": $0.executable,
                 "project_utf8": Array($0.project.utf8), "reader_index": $0.readerIndex] as [String: Any]
            }
            value["checks"] = checks
            try write(value, to: receipt)
            guard checks.values.allSatisfy({ $0 }) else {
                throw ProjectNewsMountedFixture.Failure(description: "INVALID: OCR image admission failed before capture")
            }
            let beforeCapture = try ocrInstalledState(fixture)
            guard !beforeCapture.missionLinks.contains(0), beforeCapture.missionLinks.contains(1) else {
                throw ProjectNewsMountedFixture.Failure(description: "INVALID: selected mission0 inline-editor link witness missing before capture")
            }
            value["installed_before_capture"] = ocrStateRecord(beforeCapture)
            value["selected0_link0_absent_mission1_present_before_capture"] = true
            try write(value, to: receipt)
            func checkpoint(_ stage: String) throws -> Geometry {
                let fresh = try self.geometry(fixture)
                let current = try self.ocrInstalledState(fixture, measured: fresh)
                value["installed_" + stage] = self.ocrStateRecord(current)
                checks["exact_installed_state_" + stage] = current == beforeCapture
                checks["exact_fresh_geometry_" + stage] = current.geometry == beforeCapture.geometry
                checks["selected0_link_witness_" + stage] = !current.missionLinks.contains(0) && current.missionLinks.contains(1)
                value["checks"] = checks
                try self.write(value, to: receipt)
                guard current == beforeCapture, current.geometry == beforeCapture.geometry,
                      !current.missionLinks.contains(0), current.missionLinks.contains(1) else {
                    throw ProjectNewsMountedFixture.Failure(description: "INVALID: installed state/geometry/selected0 changed at " + stage)
                }
                return fresh
            }
            root.displayIfNeeded()
            try fixture.capture(name: name + "-raw-alpha")
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: rawPNG.path)
            _ = try checkpoint("after_raw_capture")
            let rawBytes = try Data(contentsOf: rawPNG)
            let raw = try XCTUnwrap(NSBitmapImageRep(data: rawBytes))
            let bitmap = try composite(raw, over: background)
            let composition = try compositeChecks(source: raw, result: bitmap, background: background)
            value["raw_alpha_capture"] = rawPNG.lastPathComponent
            value["raw_alpha_sha256"] = sha(rawBytes)
            value["composition_checks"] = composition
            try write(value, to: receipt)
            guard composition.values.allSatisfy({ $0 }) else {
                throw ProjectNewsMountedFixture.Failure(description: "INVALID: qualified composition checks failed; raw preserved")
            }
            let image = try XCTUnwrap(bitmap.cgImage)
            let bytes = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
            try bytes.write(to: png, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: png.path)
            let blank = try ocrBlankImage(width: image.width, height: image.height, background: background)
            let blankBytes = try XCTUnwrap(NSBitmapImageRep(cgImage: blank).representation(using: .png, properties: [:]))
            try blankBytes.write(to: blankPNG, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: blankPNG.path)
            let observations = try ocr(image), blankObservations = try ocr(blank)
            let finalGeometry = try checkpoint("after_actual_and_blank_ocr")
            let eligible = observations.filter { $0.confidence >= 0.5 && exactTaskCaption($0.text) }
            let blankMatches = blankObservations.filter { $0.confidence >= 0.5 && exactTaskCaption($0.text) }
            let scaleX = CGFloat(image.width) / root.bounds.width, scaleY = CGFloat(image.height) / root.bounds.height
            checks["native_backing_scale_and_frame_preserved"] = abs(scaleX - fixture.window.backingScaleFactor) < 0.000001
                && abs(scaleY - fixture.window.backingScaleFactor) < 0.000001
            checks["exactly_one_visible_task_caption"] = eligible.count == 1
            checks["task_caption_inside_actual_mission_clip"] = eligible.count == 1 && eligible.allSatisfy {
                let local = ocrRootRect($0.box, root: root)
                return root.bounds.insetBy(dx: -0.5, dy: -0.5).contains(local)
                    && finalGeometry.mission.insetBy(dx: -0.5, dy: -0.5).contains(root.convert(local, to: nil))
            }
            for word in ["Refresh", "Roadmap"] {
                checks["actual_ocr_positive_" + word] = observations.contains {
                    $0.confidence >= 0.5 && $0.text.range(of: "\\b" + word + "\\b", options: .regularExpression) != nil
                }
            }
            checks["same_ocr_blank_theme_has_zero_task_matches"] = blankMatches.isEmpty
            checks["one_request_still_exact_after_ocr"] = fixture.script.calls.count == 1 && fixture.readers.count == 1
                && fixture.script.pendingCount == 0 && reader.currentTask == nil
            value["stage"] = "captured-and-ocr-observed-no-action"
            value["capture"] = "owned cacheDisplay raw alpha source-over actual NSWindow.backgroundColor; no crop or rescale"
            value["png"] = png.lastPathComponent; value["composite_sha256"] = sha(bytes)
            value["png_pixels"] = [image.width, image.height]
            value["point_to_pixel_ratios"] = [scaleX, scaleY]
            value["ocr_configuration"] = ["recognition": "accurate", "languages": ["en-US"], "language_correction": false,
                "orientation": "up", "minimum_confidence": 0.5, "candidate": "top1", "crop": "none"] as [String: Any]
            value["coordinate_mapping"] = "Vision normalized lower-left -> full raster top-left; root y uses root.isFlipped; root.convert to window base then window.convertToScreen"
            value["ocr_observations"] = observations.map { ocrRecord($0, image: image, root: root, window: fixture.window) }
            value["eligible_task_matches"] = eligible.map { ocrRecord($0, image: image, root: root, window: fixture.window) }
            value["blank_control_png"] = blankPNG.lastPathComponent
            value["blank_control_sha256"] = sha(blankBytes)
            value["blank_ocr_observations"] = blankObservations.map { ocrRecord($0, image: blank, root: root, window: fixture.window) }
            value["blank_task_match_count"] = blankMatches.count
            value["checks"] = checks
            value["verdict"] = checks.values.allSatisfy { $0 } ? "PASS_PENDING_ROOT_PIXEL_AND_MAPPING_REVIEW" : "FAIL_NO_ACTION_ADMITTED"
            try write(value, to: receipt)
            for key in checks.keys.sorted() { XCTAssertTrue(checks[key] == true, key) }
        } catch {
            primaryError = error
            value["primary_error"] = String(reflecting: error)
            value["verdict"] = "INVALID_OR_FAILED_NO_ACTION_ADMITTED"
            try? write(value, to: receipt)
        }
        do { try await fixture.close() }
        catch { XCTFail("Separate OCR fixture cleanup failure: \(String(reflecting: error))") }
        let drained = fixture.script.calls.count == 1 && fixture.readers.count == 1
            && fixture.sessions.visibleSubscriptionCount == 0 && fixture.sessions.storedSessionCount == 0
            && fixture.script.pendingCount == 0 && fixture.clock.pendingCount == 0
        value["final_resource_zero_one_request_one_reader"] = drained
        try write(value, to: receipt)
        XCTAssertTrue(drained, "OCR sample must close all owned demand without adding requests")
        if let primaryError { throw primaryError }
    }

    private struct OCRReadingState: Equatable {
        let view: ObjectIdentifier
        let storage: ObjectIdentifier?
        let document: ObjectIdentifier?
        let memoKey: Int?
        let delegate: ObjectIdentifier?
        let text: String
        let range: NSRange
        let scroll: ObjectIdentifier?
        let clip: ObjectIdentifier?
        let clipBounds: NSRect?
        let documentView: ObjectIdentifier?
        let documentBounds: NSRect?
    }

    private struct OCRGeometryState: Equatable {
        let frame: NSRect
        let rootBounds: NSRect
        let rootFlipped: Bool
        let backingScale: CGFloat
        let content: NSRect
        let pane: NSRect
        let news: NSRect
        let mission: NSRect
        let available: CGFloat
        let missionScroll: ObjectIdentifier
        let clipBounds: NSRect
        let documentBounds: NSRect?
    }

    private struct OCRInstalledState: Equatable {
        let root: ObjectIdentifier
        let hosts: [ObjectIdentifier]
        let hostFrames: [NSRect]
        let hostHidden: [Bool]
        let news: OCRReadingState
        let missions: [OCRReadingState]
        let missionLinks: Set<Int>
        let geometry: OCRGeometryState
        let reader: ObjectIdentifier
        let displayed: String?
        let staged: String?
        let unavailable: String?
        let visible: Bool
        let key: Bool
        let calls: Int
        let readers: Int
        let owners: Int
        let stored: Int
        let pending: Int
        let polls: Int
        let readerTaskAbsent: Bool
    }

    private func ocrReadingState(_ text: NSTextView) -> OCRReadingState {
        let scroll = text.enclosingScrollView
        return OCRReadingState(view: ObjectIdentifier(text), storage: text.textStorage.map(ObjectIdentifier.init),
            document: (text.delegate as? ProjectNewsDocumentView.Coordinator)?.document.map(ObjectIdentifier.init),
            memoKey: (text.delegate as? DecoratedDocView.Coordinator)?.key
                ?? (text.delegate as? DecoratedDocInlineView.Coordinator)?.key,
            delegate: text.delegate.map { ObjectIdentifier($0 as AnyObject) }, text: text.string,
            range: text.selectedRange(), scroll: scroll.map(ObjectIdentifier.init),
            clip: scroll.map { ObjectIdentifier($0.contentView) }, clipBounds: scroll?.contentView.bounds,
            documentView: scroll?.documentView.map(ObjectIdentifier.init), documentBounds: scroll?.documentView?.bounds)
    }

    private func ocrInstalledState(_ fixture: ProjectNewsMountedFixture, measured: Geometry? = nil) throws -> OCRInstalledState {
        let root = try XCTUnwrap(fixture.window.contentView)
        var pending = [root], all: [NSView] = []
        while let view = pending.popLast(), all.count < 10_000 {
            all.append(view); pending.append(contentsOf: view.subviews)
        }
        guard pending.isEmpty, all.count < 10_000 else {
            throw ProjectNewsMountedFixture.Failure(description: "INVALID: bounded installed-state view census exhausted")
        }
        let hosts = all.filter { String(describing: type(of: $0)).contains("HostingView") }
        let texts = all.compactMap { $0 as? NSTextView }
        let news = texts.filter { $0.accessibilityIdentifier() == "project.news.document" }
        let missions = texts.filter { !$0.isEditable && $0.accessibilityIdentifier() != "project.news.document" }
        guard news.count == 1, let newsText = news.first, !missions.isEmpty,
              texts.allSatisfy({ ($0.textStorage?.length ?? 0) <= 1_000_000 }) else {
            throw ProjectNewsMountedFixture.Failure(description: "INVALID: unique NEWS/bounded mission documents missing")
        }
        var links = Set<Int>()
        for text in missions where text.delegate is DecoratedDocInlineView.Coordinator {
            guard let storage = text.textStorage else { continue }
            var urls: [URL] = []
            storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, _, _ in
                if let url = value as? URL, url.scheme == "commandem" { urls.append(url) }
            }
            guard urls.contains(where: { $0.host == "pdetail" }) else { continue }
            for url in urls where url.host == "mission" {
                if let index = Int(url.lastPathComponent) { links.insert(index) }
            }
        }
        let g: Geometry
        if let measured { g = measured } else { g = try geometry(fixture) }
        let reader = try XCTUnwrap(fixture.readers.first)
        return OCRInstalledState(root: ObjectIdentifier(root), hosts: hosts.map(ObjectIdentifier.init),
            hostFrames: hosts.map { $0.convert($0.bounds, to: nil) }, hostHidden: hosts.map(\.isHiddenOrHasHiddenAncestor),
            news: ocrReadingState(newsText), missions: missions.map(ocrReadingState), missionLinks: links,
            geometry: OCRGeometryState(frame: fixture.window.frame, rootBounds: root.bounds, rootFlipped: root.isFlipped,
                backingScale: fixture.window.backingScaleFactor, content: g.content, pane: g.pane, news: g.news,
                mission: g.mission, available: g.available, missionScroll: ObjectIdentifier(g.missionScroll),
                clipBounds: g.missionScroll.contentView.bounds, documentBounds: g.missionScroll.documentView?.bounds),
            reader: ObjectIdentifier(reader), displayed: reader.displayed?.response.snapshotId,
            staged: reader.staged?.response.snapshotId, unavailable: reader.unavailable?.rawValue,
            visible: fixture.window.isVisible, key: fixture.window.isKeyWindow, calls: fixture.script.calls.count,
            readers: fixture.readers.count, owners: fixture.sessions.visibleSubscriptionCount,
            stored: fixture.sessions.storedSessionCount, pending: fixture.script.pendingCount, polls: fixture.clock.pendingCount,
            readerTaskAbsent: reader.currentTask == nil)
    }

    private func ocrStateRecord(_ state: OCRInstalledState) -> [String: Any] {
        func pointer(_ value: ObjectIdentifier?) -> Any { value.map { String(describing: $0) as Any } ?? NSNull() }
        func rectangle(_ value: NSRect?) -> Any { value.map { ocrRect($0) as Any } ?? NSNull() }
        func reading(_ value: OCRReadingState) -> [String: Any] {
            ["view": pointer(value.view), "storage": pointer(value.storage), "document": pointer(value.document),
             "memo_key": value.memoKey.map { $0 as Any } ?? NSNull(), "delegate": pointer(value.delegate),
             "text_sha256": sha(Data(value.text.utf8)), "text_utf8_bytes": value.text.utf8.count,
             "selected_range": NSStringFromRange(value.range), "scroll": pointer(value.scroll), "clip": pointer(value.clip),
             "clip_bounds": rectangle(value.clipBounds), "document_view": pointer(value.documentView),
             "document_bounds": rectangle(value.documentBounds)]
        }
        let g = state.geometry
        return ["root": pointer(state.root), "hosts": state.hosts.map { String(describing: $0) },
            "host_frames": state.hostFrames.map(ocrRect), "host_hidden": state.hostHidden,
            "news": reading(state.news), "missions": state.missions.map(reading),
            "inline_editor_mission_links": state.missionLinks.sorted(),
            "selected0_link0_absent_mission1_present": !state.missionLinks.contains(0) && state.missionLinks.contains(1),
            "geometry": ["frame": ocrRect(g.frame), "root_bounds": ocrRect(g.rootBounds), "root_is_flipped": g.rootFlipped,
                "backing_scale": g.backingScale, "content": ocrRect(g.content), "pane": ocrRect(g.pane),
                "news": ocrRect(g.news), "mission_clip": ocrRect(g.mission), "available": g.available,
                "mission_scroll": pointer(g.missionScroll), "clip_bounds": ocrRect(g.clipBounds),
                "document_bounds": rectangle(g.documentBounds)] as [String: Any],
            "reader": pointer(state.reader), "displayed": state.displayed ?? "none", "staged": state.staged ?? "none",
            "unavailable": state.unavailable ?? "none", "visible": state.visible, "key": state.key,
            "calls": state.calls, "readers": state.readers, "owners": state.owners, "stored": state.stored,
            "pending": state.pending, "polls": state.polls, "reader_task_absent": state.readerTaskAbsent]
    }

    private struct OCRText {
        let text: String
        let confidence: Double
        let box: CGRect // Vision normalized, lower-left origin.
    }

    private func ocr(_ image: CGImage) throws -> [OCRText] {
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

    private func exactTaskCaption(_ text: String) -> Bool {
        var caption = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if caption.first == "+" { caption.removeFirst(); caption = caption.trimmingCharacters(in: .whitespacesAndNewlines) }
        return caption == "Add task…" || caption == "Add task..."
    }

    private func ocrRootRect(_ box: CGRect, root: NSView) -> NSRect {
        let b = root.bounds
        return NSRect(x: b.minX + box.minX * b.width,
            y: b.minY + (root.isFlipped ? 1 - box.maxY : box.minY) * b.height,
            width: box.width * b.width, height: box.height * b.height)
    }

    private func ocrRecord(_ observation: OCRText, image: CGImage, root: NSView, window: NSWindow) -> [String: Any] {
        let local = ocrRootRect(observation.box, root: root)
        let base = root.convert(local, to: nil)
        return ["top_candidate": observation.text, "confidence": observation.confidence,
            "normalized_box_lower_left": ocrRect(observation.box),
            "pixel_box_top_left": ocrRect(CGRect(x: observation.box.minX * CGFloat(image.width),
                y: (1 - observation.box.maxY) * CGFloat(image.height),
                width: observation.box.width * CGFloat(image.width), height: observation.box.height * CGFloat(image.height))),
            "root_local_box": ocrRect(local), "window_base_box": ocrRect(base),
            "screen_box": ocrRect(window.convertToScreen(base)), "exact_task_caption": exactTaskCaption(observation.text)]
    }

    private func ocrRect(_ r: CGRect) -> [String: Double] {
        ["x": Double(r.minX), "y": Double(r.minY), "width": Double(r.width), "height": Double(r.height)]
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

    private func sample(name: String, placement: ProjectNewsMountedFixture.Placement,
                        width: CGFloat, height: CGFloat, dark: Bool) async throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_CAPTURE_DIR"], !path.isEmpty else {
            throw XCTSkip("first two mounted images require an explicit private COMMANDEM_NEWS_CAPTURE_DIR")
        }
        guard path.hasPrefix("/"), !path.utf8.contains(0),
              !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
            throw ProjectNewsMountedFixture.Failure(description: "Capture directory must be absolute and unambiguous")
        }
        let output = URL(fileURLWithPath: path, isDirectory: true)
        let geometryOnly = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_GEOMETRY_ONLY"] == "1"
        let png = output.appendingPathComponent(name + ".png")
        let rawPNG = output.appendingPathComponent(name + "-raw-alpha.png")
        let receipt = output.appendingPathComponent(name + ".json")
        guard !FileManager.default.fileExists(atPath: png.path),
              !FileManager.default.fileExists(atPath: rawPNG.path),
              !FileManager.default.fileExists(atPath: receipt.path) else {
            throw ProjectNewsMountedFixture.Failure(description: "Preserve previous capture; use a fresh private output directory")
        }
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let priorTheme = ThemeStore.verificationOverride
        let priorDensity = ControlDensityPrefs.override
        let theme = try palette(dark: dark)
        ThemeStore.verificationOverride = theme
        ControlDensityPrefs.override = "regular"
        defer {
            ThemeStore.verificationOverride = priorTheme
            ControlDensityPrefs.override = priorDensity
        }
        let fixture = try ProjectNewsMountedFixture(placement: placement, width: width, height: height,
            project: "synthetic-" + name, colorScheme: dark ? .dark : .light)
        do {
            applyAppearance(dark: dark, theme: theme, fixture: fixture)
            let first = try await fixture.call(number: 1)
            let titles = ["Repeated recorded label", "Repeated recorded label",
                "Long recorded title: " + String(repeating: "Unicode café 👩‍💻 retained activity · ", count: 90),
                "Recorded source information remains available", "Unknown kind remains readable"]
            try await fixture.answer(first, snapshot: "capture-shown", titles: titles,
                kind: "future_fixture_kind", urls: ["https://example.invalid/record", nil])
            let reader = try XCTUnwrap(fixture.readers.first)
            try await fixture.settleUntil { reader.displayed?.response.snapshotId == "capture-shown" }
            reader.refresh()
            let second = try await fixture.call(number: 2)
            if placement == .primary {
                try await fixture.answer(second, snapshot: "capture-staged",
                    titles: titles.map { "New observation: " + $0 }, kind: "future_fixture_kind")
            } else {
                try await fixture.fail(second, failure: .read)
            }
            try await fixture.settleUntil {
                self.applyAppearance(dark: dark, theme: theme, fixture: fixture)
                return reader.currentTask == nil && (try? self.geometry(fixture)) != nil
            }
            let observed = try geometry(fixture)
            // Derived, not hand-guessed (coordinator review, 2026-10-22): a
            // hardcoded pixel value here went stale the moment
            // ProjectNewsAllocation.height's FORMULA changed, twice, in one
            // day (180 fixed -> half+floor -> half only). The real window
            // chrome this harness measures via `observed.available` is the
            // ground truth; computing the expectation FROM it, the same way
            // the "allocation_matches_available_mode" check below already
            // does, means a future formula change can never leave this
            // specific number stale again.
            let expectedNews = ProjectNewsAllocation.height(available: observed.available)
            let calls = fixture.script.calls.map { call -> [String: Any] in
                ["id": call.id, "project": call.project, "project_utf8": Array(call.project.utf8),
                 "executable": call.executable, "limit": call.limit, "reader_index": call.readerIndex]
            }
            let rows = reader.displayed?.rows.map { row -> [String: Any] in
                ["id": row.event.id, "kind": row.event.kind, "title_utf8_bytes": row.event.title.utf8.count,
                 "row_index": row.id.index]
            } ?? []
            let expectedAppearance: NSAppearance.Name = dark ? .darkAqua : .aqua
            var checks: [String: Bool] = [
                "exactly_two_delivered_requests": fixture.script.calls.count == 2,
                "exact_executable_limit_and_project": fixture.script.calls.allSatisfy {
                    $0.limit == 5 && $0.executable == fixture.pipeline.executable
                        && $0.project.utf8.elementsEqual(fixture.project.utf8)
                },
                "last_good_five_rows_retained": reader.displayed?.response.snapshotId == "capture-shown"
                    && reader.displayed?.rows.count == 5,
                "duplicate_source_ids_preserved": Set(reader.displayed?.rows.map { $0.event.id } ?? []).count == 1,
                "unknown_kind_retained": reader.displayed?.rows.first?.event.kind == "future_fixture_kind",
                "receivers_completed": fixture.script.pendingCount == 0,
                // expectedNews is now DERIVED from observed.available (see
                // its own comment above), so this compares two
                // INDEPENDENTLY obtained quantities: the REAL rendered box
                // height vs. what the pure formula says it should be given
                // the REAL measured available space -- still a meaningful
                // check (a rendering/layout bug could make them diverge).
                // The prior sibling check here ("allocation_matches_
                // available_mode") became tautological under this change
                // (it compared the formula's own output to itself) and was
                // removed rather than kept as dead weight.
                "exact_news_allocation": abs(observed.news.height - expectedNews) <= 0.5,
                "mission_clip_at_least_96_points": observed.mission.height >= 96,
                "news_contained_in_actual_pane": observed.pane.insetBy(dx: -0.5, dy: -0.5).contains(observed.news),
                "mission_clip_contained_in_actual_pane": observed.pane.insetBy(dx: -0.5, dy: -0.5).contains(observed.mission),
                "actual_hosts_receive_appearance": !observed.hosts.isEmpty && observed.hosts.allSatisfy {
                    $0.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == expectedAppearance
                },
            ]
            if placement == .primary {
                checks["changed_snapshot_staged_without_error"] = reader.staged?.response.snapshotId == "capture-staged"
                    && reader.unavailable == nil
                checks["normal_allocation_threshold_delivered"] = observed.available >= 420
                checks["displayed_news_document_keeps_shown_rows"] =
                    (try? fixture.newsText().string.contains("Repeated recorded label")) == true
                    && (try? fixture.newsText().string.contains("New observation:")) == false
            } else {
                checks["read_error_retains_last_good_state"] = reader.unavailable == .unavailable && reader.staged == nil
                checks["compact_allocation_threshold_delivered"] = observed.available >= 288 && observed.available < 420
                checks["actual_half_split_companion_is_320_points"] = abs(observed.pane.width - 320) <= 0.5
            }
            var value: [String: Any] = [
                "case": name, "mode": geometryOnly ? "geometry-only" : "capture-after-geometry-pass",
                "capture": geometryOnly ? "no PNG requested" : "not yet captured; geometry checks run first",
                "requested_content_points": [width, height], "window_frame": NSStringFromRect(fixture.window.frame),
                "content_rect": NSStringFromRect(observed.content), "pane_rect": NSStringFromRect(observed.pane),
                "news_rect": NSStringFromRect(observed.news), "mission_clip_rect": NSStringFromRect(observed.mission),
                "available_height_from_measured_edges": observed.available,
                "available_height_derivation": placement == .primary
                    ? "news.maxY + top news padding4 - mission clip.minY"
                    : "news.maxY - pane.minY - bottom Glance padding12",
                "expected_news_height": expectedNews, "actual_news_height": observed.news.height,
                "mission_clip_minimum": 96, "backing_scale": fixture.window.backingScaleFactor,
                "mission_scroller_style": observed.missionScroll.scrollerStyle.rawValue,
                "mission_clip_bounds": NSStringFromRect(observed.missionScroll.contentView.bounds),
                "mission_document_bounds": observed.missionScroll.documentView.map { NSStringFromRect($0.bounds) } ?? "missing",
                "theme": theme.name, "theme_foreground": theme.foreground, "theme_base": theme.background,
                "theme_surface": theme.surfaces?.surface ?? "missing", "theme_elevated": theme.surfaces?.elevated ?? "missing",
                "window_appearance": fixture.window.effectiveAppearance.name.rawValue,
                "host_appearances": observed.hosts.map { $0.effectiveAppearance.name.rawValue },
                "host_rects": observed.hosts.map { NSStringFromRect($0.convert($0.bounds, to: nil)) },
                "delivered_calls": calls, "displayed_rows": rows,
                "displayed_snapshot": reader.displayed?.response.snapshotId ?? "missing",
                "staged_snapshot": reader.staged?.response.snapshotId ?? "none",
                "unavailable": reader.unavailable?.rawValue ?? "none", "reader_phase": String(describing: reader.phase),
                "pending_receivers": fixture.script.pendingCount,
                "checks": checks, "geometry_state_verdict": checks.values.allSatisfy { $0 } ? "PASS" : "FAIL",
                "claim": placement == .primary
                    ? "Shown rows and staged state; root must separately review the two original images"
                    : "Compact header/Stale only; retained-row proof is reader state, not pixels; popover remains closed",
            ]
            try write(value, to: receipt)
            for key in checks.keys.sorted() { XCTAssertTrue(checks[key] == true, key) }
            guard checks.values.allSatisfy({ $0 }) else {
                throw ProjectNewsMountedFixture.Failure(description: "Geometry/state preflight failed; receipt retained, PNG not captured")
            }
            if !geometryOnly {
                let background = try XCTUnwrap(fixture.window.backgroundColor)
                let backgroundRGBA = try rgba(background)
                let declaredRGBA = try rgba(try XCTUnwrap(NSColor(hex: theme.background)))
                let control = try compositeControls(background: background)
                let canvasChecks = [
                    "actual_owned_window_is_opaque": fixture.window.isOpaque && backgroundRGBA[3] >= 0.999,
                    "actual_background_matches_declared_theme": zip(backgroundRGBA, declaredRGBA).allSatisfy { pair in abs(pair.0 - pair.1) < 0.000001 },
                    "known_source_over_control_passes": control["source_over_passes"] == true,
                    "background_only_wrong_control_rejected": control["background_only_rejected"] == true,
                ]
                value["canvas_checks"] = canvasChecks
                value["actual_window_background_rgba_srgb"] = backgroundRGBA
                value["composite_controls"] = control
                try write(value, to: receipt)
                for key in canvasChecks.keys.sorted() { XCTAssertTrue(canvasChecks[key] == true, key) }
                guard canvasChecks.values.allSatisfy({ $0 }) else {
                    throw ProjectNewsMountedFixture.Failure(description: "Owned-window canvas/control admission failed; no PNG captured")
                }
                fixture.window.contentView?.displayIfNeeded()
                try fixture.capture(name: name + "-raw-alpha")
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: rawPNG.path)
                let rawBytes = try Data(contentsOf: rawPNG)
                let raw = try XCTUnwrap(NSBitmapImageRep(data: rawBytes))
                let bitmap = try composite(raw, over: background)
                let compositeChecks = try compositeChecks(source: raw, result: bitmap, background: background)
                value["raw_alpha_capture"] = rawPNG.lastPathComponent
                value["raw_alpha_sha256"] = sha(rawBytes)
                value["raw_sampled_opaque_fraction"] = opaqueFraction(raw)
                value["composition_checks"] = compositeChecks
                try write(value, to: receipt)
                for key in compositeChecks.keys.sorted() { XCTAssertTrue(compositeChecks[key] == true, key) }
                guard compositeChecks.values.allSatisfy({ $0 }) else {
                    throw ProjectNewsMountedFixture.Failure(description: "Capture composition failed; raw alpha/receipt retained, acceptance PNG absent")
                }
                let bytes = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                try bytes.write(to: png, options: .atomic)
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: png.path)
                value["capture"] = "owned cacheDisplay alpha layer source-over actual opaque NSWindow.backgroundColor; no view pixels reconstructed"
                value["png_pixels"] = [bitmap.pixelsWide, bitmap.pixelsHigh]
                value["sampled_opaque_fraction"] = opaqueFraction(bitmap)
                value["composite_sha256"] = sha(bytes)
                value["capture_limit"] = "Opaque canvas is composited explicitly; this does not prove every CoreAnimation layer was captured"
                try write(value, to: receipt)
            }
            try await fixture.close()
        } catch {
            try await fixture.close()
            throw error
        }
    }

    private func write(_ value: [String: Any], to destination: URL) throws {
        try JSONSerialization.data(withJSONObject: value, options: [.prettyPrinted, .sortedKeys])
            .write(to: destination, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
    }

    /// Compose the immutable owned-content raster; do not change its view tree,
    /// dimensions, foreground or geometry to repair a capture-only canvas.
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
        return ["pixel_dimensions_and_logical_scale_preserved": true, "output_sampled_opaque": resultOpaque,
                "raw_opaque_colored_foreground_observed": opaque > 0 && colored > 0,
                "raw_transparent_canvas_observed": clear > 0,
                "opaque_foreground_preserved": preserved, "transparent_canvas_matches_actual_background": filled]
    }

    /// A fully opaque background-only bitmap must fail the same observer that
    /// accepts source-over. Opacity alone cannot qualify missing view pixels.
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

    private func geometry(_ fixture: ProjectNewsMountedFixture) throws -> Geometry {
        guard let root = fixture.window.contentView else {
            throw ProjectNewsMountedFixture.Failure(description: "Sample content has not mounted")
        }
        let news = try accessibilityRect("project.news.region", root: root, window: fixture.window)
        let all = descendants(root)
        let hosts = all.filter { String(describing: type(of: $0)).contains("HostingView") }
        guard let pane = hosts.map({ $0.convert($0.bounds, to: nil) })
            .filter({ $0.insetBy(dx: -0.5, dy: -0.5).contains(news) })
            .min(by: { $0.width * $0.height < $1.width * $1.height }) else {
            throw ProjectNewsMountedFixture.Failure(description: "News has no containing actual pane host")
        }
        var seen = Set<ObjectIdentifier>()
        let scrolls = fixture.missionTexts.compactMap(\.enclosingScrollView)
            .filter { seen.insert(ObjectIdentifier($0)).inserted }
        guard let missionScroll = scrolls.filter({ scroll in
            let rect = scroll.contentView.convert(scroll.contentView.bounds, to: nil)
            return rect.width > 0 && rect.height > 0 && !rect.intersects(news)
        }).max(by: { $0.contentView.bounds.height < $1.contentView.bounds.height }) else {
            throw ProjectNewsMountedFixture.Failure(description: "Actual mission clip has not mounted below news")
        }
        let mission = missionScroll.contentView.convert(missionScroll.contentView.bounds, to: nil)
        let available = fixture.placement == .primary
            ? news.maxY + Space.xs - mission.minY : news.maxY - pane.minY - Space.md
        guard [news, pane, mission].allSatisfy({ rect in
            [rect.minX, rect.minY, rect.width, rect.height].allSatisfy(\.isFinite) && rect.width > 0 && rect.height > 0
        }), available.isFinite else {
            throw ProjectNewsMountedFixture.Failure(description: "Sample has nonfinite or empty actual geometry")
        }
        return Geometry(content: root.convert(root.bounds, to: nil), pane: pane, news: news,
                        mission: mission, available: available, missionScroll: missionScroll, hosts: hosts)
    }

    private func accessibilityRect(_ identifier: String, root: NSView, window: NSWindow) throws -> NSRect {
        var queue: [Any] = [root], seen = Set<ObjectIdentifier>(), matches: [NSRect] = []
        while !queue.isEmpty, seen.count < 10_000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let ax = object as? any NSAccessibilityProtocol {
                if ax.accessibilityIdentifier() == identifier { matches.append(window.convertFromScreen(ax.accessibilityFrame())) }
                queue += ax.accessibilityChildren() ?? []; queue += ax.accessibilityContents() ?? []
            } else {
                let ax: AnyObject = object
                if ax.accessibilityIdentifier?() == identifier, let frame = ax.accessibilityFrame?() {
                    matches.append(window.convertFromScreen(frame))
                }
                queue += ax.accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        guard matches.count == 1, let frame = matches.first else {
            throw ProjectNewsMountedFixture.Failure(description: "Expected one actual \(identifier) frame, found \(matches.count)")
        }
        return frame
    }

    private func descendants(_ root: NSView) -> [NSView] {
        var result: [NSView] = [], pending = [root]
        while let view = pending.popLast() { result.append(view); pending.append(contentsOf: view.subviews) }
        return result
    }

    private func applyAppearance(dark: Bool, theme: LoadedTheme, fixture: ProjectNewsMountedFixture) {
        let appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        fixture.window.appearance = appearance
        fixture.window.backgroundColor = NSColor(hex: theme.background) ?? (dark ? .black : .white)
        if let root = fixture.window.contentView {
            for view in descendants(root) where String(describing: type(of: view)).contains("HostingView") {
                view.appearance = appearance
            }
        }
        fixture.settle()
    }

    private func opaqueFraction(_ bitmap: NSBitmapImageRep) -> Double {
        guard bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0 else { return 0 }
        var opaque = 0, count = 0
        for x in stride(from: 0, to: bitmap.pixelsWide, by: max(1, bitmap.pixelsWide / 24)) {
            for y in stride(from: 0, to: bitmap.pixelsHigh, by: max(1, bitmap.pixelsHigh / 18)) {
                count += 1
                if (bitmap.colorAt(x: x, y: y)?.alphaComponent ?? 0) >= 0.95 { opaque += 1 }
            }
        }
        return Double(opaque) / Double(max(1, count))
    }

    private func palette(dark: Bool) throws -> LoadedTheme {
        let background = dark ? "#0b1020" : "#f7f5ef", foreground = dark ? "#dbe7ff" : "#272822"
        let object: [String: Any] = [
            "name": dark ? "Commandem Midnight" : "Commandem Paper", "appearance": dark ? "dark" : "light",
            "background": background, "foreground": foreground, "accent": dark ? "#7c9cff" : "#356ae6",
            "editor_background": background, "editor_foreground": foreground,
            "terminal_background": background, "terminal_foreground": foreground,
            "ansi": Array(repeating: foreground, count: 16),
            "syntax": ["comment": foreground, "string": foreground, "keyword": foreground, "number": foreground,
                       "function": foreground, "type": foreground, "variable": foreground, "constant": foreground],
            "surfaces": ["base": background, "surface": dark ? "#171d2d" : "#ebe9e3",
                         "elevated": dark ? "#242a3b" : "#dedcd6", "sidebar": background, "inset": background],
        ]
        return try JSONDecoder().decode(LoadedTheme.self, from: JSONSerialization.data(withJSONObject: object))
    }
}
