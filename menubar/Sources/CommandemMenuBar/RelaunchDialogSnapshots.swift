#if DEBUG
import AppKit

/// Off-screen render of the real relaunch confirmation alert for each variant
/// (COMMANDEM_SNAPSHOT_ONLY=relaunch-dialog). Synthetic chats only; the alert is built and laid out but
/// never shown, and nothing is relaunched.
extension Snapshot {
    @MainActor static func renderRelaunchDialogSamples(into dir: String) {
        func chat(_ id: String, _ label: String, _ d: RelaunchDisposition) -> RelaunchGuardChat {
            var c = RelaunchGuardChat(id: id, label: label, agent: "codex", busy: false, live: true, pid: 1, willDetach: false)
            c.disposition = d
            if case .unknown = d { c.workUncertain = true }
            return c
        }
        let idle = (1...3).map { chat("i\($0)", "Harbor \u{00B7} Chat \($0)", .idle) }
        let busy2 = [chat("b1", "Commandem \u{00B7} Codex", .busy(.running)),
                     chat("b2", "Project7 \u{00B7} Claude", .busy(.queued))]
        let variants: [(String, [RelaunchGuardChat])] = [
            ("busy-only", busy2 + [chat("b3", "Pathem \u{00B7} Claude", .busy(.approval))]),
            ("busy-idle", busy2 + idle),
            ("busy-unknown", busy2 + [chat("u1", "Pathem \u{00B7} Gemini", .unknown(.separateHost))] + idle),
            ("unknown-only", [chat("u1", "Pathem \u{00B7} Gemini", .unknown(.separateHost))] + idle),
            ("single-busy", [chat("b1", "Commandem \u{00B7} Codex", .busy(.background))]),
            ("busy-unchecked-footnote", [chat("b1", "Commandem \u{00B7} Codex", .busy(.running)),
                chat("i1", "Harbor \u{00B7} Chat 1", .idle), chat("c1", "Harbor \u{00B7} Chat 2", .idleUnchecked),
                chat("c2", "Harbor \u{00B7} Chat 3", .idleUnchecked)]),
        ]
        for (name, chats) in variants {
            for dark in [false, true] {
                let alert = AppUpdateWatch.relaunchConfirmationAlert(chats: chats)
                let appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
                alert.window.appearance = appearance
                alert.layout()
                guard let content = alert.window.contentView else { continue }
                content.appearance = appearance
                // An unshown alert has no backing material: draw the sheet color on the content layer itself and
                // hide any effect view (which renders opaque white off-screen), so dark text colors are legible.
                let sheet = dark ? NSColor(srgbRed: 0.18, green: 0.18, blue: 0.19, alpha: 1)
                                 : NSColor(srgbRed: 0.93, green: 0.93, blue: 0.93, alpha: 1)
                content.wantsLayer = true
                content.layer?.backgroundColor = sheet.cgColor
                func hideEffects(_ view: NSView) {
                    for sub in view.subviews { if sub is NSVisualEffectView { sub.isHidden = true } else { hideEffects(sub) } }
                }
                hideEffects(content)
                content.layoutSubtreeIfNeeded()
                let size = content.bounds.size
                guard let rep = content.bitmapImageRepForCachingDisplay(in: content.bounds) else { continue }
                content.cacheDisplay(in: content.bounds, to: rep)
                let image = NSImage(size: size)
                image.lockFocus()
                // An unshown alert window has no backing material, so fill the sheet color explicitly.
                (dark ? NSColor(srgbRed: 0.18, green: 0.18, blue: 0.19, alpha: 1)
                      : NSColor(srgbRed: 0.93, green: 0.93, blue: 0.93, alpha: 1)).setFill()
                NSRect(origin: .zero, size: size).fill()
                rep.draw(in: NSRect(origin: .zero, size: size))
                image.unlockFocus()
                guard let tiff = image.tiffRepresentation, let bitmap = NSBitmapImageRep(data: tiff),
                      let png = bitmap.representation(using: .png, properties: [:]) else { continue }
                try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent(
                    "relaunch-dialog-\(name)-\(dark ? "dark" : "light").png"))
            }
        }
    }
}
#endif
