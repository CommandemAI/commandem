import AppKit
import SwiftUI

// One avatar for every surface. The robot face is composed from parts (head,
// eyes, mouth, antenna, ears, plate color) chosen by a stable hash of the agent
// id, so the same agent looks the same in the tab strip, the Bots list and a
// profile page, on every launch. Parts are drawn with the mascot palette in the
// same 1024-unit authoring space as MascotFace. Images are cached per
// (spec, size, scheme); a view reads the cache and never draws on a hot path
// twice. An owner-picked image file replaces the robot and is read once, off the
// main actor, into the same cache.

/// The composed parts for one seed. Pure and deterministic.
struct AgentFaceSpec: Equatable {
    var plate: Int      // index into plateTints
    var head: Int       // 0 round, 1 square, 2 wide
    var eyes: Int       // 0 round, 1 visor, 2 cyclops, 3 happy, 4 sleepy
    var mouth: Int      // 0 smile, 1 flat, 2 grille, 3 open
    var antenna: Int    // 0 ball, 1 twin, 2 bolt, 3 none
    var ears: Int       // 0 none, 1 panels, 2 dials

    static let plateTints: [UInt32] = [0x4DA3FF, 0xFF8A3D, 0x47D6A0, 0xFF4B6E, 0xB8E636, 0x3FD0E0, 0xFFC554, 0xA78BFA]
    static let partCounts = (heads: 3, eyes: 5, mouths: 4, antennas: 4, ears: 3)

    /// FNV-1a: stable across launches and machines (Swift's hashValue is not).
    static func hash(_ s: String) -> UInt64 {
        var h: UInt64 = 0xcbf29ce484222325
        for b in s.utf8 { h = (h ^ UInt64(b)) &* 0x100000001b3 }
        return h
    }

    init(seed: String) {
        var h = Self.hash(seed)
        func take(_ n: Int) -> Int {
            let v = Int(h % UInt64(n)); h /= UInt64(n); return v
        }
        plate = take(Self.plateTints.count)
        head = take(Self.partCounts.heads)
        eyes = take(Self.partCounts.eyes)
        mouth = take(Self.partCounts.mouths)
        antenna = take(Self.partCounts.antennas)
        ears = take(Self.partCounts.ears)
    }

    var cacheKey: String { "\(plate)\(head)\(eyes)\(mouth)\(antenna)\(ears)" }
}

enum AgentAvatarImage {
    private static let cache: NSCache<NSString, NSImage> = {
        let c = NSCache<NSString, NSImage>(); c.countLimit = 256; return c
    }()

    static func robot(_ spec: AgentFaceSpec, px: CGFloat, dark: Bool) -> NSImage {
        let key = "\(spec.cacheKey)-\(Int(px))-\(dark)" as NSString
        if let hit = cache.object(forKey: key) { return hit }
        let img = NSImage(size: NSSize(width: px, height: px), flipped: false) { rect in
            guard let ctx = NSGraphicsContext.current?.cgContext else { return false }
            draw(spec, side: rect.width, dark: dark, ctx: ctx)
            return true
        }
        cache.setObject(img, forKey: key)
        return img
    }

    /// The owner's picture, scaled to `px`. Read from disk off the main actor by
    /// the loader below; this only reads the cache.
    static func cachedFile(_ path: String, px: CGFloat) -> NSImage? {
        cache.object(forKey: "file-\(path)-\(Int(px))" as NSString)
    }

    static func loadFile(_ path: String, px: CGFloat) async -> NSImage? {
        let key = "file-\(path)-\(Int(px))" as NSString
        if let hit = cache.object(forKey: key) { return hit }
        let img: NSImage? = await Task.detached(priority: .utility) {
            guard let src = NSImage(contentsOfFile: path), src.isValid else { return nil as NSImage? }
            let out = NSImage(size: NSSize(width: px, height: px), flipped: false) { r in
                src.draw(in: r, from: .zero, operation: .copy, fraction: 1)
                return true
            }
            return out
        }.value
        if let img { cache.setObject(img, forKey: key) }
        return img
    }

