// MascotPersona: role persona variants of the Commandem robot, shown on
// operator-note cards in chat to say WHO sent the note. Each role is the SAME
// robot (the .commanding face on the night plate, drawn by MascotFace.draw --
// untouched here) plus a role plate tint and one big, simple accessory so the
// roles read apart at 20-32 px. Legibility at 20 px wins over detail: every
// accessory is a bold silhouette, in a distinct place or colour.
//
// Composition: the existing MascotFace icon image is drawn first (so the
// Dock/tray/expression rendering is shared, never forked), then a tint wash
// over the plate AROUND the robot, then the accessory. Canvas is the same
// 1024 y-up authoring space as MascotFace.
//
//   orchestrator  gold headset + mic boom        (the "Commander")
//   developer     orange hard hat
//   debugger      magnifying glass + tiny bug     (rose tint)
//   reviewer      round glasses + green check badge
//   planner       clipboard with checklist        (blue tint)
//   tester        test tube, lime liquid + bubbles
//   researcher    open book                       (cyan tint)
import AppKit

enum MascotPersona {
    static let roleIDs = ["orchestrator", "developer", "debugger", "reviewer",
                          "planner", "tester", "researcher"]

    private static var cache: [String: NSImage] = [:]

    static func image(roleID: String, px: CGFloat, dark: Bool) -> NSImage {
        guard roleIDs.contains(roleID) else {
            // Unknown role: the plain resting mascot, same cache as the app's.
            return MascotFace.image(.resting, form: .icon, px: px)
        }
        let key = "\(roleID)-\(px)-\(dark)"
        if let c = cache[key] { return c }
        let img = NSImage(size: NSSize(width: px, height: px), flipped: false) { rect in
            let ctx = NSGraphicsContext.current!.cgContext
            draw(roleID: roleID, side: rect.width, dark: dark, ctx: ctx)
            return true
        }
        cache[key] = img
        return img
    }

    /// The role's own color (its plate tint): the ring color on operator-note
    /// avatars. One source so the card ring and the robot plate never differ.
    static func tint(_ roleID: String) -> NSColor {
        switch roleID {
        case "orchestrator": return MascotPalette.hex(0xFFC554)
        case "developer": return MascotPalette.hex(0xFF8A3D)
        case "debugger": return MascotPalette.hex(0xFF4B6E)
        case "reviewer": return MascotPalette.hex(0x47D6A0)
        case "planner": return MascotPalette.hex(0x4DA3FF)
        case "tester": return MascotPalette.hex(0xB8E636)
        default: return MascotPalette.hex(0x3FD0E0) // researcher
        }
    }

