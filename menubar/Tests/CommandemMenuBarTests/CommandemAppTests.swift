import AppKit
import XCTest
@testable import CommandemMenuBar

// Tests for the pure display helpers declared at module scope in
// CommandemApp.swift: summary(of:), sidebarDetail(_:attention:active:),
// and focusMarker(_:). These are the formatters every project row in
// the menubar AND the desktop window's sidebar calls; getting them
// wrong means a misleading glance surface.
final class CommandemAppTests: XCTestCase {

    private final class OpaqueTestView: NSView {
        override func draw(_ dirtyRect: NSRect) {
            NSColor.systemPurple.setFill()
            dirtyRect.fill()
        }
    }

    private func solidImage(width: Int = 160, height: Int = 100) -> CGImage {
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let context = CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8,
            bytesPerRow: width * 4, space: colorSpace,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
        context.setFillColor(NSColor.systemPurple.cgColor)
        context.fill(CGRect(x: 0, y: 0, width: width, height: height))
        return context.makeImage()!
    }

    func testWindowDiagnosticRouteMatchesOnlyCaptureURL() {
        XCTAssertTrue(WindowDiagnosticRoute.isCapture(
            URL(string: "commandem://diagnostics/capture-window")!))
        XCTAssertFalse(WindowDiagnosticRoute.isCapture(
            URL(string: "commandem://diagnostics/refresh-window")!))
        XCTAssertFalse(WindowDiagnosticRoute.isCapture(
            URL(string: "https://diagnostics/capture-window")!))
    }