    private static func draw(_ spec: AgentFaceSpec, side: CGFloat, dark: Bool, ctx: CGContext) {
        let s = side / 1024.0
        func R(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGRect { CGRect(x: x * s, y: y * s, width: w * s, height: h * s) }
        func rr(_ r: CGRect, _ c: CGFloat) -> CGPath { CGPath(roundedRect: r, cornerWidth: c * s, cornerHeight: c * s, transform: nil) }
        func fill(_ c: NSColor, _ p: CGPath) { ctx.setFillColor(c.cgColor); ctx.addPath(p); ctx.fillPath() }
        func stroke(_ c: NSColor, _ w: CGFloat, _ p: CGPath) {
            ctx.setStrokeColor(c.cgColor); ctx.setLineWidth(w * s); ctx.setLineCap(.round); ctx.setLineJoin(.round)
            ctx.addPath(p); ctx.strokePath()
        }
        func line(_ ax: CGFloat, _ ay: CGFloat, _ bx: CGFloat, _ by: CGFloat) -> CGPath {
            let p = CGMutablePath(); p.move(to: CGPoint(x: ax * s, y: ay * s)); p.addLine(to: CGPoint(x: bx * s, y: by * s)); return p
        }
        func oval(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGPath { CGPath(ellipseIn: R(x, y, w, h), transform: nil) }

        let tint = MascotPalette.hex(AgentFaceSpec.plateTints[spec.plate])
        let ink = MascotPalette.hex(0x150C38)
        let shell = dark ? MascotPalette.shellLo : NSColor.white
        let face = MascotPalette.face

        // Plate: tinted rounded square.
        let plate = rr(R(60, 60, 904, 904), 200)
        fill(dark ? MascotPalette.hex(0x241866) : tint.withAlphaComponent(0.25), plate)
        ctx.saveGState(); ctx.addPath(plate); ctx.clip()
        fill(tint.withAlphaComponent(dark ? 0.55 : 0.5), CGPath(rect: R(0, 0, 1024, 420), transform: nil))
        ctx.restoreGState()
        stroke(tint, 30, rr(R(75, 75, 874, 874), 190))

        // Antenna.
        switch spec.antenna {
        case 0:
            stroke(ink, 46, line(512, 700, 512, 820)); fill(MascotPalette.gold2, oval(466, 800, 92, 92))
        case 1:
            stroke(ink, 40, line(400, 700, 360, 830)); stroke(ink, 40, line(624, 700, 664, 830))
            fill(MascotPalette.mint, oval(326, 806, 70, 70)); fill(MascotPalette.mint, oval(628, 806, 70, 70))
        case 2:
            let bolt = CGMutablePath()
            bolt.move(to: CGPoint(x: 540 * s, y: 880 * s)); bolt.addLine(to: CGPoint(x: 470 * s, y: 770 * s))
            bolt.addLine(to: CGPoint(x: 530 * s, y: 770 * s)); bolt.addLine(to: CGPoint(x: 480 * s, y: 690 * s))
            stroke(ink, 56, bolt); stroke(MascotPalette.gold2, 28, bolt)
        default: break
        }

        // Ears.
        switch spec.ears {
        case 1:
            for x in [196.0, 760.0] as [CGFloat] { fill(ink, rr(R(x, 430, 68, 190), 30)); fill(tint, rr(R(x + 10, 442, 48, 166), 22)) }
        case 2:
            for x in [190.0, 786.0] as [CGFloat] { fill(ink, oval(x - 6, 462, 64, 64)); fill(MascotPalette.gold1, oval(x + 8, 476, 36, 36)) }
        default: break
        }

        // Head.
        let headRect: CGRect
        let headCorner: CGFloat
        switch spec.head {
        case 0: headRect = R(260, 250, 504, 470); headCorner = 215
        case 1: headRect = R(270, 260, 484, 450); headCorner = 90
        default: headRect = R(220, 290, 584, 400); headCorner = 150
        }
        ctx.addPath(CGPath(roundedRect: headRect.insetBy(dx: -16 * s, dy: -16 * s), cornerWidth: (headCorner + 16) * s, cornerHeight: (headCorner + 16) * s, transform: nil))
        ctx.setFillColor(ink.cgColor); ctx.fillPath()
        ctx.addPath(CGPath(roundedRect: headRect, cornerWidth: headCorner * s, cornerHeight: headCorner * s, transform: nil))
        ctx.setFillColor(shell.cgColor); ctx.fillPath()
        // Face screen.
        let cx = headRect.midX / s, cy = headRect.midY / s
        fill(ink, rr(R(cx - 190, cy - 130, 380, 270), 110))
        fill(ink.blended(withFraction: 0.25, of: tint) ?? ink, rr(R(cx - 178, cy - 118, 356, 246), 100))

        // Eyes.
        let ex: [CGFloat] = [cx - 85, cx + 85]
        switch spec.eyes {
        case 0:
            for x in ex { fill(face, oval(x - 38, cy + 20, 76, 92)); fill(MascotPalette.faceHi, oval(x - 16, cy + 50, 26, 26)) }
        case 1:
            fill(face, rr(R(cx - 150, cy + 28, 300, 70), 34))
        case 2:
            fill(face, oval(cx - 56, cy + 12, 112, 112)); fill(ink, oval(cx - 22, cy + 46, 44, 44))
        case 3:
            for x in ex {
                let p = CGMutablePath()
                p.move(to: CGPoint(x: (x - 40) * s, y: (cy + 30) * s))
                p.addLine(to: CGPoint(x: x * s, y: (cy + 80) * s)); p.addLine(to: CGPoint(x: (x + 40) * s, y: (cy + 30) * s))
                stroke(face, 28, p)
            }
        default:
            for x in ex { stroke(face, 28, line(x - 40, cy + 54, x + 40, cy + 54)) }
        }

        // Mouth.
        switch spec.mouth {
        case 0:
            let p = CGMutablePath()
            p.move(to: CGPoint(x: (cx - 60) * s, y: (cy - 46) * s))
            p.addQuadCurve(to: CGPoint(x: (cx + 60) * s, y: (cy - 46) * s), control: CGPoint(x: cx * s, y: (cy - 110) * s))
            stroke(face, 24, p)
        case 1:
            stroke(face, 24, line(cx - 54, cy - 62, cx + 54, cy - 62))
        case 2:
            for dx in [-36.0, 0.0, 36.0] as [CGFloat] { stroke(face, 18, line(cx + dx, cy - 90, cx + dx, cy - 36)) }
        default:
            fill(face, oval(cx - 30, cy - 98, 60, 60))
        }
    }
}

/// Role to the role-badge glyph and color. Roles are free text; unknown roles
/// get no badge rather than a wrong one.
enum AgentRoleBadge {
    static func personaID(for role: String?) -> String? {
        let r = (role ?? "").lowercased()
        if r.isEmpty { return nil }
        let table: [(String, [String])] = [
            ("orchestrator", ["super", "leader", "lead", "orchestrator", "coordinator", "commander"]),
            ("developer", ["builder", "developer", "dev", "writer", "fixer", "implementer", "engineer"]),
            ("debugger", ["debugger", "reproducer"]),
            ("reviewer", ["reviewer", "verifier", "skeptic", "auditor", "checker"]),
            ("planner", ["planner", "architect"]),
            ("tester", ["tester", "test"]),
            ("researcher", ["research", "researcher", "investigator", "analyst"]),
        ]
        for (id, words) in table where words.contains(where: { r.contains($0) }) { return id }
        return nil
    }

    static func symbol(_ personaID: String) -> String {
        switch personaID {
        case "orchestrator": return "crown.fill"
        case "developer": return "hammer.fill"
        case "debugger": return "ladybug.fill"
        case "reviewer": return "checkmark.seal.fill"
        case "planner": return "list.bullet.clipboard.fill"
        case "tester": return "testtube.2"
        default: return "book.fill"
        }
    }
}

extension AgentRing {
    var color: Color {
        switch self {
        case .busy: return StatusPalette.good
        case .waiting: return StatusPalette.warn
        case .failed: return StatusPalette.bad
        case .idle: return Color.secondary.opacity(0.45)
        }
    }
    var word: String {
        switch self {
        case .busy: return "working"
        case .waiting: return "waiting on you"
        case .failed: return "failed"
        case .idle: return "idle"
        }
    }
}

/// The one avatar view. `seed` is the stable agent id.
struct AgentAvatarView: View {
    let seed: String
    var picture: AgentProfileRow.Picture? = nil
    var role: String? = nil
    var ring: AgentRing = .idle
    var squadron: String? = nil
    var size: CGFloat = 32
    @Environment(\.colorScheme) private var scheme
    @State private var fileImage: NSImage?

    var body: some View {
        let px = max(16, size * 2)
        ZStack(alignment: .bottomTrailing) {
            Group {
                if AdmiralProfile.isAdmiral(seed) {
                    Image(nsImage: AdmiralBadge.image(side: size)).resizable().interpolation(.high)
                } else if let img = fileImage {
                    Image(nsImage: img).resizable().interpolation(.high)
                } else {
                    let spec = AgentFaceSpec(seed: (picture?.kind == "robot" ? picture?.seed : nil) ?? seed)
                    Image(nsImage: AgentAvatarImage.robot(spec, px: px, dark: scheme == .dark))
                        .resizable().interpolation(.high)
                }
            }
            .frame(width: size, height: size)
            .clipShape(RoundedRectangle(cornerRadius: size * 0.22, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: size * 0.22, style: .continuous)
                .strokeBorder(ring.color, lineWidth: max(1.5, size * 0.07)))
            if let persona = AgentRoleBadge.personaID(for: role), size >= 24 {
                Image(systemName: AgentRoleBadge.symbol(persona))
                    .font(.system(size: size * 0.26, weight: .bold))
                    .foregroundStyle(.white)
                    .frame(width: size * 0.42, height: size * 0.42)
                    .background(Circle().fill(Color(nsColor: MascotPersona.tint(persona))))
                    .overlay(Circle().strokeBorder(Color.black.opacity(0.35), lineWidth: 0.5))
                    .offset(x: size * 0.12, y: size * 0.12)
                    .accessibilityHidden(true)
            }
            if let sq = squadron, !sq.isEmpty, size >= 24 {
                Text(String(sq.prefix(1)).uppercased())
                    .font(.system(size: size * 0.2, weight: .bold))
                    .foregroundStyle(.white)
                    .frame(width: size * 0.34, height: size * 0.34)
                    .background(Circle().fill(Color.accentColor))
                    .overlay(Circle().strokeBorder(Color.black.opacity(0.35), lineWidth: 0.5))
                    .offset(x: -size * 0.66, y: -size * 0.66)
                    .accessibilityHidden(true)
            }
        }
        .frame(width: size, height: size)
        .task(id: picture?.path ?? "") {
            guard picture?.kind == "image", let path = picture?.path else { fileImage = nil; return }
            if let hit = AgentAvatarImage.cachedFile(path, px: size * 2) { fileImage = hit; return }
            fileImage = await AgentAvatarImage.loadFile(path, px: size * 2)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Agent \(seed), \(ring.word)")
    }
}
