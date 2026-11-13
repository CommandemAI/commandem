import XCTest
@testable import CommandemMenuBar

// Phase 20: verify the @AppStorage global-invalidation class -- "dotted keys
// defeat KVO". The theory (CLAUDE.md render doctrine): @AppStorage tries KVO on
// its key, but a DOTTED key (every key in this app's tree is dotted, e.g.
// commandem.chatBubbleColor) is parsed by KVO as a NESTED keypath
// (commandem -> chatBubbleColor). A flat UserDefaults store has no such
// intermediate, so the observer never fires for that key -- forcing @AppStorage
// to fall back to UserDefaults.didChangeNotification, which fires for ANY key.
// If so, one pref write dirties EVERY pref-reading view at once (explaining why
// coalescing a single bookmark write halved window-body evals).
//
// This pins the LOAD-BEARING premise -- KVO cannot observe a dotted flat key --
// which is machine-load-independent (a behavioral fact, not a timing measure).
final class AppStorageInvalidationTests: XCTestCase {
    // A KVO probe: counts observer fires for a keyPath on a defaults suite.
    private final class Probe: NSObject {
        var fired = 0
        private let defaults: UserDefaults
        private let keyPath: String
        init(_ defaults: UserDefaults, _ keyPath: String) {
            self.defaults = defaults
            self.keyPath = keyPath
            super.init()
            defaults.addObserver(self, forKeyPath: keyPath, options: [.new], context: nil)
        }
        override func observeValue(forKeyPath keyPath: String?, of object: Any?,
                                   change: [NSKeyValueChangeKey: Any]?,
                                   context: UnsafeMutableRawPointer?) {
            fired += 1
        }
        deinit { defaults.removeObserver(self, forKeyPath: keyPath) }
    }

    func testDottedKeyDefeatsKVOWhileFlatKeyDoesNot() {
        let suite = "commandem.tests.appstorage.\(UUID().uuidString)"
        guard let d = ScratchDefaults(suiteName: suite) else {
            return XCTFail("could not open a test defaults suite")
        }
        defer { d.removePersistentDomain(forName: suite) }

        // A FLAT (undotted) key: KVO CAN observe it, so a write fires the observer.
        let flat = Probe(d, "flatkey")
        d.set(1, forKey: "flatkey")
        d.set(2, forKey: "flatkey")

        // A DOTTED key: KVO parses "a.b.c" as a nested keypath; a FLAT write to
        // that exact string does not travel the nested path, so the observer
        // should NOT fire.
        let dotted = Probe(d, "commandem.dotted.key")
        d.set(1, forKey: "commandem.dotted.key")
        d.set(2, forKey: "commandem.dotted.key")

        XCTAssertGreaterThan(flat.fired, 0,
                             "sanity: KVO must observe a FLAT key's write")
        XCTAssertEqual(dotted.fired, 0,
                       "CONFIRMS phase 20: a DOTTED key defeats KVO, so @AppStorage " +
                       "on a dotted key falls back to the global didChangeNotification " +
                       "(one write dirties every pref-reading view). If this ever fails, " +
                       "dotted keys DO KVO and the global-invalidation theory is refuted.")
    }
}
