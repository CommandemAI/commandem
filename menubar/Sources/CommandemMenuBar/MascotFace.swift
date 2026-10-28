// MascotFace: the Commandem robot, rendered from code at any size, in three
// forms from one geometry:
//   .icon      full color on the night plate (Dock / app icon)
//   .tray      monochrome template face, no plate (menu bar; macOS recolors)
//
// The face expresses the app's live state via BearMood (see PolarBear.swift):
// half-lidded resting by default, a smile while commanding agents, wide-eyed
// on attention, curious when a chat waits on you, worried on a failed run,
// asleep when offline, proud when runs finish clean. The Dock icon swaps through
// MascotDock.apply(_:) (NSApp.applicationIconImage); the menu bar uses the
// .tray form. All faces are cached per (mood, size, form).
//
// Palette is the -em family system: indigo-violet night plate, warm gold
// thread on the antenna, TEAL face glow (deliberately not gold -- a gold face
// in a dark window read as a jack-o'-lantern), lavender-pink blush, red = a
// warning light. See docs/icon-brief.md.
import AppKit

enum MascotForm {
    case icon
    /// Monochrome template: face + antenna STALK, no bulb. macOS recolors it,
    /// so it follows the menu bar in light/dark.
    case tray
    /// The antenna BULB alone, in its per-expression state colour, on an
    /// otherwise empty canvas. Rendered from the SAME draw() path and the SAME
    /// tray transform as .tray, so the two layers cannot drift apart -- the
    /// 2026-07-28 antenna-clipping regression came from geometry reasoned about
    /// separately from the code that drew it. Composited over .tray by
    /// MenuBarLabel, with .renderingMode(.original) so the colour survives.
    case trayBulb
}

// The expression the mascot wears. Derived from BearMood so the whole app
// shares one state->face mapping.
enum MascotExpr: Equatable {
    case resting    // default / all quiet   (half-lidded, mint antenna)
    case commanding // agents running        (smile, gold antenna)
    case alert      // needs attention       (wide eyes + o, red antenna)
    case curious    // chat waiting for you  (wide eye + squint + raised brow, cyan antenna)
    case worried    // a run failed          (sad, red antenna)
    case sleepy     // idle overnight        (closed lids, dim antenna)
    case proud      // verified green        (^ ^ + grin, mint antenna)

    static func from(_ mood: BearMood) -> MascotExpr {
        switch mood {
        case .quiet: return .resting
        case .working: return .commanding
        case .attention, .approvals: return .alert
        case .waitingInput: return .curious // a chat is waiting on YOU -> quizzical
        case .offline: return .sleepy
        case .failed: return .worried // a failed run -> the sad/concerned face
        case .proud: return .proud    // clean completion -> the proud face
        }
    }
}

enum MascotPalette {
    static func hex(_ v: UInt32, _ a: CGFloat = 1) -> NSColor {
        NSColor(srgbRed: CGFloat((v >> 16) & 0xFF) / 255, green: CGFloat((v >> 8) & 0xFF) / 255,
                blue: CGFloat(v & 0xFF) / 255, alpha: a)
    }
    static let gold1 = hex(0xFFE9A8), gold2 = hex(0xFFC554)
    static let mint = hex(0x47D6A0), red = hex(0xFF4B47)
    static let face = hex(0x5FE6C8), faceHi = hex(0xC8FFF0)
    static let plateHue = hex(0x2B1E7E), blush = hex(0xE58BB4)
    static let plate = [0x150C38, 0x241866, 0x33249B, 0x4A3B9C].map { hex(UInt32($0)) }
    static let shellLo = hex(0xC9C1EC)
}

// MascotDock swaps the live Dock icon to match the app's mood, the way Itsycal
// draws the date or Mail shows an unread badge. Public AppKit API
// (NSApp.applicationIconImage), so App Store review is fine. When the app isn't
// running the Dock falls back to the bundled AppIcon.icns (the resting face),
// which is why that face ships as the static icon.
// DockTile: the badge half of the same lesson (sweep finding #1). The
// badge assignment is the identical main-thread hop into the Dock that
// applicationIconImage was, driven by the SAME flapping attention count.
@MainActor
enum DockTile {
    private static var current: String?
    private static var lastApplied = Date.distantPast
    private static var pending: String?
    private static var generation = 0
    private static let minGap: TimeInterval = 3

