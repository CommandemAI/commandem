import SwiftUI

// The live-value bridge across the IsolatedHost boundary (field-day capture,
// 2026-08-13 16:39Z -- the light-shape wedge class root-caused at last).
//
// THE MECHANISM THE CAPTURE NAMED: the pane content closures freeze a
// CommandemProject VALUE at capture time, so every field the pane displays had
// to live in the IsolatedHost KEY -- and the key therefore carried VOLATILE
// per-publish fields (checkResults, agent phase, bucket, lastCompletion,
// runningPID). Any stream snapshot publish that changed one of them flipped
// the key, and a key flip is a rootView REASSIGN: a full pane REMOUNT --
// tearing down and re-laying the entire detail tree (a Roadmap tab's phase
// rows, a chat window's transcript) inside the publish's own transaction.
// The wedge sample's entry chain is exactly that: closure #2/#4 in
// CommandemStream.runOnce() (the publish) -> window body -> key flip ->
// remount -> seconds of StackLayout recursion. "Why only sometimes": only
// the ticks that changed a keyed field remounted -- agent-heavy days
// changed them constantly.
//
// THE FIX: volatile state crosses the boundary BY REFERENCE instead. The
// window keeps one PaneProjectBox per pane (@Observable, reference-stable),
// writes the freshly resolved project value into it whenever it changes, and
// the pane content reads it through PaneRoot INSIDE the host's own graph. A
// box write re-evaluates one inner body; SwiftUI diffs the tree with
// IDENTITY PRESERVED (@State, scroll positions, the persistent chat pane all
// survive), and the Equatable row boundaries skip everything unchanged. The
// IsolatedHost key then carries pane IDENTITY only (which project, which
// composition) -- it flips on real pane changes, never on a data tick.
//
// The staleness contract this replaces (the old key doc's "a stream tick
// that changes check results still reaches the banners -- as a value") is
// UPGRADED, not weakened: the banners now get every tick's value, live,
// without paying a remount for it.
@Observable
final class PaneProjectBox {
    var project: CommandemProject?
}

// The chat-identity key component, de-echoed (field wedges 27+, 2026-08-13).
//
// THE MECHANISM THE DAY'S LOG NAMED: the pane keys carried the chat's raw
// ObjectIdentifier?, and the pane content itself CREATES the chat on first
// visit (chatRegistry.chat(for:) inside PaneRoot's content). So every first
// visit to a project after a launch/auto-restart computed the key with
// chatID=nil, mounted fast (~130-600ms, SwitchProbe), created the chat -- and
// then the NEXT window body eval (a tick, a keystroke; anywhere from 8s to
// 3.5min later in the day's log) saw nil -> instance, flipped the key, and
// REMOUNTED the whole populated pane. On the owner's window composition that
// remount transaction wedged main 5.5-31s+ (alignment-recursion layout +
// per-platform-host NSAppearance adoption; hang_2026-08-13T*Z samples), the
// watchdog auto-restarted the app, the restart emptied the ChatRegistry, and
// the next switch repeated it: the freeze-restart-freeze loop, self-sustained.
// 7 of the day's 8 wedges line up launch -> first-visit switch -> wedge; the
// 16:39Z one carries direct remount proof (views=MissionTitleField x36,
// ChatPaneView x9, CommandemWindow x6 -- the pane's rows re-evaluating
// mid-wedge).
//
// THE CONTRACT: a creation is NOT an identity change -- the pane created the
// instance it is already observing, so handing it back via a remount is pure
// waste. A REPLACEMENT is: if the registry ever hands this project a
// DIFFERENT instance while the pane stays pointed at it (the 2026-08-09
// blank-transcript eviction race), the pane must remount promptly or keep
// observing a dead object. So the key carries a GENERATION that bumps only on
// a replacement observed within one selection tenure -- nil -> id never bumps
// (creation echo, launch restore, eviction+recreation offscreen), id1 -> id2
// bumps even THROUGH an intervening nil (eviction then recreation while the
// pane stays on the project -- the exact backstop scenario).
//
// Plain class, deliberately NOT @Observable: it is mutated during body
// evaluation (the key is computed there), which is legal for untracked
// storage and must not invalidate anything itself. @State-held so the memo
// lives exactly as long as the window (like the pane boxes above).
final class ChatIdentityMemo {
    private var tenureProject: String?
    private var lastKnownID: ObjectIdentifier?
    private var generation = 0
    private var lastDescription = ""

