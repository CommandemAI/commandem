// iconGen — generates Commandem's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// Concept: the "clean tactical" command-hub treatment -- the judge-panel
// flagship mark on a glassy command-room plate (radar rings + grid + bearing
// ticks, fading out below 128px), the owner's pick from the wild set:
//   - Apple macOS icon geometry: 1024 canvas, 824 squircle centered (100px
//     margin), corner radius 0.225 of the squircle side, baked drop shadow
//     (y+10, blur 24, 30%) — the Big Sur+ convention.
//   - VERTICAL lighting (light top -> dark foot), the system-icon recipe,
//     with a darker foot so the tile keeps edge definition on mid-tone plates.
//   - A DOMINANT hub (~2.2x the satellites) — the "one center commanding
//     many" hierarchy that keeps the mark a command hub, not an asterisk,
//     down to 32px.
//   - An accent-blue core inside the white hub (the command ring), sized to
//     survive small renders.
//   - Small-size optical compensation: spokes/nodes thicken as the canvas
//     shrinks, so the 32/16px cells stay legible.
// Fully ownable: NOT the ⌘ command-key glyph (the SF Symbols license bars
// symbols from app icons/logos).
//
// The menu bar uses its own drawn template glyph in SwiftUI (commandGlyph) —
// this only produces the Dock/app .icns. A 512px preview is written next to it.
import AppKit

func rgb(_ hex: UInt32, _ a: CGFloat = 1) -> NSColor {
    NSColor(srgbRed: CGFloat((hex >> 16) & 0xff) / 255,
            green: CGFloat((hex >> 8) & 0xff) / 255,
            blue: CGFloat(hex & 0xff) / 255, alpha: a)
}

// The fleet palette: one color per arrow (your many projects/agents), all
// tuned to read on the azure plate -- no pure blue, it would vanish.
let FLEET: [UInt32] = [0xff3b30, 0xff9f0a, 0xffd60a, 0x32d74b, 0x0ce0e0, 0xe83df0]

