// iconGen — generates Commandem's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// Concept: the "command hub" brand mark — a central node directing six
// satellites (one command center over many repos/agents) — in white on the
// brand-blue gradient (#3b6ef5 -> #5b86f7), inside the macOS squircle. Fully
// ownable/trademarkable: it is NOT the ⌘ command-key glyph, which the SF
// Symbols license bars from app icons/logos. A crisp mark at every size.
//
// The menu bar uses its own drawn glyph in SwiftUI (commandGlyph) — this only
// produces the Dock/app .icns. A 512px preview is written next to it.
import AppKit

// Brand blue (#3b6ef5 -> #5b86f7), white mark.
let topColor = NSColor(srgbRed: 0.2314, green: 0.4314, blue: 0.9608, alpha: 1) // #3b6ef5
let botColor = NSColor(srgbRed: 0.3569, green: 0.5255, blue: 0.9686, alpha: 1) // #5b86f7
let markColor = NSColor.white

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

    // Clip to the squircle, paint the brand-blue gradient (top-left -> bottom-right).
    ctx.saveGState()
    ctx.addPath(CGPath(roundedRect: CGRect(x: 0, y: 0, width: s, height: s),
        cornerWidth: s * 0.225, cornerHeight: s * 0.225, transform: nil))
    ctx.clip()
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!
    let grad = CGGradient(colorsSpace: cs,
        colors: [topColor.cgColor, botColor.cgColor] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(grad, start: CGPoint(x: 0, y: s),
                           end: CGPoint(x: s, y: 0), options: [])

    // The command hub: 6 spokes from a central node to 6 satellites. Proportions
    // mirror gallery/favicon.svg (viewBox 128): orbit 38, satellite r 7, hub r 13,
    // spoke width 6 -> fractions of the icon size.
    let c = CGPoint(x: s / 2, y: s / 2)
    let orbit = s * 0.297, sat = s * 0.055, hub = s * 0.102, spokeW = s * 0.047
    var pts: [CGPoint] = []
    for i in 0..<6 {
        let a = CGFloat(i) * (.pi / 3)
        pts.append(CGPoint(x: c.x + orbit * cos(a), y: c.y + orbit * sin(a)))
    }
    // Subtle depth shadow under the whole mark.
    ctx.setShadow(offset: CGSize(width: 0, height: -s * 0.008), blur: s * 0.02,
                  color: NSColor.black.withAlphaComponent(0.18).cgColor)
    ctx.setStrokeColor(markColor.cgColor)
    ctx.setFillColor(markColor.cgColor)
    ctx.setLineWidth(spokeW)
    ctx.setLineCap(.round)
    for p in pts {
        ctx.move(to: c)
        ctx.addLine(to: p)
    }
    ctx.strokePath()
    for p in pts {
        ctx.fillEllipse(in: CGRect(x: p.x - sat, y: p.y - sat, width: 2 * sat, height: 2 * sat))
    }
    ctx.fillEllipse(in: CGRect(x: c.x - hub, y: c.y - hub, width: 2 * hub, height: 2 * hub))

    ctx.restoreGState()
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
