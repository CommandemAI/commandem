#if DEBUG
import SwiftUI

/// Per-instance, preview-only observations of actual laid-out leaves. No global sink.
struct MissionsPaneFrameObservation: Equatable { let text: String; let frame: CGRect }
private struct MissionsPaneFrameKey: PreferenceKey {
    static var defaultValue: [String: MissionsPaneFrameObservation] = [:]
    static func reduce(value: inout [String: MissionsPaneFrameObservation], nextValue: () -> [String: MissionsPaneFrameObservation]) {
        value.merge(nextValue(), uniquingKeysWith: { _, newer in newer })
    }
}
extension View {
    func receivingMissionsFrame(key: String, text: String,
        sink: @escaping ([String: MissionsPaneFrameObservation]) -> Void) -> some View {
        background(GeometryReader { geometry in
            Color.clear.preference(key: MissionsPaneFrameKey.self,
                value: [key: MissionsPaneFrameObservation(text: text, frame: geometry.frame(in: .global))])
        }.allowsHitTesting(false).accessibilityHidden(true))
        .onPreferenceChange(MissionsPaneFrameKey.self, perform: sink)
    }
}
#endif