let root = URL(fileURLWithPath: #filePath)
    .deletingLastPathComponent().deletingLastPathComponent()
let resDir = root.appendingPathComponent("Resources")

func renderIcon(_ size: Int) -> NSBitmapImageRep {
    let s = CGFloat(size)
    let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size,
        bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
        colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    let g = NSGraphicsContext(bitmapImageRep: rep)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = g
    let ctx = g.cgContext
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!

    // Apple geometry: 824-in-1024 squircle, baked drop shadow.
    let inset = s * (100.0 / 1024.0)
    let side = s - 2 * inset
    let box = CGRect(x: inset, y: inset, width: side, height: side)
    let squircle = CGPath(roundedRect: box, cornerWidth: side * 0.225,
                          cornerHeight: side * 0.225, transform: nil)

    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -s * (10.0 / 1024.0)),
                  blur: s * (24.0 / 1024.0),
                  color: NSColor.black.withAlphaComponent(0.30).cgColor)
    ctx.addPath(squircle)
    ctx.setFillColor(rgb(0x3b6ef5).cgColor)
    ctx.fillPath()
    ctx.restoreGState()

    ctx.saveGState()
    ctx.addPath(squircle)
    ctx.clip()

    // Vertical Apple lighting on the brand blue, darker foot.
    let grad = CGGradient(colorsSpace: cs, colors: [
        rgb(0x77a0fa).cgColor, rgb(0x3b6ef5).cgColor, rgb(0x2446c8).cgColor,
    ] as CFArray, locations: [0, 0.58, 1])!
    ctx.drawLinearGradient(grad, start: CGPoint(x: box.midX, y: box.maxY),
                           end: CGPoint(x: box.midX, y: box.minY), options: [])
    // The command-room texture: faint radar rings + fine grid + bearing ticks.
    // Fades out below 128px so the small Dock cells stay clean.
    let cT = CGPoint(x: box.midX, y: box.midY)
    if size > 128 {
        let texA: CGFloat = 0.13
        ctx.saveGState()
        ctx.setStrokeColor(NSColor.white.withAlphaComponent(texA).cgColor)
        ctx.setLineWidth(max(1, s * 0.0022))
        for f in [0.16, 0.30, 0.44, 0.58] as [CGFloat] {
            ctx.strokeEllipse(in: CGRect(x: cT.x - side * f, y: cT.y - side * f,
                                         width: 2 * side * f, height: 2 * side * f))
        }
        ctx.setStrokeColor(NSColor.white.withAlphaComponent(texA * 0.7).cgColor)
        for i in stride(from: box.minX, through: box.maxX, by: side / 8) {
            ctx.move(to: CGPoint(x: i, y: box.minY)); ctx.addLine(to: CGPoint(x: i, y: box.maxY))
            ctx.move(to: CGPoint(x: box.minX, y: i - box.minX + box.minY))
            ctx.addLine(to: CGPoint(x: box.maxX, y: i - box.minX + box.minY))
        }
        ctx.strokePath()
        ctx.setStrokeColor(NSColor.white.withAlphaComponent(texA * 1.4).cgColor)
        ctx.setLineWidth(max(1, s * 0.003))
        let rT = side * 0.58
        for i in 0..<24 {
            let a = CGFloat(i) * .pi / 12
            ctx.move(to: CGPoint(x: cT.x + rT * cos(a), y: cT.y + rT * sin(a)))
            ctx.addLine(to: CGPoint(x: cT.x + (rT - side * 0.018) * cos(a),
                                    y: cT.y + (rT - side * 0.018) * sin(a)))
        }
        ctx.strokePath()
        ctx.restoreGState()
    }

    // Glass sheen: a broad elliptical highlight across the top third.
    ctx.saveGState()
    ctx.addPath(squircle); ctx.clip()
    let sheen = CGGradient(colorsSpace: cs, colors: [
        NSColor.white.withAlphaComponent(0.22).cgColor,
        NSColor.white.withAlphaComponent(0.04).cgColor,
        NSColor.white.withAlphaComponent(0).cgColor,
    ] as CFArray, locations: [0, 0.7, 1])!
    ctx.saveGState()
    ctx.translateBy(x: box.midX, y: box.maxY + side * 0.10)
    ctx.scaleBy(x: 1.35, y: 0.55)
    ctx.addEllipse(in: CGRect(x: -side * 0.5, y: -side * 0.5, width: side, height: side))
    ctx.clip()
    ctx.drawLinearGradient(sheen, start: CGPoint(x: 0, y: side * 0.5),
                           end: CGPoint(x: 0, y: -side * 0.35), options: [])
    ctx.restoreGState()
    ctx.restoreGState()

    // The command hub: dominant hub + accent core, 6 satellites.
    var orbitF: CGFloat = 0.30, arrowLenF: CGFloat = 0.150, arrowWF: CGFloat = 0.085
    var hubF: CGFloat = 0.135
    if size <= 32 { arrowLenF *= 1.25; arrowWF *= 1.30; hubF *= 1.14 }
    else if size <= 64 { arrowLenF *= 1.12; arrowWF *= 1.15; hubF *= 1.07 }
    else if size <= 128 { arrowLenF *= 1.05; arrowWF *= 1.06 }

    let c = CGPoint(x: box.midX, y: box.midY)
    let orbit = side * orbitF
    let arrowLen = side * arrowLenF, arrowHalfW = side * arrowWF / 2
    let hubR = side * hubF

    // Six outward ARROWHEADS around the hub: command dispatched outward.
    // No rods, no bulbs -- pure direction. Rounded joins keep them friendly.
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -s * 0.008), blur: s * 0.018,
                  color: NSColor.black.withAlphaComponent(0.22).cgColor)
    // Transparency layer: fill+stroke composite first, THEN one clean outer
    // shadow (a naked fillStroke casts the stroke's shadow inside the fill).
    ctx.beginTransparencyLayer(auxiliaryInfo: nil)
    ctx.setLineJoin(.round)
    ctx.setLineWidth(max(1, side * 0.02))
    let tipR = orbit + arrowLen * 0.55      // arrow tip radius
    let baseR = orbit - arrowLen * 0.45     // arrow base radius
    for i in 0..<6 {
        let a = CGFloat(i) * (.pi / 3)
        let col = rgb(FLEET[i]).cgColor
        ctx.setFillColor(col); ctx.setStrokeColor(col)
        let dirX = cos(a), dirY = sin(a)
        let perpX = -dirY, perpY = dirX
        let tip = CGPoint(x: c.x + tipR * dirX, y: c.y + tipR * dirY)
        let b1 = CGPoint(x: c.x + baseR * dirX + arrowHalfW * perpX,
                         y: c.y + baseR * dirY + arrowHalfW * perpY)
        let b2 = CGPoint(x: c.x + baseR * dirX - arrowHalfW * perpX,
                         y: c.y + baseR * dirY - arrowHalfW * perpY)
        ctx.move(to: tip); ctx.addLine(to: b1); ctx.addLine(to: b2); ctx.closePath()
        ctx.drawPath(using: .fillStroke)
    }
    ctx.endTransparencyLayer()
    ctx.restoreGState()

    // The hub IS the mix: a full color-wheel disc (no white ring), each wedge
    // aligned with its arrow, softened toward white at the very center.
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -s * 0.008), blur: s * 0.018,
                  color: NSColor.black.withAlphaComponent(0.22).cgColor)
    ctx.beginTransparencyLayer(auxiliaryInfo: nil)
    ctx.addEllipse(in: CGRect(x: c.x - hubR, y: c.y - hubR, width: 2 * hubR, height: 2 * hubR))
    ctx.clip()
    for i in 0..<6 {
        let a = CGFloat(i) * (.pi / 3)
        ctx.setFillColor(rgb(FLEET[i]).cgColor)
        ctx.move(to: c)
        ctx.addArc(center: c, radius: hubR * 1.05,
                   startAngle: a - .pi / 6, endAngle: a + .pi / 6, clockwise: false)
        ctx.closePath()
        ctx.fillPath()
    }
    let blend = CGGradient(colorsSpace: cs, colors: [
        NSColor.white.withAlphaComponent(0.60).cgColor,
        NSColor.white.withAlphaComponent(0.12).cgColor,
        NSColor.white.withAlphaComponent(0).cgColor,
    ] as CFArray, locations: [0, 0.5, 1])!
    ctx.drawRadialGradient(blend, startCenter: c, startRadius: 0,
                           endCenter: c, endRadius: hubR, options: [])
    ctx.endTransparencyLayer()
    ctx.restoreGState()

    ctx.restoreGState() // squircle clip
    NSGraphicsContext.restoreGraphicsState()
    return rep
}

