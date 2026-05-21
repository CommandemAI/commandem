import CoreServices
import Foundation

// FSEventsWatcher wraps the CoreServices FSEvents API for SwiftUI
// callers that want to observe "anything changed in this directory
// tree". Used by the Diff tab so saving a file in the editor
// triggers an immediate refresh instead of waiting for the user to
// click the refresh button.
//
// Debounced by design: a single file save typically fires multiple
// FSEvents (write + rename for atomic-save patterns); coalesce them
// so the consumer only re-runs git diff once.
//
// Pure SwiftUI-side; the Go core has no FSEvents dep and never will
// (it'd defeat the parallel-source fan-out's "cheap stat-only"
// posture). This is per-window-pane local observation only.
final class FSEventsWatcher {
    private let paths: [String]
    private let debounce: TimeInterval
    private let queue = DispatchQueue(label: "polaris.fsevents", qos: .utility)
    private let onChange: () -> Void  // dispatched to main inside

    private var stream: FSEventStreamRef?
    private var debounceWork: DispatchWorkItem?

    init(paths: [String], debounce: TimeInterval = 0.4,
         onChange: @escaping () -> Void) {
        self.paths = paths
        self.debounce = debounce
        self.onChange = onChange
    }

    deinit { stop() }

    func start() {
        stop()
        guard !paths.isEmpty else { return }
        var context = FSEventStreamContext(
            version: 0,
            // Pass `self` as the C-callback's info pointer so the
            // static trampoline below can route events back. We
            // retain on the way in (.passRetained) and release in
            // stop() so a deinit-during-event doesn't crash.
            info: UnsafeMutableRawPointer(Unmanaged.passRetained(self).toOpaque()),
            retain: nil, release: nil, copyDescription: nil)
        let flags = UInt32(
            kFSEventStreamCreateFlagFileEvents |
            kFSEventStreamCreateFlagNoDefer |
            kFSEventStreamCreateFlagIgnoreSelf)
        guard let s = FSEventStreamCreate(
            nil,
            { (_, info, count, _, _, _) in
                guard let info else { return }
                let watcher = Unmanaged<FSEventsWatcher>
                    .fromOpaque(info).takeUnretainedValue()
                watcher.scheduleCoalesced()
            },
            &context,
            paths as CFArray,
            UInt64(kFSEventStreamEventIdSinceNow),
            0,  // latency: 0 -- coalescing happens in our debounce
            flags
        ) else { return }
        FSEventStreamSetDispatchQueue(s, queue)
        FSEventStreamStart(s)
        stream = s
    }

    func stop() {
        debounceWork?.cancel()
        debounceWork = nil
        if let s = stream {
            FSEventStreamStop(s)
            FSEventStreamInvalidate(s)
            FSEventStreamRelease(s)
            stream = nil
            // Release the +1 retain we took in start().
            Unmanaged.passUnretained(self).release()
        }
    }

    private func scheduleCoalesced() {
        debounceWork?.cancel()
        let work = DispatchWorkItem { [weak self] in
            guard let self else { return }
            DispatchQueue.main.async { self.onChange() }
        }
        debounceWork = work
        queue.asyncAfter(deadline: .now() + debounce, execute: work)
    }
}