    static func apply(badge: String?) {
        let now = Date()
        // Clearing is never throttled. More importantly, invalidate every
        // queued non-empty count so an older delayed write cannot repaint a
        // badge after Clear All.
        if badge == nil {
            generation &+= 1
            pending = nil
            current = nil
            lastApplied = now
            NSApp.dockTile.badgeLabel = nil
            return
        }
        guard badge != current else {
            // Returning to the already-painted value cancels a different
            // queued value; the latest request always wins.
            if pending != nil {
                generation &+= 1
                pending = nil
            }
            return
        }
        if pending == badge { return }
        guard now.timeIntervalSince(lastApplied) >= minGap else {
            generation &+= 1
            let request = generation
            pending = badge
            let delay = minGap - now.timeIntervalSince(lastApplied)
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
                guard request == generation, let want = pending else { return }
                pending = nil
                current = want
                lastApplied = Date()
                NSApp.dockTile.badgeLabel = want
            }
            return
        }
        generation &+= 1
        pending = nil
        current = badge
        lastApplied = now
        NSApp.dockTile.badgeLabel = badge
    }
}

// MoodLog: the diagnostic instrument for the 2026-10-12 tray/Dock bug report,
// added per the causal-design directive ("ship the INSTRUMENT that will name
// it instead of a guess") after an audit of bcadd837 raised a real gap:
// MascotMoodUpdateTests proves MenuBarLabel's body re-evaluates and
// MascotDock.apply runs correctly under an OFF-SCREEN NSHostingView, not
// under MenuBarExtra's actual private AppKit status-item bridge -- there is
// no public API to host or inspect that bridge from a test, so if IT is
// what stops re-evaluating or repainting in the field, neither that test nor
// the `.id(...)` mitigation in CommandemApp.swift can see it, and another
// state-machine edit made on guesswork would be exactly the kind of
// unconvicted fix the project's own history warns against.
//
// So: record, cheaply and durably (the render_storms.log / switch_timings.log
// pattern -- stderr + a size-capped file under the support dir), every real
// mood transition the RUNNING app observes and what MascotDock actually did
// with it. Mood changes are inherently infrequent (bodyObserved only fires
// from `.onChange`, which SwiftUI only invokes on a genuine value change),
// so no additional rate limit is needed beyond that.
enum MoodLog {
    /// A diagnostic harness (XCTest, the off-screen snapshot tool, or
    /// live-snapshots) writes to its OWN pid-scoped file under tmp, never
    /// the owner's real support dir -- even though `ThemeStore.supportDir`
    /// itself still resolves to the real directory in these processes
    /// (`make soak`'s COMMANDEM_SUPPORT_DIR redirect already covers its
    /// own case; this covers the harnesses that have no such override).
    ///
    /// RED before this: the owner's real mood_updates.log contained the
    /// fixture project name "broken" and a repeating ~52s quiet->offline
    /// cadence matching a live-snapshots launch-then-quit cycle --
    /// confirmed live: `MoodLogIsolationTests` failed against the
    /// unconditional `ThemeStore.supportDir` path (both paths resolved to
    /// the SAME real file, and a real write grew it by 160 bytes, visibly
    /// tagged `kind=harness` by the previous commit's own instrumentation).
    private static let log: URL = {
        if isDiagnosticHarness {
            return URL(fileURLWithPath: NSTemporaryDirectory())
                .appendingPathComponent("commandem-mood-updates-harness-" +
                    "\(ProcessInfo.processInfo.processIdentifier).log")
        }
        return ThemeStore.supportDir.appendingPathComponent("mood_updates.log")
    }()
    private static let logMaxBytes = 64 * 1024

    /// Test-only observability (MoodLogIsolationTests), matching the
    /// project's `...ForTesting` convention (MascotDock.appliedForTesting).
    /// Exposes the path THIS process actually resolved, so a test can
    /// assert it diverges from the owner's real support dir under a
    /// diagnostic harness.
    static var resolvedLogPathForTesting: String { log.path }

