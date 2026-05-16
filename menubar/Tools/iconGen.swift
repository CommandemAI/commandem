// iconGen — generates Polaris's app icon (.icns) from code. Run:
//   swift menubar/Tools/iconGen.swift
//
// Concept: the California grizzly. A solid bear silhouette (walking,
// facing right — mirrored from the state flag) on Polaris's deep-blue
// night-sky gradient. The bear art is a committed public-domain input
// (Resources/cabear.png, derived from the PD Flag of California — see
// Resources/NOTICE), so this generator stays self-contained and
// reproducible with no network or extra tools. A silhouette renders
// crisp and professional at every size, down to the 16px menu sizes.
//
// The menu bar uses an SF Symbol directly in SwiftUI — this only
// produces the Dock/app .icns.
import AppKit

let topColor = NSColor(srgbRed: 0.10, green: 0.14, blue: 0.40, alpha: 1)
let botColor = NSColor(srgbRed: 0.02, green: 0.03, blue: 0.08, alpha: 1)
let bearColor = NSColor(srgbRed: 0.96, green: 0.93, blue: 0.86, alpha: 1) // warm cream

let root = URL(fileURLWithPath: #filePath)
    .deletingLastPathComponent().deletingLastPathComponent()
let resDir = root.appendingPathComponent("Resources")

// Load the PD bear silhouette (grayscale: black bear on white) once
// and turn it into a CG image mask. Image-mask semantics: a sample
// value of 0 paints, 255 blocks — so the black bear paints, the white
// field does not.
func loadBearMask() -> (CGImage, CGFloat) {
    let url = resDir.appendingPathComponent("cabear.png")
    guard let src = NSImage(contentsOf: url),
          let cg = src.cgImage(forProposedRect: nil, context: nil, hints: nil)
    else { fatalError("missing Resources/cabear.png") }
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
    return (mask, CGFloat(w) / CGFloat(h)) // aspect ratio (≈2.0)
}
let (bearMask, bearAspect) = loadBearMask()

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

    // Clip to the squircle, paint the deep-blue gradient.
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

    // The bear, scaled to ~76% width, optically centered (a touch
    // high — a wide low shape sits better raised slightly).
    let bw = s * 0.78
    let bh = bw / bearAspect
    let bx = (s - bw) / 2
    let by = (s - bh) / 2 + s * 0.015
    let bearRect = CGRect(x: bx, y: by, width: bw, height: bh)

    // Soft drop shadow for depth (subtle, scales with size).
    // clip(to:mask:) renders the mask upright in this y-up context
    // (same as draw(_:in:)), so no manual flip is needed; the art is
    // already mirrored to face right in cabear.png.
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -s * 0.012),
                  blur: s * 0.03,
                  color: NSColor.black.withAlphaComponent(0.35).cgColor)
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
let icns = resDir.appendingPathComponent("AppIcon.icns").path
let p = Process()
p.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
p.arguments = ["-c", "icns", "-o", icns, iconset]
try! p.run(); p.waitUntilExit()
print("wrote \(icns) (status \(p.terminationStatus))")
