import SwiftUI

// Geometry seam for layout tests. A test needs a control's laid-out frame, and
// SwiftUI publishes no accessibility tree for a window that is never ordered
// on screen (the no-focus rule forbids ordering one in). So a control can
// report its frame through a preference instead. Off unless a test turns it
// on, so production renders no GeometryReader for it.
enum LayoutFrameProbe {
    /// Tests set this before building the view under test.
    @MainActor static var enabled = false
    static let space = "layoutFrameProbeRoot"

    struct Key: PreferenceKey {
        static let defaultValue: [String: CGRect] = [:]
        static func reduce(value: inout [String: CGRect], nextValue: () -> [String: CGRect]) {
            value.merge(nextValue()) { _, new in new }
        }
    }
}

extension View {
    /// Reports this view's frame, in the `LayoutFrameProbe.space` coordinate space,
    /// under `id`. No-op unless `LayoutFrameProbe.enabled`.
    @MainActor @ViewBuilder
    func probeLayoutFrame(_ id: String) -> some View {
        if LayoutFrameProbe.enabled {
            background(GeometryReader { geo in
                Color.clear.preference(key: LayoutFrameProbe.Key.self,
                                       value: [id: geo.frame(in: .named(LayoutFrameProbe.space))])
            })
        } else {
            self
        }
    }

    /// Root of a probed tree: names the coordinate space and hands frames to `onChange`.
    func layoutFrameProbeRoot(_ onChange: @escaping ([String: CGRect]) -> Void) -> some View {
        coordinateSpace(name: LayoutFrameProbe.space)
            .onPreferenceChange(LayoutFrameProbe.Key.self) { onChange($0) }
    }
}
