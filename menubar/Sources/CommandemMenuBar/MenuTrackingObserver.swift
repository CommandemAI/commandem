import AppKit
import ImageIO
import UniformTypeIdentifiers

/// Hover cards are click-through informational panels. They must never share a
/// window level with, or be ordered over, a menu being tracked.
///
/// Level choice: `.floating` (3) still draws above the normal main window
/// (level 0) so a card shows over the app, but sits far below `.popUpMenu`
/// (101), the level AppKit gives menu windows. `.statusBar` (25) would also
/// work; `.floating` is the smallest step that clears the main window.
@MainActor
enum HoverCardPolicy {
    static let level: NSWindow.Level = .floating

    /// True while any menu tracks, and until the mouse moves after it ends:
    /// a card re-shown under a just-closed menu (or a churning hover) would
    /// cover or dismiss the menu the owner is choosing from.
    static var suppressed = false
    static var trackingDepth = 0
    private static var moveMonitor: Any?

    static func menuBegan() {
        trackingDepth += 1
        suppressed = true
        if let m = moveMonitor { NSEvent.removeMonitor(m); moveMonitor = nil }
        hideAll()
    }

    static func menuEnded() {
        trackingDepth = max(0, trackingDepth - 1)
        guard trackingDepth == 0, moveMonitor == nil else { return }
        moveMonitor = NSEvent.addLocalMonitorForEvents(matching: [.mouseMoved]) { event in
            MainActor.assumeIsolated { clearSuppression() }
            return event
        }
    }

    static func clearSuppression() {
        suppressed = false
        trackingDepth = 0
        if let m = moveMonitor { NSEvent.removeMonitor(m); moveMonitor = nil }
    }

    /// Dismisses every hover card now, without fade.
    static func hideAll() {
        SidebarHoverCardController.shared.hideAllNow()
        ChatTabHoverCardController.shared.hideAll()
    }
}

/// Field instrument for "menu tracking ran but nothing was drawn": logs the
/// window picture at begin and 250 ms later, and hides hover cards at begin.
/// Capture only the popup window's composited pixels, never an underlying pane.
@MainActor
enum MenuTrackingObserver {
    private static var tokens: [NSObjectProtocol] = []
    private static var captureTimer: Timer?
    private static let captureLock = NSLock()

    /// Idempotent. Hiding the cards is behavior and is also covered by tests
    /// that call `install(logging: false)`.
    static func install(logging: Bool = true) {
        guard tokens.isEmpty else { return }
        let nc = NotificationCenter.default
        tokens.append(nc.addObserver(forName: NSMenu.didBeginTrackingNotification, object: nil, queue: .main) { note in
            MainActor.assumeIsolated {
                HoverCardPolicy.menuBegan()
                guard logging else { return }
                let menu = note.object as? NSMenu
                ChatTrace.note("MENU-TRACK begin title=\"\(menu?.title ?? "")\" items=\(menu?.items.count ?? 0) \(dump())")
                captureTimer?.invalidate()
                let timer = Timer(timeInterval: 0.25, repeats: false) { _ in
                    MainActor.assumeIsolated {
                        ChatTrace.note("MENU-TRACK +250ms \(dump())")
                        capturePopup()
                    }
                }
                captureTimer = timer
                RunLoop.main.add(timer, forMode: .common)
                RunLoop.main.add(timer, forMode: .eventTracking)
            }
        })
        tokens.append(nc.addObserver(forName: NSMenu.didEndTrackingNotification, object: nil, queue: .main) { note in
            MainActor.assumeIsolated {
                HoverCardPolicy.menuEnded()
                captureTimer?.invalidate()
                captureTimer = nil
                guard logging else { return }
                let menu = note.object as? NSMenu
                ChatTrace.note("MENU-TRACK end title=\"\(menu?.title ?? "")\" items=\(menu?.items.count ?? 0) \(dump())")
            }
        })
    }

    struct CaptureTarget: Sendable {
        let id: CGWindowID
        /// Menu rectangle in the actual captured window's top-left coordinate space.
        let crop: CGRect?
    }

    static func captureTarget(for popup: NSWindow, among windows: [NSWindow]) -> CaptureTarget? {
        if popup.occlusionState.contains(.visible) {
            return CaptureTarget(id: CGWindowID(popup.windowNumber), crop: nil)
        }
        // On Liquid Glass the logical popup may track without a backing surface.
        // Its own app's menu-level glass window is the visible composited surface.
        let surfaces = windows.filter { window in
            window.windowNumber > 0 && window.isVisible && window.occlusionState.contains(.visible)
                && window.level == .popUpMenu
                && String(describing: type(of: window)) == "_NSGlassEffectWindow"
                && window.frame.contains(popup.frame)
        }
        guard surfaces.count == 1, let surface = surfaces.first,
              surface.frame.width > 0, surface.frame.height > 0 else { return nil }
        let frame = popup.frame, bounds = surface.frame
        let relative = CGRect(x: (frame.minX - bounds.minX) / bounds.width,
                              y: (bounds.maxY - frame.maxY) / bounds.height,
                              width: frame.width / bounds.width, height: frame.height / bounds.height)
        return CaptureTarget(id: CGWindowID(surface.windowNumber), crop: relative)
    }

