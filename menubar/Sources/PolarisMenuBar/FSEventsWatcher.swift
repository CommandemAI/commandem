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
    private let queue = DispatchQueue(label: "commandem.fsevents", qos: .utility)
    private let onChange: () -> Void  // dispatched to main inside

    private var stream: FSEventStreamRef?
    private var debounceWork: DispatchWorkItem?  // touched only on `queue`

    // The C callback context holds a retained WeakBox -> self, NOT a
    // retained self. With a retained self, start()'s +1 pinned the object
    // so its refcount never hit 0 and `deinit { stop() }` was dead code,
    // making cleanup depend entirely on a view's .onDisappear. A weak box
    // un-pins self, so deinit is a real safety net again, while the box
    // itself stays alive for the callback to deref.
    private final class WeakBox { weak var value: FSEventsWatcher? }
    private var boxPtr: UnsafeMutableRawPointer?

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
        let box = WeakBox()
        box.value = self
        let info = UnsafeMutableRawPointer(Unmanaged.passRetained(box).toOpaque())
        var context = FSEventStreamContext(
            version: 0, info: info,
            retain: nil, release: nil, copyDescription: nil)
        let flags = UInt32(
            kFSEventStreamCreateFlagFileEvents |
            kFSEventStreamCreateFlagNoDefer |
            kFSEventStreamCreateFlagIgnoreSelf)
        guard let s = FSEventStreamCreate(
            nil,
            { (_, info, count, _, _, _) in
                guard let info else { return }
                // Deref weakly: if self was deallocated, the box's value
                // is nil and we no-op instead of resurrecting/UAF.
                let box = Unmanaged<WeakBox>.fromOpaque(info).takeUnretainedValue()
                box.value?.scheduleCoalesced()
            },
            &context,
            paths as CFArray,
            UInt64(kFSEventStreamEventIdSinceNow),
            0,  // latency: 0 -- coalescing happens in our debounce
            flags
        ) else {
            Unmanaged<WeakBox>.fromOpaque(info).release() // creation failed; drop the +1
            return
        }
        boxPtr = info
        FSEventStreamSetDispatchQueue(s, queue)
        FSEventStreamStart(s)
        stream = s
    }

    func stop() {
        if let s = stream {
            FSEventStreamStop(s)
            FSEventStreamInvalidate(s)
            // Fence on `queue`: it's serial and the callback runs there,
            // so after this sync returns no callback is in flight (and
            // none will start -- the stream is stopped). This fixes both
            // the debounceWork data race (all access now on `queue`) and
            // the teardown UAF (no callback deref while we tear down).
            queue.sync {
                debounceWork?.cancel()
                debounceWork = nil
            }
            FSEventStreamRelease(s)
            stream = nil
        }
        // Release the +1 we took on the WeakBox in start().
        if let p = boxPtr {
            Unmanaged<WeakBox>.fromOpaque(p).release()
            boxPtr = nil
        }
    }

    // Runs on `queue` (the FSEvents dispatch queue), the only place
    // debounceWork is mutated; stop() touches it under queue.sync.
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
