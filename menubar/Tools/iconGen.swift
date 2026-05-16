// iconGen — generates Polaris's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// Concept: star trails. In a long exposure the whole sky wheels in
// concentric circles around one still point — Polaris, the North
// Star (see earthsky.org/brightest-stars/polaris). That *is* the
// brand: the fixed point everything else rotates around. Concentric
// arcs are precise geometry, so this renders crisp and professional
// at every size (unlike hand-drawn illustration).
//
// The menu bar uses an SF Symbol directly in SwiftUI — this only
// produces the Dock/app .icns.
import AppKit

let topColor = NSColor(srgbRed: 0.10, green: 0.14, blue: 0.40, alpha: 1)
let botColor = NSColor(srgbRed: 0.02, green: 0.03, blue: 0.08, alpha: 1)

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

    // clip to the squircle, paint the night-sky gradient
    ctx.saveGState()
    ctx.addPath(CGPath(roundedRect: CGRect(x: 0, y: 0, width: s, height: s),
        cornerWidth: s * 0.225, cornerHeight: s * 0.225, transform: nil))
    ctx.clip()
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!
    let grad = CGGradient(colorsSpace: cs,
        colors: [topColor.cgColor, botColor.cgColor] as CFArray,
        locations: [0, 1])!
    ctx.drawLinearGradient(grad, start: CGPoint(x: 0, y: s),
                           end: CGPoint(x: 0, y: 0), options: [])

    // deterministic PRNG so the icon is reproducible
    var seed: UInt64 = 0x2545F4914F6CDD1D
    func rnd() -> CGFloat {
        seed ^= seed << 13; seed ^= seed >> 7; seed ^= seed << 17
        return CGFloat(seed % 100000) / 100000
    }

    // Polaris sits just off the true pole, so the trails circle a
    // point slightly off-center; Polaris itself draws the tiny inner
    // arc. Center a touch high-left for a dynamic composition.
    let c = CGPoint(x: s * 0.52, y: s * 0.54)
    let trailColor = NSColor(srgbRed: 0.83, green: 0.88, blue: 1.0, alpha: 1)

    ctx.setLineCap(.round)
    var r = s * 0.085
    while r < s * 0.62 {
        let arcs = 1 + Int(rnd() * 3)            // 1–3 trail segments per ring
        for _ in 0..<arcs {
            let start = rnd() * 2 * .pi
            let sweep = (0.10 + rnd() * 0.42) * 2 * .pi   // ~36°–187°
            let bright = rnd()
            let a = 0.16 + bright * 0.55
            ctx.setStrokeColor(trailColor.withAlphaComponent(a).cgColor)
            ctx.setLineWidth(max(0.6, s * (0.0016 + bright * 0.0034)))
            ctx.beginPath()
            ctx.addArc(center: c, radius: r, startAngle: start,
                       endAngle: start + sweep, clockwise: false)
            ctx.strokePath()
            // a brighter "star head" at one end of some trails
            if bright > 0.78 {
                let hx = c.x + cos(start + sweep) * r
                let hy = c.y + sin(start + sweep) * r
                let hr = s * 0.0042
                ctx.setFillColor(NSColor.white.withAlphaComponent(0.9).cgColor)
                ctx.fillEllipse(in: CGRect(x: hx - hr, y: hy - hr,
                                           width: hr * 2, height: hr * 2))
            }
        }
        r += s * (0.018 + rnd() * 0.020)
    }

    // Polaris: bright glowing core + its own short trail circle.
    ctx.setStrokeColor(NSColor.white.withAlphaComponent(0.7).cgColor)
    ctx.setLineWidth(s * 0.006)
    ctx.beginPath()
    ctx.addArc(center: c, radius: s * 0.052, startAngle: .pi * 0.15,
               endAngle: .pi * 1.55, clockwise: false)
    ctx.strokePath()

    ctx.saveGState()
    ctx.setShadow(offset: .zero, blur: s * 0.05,
                  color: NSColor(srgbRed: 0.8, green: 0.88, blue: 1, alpha: 0.95).cgColor)
    let pr = s * 0.026
    ctx.setFillColor(NSColor.white.cgColor)
    ctx.fillEllipse(in: CGRect(x: c.x - pr, y: c.y - pr, width: pr * 2, height: pr * 2))
    ctx.restoreGState()

    ctx.restoreGState()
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
