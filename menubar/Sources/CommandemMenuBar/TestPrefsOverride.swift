import Foundation

// TestPrefsOverride is a TEST-ONLY redirect for `UserDefaults.standard`.
//
// WHY A GLOBAL HOOK RATHER THAN THREADING A PARAMETER: most of this
// codebase's preference stores (ChatModePrefs, ChatPickPrefs,
// ChatAutoContinuePrefs, AgentIdentityPrefs, KeyBindingsPrefs, ...) are read
// from deep inside SwiftUI view bodies, `ProjectViewState.init`/`didSet`, and
// other call sites that have nothing to do with testing -- threading an
// injected `UserDefaults` parameter through every one of those (and every
// caller of every one of those) would touch most of the module for a
// test-only concern. A handful of leaf accessors already take an explicit
// `in defaults: UserDefaults = .standard` parameter (ChatAppearancePrefs.
// showThinking, hoverBarOffset, ChatTabPrefs.tab, ...); this hook is the
// same idea generalized to a single switch so the rest of the stores don't
// each need their own plumbing.
//
// `swift test --parallel` runs test CLASSES in separate WORKER PROCESSES,
// all of which share ONE on-disk `UserDefaults.standard` domain for the test
// bundle's id (`com.apple.dt.xctest.tool`) -- confirmed empirically
// (ShowThinkingTests' doc comment). Two workers (or two agent workbenches'
// `swift test` invocations) racing a `set`/`removeObject` on the same key is
// the shared-preferences hazard this type exists to remove.
//
// Production code must NEVER set `active` -- the override exists only for
// XCTest, except the explicitly admitted DEBUG private AppTestDriver owned
// named-suite fixture (same finite save/restore precedent as GuidedAppTestDriverSlice).
// Ordinary App runs never install that hook. With `active == nil`, `defaults`
// resolves to `.standard` and behavior is byte-for-byte unchanged from
// before this type existed. A test sets `TestPrefsOverride.active` to an
// isolated `UserDefaults(suiteName: "test-\(UUID())")` in `setUp` and MUST
// clear it (`= nil`) in `tearDown` -- a leaked override would silently
// redirect every later test in the same process onto a torn-down suite.
//
// This covers plain Swift reads/writes (`UserDefaults.standard.set(...)`,
// `.string(forKey:)`, ...). It does NOT cover `@AppStorage`, which resolves
// its store from the SwiftUI environment (`\.defaultAppStorage`) rather than
// through any Swift-level indirection -- a test that mounts a view relying
// on `@AppStorage` isolates it with the `.defaultAppStorage(suite)` view
// modifier instead, not this hook.
enum TestPrefsOverride {
    /// Set by XCTest or the admitted DEBUG owned-suite private AppTestDriver.
    /// `nonisolated(unsafe)` because XCTest's
    /// setUp/tearDown around a single test method already serializes access
    /// (tests within one worker process run sequentially unless a test
    /// class opts into its own concurrency), and this file cannot depend on
    /// the test target to see a safer wrapper.
    nonisolated(unsafe) static var active: UserDefaults?

    /// The effective store every production read/write in this file (and
    /// any other file converted alongside it) should use in place of a bare
    /// `UserDefaults.standard` reference.
    static var defaults: UserDefaults { active ?? .standard }
}