    @MainActor
    func testWindowSelfCaptureWritesPrivatePNG() throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-window-capture-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: root) }
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 160, height: 100),
            styleMask: [.titled], backing: .buffered, defer: false)
        let view = OpaqueTestView(frame: NSRect(x: 0, y: 0, width: 160, height: 100))
        window.contentView = view

        let result = try WindowSelfCapture.captureLatest(
            window: window,
            supportDirectory: root,
            compositeImage: { _ in nil })

        XCTAssertEqual(result.source, .viewHierarchy)
        XCTAssertEqual(result.url.lastPathComponent, "window-latest.png")
        XCTAssertGreaterThan(try Data(contentsOf: result.url).count, 100)
        let attributes = try FileManager.default.attributesOfItem(atPath: result.url.path)
        XCTAssertEqual((attributes[.posixPermissions] as? NSNumber)?.intValue, 0o600)
    }

    @MainActor
    func testWindowSelfCapturePrefersCompositedWindowPixels() throws {
        let artifactRoot = ProcessInfo.processInfo.environment["COMMANDEM_CAPTURE_TEST_ARTIFACT"]
            .map { URL(fileURLWithPath: $0, isDirectory: true) }
        let root = artifactRoot ?? FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-window-composite-\(UUID().uuidString)")
        if artifactRoot == nil { defer { try? FileManager.default.removeItem(at: root) } }
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 160, height: 100),
            styleMask: [.titled], backing: .buffered, defer: false)
        // An empty view would fail the fallback coverage gate. Success proves
        // the composed pixels were selected and persisted instead.
        window.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 160, height: 100))

        let result = try WindowSelfCapture.captureLatest(
            window: window,
            supportDirectory: root,
            compositeImage: { _ in self.solidImage() })

        XCTAssertEqual(result.source, .windowServer)
        XCTAssertEqual(result.opaqueFraction, 1, accuracy: 0.001)
        let bitmap = NSBitmapImageRep(data: try Data(contentsOf: result.url))
        XCTAssertGreaterThan(bitmap?.colorAt(x: 80, y: 50)?.alphaComponent ?? 0, 0.99)
        let attributes = try FileManager.default.attributesOfItem(atPath: result.url.path)
        XCTAssertEqual((attributes[.posixPermissions] as? NSNumber)?.intValue, 0o600)
    }

    @MainActor
    func testWindowSelfCaptureRejectsAnIncompleteViewHierarchy() throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-window-capture-incomplete-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: root) }
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 160, height: 100),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 160, height: 100))
        let stale = root.appendingPathComponent("diagnostics/window-latest.png")
        try FileManager.default.createDirectory(
            at: stale.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data("stale".utf8).write(to: stale)

        XCTAssertThrowsError(
            try WindowSelfCapture.captureLatest(
                window: window,
                supportDirectory: root,
                compositeImage: { _ in nil })
        ) { error in
            guard case WindowSelfCapture.CaptureError.incompleteViewHierarchy(let fraction) = error else {
                return XCTFail("unexpected error: \(error)")
            }
            XCTAssertLessThan(fraction, 0.80)
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: stale.path))
    }

    // MARK: - summary(of:)

    func testSummaryIdleProject() {
        let p = proj("X")
        XCTAssertEqual(summary(of: p), "idle")
    }

    func testSummaryWithError() {
        let p = proj("X", error: "kaboom")
        let s = summary(of: p)
        XCTAssertTrue(s.contains("error: kaboom"), "got: \(s)")
    }

    func testSummaryPeriodicChecksPassing() {
        let p = proj("X", isPeriodic: true, checkOK: true)
        XCTAssertTrue(summary(of: p).contains("checks passing"))
    }

    func testSummaryPeriodicChecksFailing() {
        let p = proj("X", isPeriodic: true, checkOK: false)
        XCTAssertTrue(summary(of: p).contains("checks failing"))
    }

    func testSummaryPeriodicNoCheckConfigured() {
        let p = proj("X", isPeriodic: true)
        XCTAssertTrue(summary(of: p).contains("no check configured"))
    }

    func testSummaryRunningPID() {
        let p = proj("X", runningPID: 42)
        XCTAssertTrue(summary(of: p).contains("running (pid 42)"))
    }

    func testSummaryFinishedAwaitingReview() {
        let p = proj("X", lastCompletion: "results.log")
        XCTAssertTrue(summary(of: p).contains("finished - awaiting review"))
    }

    func testSummaryGitBranchWithAheadBehindDirty() {
        let p = proj("X", branch: "main", ahead: 2, behind: 1, dirty: true)
        let s = summary(of: p)
        // Branch name appears only when there's extra git info.
        XCTAssertTrue(s.contains("main"), "branch missing in: \(s)")
        XCTAssertTrue(s.contains("2 ahead"), "ahead missing in: \(s)")
        XCTAssertTrue(s.contains("1 behind"), "behind missing in: \(s)")
        XCTAssertTrue(s.contains("uncommitted changes"), "dirty missing in: \(s)")
    }

    func testSummaryGitBranchOnlyNoExtra() {
        // When the branch is the only git info, it should NOT appear
        // (the summary omits branch-only noise).
        let p = proj("X", branch: "main")
        let s = summary(of: p)
        XCTAssertFalse(s.contains("main"),
                       "branch-only should be omitted; got: \(s)")
    }

    func testSummaryPRsToReview() {
        let p = proj("X", awaitingReview: 3)
        XCTAssertTrue(summary(of: p).contains("3 PRs to review"))
    }

    func testSummaryOnePRToReview() {
        let p = proj("X", awaitingReview: 1)
        // Singular form.
        XCTAssertTrue(summary(of: p).contains("1 PR to review"))
    }

    func testSummaryMultiplePartsJoinedByDot() {
        // Error + git info should be joined by " · ".
        let p = proj("X", error: "fail", branch: "dev", ahead: 1)
        let s = summary(of: p)
        XCTAssertTrue(s.contains(" · "),
                      "parts should be separated by ' · '; got: \(s)")
    }

    func testSummaryWaitingInput() {
        let p = proj("X", waitingInput: true)
        let s = summary(of: p)
        XCTAssertTrue(s.contains("waiting for input"),
                      "expected 'waiting for input'; got: \(s)")
    }

    // MARK: - sidebarDetail(_:attention:active:)

    func testSidebarDetailAttentionShowsFullSummary() {
        let p = proj("X", error: "kaboom")
        let detail = sidebarDetail(p, attention: true, active: false)
        XCTAssertEqual(detail, summary(of: p),
                       "attention row must show the full summary")
    }

    func testSidebarDetailActiveShowsFullSummary() {
        let p = proj("X", runningPID: 99)
        let detail = sidebarDetail(p, attention: false, active: true)
        XCTAssertEqual(detail, summary(of: p))
    }

    func testSidebarDetailQuietShowsGitOnly() {
        // A quiet row should suppress the main state and show only
        // git-relevant info (ahead/behind/dirty).
        let p = proj("X", isPeriodic: true, checkOK: true,
                     branch: "main", ahead: 3)
        let detail = sidebarDetail(p, attention: false, active: false)
        XCTAssertTrue(detail.contains("3 ahead"), "got: \(detail)")
        XCTAssertFalse(detail.contains("checks passing"),
                       "quiet row must not repeat check status; got: \(detail)")
    }

    func testSidebarDetailQuietNoGitIsEmpty() {
        let p = proj("X")
        let detail = sidebarDetail(p, attention: false, active: false)
        XCTAssertEqual(detail, "")
    }

    func testSidebarDetailQuietDirtyOnly() {
        let p = proj("X", branch: "main", dirty: true)
        let detail = sidebarDetail(p, attention: false, active: false)
        XCTAssertEqual(detail, "uncommitted changes")
    }

    func testSidebarDetailQuietBehindOnly() {
        let p = proj("X", branch: "feat", behind: 5)
        let detail = sidebarDetail(p, attention: false, active: false)
        XCTAssertEqual(detail, "5 behind")
    }

    func testSidebarDetailQuietMultipleGitBits() {
        let p = proj("X", branch: "main", ahead: 1, behind: 2, dirty: true)
        let detail = sidebarDetail(p, attention: false, active: false)
        XCTAssertEqual(detail, "1 ahead, 2 behind, uncommitted changes")
    }

    // MARK: - focusMarker(_:)

    func testFocusMarkerVSCodeOpen() {
        let p = proj("X", vscodeOpen: true)
        XCTAssertEqual(focusMarker(p), "working (vs code)")
    }

    func testFocusMarkerNoSignalIsNil() {
        let p = proj("X")
        XCTAssertNil(focusMarker(p))
    }

    func testFocusMarkerVSCodeOpenTrumpsClaudeActivity() {
        // VS Code check comes first; even with recent claude activity,
        // the marker should say "vs code".
        let recent = isoNow()
        let p = proj("X", vscodeOpen: true, lastActivity: recent)
        XCTAssertEqual(focusMarker(p), "working (vs code)")
    }

    func testFocusMarkerRecentClaudeActivity() {
        // An ISO timestamp ~5 seconds ago should produce a marker.
        let recent = isoAgo(seconds: 5)
        let p = proj("X", lastActivity: recent)
        let marker = focusMarker(p)
        XCTAssertNotNil(marker, "recent activity should produce a marker")
        XCTAssertTrue(marker!.hasPrefix("working "),
                      "expected 'working ...' prefix; got: \(marker!)")
    }

    func testFocusMarkerStaleClaudeActivityIsNil() {
        // 2 hours ago is well beyond the 30-minute window.
        let stale = isoAgo(seconds: 7200)
        let p = proj("X", lastActivity: stale)
        XCTAssertNil(focusMarker(p),
                     "stale activity (>30m) must not produce a marker")
    }

    func testFocusMarkerEmptyActivityStringIsNil() {
        let p = proj("X", lastActivity: "")
        XCTAssertNil(focusMarker(p))
    }

    // MARK: - activityDate / recencyText zero-time guard
    //
    // Trigger (owner report): a project whose Go-emitted last_action_time /
    // git.last_commit_time / claude.last_activity carries Go's zero
    // time.Time ("0001-01-01T00:00:00Z" -- `omitempty` on a `time.Time`
    // field does not suppress it) rendered as "739897d ago" instead of
    // being treated as "no known activity". RED before the fix: this used
    // ISODateCache.parse directly, which happily returns a real (year 1)
    // Date for that stamp.

    func testActivityDateIgnoresGoZeroTimeOnEveryCandidateField() {
        let p = proj("X", lastActivity: "0001-01-01T00:00:00Z",
                     lastActionTime: "0001-01-01T00:00:00Z",
                     lastCommitTime: "0001-01-01T00:00:00Z")
        XCTAssertNil(activityDate(p),
                    "a project with ONLY zero-time stamps has no known activity")
    }

    func testActivityDatePicksARealCandidateOverAZeroOne() throws {
        let real = isoAgo(seconds: 3600)
        // lastActionTime (checked first) is the zero placeholder; the real
        // git commit time must still win, not be shadowed by the zero one
        // "parsing" and getting picked as the (bogus) best.
        let p = proj("X", lastActionTime: "0001-01-01T00:00:00Z", lastCommitTime: real)
        let d = try XCTUnwrap(activityDate(p))
        XCTAssertEqual(d.timeIntervalSince1970,
                       ISODateCache.parse(real)?.timeIntervalSince1970 ?? -1,
                       accuracy: 1.0)
    }

    func testRecencyTextIsEmptyForGoZeroTimeNotA739897dAgoBug() {
        let p = proj("X", lastActivity: "0001-01-01T00:00:00Z")
        XCTAssertEqual(recencyText(p), "",
                       "a zero-time stamp must never render as '<huge number>d ago'")
    }

    func testRecencyTextRendersARealRecentStamp() {
        let p = proj("X", lastActivity: isoAgo(seconds: 30))
        XCTAssertTrue(recencyText(p).hasSuffix(" ago"), "expected '<n>s ago'; got \(recencyText(p))")
        XCTAssertFalse(recencyText(p).isEmpty)
    }

    // MARK: - helpers

    /// Build a CommandemProject from JSON fields, same pattern as
    /// CommandemModelTests.
    private func proj(_ name: String,
                      runningPID: Int? = nil,
                      lastCompletion: String? = nil,
                      isPeriodic: Bool? = nil,
                      checkOK: Bool? = nil,
                      error: String? = nil,
                      awaitingReview: Int? = nil,
                      waitingInput: Bool? = nil,
                      vscodeOpen: Bool? = nil,
                      branch: String? = nil,
                      ahead: Int? = nil,
                      behind: Int? = nil,
                      dirty: Bool? = nil,
                      lastActivity: String? = nil,
                      lastActionTime: String? = nil,
                      lastCommitTime: String? = nil) -> CommandemProject {
        var fields = [
            "\"name\":\"\(name)\"",
            "\"working_dir\":\"/tmp/\(name)\"",
        ]
        if let lat = lastActionTime { fields.append("\"last_action_time\":\"\(lat)\"") }
        if let runningPID { fields.append("\"running_pid\":\(runningPID)") }
        if let lastCompletion {
            fields.append("\"last_completion\":\"\(lastCompletion)\"")
        }
        if let checkOK { fields.append("\"check_ok\":\(checkOK)") }
        if let isPeriodic { fields.append("\"is_periodic\":\(isPeriodic)") }
        if let error { fields.append("\"error\":\"\(error)\"") }
        if let n = awaitingReview {
            fields.append(#""gh":{"open_prs":0,"my_open_prs":0,"awaiting_my_review":\#(n)}"#)
        }
        if let w = waitingInput {
            fields.append(#""claude":{"session_count":1,"waiting_input":\#(w)}"#)
        }
        if let v = vscodeOpen {
            fields.append("\"vscode_open\":\(v)")
        }
        // Git status: build a nested object only when at least one
        // git field is provided.
        if branch != nil || ahead != nil || behind != nil || dirty != nil || lastCommitTime != nil {
            var gitBits: [String] = []
            if let b = branch { gitBits.append("\"branch\":\"\(b)\"") }
            if let a = ahead { gitBits.append("\"ahead\":\(a)") }
            if let b = behind { gitBits.append("\"behind\":\(b)") }
            if let d = dirty { gitBits.append("\"dirty\":\(d)") }
            if let c = lastCommitTime { gitBits.append("\"last_commit_time\":\"\(c)\"") }
            fields.append("\"git\":{" + gitBits.joined(separator: ",") + "}")
        }
        // Claude status with lastActivity (only when not already set
        // via waitingInput, which builds its own claude block).
        if let la = lastActivity, waitingInput == nil {
            fields.append(#""claude":{"session_count":1,"last_activity":"\#(la)"}"#)
        }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            CommandemProject.self, from: json.data(using: .utf8)!)
    }

    /// ISO-8601 timestamp for "now", matching the Go side's
    /// time.RFC3339 (second precision, no fractional seconds).
    private func isoNow() -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy-MM-dd'T'HH:mm:ssXXXXX"
        return f.string(from: Date())
    }

    /// ISO-8601 timestamp for `seconds` seconds ago.
    private func isoAgo(seconds: TimeInterval) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy-MM-dd'T'HH:mm:ssXXXXX"
        return f.string(from: Date().addingTimeInterval(-seconds))
    }
}
