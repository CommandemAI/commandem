// iconGen — generates Polaris's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// Concept: the licensed polar-bear-in-sunglasses logo (owned Etsy
// license, Resources/polar-bear.png) as a dark mask on an icy/arctic
// gradient, with a small North Star (Polaris) glinting top-right. The
// logo is line-art (outline + solid lens shapes); used as a CG image
// mask it paints exactly the inked strokes + the sunglass lenses, so the
// shades stay dark and read as sunglasses while the white field drops to
// the gradient. A small-but-crisp mark at every size, down to 16px.
//
// The menu bar uses its own embedded glyph in SwiftUI — this only
// produces the Dock/app .icns. A 512px preview is also written next to
// the .icns for eyeballing.
import AppKit

// Icy/arctic gradient + a dark, near-charcoal ink for the bear so the
// sunglasses still read as shades. Cream star for the Polaris nod.
let topColor = NSColor(srgbRed: 0.90, green: 0.95, blue: 0.99, alpha: 1) // pale ice
let botColor = NSColor(srgbRed: 0.49, green: 0.72, blue: 0.90, alpha: 1) // arctic blue
let bearColor = NSColor(srgbRed: 0.09, green: 0.13, blue: 0.24, alpha: 1) // deep ink
let starColor = NSColor(srgbRed: 1.00, green: 0.99, blue: 0.92, alpha: 1) // warm white

let root = URL(fileURLWithPath: #filePath)
    .deletingLastPathComponent().deletingLastPathComponent()
let resDir = root.appendingPathComponent("Resources")

// Load the logo (grayscale: black ink on white) once and turn it into a
// CG image mask. Mask semantics: 0 paints, 255 blocks — so the inked
// strokes + solid lenses paint, the white field does not.
func loadBearMask() -> (CGImage, CGFloat) {
    let url = resDir.appendingPathComponent("polar-bear.png")
    guard let src = NSImage(contentsOf: url),
          let cg = src.cgImage(forProposedRect: nil, context: nil, hints: nil)
    else { fatalError("missing Resources/polar-bear.png") }
    let w = cg.width, h = cg.height
    var bytes = [UInt8](repeating: 255, count: w * h)
    let gray = CGColorSpace(name: CGColorSpace.linearGray) ?? CGColorSpaceCreateDeviceGray()
    let bctx = CGContext(data: &bytes, width: w, height: h, bitsPerComponent: 8,
                         bytesPerRow: w, space: gray,
                         bitmapInfo: CGImageAlphaInfo.none.rawValue)!
    bctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
    let provider = CGDataProvider(data: Data(bytes) as CFData)!
    let mask = CGImage(maskWidth: w, height: h, bitsPerComponent: 8,
                       bitsPerPixel: 8, bytesPerRow: w,
                       provider: provider, decode: nil, shouldInterpolate: true)!
    return (mask, CGFloat(w) / CGFloat(h)) // aspect ratio (≈1.0)
}
let (bearMask, bearAspect) = loadBearMask()

// A 4-point sparkle (North Star) centered at c with arm length r.
func starPath(center c: CGPoint, r: CGFloat) -> CGPath {
    let waist = r * 0.18
    let p = CGMutablePath()
    p.move(to: CGPoint(x: c.x, y: c.y + r))
    p.addLine(to: CGPoint(x: c.x + waist, y: c.y + waist))
    p.addLine(to: CGPoint(x: c.x + r, y: c.y))
    p.addLine(to: CGPoint(x: c.x + waist, y: c.y - waist))
    p.addLine(to: CGPoint(x: c.x, y: c.y - r))
    p.addLine(to: CGPoint(x: c.x - waist, y: c.y - waist))
    p.addLine(to: CGPoint(x: c.x - r, y: c.y))
    p.addLine(to: CGPoint(x: c.x - waist, y: c.y + waist))
    p.closeSubpath()
    return p
}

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

    // Clip to the squircle, paint the icy gradient.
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

    // North Star, top-right, with a soft glow. Drawn before the bear so
    // the bear sits in front if they ever overlap.
    let starC = CGPoint(x: s * 0.80, y: s * 0.80)
    ctx.saveGState()
    ctx.setShadow(offset: .zero, blur: s * 0.03,
                  color: starColor.withAlphaComponent(0.9).cgColor)
    ctx.addPath(starPath(center: starC, r: s * 0.075))
    ctx.setFillColor(starColor.cgColor)
    ctx.fillPath()
    ctx.restoreGState()

    // The bear, scaled to ~74% width, optically centered (a touch low
    // so the star has room up top).
    let bw = s * 0.74
    let bh = bw / bearAspect
    let bx = (s - bw) / 2
    let by = (s - bh) / 2 - s * 0.03
    let bearRect = CGRect(x: bx, y: by, width: bw, height: bh)

    // clip(to:mask:) renders the mask upright in this y-up context, so
    // no manual flip is needed. Subtle shadow for depth.
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -s * 0.01),
                  blur: s * 0.025,
                  color: NSColor.black.withAlphaComponent(0.25).cgColor)
    ctx.clip(to: bearRect, mask: bearMask)
    ctx.setFillColor(bearColor.cgColor)
    ctx.fill(bearRect)
    ctx.restoreGState()

    ctx.restoreGState()
    NSGraphicsContext.restoreGraphicsState()
    return rep
}

let fm = FileManager.default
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
// A standalone preview for eyeballing the design.
let preview = renderIcon(512).representation(using: .png, properties: [:])!
try! preview.write(to: resDir.appendingPathComponent("AppIcon-preview.png"))

let icns = resDir.appendingPathComponent("AppIcon.icns").path
let p = Process()
p.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
p.arguments = ["-c", "icns", "-o", icns, iconset]
try! p.run(); p.waitUntilExit()
print("wrote \(icns) (status \(p.terminationStatus))")
