// iconGen — generates Polaris's app icon (.icns) and menubar template
// from code (CoreGraphics, no designer, no dependency). Run:
//   swift menubar/Tools/iconGen.swift
//
// Concept: the Great Bear (Ursa Major) drawn as a constellation
// star-figure — the bear *is* the connected stars, with the Big
// Dipper forming its hindquarters + long tail. The Dipper's pointer
// stars throw a faint line to a bright, glowing Polaris. The literal
// symbol of "the thing that guides you to your fixed point" — which
// is what polaris does for projects.
import AppKit

// Ursa Major as a bear facing left. Normalized 0..1 (x right, y up),
// mapped into a padded square. Not exact astrometry — a clean,
// readable star-figure (H.A. Rey style: long tail = Dipper handle).
let S: [String: CGPoint] = [
    "nose":     CGPoint(x: 0.05, y: 0.42),
    "head":     CGPoint(x: 0.15, y: 0.49),
    "ear":      CGPoint(x: 0.17, y: 0.60),
    "neck":     CGPoint(x: 0.29, y: 0.53),
    "shoulder": CGPoint(x: 0.43, y: 0.57),
    "phecda":   CGPoint(x: 0.57, y: 0.58), // bowl inner-bottom
    "megrez":   CGPoint(x: 0.66, y: 0.62), // bowl inner-top (back)
    "alioth":   CGPoint(x: 0.76, y: 0.67), // tail
    "mizar":    CGPoint(x: 0.85, y: 0.71), // tail
    "alkaid":   CGPoint(x: 0.94, y: 0.74), // tail tip
    "dubhe":    CGPoint(x: 0.64, y: 0.45), // bowl outer-top (pointer)
    "merak":    CGPoint(x: 0.74, y: 0.42), // bowl outer-bottom (pointer)
    "foreKnee": CGPoint(x: 0.33, y: 0.34),
    "forePaw":  CGPoint(x: 0.30, y: 0.13),
    "hindKnee": CGPoint(x: 0.66, y: 0.33),
    "hindPaw":  CGPoint(x: 0.71, y: 0.13),
]
// Edges that draw the bear. The Dipper is the subset
// phecda-megrez-alioth-mizar-alkaid (tail) + the bowl quad.
let edges: [(String, String)] = [
    ("nose", "head"), ("head", "ear"), ("head", "neck"),
    ("neck", "shoulder"), ("shoulder", "phecda"),
    ("phecda", "megrez"), ("megrez", "alioth"),
    ("alioth", "mizar"), ("mizar", "alkaid"),          // long tail
    ("megrez", "dubhe"), ("dubhe", "merak"),
    ("merak", "phecda"),                                // Dipper bowl
    ("neck", "foreKnee"), ("foreKnee", "forePaw"),      // front leg
    ("dubhe", "hindKnee"), ("hindKnee", "hindPaw"),     // hind leg
]
let dipperStars = ["phecda", "megrez", "alioth", "mizar", "alkaid", "dubhe", "merak"]

func map(_ p: CGPoint, _ s: CGFloat) -> CGPoint {
    let pad = s * 0.15, w = s - pad * 2
    return CGPoint(x: pad + p.x * w, y: pad + p.y * w)
}

// Polaris: artistic license — placed above the bear's back, with the
// Dipper's pointer stars (Merak, Dubhe) aimed at it.
func polarisPoint() -> CGPoint { CGPoint(x: 0.83, y: 0.95) }

func star(_ ctx: CGContext, _ c: CGPoint, _ r: CGFloat,
          glow: CGFloat, color: NSColor, spikes: Bool = false) {
    if glow > 0 {
        ctx.saveGState()
        ctx.setShadow(offset: .zero, blur: glow,
                      color: color.withAlphaComponent(0.95).cgColor)
        ctx.setFillColor(color.cgColor)
        ctx.fillEllipse(in: CGRect(x: c.x - r, y: c.y - r, width: r * 2, height: r * 2))
        ctx.restoreGState()
    }
    ctx.setFillColor(color.cgColor)
    ctx.fillEllipse(in: CGRect(x: c.x - r, y: c.y - r, width: r * 2, height: r * 2))
    if spikes {
        let L = r * 4.0
        ctx.setStrokeColor(color.cgColor)
        ctx.setLineWidth(max(1, r * 0.45))
        ctx.setLineCap(.round)
        for (dx, dy) in [(1.0, 0.0), (0.0, 1.0)] {
            ctx.move(to: CGPoint(x: c.x - CGFloat(dx) * L, y: c.y - CGFloat(dy) * L))
            ctx.addLine(to: CGPoint(x: c.x + CGFloat(dx) * L, y: c.y + CGFloat(dy) * L))
        }
        ctx.strokePath()
    }
}

// A crisp 4-point star (Polaris) — the menu-bar glyph. The full bear
// figure is unreadable at ~16px; a single North Star is unmistakable
// at any size and pairs with the constellation app icon (icon = the
// whole story, menu bar = the star you steer by).
func drawPolarisGlyph(_ ctx: CGContext, _ s: CGFloat) {
    let c = CGPoint(x: s / 2, y: s / 2)
    let R = s * 0.46          // spike reach
    let w = s * 0.14          // waist half-width
    ctx.setFillColor(NSColor.black.cgColor)
    let star = CGMutablePath()
    let pts: [(CGFloat, CGFloat)] = [(0, R), (w, w), (R, 0), (w, -w),
                                     (0, -R), (-w, -w), (-R, 0), (-w, w)]
    star.move(to: CGPoint(x: c.x + pts[0].0, y: c.y + pts[0].1))
    for p in pts.dropFirst() {
        star.addLine(to: CGPoint(x: c.x + p.0, y: c.y + p.1))
    }
    star.closeSubpath()
    ctx.addPath(star); ctx.fillPath()
}

