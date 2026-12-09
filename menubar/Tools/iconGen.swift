// iconGen — generates Commandem's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// The icon is the MASCOT: a friendly command robot on the -em family night
// plate (indigo-violet sky + faint star chart), wearing its RESTING face
// (half-lidded teal eyes, mint antenna) -- the "all quiet" default. The live
// app swaps the Dock icon to other expressions at runtime (MascotFace.swift /
// MascotDock); this static .icns is what the Dock shows when the app isn't
// running, so it ships the resting default.
//
// Geometry authored on a 1024 canvas (Apple 824-in-1024 squircle + baked
// shadow), and kept in lockstep with MascotFace.swift (the in-app renderer)
// and gallery/favicon.svg (the neutral tab mark). Palette per docs/icon-brief.md:
// warm gold thread on the antenna, TEAL face glow (a gold face in a dark
// window read as a jack-o'-lantern), lavender-pink blush. Fully ownable.
import AppKit

func rgb(_ hex: UInt32, _ a: CGFloat = 1) -> NSColor {
    NSColor(srgbRed: CGFloat((hex >> 16) & 0xff) / 255,
            green: CGFloat((hex >> 8) & 0xff) / 255,
            blue: CGFloat(hex & 0xff) / 255, alpha: a)
}

let root = URL(fileURLWithPath: #filePath)
    .deletingLastPathComponent().deletingLastPathComponent()
let resDir = root.appendingPathComponent("Resources")

let GOLD2 = rgb(0xFFC554), MINT = rgb(0x47D6A0)
let FACE = rgb(0x5FE6C8), FACEHI = rgb(0xC8FFF0)
let PLATEHUE = rgb(0x2B1E7E), BLUSH = rgb(0xE58BB4)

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
    let k = s / 1024.0
    func P(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: x * k, y: y * k) }
    func Rr(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGRect {
        CGRect(x: x * k, y: y * k, width: w * k, height: h * k)
    }

    // Apple geometry: 824-in-1024 squircle, baked drop shadow.
    // Small renditions (<= 64 px: the 16/32 pt slots Finder, System Settings and
    // the Dock list use) are hand-tuned, not a proportional shrink: a thinner
    // plate margin, the robot head scaled up to fill the plate, wider full-open
    // eyes and no fine detail, so the white head against the dark plate and the
    // teal eyes survive at 16 px. Larger sizes are unchanged.
    let small = size <= 64
    let m: CGFloat = small ? 1.55 : 1.0
    let mcy: CGFloat = 556          // vertical centre of the antenna+shell group
    let plateMid: CGFloat = small ? 500 : 556
    func MP(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
        CGPoint(x: (512 + (x - 512) * m) * k, y: (plateMid + (y - mcy) * m) * k)
    }
    func MR(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGRect {
        let o = MP(x, y); return CGRect(x: o.x, y: o.y, width: w * m * k, height: h * m * k)
    }
    let inset = s * ((small ? 44.0 : 100.0) / 1024.0)
    let side = s - 2 * inset
    let box = CGRect(x: inset, y: inset, width: side, height: side)
    let squircle = CGPath(roundedRect: box, cornerWidth: side * 0.225,
                          cornerHeight: side * 0.225, transform: nil)
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -s * (10.0 / 1024.0)),
                  blur: s * (24.0 / 1024.0),
                  color: NSColor.black.withAlphaComponent(0.30).cgColor)
    ctx.addPath(squircle)
    ctx.setFillColor(rgb(0x241866).cgColor)
    ctx.fillPath()
    ctx.restoreGState()

    ctx.saveGState()
    ctx.addPath(squircle)
    ctx.clip()

    // Night plate: 4-stop vertical gradient (dark top -> lighter foot).
    let grad = CGGradient(colorsSpace: cs, colors: [
        rgb(0x150C38).cgColor, rgb(0x241866).cgColor, rgb(0x33249B).cgColor, rgb(0x4A3B9C).cgColor,
    ] as CFArray, locations: [0, 0.38, 0.72, 1])!
    ctx.drawLinearGradient(grad, start: P(512, 924), end: P(512, 100), options: [])

    // Star-chart texture (fades out below 128px).
    if size > 128 {
        var seed: UInt64 = 7
        func rnd() -> CGFloat { seed = seed &* 6364136223846793005 &+ 1442695040888963407; return CGFloat((seed >> 33) & 0xFFFF) / 65535.0 }
        var stars: [CGPoint] = []
        ctx.setFillColor(NSColor.white.withAlphaComponent(0.11).cgColor)
        for _ in 0..<46 {
            let x = 120 + rnd() * 784, y = 120 + rnd() * 784, r = 2.5 + rnd() * 3
            stars.append(P(x, y))
            ctx.fillEllipse(in: Rr(x - r, y - r, 2 * r, 2 * r))
        }
        ctx.setStrokeColor(NSColor.white.withAlphaComponent(0.075).cgColor)
        ctx.setLineWidth(3.5 * k)
        for grp in [[0,5,11,17],[23,29,31],[8,14,20,26],[35,40,44]] {
            for (i, idx) in grp.enumerated() {
                if i == 0 { ctx.move(to: stars[idx]) } else { ctx.addLine(to: stars[idx]) }
            }
            ctx.strokePath()
        }
    }
    // Bottom vignette.
    let vig = CGGradient(colorsSpace: cs, colors: [
        rgb(0x0A0620, 0.4).cgColor, rgb(0x0A0620, 0).cgColor,
    ] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(vig, start: P(512, 100), end: P(512, 470), options: [.drawsBeforeStartLocation])

    // Antenna (mint, resting state).
    ctx.setStrokeColor(NSColor.white.cgColor)
    ctx.setLineWidth((small ? 34 : 16) * m * k); ctx.setLineCap(.round)
    ctx.move(to: MP(512, 712)); ctx.addLine(to: MP(512, 786)); ctx.strokePath()
    ctx.saveGState()
    ctx.setShadow(offset: .zero, blur: 22 * k, color: MINT.withAlphaComponent(0.9).cgColor)
    ctx.setFillColor(MINT.cgColor)
    ctx.fillEllipse(in: MR(small ? 476 : 489, small ? 761 : 774, small ? 72 : 46, small ? 72 : 46))
    ctx.restoreGState()

    // Shell.
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -12 * k), blur: 22 * k, color: rgb(0x080422, 0.6).cgColor)
    let shell = CGPath(roundedRect: MR(282, 292, 460, 420), cornerWidth: 205 * m * k, cornerHeight: 205 * m * k, transform: nil)
    ctx.saveGState(); ctx.addPath(shell); ctx.clip()
    let sg = CGGradient(colorsSpace: cs, colors: [rgb(0xC9C1EC).cgColor, NSColor.white.cgColor] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(sg, start: MP(512, 292), end: MP(512, 712), options: [])
    ctx.restoreGState()
    ctx.restoreGState()

    // Faceplate window.
    ctx.setFillColor(PLATEHUE.cgColor)
    ctx.addPath(CGPath(roundedRect: MR(338, 352, 348, 260), cornerWidth: 128 * m * k, cornerHeight: 128 * m * k, transform: nil))
    ctx.fillPath()

    // Resting face: half-lidded teal eyes (flat-topped ovals).
    let eyeXs: [CGFloat] = small ? [388, 538] : [404, 546]
    let eyeW: CGFloat = small ? 98 : 74
    for ex in eyeXs {
        ctx.saveGState()
        if small {
            // Full-open eyes: legible, and no half-lid sliver at 16 px.
            ctx.setFillColor(FACE.cgColor)
            ctx.fillEllipse(in: MR(ex, 440, eyeW, 110))
        } else {
            ctx.clip(to: MR(ex, 448, 74, 56))
            ctx.setShadow(offset: .zero, blur: 24 * k, color: FACE.withAlphaComponent(0.9).cgColor)
            ctx.setFillColor(FACE.cgColor)
            ctx.fillEllipse(in: MR(ex, 448, 74, 82))
        }
        ctx.restoreGState()
    }
    // Soft blush (drops out at small sizes where it would just muddy).
    if size > 64 {
        ctx.setFillColor(BLUSH.withAlphaComponent(0.6).cgColor)
        ctx.fillEllipse(in: MR(358, 398, 44, 26))
        ctx.fillEllipse(in: MR(622, 398, 44, 26))
    }

    // Glass sheen across the top.
    let gloss = CGGradient(colorsSpace: cs, colors: [
        NSColor.white.withAlphaComponent(0).cgColor, NSColor.white.withAlphaComponent(0.10).cgColor,
    ] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(gloss, start: P(512, 560), end: P(512, 924), options: [.drawsAfterEndLocation])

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
let preview = renderIcon(512).representation(using: .png, properties: [:])!
try! preview.write(to: resDir.appendingPathComponent("AppIcon-preview.png"))

let icns = resDir.appendingPathComponent("AppIcon.icns").path
let p = Process()
p.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
p.arguments = ["-c", "icns", "-o", icns, iconset]
try! p.run(); p.waitUntilExit()
print("wrote \(icns) (status \(p.terminationStatus))")