    private static func draw(roleID: String, side: CGFloat, dark: Bool, ctx: CGContext) {
        let s = side / 1024.0
        func P(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: x * s, y: y * s) }
        func R(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGRect {
            CGRect(x: x * s, y: y * s, width: w * s, height: h * s)
        }
        func rr(_ r: CGRect, _ c: CGFloat) -> CGPath {
            CGPath(roundedRect: r, cornerWidth: c * s, cornerHeight: c * s, transform: nil)
        }
        let col = tint(roleID)
        let ink = MascotPalette.hex(0x150C38)
        let white = NSColor.white

        // 1. The shared robot on its plate.
        MascotFace.image(.commanding, form: .icon, px: side)
            .draw(in: CGRect(x: 0, y: 0, width: side, height: side))

        // 2. Plate tint wash around the robot (shell + antenna kept clean).
        let plate = rr(R(100, 100, 824, 824), 185)
        ctx.saveGState()
        ctx.addPath(plate); ctx.clip()
        let keepOut = CGMutablePath()
        keepOut.addPath(rr(R(270, 280, 484, 444), 215))
        keepOut.addRect(R(480, 700, 64, 140))
        ctx.addPath(keepOut)
        ctx.addRect(CGRect(x: 0, y: 0, width: side, height: side))
        ctx.clip(using: .evenOdd)
        ctx.setFillColor(col.withAlphaComponent(0.6).cgColor)
        ctx.fill(CGRect(x: 0, y: 0, width: side, height: side))
        ctx.restoreGState()
        // Tinted rim so the role colour survives even at 20 px.
        ctx.setStrokeColor(col.withAlphaComponent(0.95).cgColor)
        ctx.setLineWidth(34 * s)
        ctx.addPath(rr(R(117, 117, 790, 790), 170)); ctx.strokePath()
        if dark {
            ctx.setStrokeColor(white.withAlphaComponent(0.22).cgColor)
            ctx.setLineWidth(10 * s)
            ctx.addPath(rr(R(96, 96, 832, 832), 189)); ctx.strokePath()
        }

        func stroke(_ c: NSColor, _ w: CGFloat, _ path: CGPath) {
            ctx.setStrokeColor(c.cgColor); ctx.setLineWidth(w * s)
            ctx.setLineCap(.round); ctx.setLineJoin(.round)
            ctx.addPath(path); ctx.strokePath()
        }
        func fill(_ c: NSColor, _ path: CGPath) {
            ctx.setFillColor(c.cgColor); ctx.addPath(path); ctx.fillPath()
        }
        func arcPath(_ cx: CGFloat, _ cy: CGFloat, _ r: CGFloat, _ a0: CGFloat, _ a1: CGFloat) -> CGPath {
            let p = CGMutablePath()
            p.addArc(center: P(cx, cy), radius: r * s, startAngle: a0 * .pi / 180,
                     endAngle: a1 * .pi / 180, clockwise: false)
            return p
        }
        func line(_ ax: CGFloat, _ ay: CGFloat, _ bx: CGFloat, _ by: CGFloat) -> CGPath {
            let p = CGMutablePath(); p.move(to: P(ax, ay)); p.addLine(to: P(bx, by)); return p
        }
        func rotated(about c: CGPoint, deg: CGFloat, _ body: () -> Void) {
            ctx.saveGState()
            ctx.translateBy(x: c.x * s, y: c.y * s)
            ctx.rotate(by: deg * .pi / 180)
            ctx.translateBy(x: -c.x * s, y: -c.y * s)
            body()
            ctx.restoreGState()
        }

        // 3. Accessory, scaled up about the face so it holds at 20 px.
        ctx.translateBy(x: 512 * s, y: 500 * s)
        ctx.scaleBy(x: 1.2, y: 1.2)
        ctx.translateBy(x: -512 * s, y: -500 * s)
        switch roleID {
        case "orchestrator":
            let gold = MascotPalette.gold2
            stroke(ink, 56, arcPath(512, 500, 262, 8, 172))
            stroke(gold, 36, arcPath(512, 500, 262, 8, 172))
            for x in [214.0, 738.0] as [CGFloat] {
                fill(ink, rr(R(x - 8, 392, 100, 190), 40))
                fill(gold, rr(R(x, 400, 84, 174), 34))
            }
            let boom = CGMutablePath()
            boom.move(to: P(750, 410)); boom.addQuadCurve(to: P(640, 300), control: P(750, 300))
            stroke(ink, 38, boom); stroke(gold, 22, boom)
            fill(white, CGPath(ellipseIn: R(612, 272, 56, 56), transform: nil))
        case "developer":
            let hat = CGMutablePath()
            hat.move(to: P(290, 700))
            hat.addCurve(to: P(734, 700), control1: P(290, 900), control2: P(734, 900))
            hat.closeSubpath()
            fill(ink, rr(R(246, 676, 532, 58), 28))
            fill(col, rr(R(256, 684, 512, 44), 22))
            fill(ink, hat)
            ctx.saveGState(); ctx.translateBy(x: 0, y: 0)
            fill(col, hat)
            ctx.restoreGState()
            fill(white.withAlphaComponent(0.55), rr(R(486, 724, 52, 112), 24)) // ridge
            fill(MascotPalette.gold2, CGPath(ellipseIn: R(489, 840, 46, 46), transform: nil))
            stroke(white, 16, line(512, 826, 512, 846))
        case "debugger":
            let c = CGPoint(x: 706, y: 306)
            stroke(ink, 78, line(c.x + 90, c.y - 90, c.x + 190, c.y - 190))
            stroke(MascotPalette.hex(0xFFE9A8), 50, line(c.x + 90, c.y - 90, c.x + 190, c.y - 190))
            fill(white.withAlphaComponent(0.92), CGPath(ellipseIn: R(c.x - 124, c.y - 124, 248, 248), transform: nil))
            stroke(ink, 64, CGPath(ellipseIn: R(c.x - 124, c.y - 124, 248, 248), transform: nil))
            stroke(MascotPalette.hex(0xFFE9A8), 36, CGPath(ellipseIn: R(c.x - 124, c.y - 124, 248, 248), transform: nil))
            // the bug
            for dy in [-34.0, 0.0, 34.0] as [CGFloat] {
                stroke(ink, 14, line(c.x - 62, c.y + dy, c.x + 62, c.y + dy))
            }
            fill(col, CGPath(ellipseIn: R(c.x - 40, c.y - 58, 80, 116), transform: nil))
            fill(ink, CGPath(ellipseIn: R(c.x - 22, c.y + 40, 44, 40), transform: nil))
        case "reviewer":
            for ex in [441.0, 583.0] as [CGFloat] {
                stroke(ink, 44, CGPath(ellipseIn: R(ex - 78, 489 - 78, 156, 156), transform: nil))
                stroke(white, 24, CGPath(ellipseIn: R(ex - 78, 489 - 78, 156, 156), transform: nil))
            }
            stroke(white, 18, line(519, 500, 505, 500))
            let badge = CGPath(ellipseIn: R(646, 168, 190, 190), transform: nil)
            fill(white, CGPath(ellipseIn: R(636, 158, 210, 210), transform: nil))
            fill(MascotPalette.mint, badge)
            let tick = CGMutablePath()
            tick.move(to: P(688, 262)); tick.addLine(to: P(725, 222)); tick.addLine(to: P(796, 308))
            stroke(white, 36, tick)
        case "planner":
            rotated(about: CGPoint(x: 740, y: 270), deg: -12) {
                fill(ink, rr(R(620, 130, 240, 300), 34))
                fill(white, rr(R(634, 144, 212, 272), 26))
                for (i, y) in [336.0, 276.0, 216.0].enumerated() {
                    fill(col, CGPath(ellipseIn: R(656, y - 16, 32, 32), transform: nil))
                    stroke(ink.withAlphaComponent(0.7), 16, line(710, y, i == 2 ? 790 : 820, y))
                }
                fill(ink, rr(R(690, 396, 100, 52), 18))
                fill(MascotPalette.gold2, rr(R(702, 404, 76, 36), 14))
            }
        case "tester":
            rotated(about: CGPoint(x: 736, y: 270), deg: 28) {
                let tube = CGMutablePath()
                tube.move(to: P(682, 430)); tube.addLine(to: P(682, 200))
                tube.addArc(center: P(736, 200), radius: 54 * s, startAngle: .pi, endAngle: 0, clockwise: false)
                tube.addLine(to: P(790, 430))
                stroke(ink, 62, tube)
                fill(col, {
                    let l = CGMutablePath()
                    l.move(to: P(684, 320)); l.addLine(to: P(684, 200))
                    l.addArc(center: P(736, 200), radius: 52 * s, startAngle: .pi, endAngle: 0, clockwise: false)
                    l.addLine(to: P(788, 320)); l.closeSubpath(); return l
                }())
                stroke(white.withAlphaComponent(0.9), 22, tube)
                fill(col, CGPath(ellipseIn: R(716, 360, 28, 28), transform: nil))
                fill(white, CGPath(ellipseIn: R(708, 250, 26, 26), transform: nil))
                fill(white, CGPath(ellipseIn: R(742, 210, 18, 18), transform: nil))
                fill(white, rr(R(662, 424, 148, 34), 14))
            }
        default: // researcher: open book
            let left = CGMutablePath()
            left.move(to: P(512, 292)); left.addLine(to: P(512, 130))
            left.addQuadCurve(to: P(290, 150), control: P(400, 190))
            left.addLine(to: P(290, 312)); left.addQuadCurve(to: P(512, 292), control: P(400, 350))
            let right = CGMutablePath()
            right.move(to: P(512, 292)); right.addLine(to: P(512, 130))
            right.addQuadCurve(to: P(734, 150), control: P(624, 190))
            right.addLine(to: P(734, 312)); right.addQuadCurve(to: P(512, 292), control: P(624, 350))
            stroke(ink, 44, left); stroke(ink, 44, right)
            fill(white, left); fill(white, right)
            fill(col, rr(R(500, 126, 24, 170), 10))
            for dy in [0.0, 36.0, 72.0] as [CGFloat] {
                stroke(ink.withAlphaComponent(0.45), 12, line(330, 256 - dy + 8, 470, 262 - dy + 8))
                stroke(ink.withAlphaComponent(0.45), 12, line(554, 262 - dy + 8, 694, 256 - dy + 8))
            }
        }
    }
}

extension MascotFace {
    /// Role persona for operator-note cards. `roleID` is one of orchestrator,
    /// developer, debugger, reviewer, planner, tester, researcher; anything
    /// else returns the plain resting mascot. Cached per (roleID, px, dark).
    static func personaImage(roleID: String, px: CGFloat, dark: Bool) -> NSImage {
        MascotPersona.image(roleID: roleID, px: px, dark: dark)
    }
}