func drawIcon(_ ctx: CGContext, _ s: CGFloat, template: Bool) {
    if template { drawPolarisGlyph(ctx, s); return }
    let fg = NSColor(calibratedRed: 0.80, green: 0.87, blue: 1.0, alpha: 1)
    let bearGlow = NSColor(calibratedRed: 0.45, green: 0.60, blue: 1.0, alpha: 1)

    if !template {
        let rect = CGRect(x: 0, y: 0, width: s, height: s)
        let corner = s * 0.225
        ctx.saveGState()
        ctx.addPath(CGPath(roundedRect: rect, cornerWidth: corner,
                           cornerHeight: corner, transform: nil))
        ctx.clip()
        let cs = CGColorSpace(name: CGColorSpace.sRGB)!
        let grad = CGGradient(colorsSpace: cs, colors: [
            NSColor(calibratedRed: 0.07, green: 0.10, blue: 0.24, alpha: 1).cgColor,
            NSColor(calibratedRed: 0.02, green: 0.03, blue: 0.07, alpha: 1).cgColor,
        ] as CFArray, locations: [0, 1])!
        ctx.drawLinearGradient(grad, start: CGPoint(x: 0, y: s),
                               end: CGPoint(x: 0, y: 0), options: [])
        var seed: UInt64 = 0x9E3779B97F4A7C15
        func rnd() -> CGFloat {
            seed ^= seed << 13; seed ^= seed >> 7; seed ^= seed << 17
            return CGFloat(seed % 10000) / 10000
        }
        for _ in 0..<44 {
            let p = CGPoint(x: rnd() * s, y: rnd() * s)
            let rr = 0.4 + rnd() * (s * 0.0015)
            ctx.setFillColor(NSColor.white.withAlphaComponent(0.05 + rnd() * 0.11).cgColor)
            ctx.fillEllipse(in: CGRect(x: p.x, y: p.y, width: rr, height: rr))
        }
        ctx.restoreGState()
    }

    func P(_ k: String) -> CGPoint { map(S[k]!, s) }
    let pol = map(polarisPoint(), s)

    // pointer line: bowl stars -> Polaris (faint, dashed)
    ctx.saveGState()
    ctx.setStrokeColor(fg.withAlphaComponent(template ? 0.5 : 0.38).cgColor)
    ctx.setLineWidth(max(1, s * 0.005))
    ctx.setLineDash(phase: 0, lengths: [s * 0.018, s * 0.02])
    ctx.move(to: P("merak")); ctx.addLine(to: P("dubhe")); ctx.addLine(to: pol)
    ctx.strokePath()
    ctx.restoreGState()

    // bear figure: glowing connecting lines
    ctx.saveGState()
    if !template {
        ctx.setShadow(offset: .zero, blur: s * 0.03,
                      color: bearGlow.withAlphaComponent(0.9).cgColor)
    }
    ctx.setStrokeColor(fg.withAlphaComponent(template ? 0.9 : 0.62).cgColor)
    ctx.setLineWidth(max(1.2, s * 0.0075))
    ctx.setLineCap(.round); ctx.setLineJoin(.round)
    for (a, b) in edges { ctx.move(to: P(a)); ctx.addLine(to: P(b)) }
    ctx.strokePath()
    ctx.restoreGState()

    // stars: Dipper members brighter/larger than the rest
    for (k, _) in S {
        let big = dipperStars.contains(k)
        star(ctx, P(k), max(1.4, s * (big ? 0.020 : 0.014)),
             glow: template ? 0 : s * (big ? 0.022 : 0.014), color: fg)
    }
    // Polaris — the bright guide
    star(ctx, pol, max(2.4, s * 0.032),
         glow: template ? 0 : s * 0.06, color: fg, spikes: true)
}

func render(size: Int, template: Bool) -> NSBitmapImageRep {
    let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size,
        bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
        colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    let g = NSGraphicsContext(bitmapImageRep: rep)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = g
    drawIcon(g.cgContext, CGFloat(size), template: template)
    NSGraphicsContext.restoreGraphicsState()
    return rep
}

func writePNG(_ rep: NSBitmapImageRep, _ path: String) {
    try! rep.representation(using: .png, properties: [:])!
        .write(to: URL(fileURLWithPath: path))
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
    writePNG(render(size: px, template: false), "\(iconset)/\(name)")
}
let icns = resDir.appendingPathComponent("AppIcon.icns").path
let p = Process()
p.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
p.arguments = ["-c", "icns", "-o", icns, iconset]
try! p.run(); p.waitUntilExit()

writePNG(render(size: 36, template: true),
         resDir.appendingPathComponent("MenuBarIcon.png").path)
writePNG(render(size: 18, template: true),
         resDir.appendingPathComponent("MenuBarIcon@1x.png").path)

print("wrote \(icns) (status \(p.terminationStatus)) + MenuBarIcon.png")