    /// Identifies the WRITING PROCESS on every line: pid, the harness/app
    /// classification (see `isDiagnosticHarness`), and the running bundle's
    /// path. Resolved once per process (cheap: no per-line cost beyond
    /// string interpolation).
    ///
    /// Trigger (coordinator finding, 2026-10-28): the owner's real
    /// mood_updates.log showed the exact fixture project name "broken"
    /// (MascotMoodUpdateTests' `projWithAgentPhase`) and a repeating ~52s
    /// quiet->offline cadence matching a live-snapshots launch-then-quit
    /// cycle -- meaning this session's earlier "live evidence" (every
    /// transition in that log looked healthy) was reading test/harness
    /// noise, not the owner's real app, and the log as it stood could not
    /// tell the two apart. This tag makes every future line
    /// self-describing instead of requiring another guess.
    private static let processTag: String = {
        let pid = ProcessInfo.processInfo.processIdentifier
        let kind = isDiagnosticHarness ? "harness" : "app"
        return "pid=\(pid) kind=\(kind) bundle=\(Bundle.main.bundlePath)"
    }()

    /// True for a process that is NOT the owner's one real running app --
    /// an XCTest run (unit/UI tests), the off-screen snapshot tool, or the
    /// live-snapshots harness. `make soak` is deliberately NOT listed: it
    /// already points `ThemeStore.supportDir` at a throwaway directory via
    /// `COMMANDEM_SUPPORT_DIR`, so its lines never reach the real log in
    /// the first place and tagging/redirecting it here would be inert.
    static var isDiagnosticHarness: Bool {
        if NSClassFromString("XCTestCase") != nil { return true }
        if ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil { return true }
        for key in ["COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                    "COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT"] {
            if !(ProcessInfo.processInfo.environment[key] ?? "").isEmpty { return true }
        }
        return false
    }

    /// Called from MenuBarLabel's `.onChange(of: bearMood(model))` in the
    /// REAL running app only (the off-screen test harness asserts on
    /// MascotDock.appliedForTesting directly and never calls this) -- so a
    /// line here in the real support dir is direct, in-the-field proof that
    /// the MenuBarExtra label's body re-evaluated and observed the new
    /// mood, which is precisely the fact no off-screen test can establish.
    ///
    /// `contributors` (see `moodContributors`) names the project(s) behind a
    /// non-quiet mood's count, capped to 5 with a "+N" remainder marker --
    /// diagnostics only, never read by any mood-selection or painting logic.
    static func bodyObserved(_ mood: BearMood, contributors: [String] = []) {
        var line = "body-onchange mood=\(mood)"
        if !contributors.isEmpty {
            let shown = contributors.prefix(5)
            let extra = contributors.count - shown.count
            line += " projects=\(shown.joined(separator: ","))"
            if extra > 0 { line += ",+\(extra)" }
        }
        record(line)
    }

    /// Called from MascotDock.apply with the outcome it actually took, so
    /// the log also answers "did the Dock image assignment happen, get
    /// queued, or get cancelled" without re-deriving it from code days later.
    static func dockOutcome(_ outcome: String) {
        record("dock \(outcome)")
    }

    private static func record(_ line: String) {
        let tagged = "\(line) \(processTag)"
        FileHandle.standardError.write(Data("commandem-mood: \(tagged)\n".utf8))
        let stamp = ISO8601DateFormatter().string(from: Date())
        guard let data = "\(stamp) \(tagged)\n".data(using: .utf8) else { return }
        let fm = FileManager.default
        // The actual resolved parent -- never unconditionally the owner's
        // real support dir, which a harness process must not even mkdir.
        try? fm.createDirectory(at: log.deletingLastPathComponent(), withIntermediateDirectories: true)
        // Rotate by truncation when oversized -- a diagnostic log, not an
        // audit trail; the recent tail is what matters.
        if let attrs = try? fm.attributesOfItem(atPath: log.path),
           let size = attrs[.size] as? Int, size > logMaxBytes {
            try? fm.removeItem(at: log)
        }
        if let h = try? FileHandle(forWritingTo: log) {
            defer { try? h.close() }
            h.seekToEndOfFile()
            h.write(data)
        } else {
            try? data.write(to: log)
        }
    }
}

enum MascotDock {
    private static var current: MascotExpr?
    private static var lastApplied = Date.distantPast
    private static var pending: MascotExpr?
    private static var pendingGeneration: UInt64 = 0
    /// Minimum gap between Dock-icon assignments. Setting
    /// NSApp.applicationIconImage is NOT free -- it is a main-thread hop
    /// into the Dock (scale + IPC), and it measured 481 of 1,373
    /// main-thread samples (35%) in the 2026-07-31 stall capture, because
    /// a flapping mood (attention count ticking, a turn starting and
    /// ending) reassigned it repeatedly. The image itself was already
    /// cached; the ASSIGNMENT was the cost. Coalesce instead.
    /// `var`, not `let` -- `resetForTesting` below can shrink it so a
    /// coalescing-path test doesn't need to sleep 3 real seconds per case.
    private static var minGap: TimeInterval = 3