    /// The key component for the pane currently showing `project` whose
    /// registry chat is `id` (nil = no instance yet). Pure lookups plus
    /// untracked memo writes; safe on the render path.
    func component(project: String?, id: ObjectIdentifier?, pane: String = "?",
                   describe: () -> String = { "" }) -> Int {
        guard let project else {
            tenureProject = nil
            lastKnownID = nil
            return generation
        }
        if project != tenureProject {
            // Pane repointed: the selection component already flips the key,
            // so this tenure starts fresh -- whatever instance exists (or
            // doesn't) is the baseline, never a bump.
            tenureProject = project
            lastKnownID = id
            if id != nil { lastDescription = describe() }
            return generation
        }
        if let id {
            if let known = lastKnownID, known != id {
                generation += 1 // replacement: the one event that needs a remount
                // Crash trace (2026-12-10 remount storms): name what replaced the chat.
                let now = describe()
                RenderWatch.noteChatGen("\(pane) project=\(project) gen=\(generation) from={\(lastDescription)} to={\(now)}")
                lastDescription = now
            } else if lastKnownID == nil {
                lastDescription = describe()
            }
            lastKnownID = id // first sight in tenure (creation echo): no bump
        }
        // id == nil: eviction. Keep lastKnownID so a recreation still reads
        // as a replacement (id1 -> nil -> id2 bumps).
        return generation
    }
}

// IsolatedHost keeps its root view until a key component changes. A restored
// SceneStorage selection can exist before the first project snapshot, so the
// host initially captures the no-project placeholder. Project identity alone
// deliberately stays stable across nil/found stream churn; without a separate
// first-resolution component, that placeholder therefore remains forever.
//
// This memo flips false -> true once for each declared project and never flips
// back when a later snapshot temporarily omits it. The first real resolution
// remounts the placeholder into PaneRoot; ordinary stream churn retains the
// existing pane and its state.
final class PaneResolutionMemo {
    private var resolvedProjects = Set<String>()

    func component(project: String?, isResolved: Bool) -> Bool {
        guard let project else { return false }
        if isResolved { resolvedProjects.insert(project) }
        return resolvedProjects.contains(project)
    }
}

// The SAME resolution-presence class PaneResolutionMemo closes for
// primaryPaneKey's "resolved" field, applied to the roadmap companion's
// existence check (owner report 2026-10-29, "the resizable sections like
// project news -- i drag to resize, then release and it snaps back").
//
// THE MECHANISM: roadmapCompanionProject (CommandemWindow.swift) gates the
// companion -- which hosts the resizable "Project news"/"Roadmap" split --
// behind `model.projects.first(where: { $0.name == name })`. CommandemStream's
// snapshot decode is DELIBERATELY LOSSY per project ("Surfaced as a soft
// error; the good projects still render" -- CommandemStream.swift's
// StreamSnapshot init): a single project's blob can fail to decode on ONE
// tick (a transient field glitch, most likely on the very project the user
// is actively working in, since that is the one with git/check state
// changing underneath it) and simply be DROPPED from that tick's array,
// recovering on the next. secondPaneKey folds roadmapCompanionProject's
// result into its "companion" key component, so that single missed tick
// flips the key and makes IsolatedHost REASSIGN rootView for the second
// pane -- a full remount of the companion, including a BRAND NEW
// ResizableSectionsNativeView that starts at its built-in 50/50 default
// before its own async store reload resolves. A user who just dragged the
// news/roadmap divider and glances back a moment later can catch exactly
// this window: the divider visibly "snaps back" toward the default, before
// silently self-correcting once the reload completes. This is the same
// resolution-PRESENCE vector `paneIdentityFields`/`primaryResolutionMemo`
// already close for the primary and explicit-secondary panes (see
// CommandemWindow.swift's "phase 46" commentary); the companion's own
// existence check was never given the same protection.
//
// THE FIX: retain the last project actually found for the CURRENT
// selection, and keep using it when a single tick's lookup misses. A
// selection change (a different name) clears the retention outright, so a
// stale snapshot never survives a genuine project switch.
//
// HONESTY NOTE (coordinator, 2026-10-29): the lossy-decode remount above is
// a PLAUSIBLE, EVIDENCE-BACKED mechanism -- the lossy decode itself is real
// and documented, and roadmapCompanionProject's unprotected
// `model.projects.first(where:)` is a genuine, matching instance of the
// resolution-presence class this project has hit before -- but it is NOT a
// reproduced one. Nobody has caught the owner's exact session mid-flicker.
// The memo is a safe improvement regardless (it can only ever make the
// companion STICKIER, never stricter, and PaneResolutionMemo already
// established the same tradeoff is acceptable). CompanionResolutionDiagnostics
// below is the cheap, content-free instrument that turns "plausible" into
// "convicted" or "refuted": if `retainedFallback` never increments in real
// use, this mechanism did not fire and the search moves elsewhere.
final class CompanionResolutionMemo {
    private var retained: CommandemProject?

