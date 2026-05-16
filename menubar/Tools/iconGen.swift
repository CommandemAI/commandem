// iconGen — generates Polaris's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// A clean SF Symbol (`location.north.fill` — a navigation arrow:
// "orient / your fixed point / the North Star you steer by") tinted
// white on a deep indigo->navy gradient squircle. Apple's glyph is
// professionally drawn, so this renders crisp at every size — unlike
// hand-plotted CoreGraphics illustration. The menu bar uses the same
// SF Symbol directly in SwiftUI (no bundled image needed), so this
// only produces the Dock/app .icns.
import AppKit

let symbolName = "location.north.fill"
let topColor = NSColor(srgbRed: 0.14, green: 0.18, blue: 0.48, alpha: 1)
let botColor = NSColor(srgbRed: 0.03, green: 0.04, blue: 0.10, alpha: 1)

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

    // gradient squircle
    ctx.saveGState()
    ctx.addPath(CGPath(roundedRect: CGRect(x: 0, y: 0, width: s, height: s),
        cornerWidth: s * 0.225, cornerHeight: s * 0.225, transform: nil))
    ctx.clip()
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!
    let grad = CGGradient(colorsSpace: cs,
        colors: [topColor.cgColor, botColor.cgColor] as CFArray,
        locations: [0, 1])!
    ctx.drawLinearGradient(grad, start: CGPoint(x: 0, y: s),
                           end: CGPoint(x: s, y: 0), options: [])
    ctx.restoreGState()

    // SF Symbol, tinted white, centered
    let cfg = NSImage.SymbolConfiguration(pointSize: s * 0.44, weight: .semibold)
    if let base = NSImage(systemSymbolName: symbolName,
                          accessibilityDescription: nil)?
        .withSymbolConfiguration(cfg) {
        let ts = base.size
        let tinted = NSImage(size: ts)
        tinted.lockFocus()
        NSColor.white.set()
        let rr = NSRect(origin: .zero, size: ts)
        base.draw(in: rr)
        rr.fill(using: .sourceAtop)
        tinted.unlockFocus()
        tinted.draw(at: NSPoint(x: (s - ts.width) / 2, y: (s - ts.height) / 2),
                    from: .zero, operation: .sourceOver, fraction: 1)
    }

    NSGraphicsContext.restoreGraphicsState()
    return rep
}

let fm = FileManager.default
let root = URL(fileURLWithPath: #filePath)
    .deletingLastPathComponent().deletingLastPathComponent()
let resDir = root.appendingPathComponent("Resources")
try? fm.createDirectory(at: resDir, withIntermediateDirectories: true)

let iconset = NSTemporaryDirectory() + "Polaris.iconset"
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
let icns = resDir.appendingPathComponent("AppIcon.icns").path
let p = Process()
p.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
p.arguments = ["-c", "icns", "-o", icns, iconset]
try! p.run(); p.waitUntilExit()
print("wrote \(icns) (status \(p.terminationStatus))")
