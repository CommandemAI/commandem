import SwiftUI

// BearMood maps "what's happening in the app" to the sunglasses: a lens
// tint + an optional symbol drawn in the lenses.
enum BearMood: Equatable {
    case quiet
    case attention(Int)
    case waitingInput
    case approvals(Int)
    case working
    case offline

    var symbol: String? {
        switch self {
        case .attention: return "!"
        case .waitingInput: return "?"
        case .approvals: return "!"
        case .working: return "•"
        case .quiet, .offline: return nil
        }
    }

    var tint: Color {
        switch self {
        case .attention, .approvals: return .orange
        case .waitingInput: return .yellow
        case .working: return .blue
        case .quiet: return .black
        case .offline: return Color(white: 0.45)
        }
    }

    var label: String {
        switch self {
        case .quiet: return "All quiet"
        case .attention(let n): return "\(n) need\(n == 1 ? "s" : "") attention"
        case .waitingInput: return "Chat waiting for you"
        case .approvals(let n): return "\(n) approval\(n == 1 ? "" : "s") pending"
        case .working: return "Working"
        case .offline: return "Reconnecting…"
        }
    }

    var isQuiet: Bool { if case .quiet = self { return true }; return false }
}

// bearMood derives the single most-important mood from live model state,
// in priority order (offline > approvals > attention > waiting > working).
@MainActor
func bearMood(_ model: CommandemModel) -> BearMood {
    if !model.streamConnected { return .offline }
    let appr = model.pendingApprovals.count
    if appr > 0 { return .approvals(appr) }
    let attn = model.attentionProjects.count
    if attn > 0 { return .attention(attn) }
    if model.projects.contains(where: { $0.claude?.waitingInput == true }) { return .waitingInput }
    if !model.activeProjects.isEmpty { return .working }
    return .quiet
}

// PolarBearView renders the licensed polar-bear logo with dynamic
// sunglass lenses: a tint + a symbol per lens reflecting BearMood. Lens
// geometry is fractions of the square logo, tuned to the art via the
// snapshot harness.
struct PolarBearView: View {
    let mood: BearMood
    var size: CGFloat = 96

    private let leftLens = CGPoint(x: 0.365, y: 0.405)
    private let rightLens = CGPoint(x: 0.635, y: 0.405)
    private let lensW: CGFloat = 0.205
    private let lensH: CGFloat = 0.135

    var body: some View {
        Image(nsImage: PolarBearAsset.image)
            .resizable()
            .scaledToFit()
            .frame(width: size, height: size)
            .overlay(
                GeometryReader { geo in
                    let s = min(geo.size.width, geo.size.height)
                    lens(at: leftLens, in: s)
                    lens(at: rightLens, in: s)
                }
            )
    }

    @ViewBuilder private func lens(at c: CGPoint, in s: CGFloat) -> some View {
        let w = lensW * s
        let h = lensH * s
        ZStack {
            if !mood.isQuiet {
                Ellipse()
                    .fill(mood.tint.opacity(mood == .offline ? 0.55 : 0.9))
                    .frame(width: w, height: h)
            }
            if let sym = mood.symbol {
                Text(sym)
                    .font(.system(size: h * 0.82, weight: .black))
                    .foregroundStyle(.white)
            }
        }
        .position(x: c.x * s, y: c.y * s)
    }
}