    /// The expression most recently ACTUALLY painted to
    /// NSApp.applicationIconImage (a real, non-coalesced assignment --
    /// never merely a requested/pending one). nil until the first paint
    /// after `resetForTesting`. Mirrors this target's established
    /// `...ForTesting` observability convention (ChatTabs.resetForTesting,
    /// AppResponsivenessEvidence.resetForTesting, ...): MascotDock's
    /// `current`/`pending`/`lastApplied` were process-global static state
    /// with NO reset or inspection seam at all (named directly in
    /// c53b8314's own commit message as why that fix shipped untested), so
    /// a test exercising the real apply() path had no way to observe it
    /// short of racing NSApp.applicationIconImage's AppKit-internal copy
    /// semantics.
    static var appliedForTesting: MascotExpr?

    /// Resets all static state so tests don't leak into each other, and
    /// optionally shrinks `minGap` so a coalescing-path test doesn't need a
    /// real 3s sleep. Test-only; production call sites never call this.
    static func resetForTesting(minGap: TimeInterval = 3) {
        current = nil
        pending = nil
        pendingGeneration &+= 1
        lastApplied = .distantPast
        appliedForTesting = nil
        Self.minGap = minGap
    }

    /// Update the Dock icon to reflect `mood`. No-op if unchanged;
    /// coalesced to at most one assignment per minGap, with the newest
    /// expression winning when a burst settles.
    static func apply(_ mood: BearMood) {
        let expr = MascotExpr.from(mood)
        guard expr != current else {
            // A mood that flapped away and back within minGap (attention
            // ticking, a turn starting and ending) leaves `current` already
            // correct, but a stale `pending` from the away-trip was never
            // cancelled -- its trailing hop fires later and overwrites the
            // correct icon with the old target. DockTile's badge already
            // cancels pending here (the "same lesson" this enum's own header
            // comment names); this mirrors that.
            let hadPending = pending != nil
            pending = nil
            pendingGeneration &+= 1
            MoodLog.dockOutcome("cancelled-flap-to-current expr=\(expr) hadPending=\(hadPending)")
            return
        }
        let now = Date()
        guard now.timeIntervalSince(lastApplied) >= minGap else {
            // Too soon: remember the target and let the trailing hop apply
            // it, so a burst costs ONE assignment instead of N.
            let hadPending = pending != nil
            pending = expr
            guard !hadPending else {
                MoodLog.dockOutcome("coalesced-into-pending expr=\(expr)")
                return
            }
            pendingGeneration &+= 1
            let generation = pendingGeneration
            let delay = minGap - now.timeIntervalSince(lastApplied)
            MoodLog.dockOutcome("queued expr=\(expr) delaySec=\(String(format: "%.1f", delay))")
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
                guard generation == pendingGeneration else {
                    MoodLog.dockOutcome("trailing-noop (superseded generation)")
                    return
                }
                guard let want = pending else {
                    MoodLog.dockOutcome("trailing-noop (pending was cancelled before it fired)")
                    return
                }
                pending = nil
                current = want
                lastApplied = Date()
                NSApp.applicationIconImage = MascotFace.image(want, form: .icon, px: 512)
                appliedForTesting = want
                MoodLog.dockOutcome("applied-trailing expr=\(want)")
            }
            return
        }
        // A delayed older callback can still be queued after this gap elapsed.
        // Supersede its ownership before painting the newer immediate value;
        // it must neither repaint the old target nor consume a later pending one.
        pending = nil
        pendingGeneration &+= 1
        current = expr
        lastApplied = now
        NSApp.applicationIconImage = MascotFace.image(expr, form: .icon, px: 512)
        appliedForTesting = expr
        MoodLog.dockOutcome("applied-immediate expr=\(expr)")
    }
}

enum MascotFace {
    private static var cache: [String: NSImage] = [:]

