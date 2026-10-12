import SwiftUI
import GestureContract
import GestureRecording

/// Six bounded controls, not an unbounded scrolled collection of composed rows.
struct DesktopGestureSettings: View {
    @ObservedObject var profile: DesktopGestureProfile = .shared
    @State private var action = DesktopGestureAction.nextTab
    @State private var strokeText = "R"
    @State private var recorded: [GestureDirection] = []
    private var parsed: [GestureDirection]? {
        let map: [Character:GestureDirection] = ["L":.left,"R":.right,"U":.up,"D":.down]
        let tokens = strokeText.uppercased().filter { !$0.isWhitespace }
        let directions = tokens.compactMap { map[$0] }
        return directions.count == tokens.count ? directions : nil
    }
    var body: some View {
        VStack(alignment:.leading,spacing:10) {
            Toggle("Enable mouse gestures", isOn: Binding(get:{ profile.enabled },set:{ profile.setEnabled($0) })).accessibilityIdentifier("desktop-gesture-enable")
            Text("Hold the middle mouse button anywhere in a pane or the sidebar, draw, then release. Right-button drawing still works in the pane's bottom strip. The preview names the action; Escape cancels and unmatched strokes do nothing. A plain middle-click does nothing. Gestures are off until enabled above.")
                .font(.caption).foregroundStyle(.secondary)
            Text(profile.bindings.map { "\(DesktopGestureProfile.arrows($0.stroke))  \($0.action.title)\($0.enabled ? "" : " (disabled)")  ·  \($0.action.shortcutHint)" }.joined(separator:"\n"))
                .font(.system(.body,design:.monospaced)).textSelection(.enabled).fixedSize(horizontal:false,vertical:true)
            Picker("Action",selection:$action) {
                ForEach(DesktopGestureAction.allCases) { Text($0.title).tag($0) }
            }.onChange(of:action) { selected in
                if let binding = profile.bindings.first(where:{ $0.action == selected }) {
                    strokeText = DesktopGestureProfile.letters(binding.stroke)
                }
            }
            Toggle("Enable selected action", isOn: Binding(
                get:{ profile.bindings.first(where:{ $0.action == action })?.enabled ?? false },
                set:{ profile.setActionEnabled(action,$0) }))
            HStack {
                TextField("Stroke: L R U D",text:$strokeText).textFieldStyle(.roundedBorder)
                Button("Apply") { _ = profile.assign(parsed ?? [],to:action) }.accessibilityIdentifier("desktop-gesture-apply")
                Button("Swap") { _ = profile.assign(parsed ?? [],to:action,swap:true) }
            }
            Text("1–4 directions; L=left, R=right, U=up, D=down. Apply refuses conflicts; Swap explicitly exchanges the two actions' strokes.")
                .font(.caption).foregroundStyle(.secondary)
            DesktopGesturePractice(profile: profile, recorded:{ directions in recorded = directions; strokeText = DesktopGestureProfile.letters(try! GestureStroke(directions:directions)) })
                .frame(height:80).border(.secondary.opacity(0.4))
            Text(recorded.isEmpty ? "Practice above. Recording fills the stroke field; Apply activates it." : "Recorded: \(strokeText). No action ran. Apply to activate.")
                .font(.caption).foregroundStyle(.secondary)
            if !profile.notice.isEmpty { Text(profile.notice).font(.caption).accessibilityLabel(profile.notice) }
            Button("Reset default strokes") {
                profile.reset()
                if let binding = profile.bindings.first(where: { $0.action == action }) { strokeText = DesktopGestureProfile.letters(binding.stroke) }
            }.accessibilityIdentifier("desktop-gesture-reset")
        }.onAppear {
            if let binding = profile.bindings.first(where: { $0.action == action }) { strokeText = DesktopGestureProfile.letters(binding.stroke) }
        }
    }
}

/// The shared canvas records only. Host action titles and eligibility remain local.
private struct DesktopGesturePractice: NSViewRepresentable {
    @ObservedObject var profile: DesktopGestureProfile
    var recorded: ([GestureDirection]) -> Void
    func makeNSView(context: Context) -> StrokeRecordingView { StrokeRecordingView() }
    func updateNSView(_ view: StrokeRecordingView, context: Context) {
        view.allowedButtons = [1]
        view.accentColor = .systemBlue
        view.onStroke = recorded
        view.idleText = "Draw to practice / record · no actions run · Escape cancels"
        // Practice always shows its hint (that is the point of practicing);
        // only its SIZE follows the accessibility appearance pref, not the
        // visibility toggle -- that one is scoped to the live overlay that
        // appears uninvited over real work, not this explicit opt-in canvas.
        view.hintFont = .systemFont(ofSize: 13 * DesktopGestureFeedbackPrefs.appearance().scale)
        view.preview = { directions in
            switch profile.resolution(directions, available: { _ in true }) {
            case .candidate(let action): return (DesktopGestureAction(rawValue: action.id)?.title ?? "Record") + " · practice only"
            case .unbound: return directions.isEmpty ? "Draw · Escape cancels" : "No matching action · release to record"
            case .unavailable: return "Action disabled · practice only"
            }
        }
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: StrokeRecordingView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 220, height: proposal.height ?? 80)
    }
    static func dismantleNSView(_ view: StrokeRecordingView, coordinator: ()) { view.cancelRecording() }
}