    /// Pure lookup: `retained` is honored only when it matches `selection`
    /// (never cross-project), so this can never paper over a genuine switch.
    /// Unit-pinned without any CommandemWindowView (CompanionResolutionMemoTests).
    static func resolve(selection: String, projects: [CommandemProject],
                        retained: CommandemProject?) -> CommandemProject? {
        if let found = projects.first(where: { $0.name == selection }) { return found }
        guard let retained, retained.name == selection else { return nil }
        return retained
    }

    /// Stateful wrapper for the render path: untracked storage, safe to
    /// mutate during body evaluation (same discipline as ChatIdentityMemo).
    /// Also the instrumentation seam: exactly one of the two diagnostics
    /// counters below fires per non-nil result, by construction (either the
    /// fresh lookup resolved, or the retained fallback did).
    func project(selection: String?, projects: [CommandemProject]) -> CommandemProject? {
        guard let selection else { retained = nil; return nil }
        let result = Self.resolve(selection: selection, projects: projects, retained: retained)
        if result != nil {
            if projects.contains(where: { $0.name == selection }) {
                CompanionResolutionDiagnostics.noteFreshResolution()
            } else {
                CompanionResolutionDiagnostics.noteRetainedFallback()
            }
        }
        retained = result
        return result
    }
}

/// Content-free counters for the hypothesis above: no project name, path, or
/// other identifying value is ever recorded, only counts. `retainedFallback`
/// incrementing at all in real use is the convicting signal; it staying at
/// zero across a real session is the refuting one. Lock-guarded like
/// HostReassignLog (same file's sibling pattern); safe from any thread,
/// cheap enough to run unconditionally (not gated behind #if DEBUG).
enum CompanionResolutionDiagnostics {
    private static let lock = NSLock()
    private static var freshResolutions = 0
    private static var retainedFallbacks = 0

    static func noteFreshResolution() { lock.lock(); freshResolutions += 1; lock.unlock() }
    static func noteRetainedFallback() { lock.lock(); retainedFallbacks += 1; lock.unlock() }

    /// "fresh=N retainedFallback=M" -- read by the soak summary (LiveSoak.swift)
    /// so a run's log states both counts without exposing any project identity.
    static func describe() -> String {
        lock.lock(); defer { lock.unlock() }
        return "fresh=\(freshResolutions) retainedFallback=\(retainedFallbacks)"
    }

    #if DEBUG
    static func resetForTesting() { lock.lock(); freshResolutions = 0; retainedFallbacks = 0; lock.unlock() }
    static var countsForTesting: (fresh: Int, retainedFallback: Int) {
        lock.lock(); defer { lock.unlock() }
        return (freshResolutions, retainedFallbacks)
    }
    #endif
}

struct PaneRoot<Content: View>: View {
    let box: PaneProjectBox
    let initial: CommandemProject
    @ViewBuilder let content: (CommandemProject) -> Content

    /// The value handed to the pane: the box's live value once it has caught
    /// up to THIS pane's identity, the captured initial until then (the first
    /// frame after a project switch, before the window's onChange has run).
    /// Pure + unit-pinned (PaneLiveValueTests).
    static func liveValue(boxed: CommandemProject?,
                          initial: CommandemProject) -> CommandemProject {
        guard let boxed, boxed.name == initial.name else { return initial }
        return boxed
    }

    var body: some View {
        content(Self.liveValue(boxed: box.project, initial: initial))
    }
}

// Chat-generation storm tripwire (crash fix, 2026-12-10). A chatgen bump is a
// full pane remount; before both of that night's crashes the log shows 11-66
// per second for minutes. More than `threshold` bumps inside `window` seconds
// is a storm: the caller logs STORM once and takes one main-thread sample.
// Re-arms only after a quiet window, so one storm trips once.
final class ChatGenStormTripwire {
    let threshold: Int
    let window: TimeInterval
    private var stamps: [TimeInterval] = []
    private var tripped = false
    private let lock = NSLock()

    init(threshold: Int = 20, window: TimeInterval = 5) {
        self.threshold = threshold
        self.window = window
    }

    #if DEBUG
    var retainedCountForTesting: Int {
        lock.lock(); defer { lock.unlock() }
        return stamps.count
    }
    #endif

    /// Record one bump at `now`. Return the window count when a storm starts.
    func note(at now: TimeInterval) -> Int? {
        lock.lock(); defer { lock.unlock() }
        if let last = stamps.last, now - last > window { tripped = false }
        stamps.removeAll { now - $0 > window }
        // Only the newest threshold + 1 stamps can affect the trip decision.
        if stamps.count > threshold { stamps.removeFirst() }
        stamps.append(now)
        guard stamps.count > threshold, !tripped else { return nil }
        tripped = true
        return stamps.count
    }
}