let fm = FileManager.default
try? fm.createDirectory(at: resDir, withIntermediateDirectories: true)

let iconset = NSTemporaryDirectory() + "Commandem.iconset"
try? fm.removeItem(atPath: iconset)
try! fm.createDirectory(atPath: iconset, withIntermediateDirectories: true)
let specs: [(Int, String)] = [
    (16, "icon_16x16.png"), (32, "icon_16x16@2x.png"),
    (32, "icon_32x32.png"), (64, "icon_32x32@2x.png"),
    (128, "icon_128x128.png"), (256, "icon_128x128@2x.png"),
    (256, "icon_256x256.png"), (512, "icon_256x256@2x.png"),
    (512, "icon_512x512.png"), (1024, "icon_512x512@2x.png"),
]
for (px, name) in specs {
    let data = renderIcon(px).representation(using: .png, properties: [:])!
    try! data.write(to: URL(fileURLWithPath: "\(iconset)/\(name)"))
}
// A standalone preview for eyeballing the design.
let preview = renderIcon(512).representation(using: .png, properties: [:])!
try! preview.write(to: resDir.appendingPathComponent("AppIcon-preview.png"))

let icns = resDir.appendingPathComponent("AppIcon.icns").path
let p = Process()
p.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
p.arguments = ["-c", "icns", "-o", icns, iconset]
try! p.run(); p.waitUntilExit()
print("wrote \(icns) (status \(p.terminationStatus))")