    private enum CaptureError: LocalizedError {
        case noPopupPixels

        var errorDescription: String? { "WindowServer returned no popup pixels." }
    }

    static nonisolated func storePopup(_ target: CaptureTarget, to directory: URL) throws {
        guard let capture = CGWindowListCreateImage(.null, .optionIncludingWindow, target.id,
                                                    [.boundsIgnoreFraming, .bestResolution]),
              capture.width > 1, capture.height > 1 else { throw CaptureError.noPopupPixels }
        let image: CGImage
        if let crop = target.crop {
            let width = CGFloat(capture.width), height = CGFloat(capture.height)
            let pixels = CGRect(x: crop.minX * width, y: crop.minY * height,
                                width: crop.width * width, height: crop.height * height).integral
            guard let cropped = capture.cropping(to: pixels) else { throw CaptureError.noPopupPixels }
            image = cropped
        } else {
            image = capture
        }
        let png = NSMutableData()
        guard let encoder = CGImageDestinationCreateWithData(png, UTType.png.identifier as CFString, 1, nil)
        else { throw CocoaError(.fileWriteUnknown) }
        CGImageDestinationAddImage(encoder, image, nil)
        guard CGImageDestinationFinalize(encoder) else { throw CocoaError(.fileWriteUnknown) }
        let fm = FileManager.default
        try fm.createDirectory(at: directory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        let destination = directory.appendingPathComponent("menu-latest.png")
        // Write a private temporary file, then atomically replace the kept image.
        let scratch = directory.appendingPathComponent(".menu-" + UUID().uuidString)
        defer { try? fm.removeItem(at: scratch) }
        guard fm.createFile(atPath: scratch.path, contents: png as Data,
                            attributes: [.posixPermissions: 0o600])
        else { throw CocoaError(.fileWriteUnknown) }
        guard rename(scratch.path, destination.path) == 0 else {
            throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
        }
    }

    private static func capturePopup() {
        guard let popup = NSApp?.windows.first(where: {
            $0.isVisible && String(describing: type(of: $0)) == "NSPopupMenuWindow" && $0.windowNumber > 0
        }) else {
            ChatTrace.note("MENU-TRACK pixels no-popup-window")
            return
        }
        let id = CGWindowID(popup.windowNumber)
        guard let target = captureTarget(for: popup, among: NSApp.windows) else {
            ChatTrace.note("MENU-TRACK pixels window=\(id) failed=no visible menu surface")
            return
        }
        let directory = ThemeStore.supportDir.appendingPathComponent("diagnostics", isDirectory: true)
        let lock = captureLock
        Thread.detachNewThread {
            guard lock.try() else { return }
            defer { lock.unlock() }
            let result = Result { try storePopup(target, to: directory) }
            Task { @MainActor in
                switch result {
                case .success: ChatTrace.note("MENU-TRACK pixels window=\(id) file=menu-latest.png")
                case .failure(let error):
                    ChatTrace.note("MENU-TRACK pixels window=\(id) failed=\(error.localizedDescription)")
                }
            }
        }
    }

    private static func fmt(_ w: NSWindow) -> String {
        let vis = w.occlusionState.contains(.visible)
        return "\(String(describing: type(of: w)))(num=\(w.windowNumber) frame=\(NSStringFromRect(w.frame)) "
            + "screen=\(w.screen.map { NSStringFromRect($0.frame) } ?? "none") lvl=\(w.level.rawValue) "
            + "visible=\(w.isVisible) occ=\(vis) a=\(String(format: "%.2f", w.alphaValue)))"
    }

    private static func dump() -> String {
        let menus = NSApp.windows.filter { String(describing: type(of: $0)).contains("Menu") }.map(fmt)
        var cards: [String] = []
        if let p = SidebarHoverCardController.shared.debugPanel { cards.append("sidebar" + fmt(p)) }
        if let p = ChatTabHoverCardController.shared.debugPanel { cards.append("tab" + fmt(p)) }
        return "menuWindows=[\(menus.joined(separator: ","))] cards=[\(cards.joined(separator: ","))]"
    }
}
