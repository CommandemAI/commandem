// iconGen — generates Commandem's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// Concept: the "flagship" command-hub treatment, the synthesis of a 3-judge
// design panel (legibility / macOS-native fit / brand distinctiveness) over
// three candidate treatments:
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
        rgb(0x6f96f9).cgColor, rgb(0x3b6ef5).cgColor, rgb(0x2a52d4).cgColor,
    ] as CFArray, locations: [0, 0.58, 1])!
    ctx.drawLinearGradient(grad, start: CGPoint(x: box.midX, y: box.maxY),
                           end: CGPoint(x: box.midX, y: box.minY), options: [])
    // Top rim light (material cue).
    let hl = CGGradient(colorsSpace: cs, colors: [
        NSColor.white.withAlphaComponent(0.20).cgColor,
        NSColor.white.withAlphaComponent(0).cgColor,
    ] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(hl, start: CGPoint(x: box.midX, y: box.maxY),
                           end: CGPoint(x: box.midX, y: box.maxY - side * 0.24), options: [])

    // The command hub: dominant hub + accent core, 6 satellites.
    var orbitF: CGFloat = 0.295, satF: CGFloat = 0.058, hubF: CGFloat = 0.130
    var spokeF: CGFloat = 0.050, coreF: CGFloat = 0.55
    if size <= 32 { spokeF *= 1.55; satF *= 1.22; hubF *= 1.14; coreF = 0.62 }
    else if size <= 64 { spokeF *= 1.30; satF *= 1.12; hubF *= 1.07; coreF = 0.58 }
    else if size <= 128 { spokeF *= 1.12; satF *= 1.05 }

    let c = CGPoint(x: box.midX, y: box.midY)
    let orbit = side * orbitF, sat = side * satF
    let hubR = side * hubF, spokeW = side * spokeF
    var pts: [CGPoint] = []
    for i in 0..<6 {
        let a = CGFloat(i) * (.pi / 3)
        pts.append(CGPoint(x: c.x + orbit * cos(a), y: c.y + orbit * sin(a)))
    }

    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -s * 0.008), blur: s * 0.018,
                  color: NSColor.black.withAlphaComponent(0.22).cgColor)
    ctx.setStrokeColor(NSColor.white.cgColor)
    ctx.setLineWidth(spokeW)
    ctx.setLineCap(.round)
    for p in pts { ctx.move(to: c); ctx.addLine(to: p) }
    ctx.strokePath()
    ctx.restoreGState()

    ctx.setFillColor(NSColor.white.cgColor)
    for p in pts {
        ctx.fillEllipse(in: CGRect(x: p.x - sat, y: p.y - sat, width: 2 * sat, height: 2 * sat))
    }
    ctx.fillEllipse(in: CGRect(x: c.x - hubR, y: c.y - hubR, width: 2 * hubR, height: 2 * hubR))

    // The accent core — the command ring's center, sized to survive 32px.
    let coreR = hubR * coreF
    ctx.saveGState()
    ctx.addEllipse(in: CGRect(x: c.x - coreR, y: c.y - coreR, width: 2 * coreR, height: 2 * coreR))
    ctx.clip()
    let core = CGGradient(colorsSpace: cs, colors: [
        rgb(0x5b86f7).cgColor, rgb(0x2f5ade).cgColor,
    ] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(core, start: CGPoint(x: c.x, y: c.y + coreR),
                           end: CGPoint(x: c.x, y: c.y - coreR), options: [])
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
