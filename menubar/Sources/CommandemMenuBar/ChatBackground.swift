import SwiftUI

// ChatBackground is the optional wash behind the chat transcript: from a plain
// appearance-mode background (None) through subtle static tints/gradients to a
// few slowly-drifting ANIMATED gradients (the iMessage-style option). Every
// preset is THEME-AWARE (distinct light/dark palettes) and kept low-contrast so
// message bubbles stay readable on top. Animated presets are GPU-composited (a
// slow implicit transform on a few blurred blobs -- the body evaluates once,
// Core Animation interpolates, so it never re-runs the transcript body and
// can't drive a render storm) and honor Reduce Motion (static fallback).

struct ChatBackground: Identifiable {
    enum Kind { case none, solid, gradient, animated }
    let id: String
    let name: String
    let kind: Kind
    let light: [Color]
    let dark: [Color]
}

enum ChatBackgroundCatalog {
    static let key = "commandem.chatBackground"

    // Curated, tasteful, subtle. Ordered None -> static -> animated.
    static let all: [ChatBackground] = [
        ChatBackground(id: "none", name: "None", kind: .none, light: [], dark: []),

        ChatBackground(id: "slate", name: "Slate", kind: .solid,
                       light: [c(0.93, 0.94, 0.96)],
                       dark: [c(0.11, 0.12, 0.15)]),
        ChatBackground(id: "sand", name: "Sand", kind: .solid,
                       light: [c(0.97, 0.95, 0.90)],
                       dark: [c(0.14, 0.12, 0.10)]),
        ChatBackground(id: "dawn", name: "Dawn", kind: .gradient,
                       light: [c(0.99, 0.93, 0.90), c(0.92, 0.94, 0.99)],
                       dark: [c(0.16, 0.11, 0.14), c(0.10, 0.12, 0.18)]),

        ChatBackground(id: "aurora", name: "Aurora (animated)", kind: .animated,
                       light: [c(0.80, 0.91, 0.99), c(0.90, 0.85, 0.99), c(0.85, 0.98, 0.92)],
                       dark: [c(0.10, 0.17, 0.24), c(0.17, 0.11, 0.24), c(0.09, 0.19, 0.17)]),
        ChatBackground(id: "dusk", name: "Dusk (animated)", kind: .animated,
                       light: [c(0.99, 0.89, 0.85), c(0.95, 0.86, 0.97), c(0.86, 0.89, 0.99)],
                       dark: [c(0.22, 0.10, 0.14), c(0.15, 0.10, 0.22), c(0.10, 0.12, 0.23)]),
        ChatBackground(id: "ocean", name: "Ocean (animated)", kind: .animated,
                       light: [c(0.83, 0.95, 0.98), c(0.86, 0.92, 0.99), c(0.88, 0.98, 0.95)],
                       dark: [c(0.06, 0.16, 0.24), c(0.07, 0.13, 0.21), c(0.06, 0.19, 0.21)]),
    ]

    static func byID(_ id: String) -> ChatBackground { all.first { $0.id == id } ?? all[0] }
    private static func c(_ r: Double, _ g: Double, _ b: Double) -> Color {
        Color(red: r, green: g, blue: b)
    }
}

struct ChatBackgroundView: View {
    let bg: ChatBackground
    @Environment(\.colorScheme) private var scheme
    @State private var drift = false

    var body: some View {
        let colors = (scheme == .dark ? bg.dark : bg.light)
        switch bg.kind {
        case .none:
            Color.clear
        case .solid:
            (colors.first ?? Color.clear).ignoresSafeArea()
        case .gradient:
            LinearGradient(colors: colors, startPoint: .topLeading, endPoint: .bottomTrailing)
                .ignoresSafeArea()
        case .animated:
            animated(colors)
        }
    }

    // An opaque base wash (full coverage, no gaps) with a few large, heavily
    // blurred blobs drifting on top -- a soft iMessage-style gradient, not hard
    // shapes. The base is sharp so the blur can fade to it (never to black); the
    // blobs are big + blurred so they read as a smooth wash. Reduce Motion ->
    // the same blobs, parked.
    @ViewBuilder private func animated(_ colors: [Color]) -> some View {
        let cs = colors.isEmpty ? [Color.gray] : colors
        ZStack {
            cs[0] // sharp base fill: full coverage, no gaps
            // NO live .blur here. A blur over repeatForever-animating content is
            // re-evaluated EVERY FRAME for as long as the pane exists -- with
            // three 500pt blobs per pane and three panes open, that pinned the
            // app at ~100% CPU and WindowServer at 82% while the app sat "idle"
            // (the 2026-07-18 lag: continuous SwiftUI observer callbacks with
            // zero data flowing). The softness the blur provided is baked into
            // the radial gradient STOPS instead (see blob), so the only
            // animated property is offset -- a compositor-side transform,
            // near-free at any frame rate.
            ZStack {
                blob(cs[1 % cs.count], size: 540, from: CGPoint(x: -150, y: -130), to: CGPoint(x: 140, y: -50))
                blob(cs[2 % cs.count], size: 500, from: CGPoint(x: 170, y: 150), to: CGPoint(x: -100, y: 90))
                blob(cs[1 % cs.count], size: 460, from: CGPoint(x: 10, y: 180), to: CGPoint(x: -40, y: -160))
            }
        }
        .ignoresSafeArea()
        .onAppear {
            guard !Motion.reduced else { return }
            // Deterministic RESTART, not a one-shot flip: after any
            // detach/re-attach (tab switch, pane re-parent) `drift` is still
            // true, so the old `withAnimation { drift = true }` mutated
            // nothing and the repeatForever never restarted -- blobs parked
            // at an endpoint, "animated" backgrounds visibly static. Reset
            // without animation, then start the drift on the next turn.
            var tx = Transaction()
            tx.disablesAnimations = true
            withTransaction(tx) { drift = false }
            DispatchQueue.main.async {
                withAnimation(.easeInOut(duration: 12).repeatForever(autoreverses: true)) {
                    drift = true
                }
            }
        }
    }

    // A radial gradient from the color to fully transparent -- fades to the base
    // with NO hard circle edge (a solid circle would show its outline). Drifts
    // between two points.
    private func blob(_ color: Color, size: CGFloat, from: CGPoint, to: CGPoint) -> some View {
        // Multi-stop fade = the smoothing the old 40pt live blur bought, at
        // zero per-frame cost (the gradient renders once; only offset animates).
        Circle()
            .fill(RadialGradient(gradient: Gradient(stops: [
                .init(color: color, location: 0),
                .init(color: color.opacity(0.72), location: 0.35),
                .init(color: color.opacity(0.38), location: 0.62),
                .init(color: color.opacity(0.14), location: 0.84),
                .init(color: color.opacity(0), location: 1),
            ]), center: .center, startRadius: 0, endRadius: size / 2))
            .frame(width: size, height: size)
            .offset(x: drift ? to.x : from.x, y: drift ? to.y : from.y)
    }
}