    /// A rendered mascot at `px` logical points (rendered at 2x for retina),
    /// cached. `form` picks color-on-plate vs monochrome tray template.
    static func image(_ expr: MascotExpr, form: MascotForm, px: CGFloat) -> NSImage {
        let key = "\(expr)-\(form)-\(px)"
        if let c = cache[key] { return c }
        let img = NSImage(size: NSSize(width: px, height: px), flipped: false) { rect in
            let side = rect.width
            let ctx = NSGraphicsContext.current!.cgContext
            draw(expr, form: form, side: side, ctx: ctx)
            return true
        }
        // Only the mono layer is a template. The bulb keeps its baked colour.
        if form == .tray { img.isTemplate = true }
        cache[key] = img
        return img
    }

    // Geometry authored on a 1024 canvas (matching Tools/iconGen.swift), scaled
    // to `side`. Coordinates are y-up (AppKit default here).
    private static func draw(_ expr: MascotExpr, form: MascotForm, side: CGFloat, ctx: CGContext) {
        let s = side / 1024.0
        func P(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: x * s, y: y * s) }
        func R(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGRect {
            CGRect(x: x * s, y: y * s, width: w * s, height: h * s)
        }
        let srgb = CGColorSpace(name: CGColorSpace.sRGB)!
        let P0 = MascotPalette.self

        let mono = form == .tray || form == .trayBulb
        // Tray/menu-bar sizing: the mascot content (shell + antenna) fills only
        // ~45% of the authored 1024 canvas, centered with icon-style padding.
        // That padding is correct for the Dock/app icon, but at an 18pt menu-bar
        // glyph it made the face read TINY (only ~8pt of actual mascot). For the
        // tray form ONLY, zoom the drawing to fill the height around the content
        // center (512, 556); nothing clips (antenna tip 820 -> ~1004 < 1024).
        if mono {
            // 1.72 CROPPED THE ANTENNA (reported 2026-07-28): the comment's
            // arithmetic assumed the tip at y=820, but the authored tip sits
            // higher, so 1.72x around (512,556) pushed it past the 1024
            // canvas and the menu-bar glyph lost its antenna. 1.45 keeps the
            // face large while leaving real headroom above the tip; the
            // zoom-anchor also drops to 600 so growth favors the face, not
            // the antenna's side of the canvas.
            let cx = 512 * s, cy = 600 * s
            ctx.translateBy(x: cx, y: cy)
            ctx.scaleBy(x: 1.45, y: 1.45)
            ctx.translateBy(x: -cx, y: -cy)
        }
        // In tray/template form everything is opaque black; macOS recolors it.
        let ink = NSColor.black
        func faceColor() -> NSColor { mono ? ink : P0.face }
        func shellColor() -> NSColor { mono ? ink : NSColor.white }

        // ---- plate (icon form only) ----
        if !mono {
            let plateRect = R(100, 100, 824, 824)
            let plate = CGPath(roundedRect: plateRect, cornerWidth: 185 * s, cornerHeight: 185 * s, transform: nil)
            ctx.saveGState()
            ctx.addPath(plate); ctx.clip()
            let grad = CGGradient(colorsSpace: srgb,
                colors: P0.plate.map { $0.cgColor } as CFArray, locations: [0, 0.38, 0.72, 1])!
            ctx.drawLinearGradient(grad, start: P(512, 924), end: P(512, 100), options: [])
            // star-chart texture
            var seed: UInt64 = 7
            func rnd() -> CGFloat { seed = seed &* 6364136223846793005 &+ 1442695040888963407; return CGFloat((seed >> 33) & 0xFFFF) / 65535.0 }
            ctx.setFillColor(NSColor.white.withAlphaComponent(0.10).cgColor)
            for _ in 0..<40 {
                let x = 120 + rnd() * 784, y = 120 + rnd() * 784, r = 2.5 + rnd() * 3
                ctx.fillEllipse(in: R(x - r, y - r, 2 * r, 2 * r))
            }
            // bottom vignette
            let vig = CGGradient(colorsSpace: srgb,
                colors: [P0.hex(0x0A0620, 0.4).cgColor, P0.hex(0x0A0620, 0).cgColor] as CFArray, locations: [0, 1])!
            ctx.drawLinearGradient(vig, start: P(512, 100), end: P(512, 470),
                                   options: [.drawsBeforeStartLocation])
            ctx.restoreGState()
        }

        // ---- antenna (behind shell) ----
        let antColor: NSColor = {
            switch expr {
            case .resting, .proud: return P0.mint
            case .commanding: return P0.gold2
            case .alert, .worried: return P0.red
            case .curious: return P0.hex(0x56C7E9) // cyan "thinking" light
            case .sleepy: return P0.hex(0x6F63B8)
            }
        }()
        // THE BULB LAYER, alone and in colour. Same canvas, same tray
        // transform, same authored rect as every other form -- drawn here so a
        // future geometry change moves both layers together. Solid, no glow: a
        // 46/1024 dot rendered at 14-22pt is already near the resolution floor,
        // and a blur at that scale reads as a smudge rather than a light.
        if form == .trayBulb {
            ctx.setFillColor(antColor.cgColor)
            ctx.fillEllipse(in: R(489, 774, 46, 46))
            return
        }
        if mono {
            // Template form draws the STALK only. The tray glyph had no antenna
            // at all before this (the whole block was icon-only), so the shape
            // that carries the mascot's identity was missing from the menu bar
            // and the state signal had nowhere to sit.
            ctx.setStrokeColor(ink.cgColor)
            ctx.setLineWidth(16 * s); ctx.setLineCap(.round)
            ctx.move(to: P(512, 712)); ctx.addLine(to: P(512, 786)); ctx.strokePath()
        } else {
            ctx.setStrokeColor(NSColor.white.cgColor)
            ctx.setLineWidth(16 * s); ctx.setLineCap(.round)
            ctx.move(to: P(512, 712)); ctx.addLine(to: P(512, 786)); ctx.strokePath()
            ctx.saveGState()
            if expr != .sleepy { ctx.setShadow(offset: .zero, blur: 22 * s, color: antColor.withAlphaComponent(0.9).cgColor) }
            ctx.setFillColor(antColor.cgColor)
            ctx.fillEllipse(in: R(489, 774, 46, 46))
            ctx.restoreGState()
        }

        // ---- shell ----
        let shellRect = R(282, 292, 460, 420)
        let shell = CGPath(roundedRect: shellRect, cornerWidth: 205 * s, cornerHeight: 205 * s, transform: nil)
        if mono {
            ctx.addPath(shell); ctx.setFillColor(ink.cgColor); ctx.fillPath()
        } else {
            ctx.saveGState(); ctx.addPath(shell); ctx.clip()
            let sg = CGGradient(colorsSpace: srgb, colors: [P0.shellLo.cgColor, NSColor.white.cgColor] as CFArray, locations: [0, 1])!
            ctx.drawLinearGradient(sg, start: P(512, 292), end: P(512, 712), options: [])
            ctx.restoreGState()
            // faceplate window
            ctx.setFillColor(P0.plateHue.cgColor)
            ctx.addPath(CGPath(roundedRect: R(338, 352, 348, 260), cornerWidth: 128 * s, cornerHeight: 128 * s, transform: nil))
            ctx.fillPath()
        }
        // In tray form, punch the faceplate + features OUT of the shell so the
        // recolored template reads as a face (a solid disc would be a blob).
        if mono {
            ctx.saveGState()
            ctx.setBlendMode(.clear)
            ctx.addPath(CGPath(roundedRect: R(346, 360, 332, 244), cornerWidth: 120 * s, cornerHeight: 120 * s, transform: nil))
            ctx.fillPath()
            ctx.restoreGState()
        }

        // ---- face features ----
        func glowFill(_ rect: CGRect, blur: CGFloat) {
            ctx.saveGState()
            if !mono { ctx.setShadow(offset: .zero, blur: blur * s, color: P0.face.withAlphaComponent(0.9).cgColor) }
            ctx.setFillColor(faceColor().cgColor)
            ctx.fillEllipse(in: rect)
            ctx.restoreGState()
        }
        func glowStroke(_ path: CGPath, width: CGFloat, blur: CGFloat) {
            ctx.saveGState()
            if !mono { ctx.setShadow(offset: .zero, blur: blur * s, color: P0.face.withAlphaComponent(0.9).cgColor) }
            ctx.setStrokeColor(faceColor().cgColor)
            ctx.setLineWidth(width * s); ctx.setLineCap(.round); ctx.setLineJoin(.round)
            ctx.addPath(path); ctx.strokePath()
            ctx.restoreGState()
        }
        // In tray form the faceplate is already punched to a hole; features
        // then draw as SOLID black dots inside it (they become visible glyph,
        // recolored by the menu bar), so no extra blend mode is needed.
        func featureBlend() {}
        func glint(_ x: CGFloat, _ y: CGFloat, _ d: CGFloat = 22) {
            if mono { return }
            ctx.setFillColor(P0.faceHi.withAlphaComponent(0.95).cgColor)
            ctx.fillEllipse(in: R(x, y, d, d))
        }
        func blush(strong: Bool = false) {
            if mono { return }
            ctx.setFillColor(P0.blush.withAlphaComponent(strong ? 0.85 : 0.6).cgColor)
            ctx.fillEllipse(in: R(358, 398, 44, 26))
            ctx.fillEllipse(in: R(622, 398, 44, 26))
        }
        func arc(_ cx: CGFloat, _ cy: CGFloat, _ r: CGFloat, _ a0: CGFloat, _ a1: CGFloat) -> CGPath {
            let p = CGMutablePath()
            p.addArc(center: P(cx, cy), radius: r * s, startAngle: a0 * .pi / 180, endAngle: a1 * .pi / 180, clockwise: false)
            return p
        }

        ctx.saveGState()
        featureBlend()
        switch expr {
        case .resting:
            // half-lidded: flat-topped eyes (clip the ovals)
            for ex in [404.0, 546.0] as [CGFloat] {
                ctx.saveGState()
                ctx.clip(to: R(ex, 448, 74, 56))
                glowFill(R(ex, 448, 74, 82), blur: 24)
                ctx.restoreGState()
            }
        case .commanding:
            glowFill(R(404, 448, 74, 82), blur: 26); glowFill(R(546, 448, 74, 82), blur: 26)
            glint(424, 496); glint(566, 496)
            glowStroke(arc(512, 448, 34, 200, 340), width: 22, blur: 18)
            blush()
        case .alert:
            glowFill(R(396, 440, 88, 98), blur: 30); glowFill(R(540, 440, 88, 98), blur: 30)
            glint(418, 494, 26); glint(562, 494, 26)
            glowStroke(CGPath(ellipseIn: R(494, 408, 36, 36), transform: nil), width: 16, blur: 12)
            blush(strong: true)
        case .curious:
            // Quizzical/"waiting on you": left eye wide + round, right eye a
            // squint under a raised brow, small attentive "o" mouth.
            glowFill(R(400, 446, 82, 82), blur: 26)
            glint(422, 494, 24)
            glowStroke(arc(583, 500, 36, 205, 335), width: 22, blur: 14) // right-eye squint
            let brow = CGMutablePath()                                    // raised brow above it
            brow.move(to: P(548, 556)); brow.addLine(to: P(620, 572))
            glowStroke(brow, width: 15, blur: 10)
            glowStroke(CGPath(ellipseIn: R(497, 402, 32, 32), transform: nil), width: 14, blur: 12)
            blush()
        case .worried:
            glowFill(R(410, 440, 64, 66), blur: 22); glowFill(R(550, 440, 64, 66), blur: 22)
            let b1 = CGMutablePath(); b1.move(to: P(408, 528)); b1.addLine(to: P(472, 546))
            glowStroke(b1, width: 16, blur: 10)
            let b2 = CGMutablePath(); b2.move(to: P(616, 528)); b2.addLine(to: P(552, 546))
            glowStroke(b2, width: 16, blur: 10)
            glowStroke(arc(512, 396, 30, 30, 150), width: 16, blur: 10)
        case .sleepy:
            glowStroke(arc(441, 500, 40, 200, 340), width: 24, blur: 12)
            glowStroke(arc(583, 500, 40, 200, 340), width: 24, blur: 12)
        case .proud:
            glowStroke(arc(438, 496, 42, 20, 160), width: 26, blur: 22)
            glowStroke(arc(586, 496, 42, 20, 160), width: 26, blur: 22)
            glowStroke(arc(512, 434, 36, 200, 340), width: 20, blur: 14)
            blush()
        }
        ctx.restoreGState()

        // ---- gloss + rims (icon only) ----
        if !mono {
            let plateRect = R(100, 100, 824, 824)
            ctx.saveGState()
            ctx.addPath(CGPath(roundedRect: plateRect, cornerWidth: 185 * s, cornerHeight: 185 * s, transform: nil))
            ctx.clip()
            let gloss = CGGradient(colorsSpace: srgb,
                colors: [NSColor.white.withAlphaComponent(0).cgColor, NSColor.white.withAlphaComponent(0.10).cgColor] as CFArray,
                locations: [0, 1])!
            ctx.drawLinearGradient(gloss, start: P(512, 560), end: P(512, 924), options: [.drawsAfterEndLocation])
            ctx.restoreGState()
        }
    }
}
