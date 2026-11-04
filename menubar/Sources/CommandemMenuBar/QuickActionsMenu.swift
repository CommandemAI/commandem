import SwiftUI

// Quick Actions: the composer-level menu the owner asked for (2026-10-29):
// "the actions menu seems like a dud so far ... frequent and useful
// messages, user scripts, stuff like that ... down here in the chat input
// area." Go computes every section (`commandem quick <project> --json`);
// this file only renders + dispatches taps. See internal/quick's package
// doc (Go side) for the full section contract.
//
// Perf doctrine followed: data is fetched lazily (only when the popover
// opens, via `.task(id: isPresented)`), cached per-project with a short TTL
// (QuickActionsCache), never on a keystroke or render path. All state is
// local to this file's own views -- nothing here is added to
// ChatComposerViews.swift's composerBar IsolatedHost key. Rows are
// equatable child structs (QuickActionRow) with closures excluded from
// equality, per CLAUDE.md's render-performance doctrine. No new
// @AppStorage key is introduced (nothing here needs Settings-reset
// classification).

// MARK: - Wire types (mirror internal/quick's JSON contract exactly)

struct QuickActionsSection<Item: Decodable & Equatable>: Decodable, Equatable {
    var status: String
    var reason: String?
    var items: [Item]
    // `pinned` section only: the pin file was reset (corrupt) or rejected
    // (written for another folder). Never silent: the view says so.
    var recovered: Bool? = nil
    var rejected: Bool? = nil
}

struct QuickFrequentItem: Decodable, Equatable, Identifiable {
    var text: String
    var reason: String?
    var score: Double?
    // Additive (new binary only): stable id `freq:<12 hex>`, source agent
    // and profile, and the pin flag. An old binary omits all four.
    var wireID: String? = nil
    var agent: String? = nil
    var profile: String? = nil
    var pinned: Bool? = nil
    var id: String { wireID ?? text }
    enum CodingKeys: String, CodingKey {
        case text, reason, score, agent, profile, pinned
        case wireID = "id"
    }
}

struct QuickSavedItem: Decodable, Equatable, Identifiable {
    var name: String
    var title: String?
    var description: String?
    var builtin: Bool
    var needsInput: Bool
    var wireID: String? = nil
    var pinned: Bool? = nil
    var id: String { wireID ?? "saved:" + name }
    enum CodingKeys: String, CodingKey {
        case name, title, description, builtin, pinned
        case needsInput = "needs_input"
        case wireID = "id"
    }
    var displayTitle: String {
        if let title, !title.isEmpty { return title }
        return name
    }
}

struct QuickScriptItem: Decodable, Equatable, Identifiable {
    var id: String
    var name: String
    var kind: String
    var command: String?
    var description: String?
    var outward: Bool?
    var pinned: Bool? = nil
    var isOutward: Bool { outward ?? false }
}

/// One row of the `pinned` section. `available == false` means the pin's
/// target is gone: the row stays (greyed) so the pin does not silently
/// vanish, and can still be unpinned.
struct QuickPinnedItem: Decodable, Equatable, Identifiable {
    var id: String
    var section: String
    var title: String
    var text: String? = nil
    var available: Bool? = nil
    var reason: String? = nil
    var kind: String? = nil
    var command: String? = nil
    var needsInput: Bool? = nil
    var isAvailable: Bool { available ?? true }
    enum CodingKeys: String, CodingKey {
        case id, section, title, text, available, reason, kind, command
        case needsInput = "needs_input"
    }
}

struct QuickContextItem: Decodable, Equatable, Identifiable {
    var key: String
    var label: String
    var preview: String
    var bytes: Int
    var truncated: Bool?
    var id: String { key }
}

struct QuickActionsPayload: Decodable, Equatable {
    var project: String
    var frequent: QuickActionsSection<QuickFrequentItem>
    var saved: QuickActionsSection<QuickSavedItem>
    var scripts: QuickActionsSection<QuickScriptItem>
    var context: QuickActionsSection<QuickContextItem>
    // Additive (new binary only).
    var cache: String? = nil          // "live" | "cached" | "empty"
    var cachedAt: String? = nil
    var stale: Bool? = nil
    var pinned: QuickActionsSection<QuickPinnedItem>? = nil
    var ageSeconds: Int? = nil
    var headChanged: Bool? = nil
    enum CodingKeys: String, CodingKey {
        case project, frequent, saved, scripts, context, cache, stale, pinned
        case cachedAt = "cached_at"
        case ageSeconds = "age_seconds"
        case headChanged = "head_changed"
    }

    /// Cached Context (diff, status, failing checks) may be inserted into a
    /// prompt only when the data is live, or when HEAD is KNOWN unchanged and
    /// the cache is young. Absent head_changed, a changed HEAD or a large age
    /// all mean "refresh first". (HEAD does not capture uncommitted edits, so
    /// even then the preview can lag; the contract says so.)
    static let contextMaxAgeSeconds = 300
    var contextInsertable: Bool {
        guard cache == "cached" else { return true }
        guard headChanged == false, let age = ageSeconds else { return false }
        return age <= Self.contextMaxAgeSeconds
    }

    /// Quiet note when the pin file was reset or ignored.
    var pinNote: String? {
        if pinned?.recovered == true {
            return "Pins were reset" + (pinned?.reason.map { ": \($0)" } ?? ".")
        }
        if pinned?.rejected == true {
            return "Pins were ignored" + (pinned?.reason.map { ": \($0)" } ?? ".")
        }
        return nil
    }
}

struct QuickActionsEnvelope: Decodable {
    var quick: QuickActionsPayload
}

private struct QuickRenderResult: Decodable {
    struct InputRange: Decodable { var start: Int; var end: Int }
    var rendered: String
    var needsInput: Bool
    var inputRange: InputRange?
    enum CodingKeys: String, CodingKey {
        case rendered
        case needsInput = "needs_input"
        case inputRange = "input_range"
    }
}

private struct QuickRunResult: Decodable {
    struct Inner: Decodable {
        var output: String
        var exitCode: Int
        var error: String?
        enum CodingKeys: String, CodingKey {
            case output, exitCode = "exit_code", error
        }
    }
    var result: Inner
}

// MARK: - Pure helpers (unit-testable without a view or a subprocess)

/// Typing "/" as the first character of an EMPTY draft opens Quick Actions,
/// UNLESS the connected agent already advertises its own native slash
/// commands (claude's `/clear`, `/compact`, ... -- ComposerField's existing
/// autocomplete owns "/" in that case). This file does not own
/// ComposerField's internals, so it deliberately steps aside rather than
/// risk a double-popup on the one surface both systems would otherwise
/// compete for.
enum QuickActionsSlashTrigger {
    static func shouldOpen(old: String, new: String, nativeSlashCommandsAvailable: Bool) -> Bool {
        guard !nativeSlashCommandsAvailable else { return false }
        return old.isEmpty && new == "/"
    }
}

/// Replaces the exact UTF-8 byte range `start..<end` (as reported by
/// `commandem quick --render`'s `input_range`) with a visible placeholder,
/// so a saved template that needs `{{input}}` shows an obvious,
/// easily-double-click-selectable fill-in slot. ComposerField exposes no
/// API to place the caret mid-text today, so this is the deliberately
/// simple stand-in for "place the cursor at the slot" -- falls back to
/// appending the placeholder when the byte range doesn't land on a valid
/// UTF-8 boundary (should not happen in practice; the range comes from the
/// same string it is applied to).
func quickActionsApplyInputPlaceholder(to text: String, start: Int, end: Int, placeholder: String) -> String {
    guard start >= 0, end >= start else { return text + " " + placeholder }
    let utf8 = text.utf8
    guard let lowerUTF8 = utf8.index(utf8.startIndex, offsetBy: start, limitedBy: utf8.endIndex),
          let upperUTF8 = utf8.index(utf8.startIndex, offsetBy: end, limitedBy: utf8.endIndex),
          let lower = String.Index(lowerUTF8, within: text),
          let upper = String.Index(upperUTF8, within: text)
    else {
        return text + " " + placeholder
    }
    var out = text
    out.replaceSubrange(lower..<upper, with: placeholder)
    return out
}

/// Mirrors internal/recipe's `nameRe` (`^[a-z0-9][a-z0-9-]*$`) so an invalid
/// save name is caught client-side before a subprocess round trip.
func quickActionsIsValidSaveName(_ s: String) -> Bool {
    guard !s.isEmpty else { return false }
    return s.range(of: #"^[a-z0-9][a-z0-9-]*$"#, options: .regularExpression) != nil
}

// MARK: - Payload helpers (pure)

extension QuickActionsPayload {
    /// Every row id currently shown, for selection reconciliation.
    var allRowIDs: Set<String> {
        var out = Set<String>()
        for p in pinned?.items ?? [] { out.insert(p.id) }
        for f in frequent.items { out.insert(f.id) }
        for f in saved.items { out.insert(f.id) }
        for f in scripts.items { out.insert(f.id) }
        for f in context.items { out.insert(f.id) }
        return out
    }

    func isPinned(_ id: String) -> Bool? {
        guard let pinned else { return nil }
        return pinned.items.contains { $0.id == id }
    }

    /// Returns a copy with `id` pinned/unpinned, mirrored into the item's own
    /// section flag. `original` supplies the pinned row to restore on a
    /// rollback of an unpin (so an unavailable pin comes back intact).
    func applyingPin(id: String, pinned target: Bool, original: QuickPinnedItem? = nil) -> QuickActionsPayload {
        var out = self
        var list = pinned ?? QuickActionsSection(status: "ok", reason: nil, items: [])
        if target {
            if !list.items.contains(where: { $0.id == id }) {
                if let original { list.items.append(original) }
                else if let f = frequent.items.first(where: { $0.id == id }) {
                    list.items.append(QuickPinnedItem(id: id, section: "frequent", title: f.text, text: f.text))
                } else if let sv = saved.items.first(where: { $0.id == id }) {
                    list.items.append(QuickPinnedItem(id: id, section: "saved", title: sv.name,
                                                      needsInput: sv.needsInput))
                } else if let sc = scripts.items.first(where: { $0.id == id }) {
                    list.items.append(QuickPinnedItem(id: id, section: "scripts", title: sc.name,
                                                      kind: sc.kind, command: sc.command))
                }
            }
            list.status = "ok"
        } else {
            list.items.removeAll { $0.id == id }
            if list.items.isEmpty { list.status = "empty" }
        }
        out.pinned = list
        for k in out.frequent.items.indices where out.frequent.items[k].id == id { out.frequent.items[k].pinned = target }
        for k in out.saved.items.indices where out.saved.items[k].id == id { out.saved.items[k].pinned = target }
        for k in out.scripts.items.indices where out.scripts.items[k].id == id { out.scripts.items[k].pinned = target }
        return out
    }
}

/// "Updated 3m ago" for a cached payload; nil when the stamp is unusable.
func quickActionsUpdatedLabel(cachedAt: String?, now: Date = Date()) -> String? {
    guard let cachedAt else { return nil }
    let f = ISO8601DateFormatter()
    guard let d = f.date(from: cachedAt) ?? {
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.date(from: cachedAt)
    }() else { return nil }
    let secs = max(0, Int(now.timeIntervalSince(d)))
    if secs < 60 { return "Updated just now" }
    if secs < 3600 { return "Updated \(secs / 60)m ago" }
    if secs < 86400 { return "Updated \(secs / 3600)h ago" }
    return "Updated \(secs / 86400)d ago"
}

// MARK: - Cache

/// Short-TTL in-memory cache so re-opening the popover within a few seconds
/// doesn't re-spawn a subprocess. Keyed by project + agent + profile so a
/// loadout switch never shows another loadout's ranking. Only LIVE results
/// are stored (a disk-cached payload is always stale by contract).
@MainActor
final class QuickActionsCache {
    static let shared = QuickActionsCache()
    private var entries: [String: (payload: QuickActionsPayload, fetchedAt: Date)] = [:]
    private let ttl: TimeInterval = 20

    nonisolated static func key(project: String, agent: String, profile: String) -> String {
        [project, agent, profile].joined(separator: "\u{1F}")
    }
    func cached(key: String, now: Date = Date()) -> QuickActionsPayload? {
        guard let e = entries[key], now.timeIntervalSince(e.fetchedAt) < ttl else { return nil }
        return e.payload
    }
    func store(key: String, payload: QuickActionsPayload, now: Date = Date()) {
        entries[key] = (payload, now)
    }
    /// Replace the payload but keep the original fetch time (a pin edit must
    /// not make old rows look fresh).
    func update(key: String, payload: QuickActionsPayload) {
        guard let e = entries[key] else { return }
        entries[key] = (payload, e.fetchedAt)
    }
    func invalidate(project: String) {
        for k in entries.keys where k.hasPrefix(project + "\u{1F}") { entries[k] = nil }
    }
}

// MARK: - Loader model (all I/O injected, so tests use a fake runner)

/// One `commandem` invocation's result. `unknownFlag` is true ONLY when the
/// binary rejected a flag it does not know (an old commandem); any other
/// failure (busy, transient, timeout) leaves it false so it never disables
/// features for the view's life.
struct QuickRunOutput: Sendable {
    var data: Data?
    var unknownFlag = false
}

@MainActor @Observable
final class QuickActionsModel {
    /// Runs `commandem <args>`.
    typealias Runner = @Sendable ([String]) async -> QuickRunOutput

    var payload: QuickActionsPayload?
    var isLoading = false
    var loadError: String?
    var note: String?
    var staleLabel: String?
    var selectedID: String?
    var pendingPins = Set<String>()

    @ObservationIgnored var runner: Runner
    @ObservationIgnored var cache: QuickActionsCache
    @ObservationIgnored var now: () -> Date
    /// Set only when the binary REJECTS a flag as unknown (an old commandem):
    /// the full call then falls back to the original flag-free form. A model
    /// is rebuilt with the view, which resets it.
    @ObservationIgnored private(set) var legacyBinary = false
    @ObservationIgnored private var project = ""
    @ObservationIgnored private var key = ""
    @ObservationIgnored private var flags: [String] = []
    /// Bumped by every open(): a result from an older open is ignored.
    @ObservationIgnored private var generation = 0
    /// Bumped by every pin toggle. `pinOverrides` remembers the user's latest
    /// pin state and the epoch it was made at, so a refresh that STARTED
    /// before the pin cannot undo it in the view or the cache.
    @ObservationIgnored private var pinEpoch = 0
    @ObservationIgnored private var pinOverrides: [String: (pinned: Bool, epoch: Int, original: QuickPinnedItem?)] = [:]

    init(runner: @escaping Runner = { _ in QuickRunOutput() }, cache: QuickActionsCache? = nil,
         now: @escaping () -> Date = Date.init) {
        self.runner = runner
        self.cache = cache ?? QuickActionsCache.shared
        self.now = now
    }

    /// Rows are replaced in place; a selection survives if its row still exists.
    private func swapPayload(_ new: QuickActionsPayload) {
        if let sel = selectedID, !new.allRowIDs.contains(sel) { selectedID = nil }
        payload = new
    }

    private static func decode(_ data: Data?) -> QuickActionsPayload? {
        guard let data else { return nil }
        return (try? JSONDecoder().decode(QuickActionsEnvelope.self, from: data))?.quick
    }

    /// True when `cached` no longer carries Frequent text or Context that
    /// `shown` is displaying: the CLI withheld it (project reclassified) or
    /// deleted the cache. The cached read then replaces what is on screen.
    private static func withholdsContent(_ cached: QuickActionsPayload, comparedTo shown: QuickActionsPayload) -> Bool {
        let showsText = !shown.frequent.items.isEmpty || !shown.context.items.isEmpty
        guard showsText else { return false }
        if cached.cache == "empty" { return true }
        return (cached.frequent.status == "unavailable" && !shown.frequent.items.isEmpty)
            || (cached.context.status == "unavailable" && !shown.context.items.isEmpty)
    }

    /// Re-applies every pin the user made AFTER a read began, so the older
    /// read cannot overwrite it.
    private func reconciled(_ p: QuickActionsPayload, readStartedAtEpoch start: Int) -> QuickActionsPayload {
        var out = p
        for (id, o) in pinOverrides where o.epoch > start && out.pinned != nil {
            out = out.applyingPin(id: id, pinned: o.pinned, original: o.original)
        }
        return out
    }

    func open(project: String, agent: String, profile: String) async {
        let newKey = QuickActionsCache.key(project: project, agent: agent, profile: profile)
        if newKey != key { payload = nil; selectedID = nil }
        generation += 1
        let gen = generation
        let startEpoch = pinEpoch
        self.project = project
        key = newKey
        flags = []
        if !agent.isEmpty { flags += ["--agent", agent] }
        if !profile.isEmpty { flags += ["--profile", profile] }
        note = nil
        loadError = nil
        if let hit = cache.cached(key: newKey, now: now()) {
            swapPayload(hit)
            staleLabel = nil
            // The hit is at most 20 s old, but the project may have been
            // reclassified in that window. Re-read the CLI's own cached view
            // in the background and swap if it now withholds content.
            let out = await runner(["quick", project] + flags + ["--cached", "--json"])
            guard gen == generation else { return }
            if out.unknownFlag { legacyBinary = true }
            if let c = Self.decode(out.data), Self.withholdsContent(c, comparedTo: hit) {
                cache.invalidate(project: project)
                swapPayload(reconciled(c, readStartedAtEpoch: startEpoch))
                staleLabel = quickActionsUpdatedLabel(cachedAt: c.cachedAt, now: now())
            }
            return
        }
        isLoading = true
        defer { if gen == generation { isLoading = false } }

        // Whatever is on screen from an earlier open is NOT trusted on reopen:
        // it may hold prompt text or Context that the CLI has since withheld
        // (reclassified project) or that went stale. It is replaced by the
        // cached read below, or dropped.
        var cachedPayload: QuickActionsPayload?
        if !legacyBinary {
            let out = await runner(["quick", project] + flags + ["--cached", "--json"])
            guard gen == generation else { return }
            if out.unknownFlag { legacyBinary = true }
            cachedPayload = Self.decode(out.data)
        }
        if let cached = cachedPayload {
            swapPayload(reconciled(cached, readStartedAtEpoch: startEpoch))
            staleLabel = quickActionsUpdatedLabel(cachedAt: cached.cachedAt, now: now())
        } else {
            payload = nil
            selectedID = nil
            staleLabel = nil
        }

        var out = await runner(["quick", project] + (legacyBinary ? [] : flags) + ["--json"])
        guard gen == generation else { return }
        if out.unknownFlag, !legacyBinary {
            legacyBinary = true
            out = await runner(["quick", project, "--json"])
            guard gen == generation else { return }
        }
        if let fresh = Self.decode(out.data) {
            let merged = reconciled(fresh, readStartedAtEpoch: startEpoch)
            swapPayload(merged)
            cache.store(key: newKey, payload: merged, now: now())
            staleLabel = nil
            note = nil
        } else if payload == nil {
            loadError = "Could not load quick actions."
        } else {
            note = "Couldn't refresh. Showing earlier results."
        }
    }

    /// True while only pins (or nothing) can be shown and the full call runs.
    var showsLoading: Bool {
        isLoading && (payload == nil || payload?.cache == "empty")
    }

    /// Optimistic pin toggle: update rows at once, shell to the CLI, roll
    /// back this one pin on failure (other edits made meanwhile survive). The
    /// pin carries the same --agent/--profile as the listing, so the CLI
    /// resolves the row from that cache key instead of rescanning transcripts.
    func togglePin(id: String) async {
        guard let before = payload, let current = before.isPinned(id),
              !pendingPins.contains(id), !legacyBinary else { return }
        let target = !current
        let original = before.pinned?.items.first { $0.id == id }
        pendingPins.insert(id)
        pinEpoch += 1
        pinOverrides[id] = (target, pinEpoch, original)
        let startKey = key
        swapPayload(before.applyingPin(id: id, pinned: target))
        if let p = payload { cache.update(key: startKey, payload: p) }
        let out = await runner(["quick", project, target ? "--pin" : "--unpin", id] + flags + ["--json"])
        let ok = out.data != nil
        pendingPins.remove(id)
        guard key == startKey else { return }
        if !ok {
            pinEpoch += 1
            pinOverrides[id] = (current, pinEpoch, original)
            if let p = payload {
                swapPayload(p.applyingPin(id: id, pinned: current, original: original))
                if let p2 = payload { cache.update(key: startKey, payload: p2) }
            }
            note = "Couldn't update the pin."
        }
    }
}

// MARK: - Menu state

private enum QuickActionsPhase: Equatable {
    case browsing
    case confirmingScript(QuickScriptItem)
    case running(String)
    case result(name: String, output: String, ok: Bool, exitCode: Int)
    case saving(draftSnapshot: String)
}

// MARK: - Equatable leaf row (closures excluded from equality by design)

struct QuickActionRow: View, Equatable {
    let title: String
    let subtitle: String?
    var accessory: String?
    /// nil = no pin control (old binary); otherwise the current pin state.
    var pinned: Bool? = nil
    var dimmed = false
    var pinBusy = false
    let action: () -> Void
    var onTogglePin: () -> Void = {}

    static func == (lhs: QuickActionRow, rhs: QuickActionRow) -> Bool {
        lhs.title == rhs.title && lhs.subtitle == rhs.subtitle && lhs.accessory == rhs.accessory
            && lhs.pinned == rhs.pinned && lhs.dimmed == rhs.dimmed && lhs.pinBusy == rhs.pinBusy
    }

    var body: some View {
        HStack(spacing: 6) {
            Button(action: action) {
                HStack(spacing: 6) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(title).font(.caption).lineLimit(1)
                        if let subtitle, !subtitle.isEmpty {
                            Text(subtitle).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                        }
                    }
                    Spacer(minLength: 4)
                    if let accessory {
                        Image(systemName: accessory).font(.caption2).foregroundStyle(.secondary)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(dimmed)
            if let pinned {
                Button(action: onTogglePin) {
                    Image(systemName: pinned ? "pin.fill" : "pin")
                        .font(.caption2)
                        .foregroundStyle(pinned ? Color.accentColor : Color.secondary)
                        .frame(width: 18, height: 18)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(pinBusy)
                .accessibilityLabel(pinned ? "Unpin" : "Pin")
                .help(pinned ? "Unpin" : "Pin to the top")
            }
        }
        .opacity(dimmed ? 0.5 : 1)
    }
}

// MARK: - Browsing content (standalone + fixture-drivable, so the off-
// screen snapshot harness can render it directly with realistic data
// instead of spawning the real `commandem quick` subprocess).

struct QuickActionsBrowsingView: View {
    let payload: QuickActionsPayload?
    let isLoading: Bool
    let loadError: String?
    let canSaveDraft: Bool
    /// Quiet status lines: "Updated 3m ago" and a refresh/pin failure note.
    var staleLabel: String? = nil
    var note: String? = nil
    /// True while the full call runs and only pins can be shown.
    var showsLoading: Bool = false
    var pendingPins: Set<String> = []
    var onSaveDraft: () -> Void = {}
    var onPickFrequent: (QuickFrequentItem) -> Void = { _ in }
    var onPickSaved: (QuickSavedItem) -> Void = { _ in }
    var onPickScript: (QuickScriptItem) -> Void = { _ in }
    var onPickContext: (QuickContextItem) -> Void = { _ in }
    var onPickPinned: (QuickPinnedItem) -> Void = { _ in }
    var onTogglePin: (String) -> Void = { _ in }

    /// Sections stay short on purpose: the popover is a few rows, not a
    /// scrolled document.
    static let rowCap = 6

    private var pinsEnabled: Bool { payload?.pinned != nil }
    private func pinState(_ flag: Bool?) -> Bool? { pinsEnabled ? (flag ?? false) : nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Quick Actions").font(.headline)
                Spacer()
                Button("Save draft…", action: onSaveDraft)
                    .buttonStyle(.borderless)
                    .font(.caption)
                    .disabled(!canSaveDraft)
            }
            if let line = statusLine {
                Text(line).font(.caption2).foregroundStyle(.secondary)
            }
            if isLoading, payload == nil {
                loadingRow
            } else if let loadError, payload == nil {
                Text(loadError).font(.caption).foregroundStyle(.secondary)
            } else if let payload {
                pinnedSection(payload)
                if showsLoading {
                    loadingRow
                } else {
                    sectionView(title: "Frequent", section: payload.frequent) {
                        ForEach(payload.frequent.items.prefix(Self.rowCap)) { item in
                            QuickActionRow(title: item.text, subtitle: item.reason,
                                           pinned: pinState(item.pinned),
                                           pinBusy: pendingPins.contains(item.id),
                                           action: { onPickFrequent(item) },
                                           onTogglePin: { onTogglePin(item.id) })
                        }
                    }
                    sectionView(title: "Saved", section: payload.saved) {
                        ForEach(payload.saved.items.prefix(Self.rowCap)) { item in
                            QuickActionRow(title: item.displayTitle, subtitle: item.description,
                                           accessory: item.needsInput ? "square.and.pencil" : nil,
                                           pinned: pinState(item.pinned),
                                           pinBusy: pendingPins.contains(item.id),
                                           action: { onPickSaved(item) },
                                           onTogglePin: { onTogglePin(item.id) })
                        }
                    }
                    sectionView(title: "Scripts", section: payload.scripts) {
                        ForEach(payload.scripts.items.prefix(Self.rowCap)) { item in
                            QuickActionRow(title: item.name, subtitle: item.description,
                                           accessory: item.isOutward ? "arrow.up.forward.circle" : "play.fill",
                                           pinned: pinState(item.pinned),
                                           pinBusy: pendingPins.contains(item.id),
                                           action: { onPickScript(item) },
                                           onTogglePin: { onTogglePin(item.id) })
                        }
                    }
                    sectionView(title: "Context",
                                section: payload.contextInsertable ? payload.context : QuickActionsSection(
                                    status: "empty",
                                    reason: "Context refreshes first (cached copy may be out of date).",
                                    items: [QuickContextItem]())) {
                        ForEach(payload.context.items.prefix(Self.rowCap)) { item in
                            QuickActionRow(title: item.label,
                                           subtitle: "\(item.bytes) bytes" + (item.truncated == true ? " (truncated)" : ""),
                                           action: { onPickContext(item) })
                        }
                    }
                }
            }
        }
    }

    private var statusLine: String? {
        [staleLabel, note, payload?.pinNote].compactMap { $0 }.joined(separator: " · ").nilIfEmpty
    }

    private var loadingRow: some View {
        HStack(spacing: 6) {
            ProgressView().controlSize(.small)
            Text("Loading…").font(.caption).foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private func pinnedSection(_ payload: QuickActionsPayload) -> some View {
        if let pins = payload.pinned, !pins.items.isEmpty {
            VStack(alignment: .leading, spacing: 3) {
                Text("Pinned").font(.caption).fontWeight(.semibold).foregroundStyle(.secondary)
                ForEach(pins.items.prefix(Self.rowCap)) { item in
                    QuickActionRow(title: item.title,
                                   subtitle: item.isAvailable ? item.section.capitalized : (item.reason ?? "Unavailable"),
                                   pinned: true, dimmed: !item.isAvailable,
                                   pinBusy: pendingPins.contains(item.id),
                                   action: { onPickPinned(item) },
                                   onTogglePin: { onTogglePin(item.id) })
                }
            }
        }
    }

    @ViewBuilder
    private func sectionView<Item, Content: View>(
        title: String, section: QuickActionsSection<Item>, @ViewBuilder rows: () -> Content
    ) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title).font(.caption).fontWeight(.semibold).foregroundStyle(.secondary)
            switch section.status {
            case "ok":
                rows()
            case "empty":
                Text(section.reason ?? "Nothing here yet.").font(.caption2).foregroundStyle(.secondary)
            default:
                Text(section.reason ?? "Unavailable.").font(.caption2).foregroundStyle(.secondary)
            }
        }
    }
}

private extension String {
    var nilIfEmpty: String? { isEmpty ? nil : self }
}

// MARK: - The button + popover

struct QuickActionsButton: View {
    let project: String
    let workingDir: String
    let commandemPath: String?
    @Binding var draft: String
    @Binding var composerFocusNonce: Int
    @Binding var isPresented: Bool
    var onNotice: (String) -> Void = { _ in }

    /// Chat agent and Loadout account for this composer. They key the
    /// in-memory cache and bias Frequent ranking (a boost, never a filter).
    var agent: String = ""
    var profile: String = ""

    @State private var model = QuickActionsModel()
    @State private var phase: QuickActionsPhase = .browsing
    @State private var saveDraftName = ""

    var body: some View {
        Button {
            isPresented = true
        } label: {
            Label("Quick Actions", systemImage: "bolt.fill")
                .labelStyle(.iconOnly)
                .frame(width: 30, height: 30)
                .contentShape(Rectangle())
        }
        .buttonStyle(HoverFillButtonStyle())
        .accessibilityLabel("Quick Actions")
        .help("Quick Actions — frequent messages, saved templates, scripts, and context to insert.")
        .popover(isPresented: $isPresented, arrowEdge: .top) {
            content
                .frame(width: 340)
                .padding(12)
        }
        .task(id: isPresented) {
            guard isPresented else { return }
            if phase == .browsing { await loadIfNeeded() }
        }
        .onChange(of: isPresented) { _, open in
            if !open { phase = .browsing }
        }
    }

    @ViewBuilder
    private var content: some View {
        switch phase {
        case .browsing:
            browsingView
        case .confirmingScript(let script):
            confirmScriptView(script)
        case .running(let name):
            runningView(name)
        case .result(let name, let output, let ok, let exitCode):
            resultView(name: name, output: output, ok: ok, exitCode: exitCode)
        case .saving(let snapshot):
            savingView(draftSnapshot: snapshot)
        }
    }

    // MARK: Browsing

    private var browsingView: some View {
        QuickActionsBrowsingView(
            payload: model.payload, isLoading: model.isLoading, loadError: model.loadError,
            canSaveDraft: !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
            staleLabel: model.staleLabel, note: model.note,
            showsLoading: model.showsLoading, pendingPins: model.pendingPins,
            onSaveDraft: { phase = .saving(draftSnapshot: draft) },
            onPickFrequent: { insertIntoDraft($0.text) },
            onPickSaved: { item in Task { await applySavedTemplate(item) } },
            onPickScript: { item in
                if item.isOutward {
                    phase = .confirmingScript(item)
                } else {
                    Task { await runScript(item, confirmed: false) }
                }
            },
            onPickContext: { appendContext($0) },
            onPickPinned: { pickPinned($0) },
            onTogglePin: { id in Task { await model.togglePin(id: id) } })
    }

    // MARK: Actions

    private func pickPinned(_ pin: QuickPinnedItem) {
        guard pin.isAvailable else { return }
        switch pin.section {
        case "frequent":
            insertIntoDraft(pin.text ?? pin.title)
        case "saved":
            if let item = model.payload?.saved.items.first(where: { $0.id == pin.id }) {
                Task { await applySavedTemplate(item) }
            } else {
                Task { await applySavedTemplate(QuickSavedItem(
                    name: String(pin.id.dropFirst("saved:".count)), title: pin.title, description: nil,
                    builtin: false, needsInput: pin.needsInput ?? false)) }
            }
        case "scripts":
            // Outward-ness is only known from the Scripts section; when it is
            // absent, take the confirmed path rather than guess it is safe.
            let item = model.payload?.scripts.items.first(where: { $0.id == pin.id })
                ?? QuickScriptItem(id: pin.id, name: pin.title, kind: pin.kind ?? "declared",
                                   command: pin.command, description: nil, outward: true)
            if item.isOutward { phase = .confirmingScript(item) }
            else { Task { await runScript(item, confirmed: false) } }
        default: break
        }
    }

    private func insertIntoDraft(_ text: String) {
        draft = text
        composerFocusNonce += 1
        isPresented = false
    }

    private func appendContext(_ item: QuickContextItem) {
        guard model.payload?.contextInsertable ?? true else { return }
        let block = (draft.isEmpty ? "" : draft + "\n\n") + "\(item.label):\n```\n\(item.preview)\n```\n"
        draft = block
        composerFocusNonce += 1
        isPresented = false
    }

    private func applySavedTemplate(_ item: QuickSavedItem) async {
        guard let data = await runQuick(["quick", project, "--render", item.name, "--json"]) else {
            onNotice("Could not render \"\(item.name)\".")
            return
        }
        guard let decoded = try? JSONDecoder().decode(QuickRenderResult.self, from: data) else {
            onNotice("Could not parse the rendered template.")
            return
        }
        var text = decoded.rendered
        if decoded.needsInput, let range = decoded.inputRange {
            text = quickActionsApplyInputPlaceholder(
                to: text, start: range.start, end: range.end, placeholder: "⟨fill in⟩")
        }
        insertIntoDraft(text)
    }

    private func runScript(_ item: QuickScriptItem, confirmed: Bool) async {
        phase = .running(item.name)
        var args = ["quick", project, "--run", item.id, "--json"]
        if confirmed { args.append("--yes") }
        guard let data = await runQuick(args, timeout: 130),
              let decoded = try? JSONDecoder().decode(QuickRunResult.self, from: data)
        else {
            phase = .result(name: item.name, output: "Could not run this script.", ok: false, exitCode: -1)
            return
        }
        phase = .result(name: item.name, output: decoded.result.output,
                         ok: decoded.result.error == nil && decoded.result.exitCode == 0,
                         exitCode: decoded.result.exitCode)
    }

    private func confirmScriptView(_ item: QuickScriptItem) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Run \"\(item.name)\"?").font(.headline)
            Text("This script is outward-facing (it deploys). It will run for real.")
                .font(.caption).foregroundStyle(.secondary)
            HStack {
                Button("Cancel") { phase = .browsing }
                Spacer()
                Button("Run") { Task { await runScript(item, confirmed: true) } }
                    .buttonStyle(.borderedProminent)
            }
        }
    }

    private func runningView(_ name: String) -> some View {
        HStack(spacing: 6) {
            ProgressView().controlSize(.small)
            Text("Running \(name)…").font(.caption)
        }
        .padding(.vertical, 6)
    }

    private func resultView(name: String, output: String, ok: Bool, exitCode: Int) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: ok ? "checkmark.circle.fill" : "xmark.circle.fill")
                    .foregroundStyle(ok ? StatusPalette.good : StatusPalette.bad)
                Text(ok ? "\(name) finished" : "\(name) exited \(exitCode)").font(.subheadline)
            }
            ScrollView {
                Text(output.isEmpty ? "(no output)" : output)
                    .font(.system(.caption2, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(height: 160)
            HStack {
                Button("Close") { phase = .browsing }
                Spacer()
                Button("Insert output into draft") {
                    insertOutputIntoDraft(output: output)
                }
                .disabled(output.isEmpty)
            }
        }
    }

    private func insertOutputIntoDraft(output: String) {
        let capped = String(output.prefix(4000))
        let block = (draft.isEmpty ? "" : draft + "\n\n") + "```\n\(capped)\n```\n"
        draft = block
        composerFocusNonce += 1
        isPresented = false
        phase = .browsing
    }

    private func savingView(draftSnapshot: String) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Save draft as a quick message").font(.headline)
            TextField("Name (e.g. review-diff)", text: $saveDraftName)
                .textFieldStyle(.roundedBorder)
            if !saveDraftName.isEmpty, !quickActionsIsValidSaveName(saveDraftName) {
                Text("Lowercase letters, digits, and dashes only.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            HStack {
                Button("Cancel") { phase = .browsing; saveDraftName = "" }
                Spacer()
                Button("Save") { Task { await saveDraft(text: draftSnapshot) } }
                    .buttonStyle(.borderedProminent)
                    .disabled(!quickActionsIsValidSaveName(saveDraftName))
            }
        }
    }

    private func saveDraft(text: String) async {
        let name = saveDraftName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let path = commandemPath else { return }
        let result = await CommandemExec.capture(
            commandemPath: path, ["quick", project, "--save", name, "--json"], stdin: text)
        if result.ok {
            onNotice("Saved quick message \"\(name)\".")
            QuickActionsCache.shared.invalidate(project: project)
            model.payload = nil
            saveDraftName = ""
            phase = .browsing
            await loadIfNeeded()
        } else {
            onNotice("Could not save \"\(name)\".")
        }
    }

    // MARK: Data

    private func loadIfNeeded() async {
        let path = commandemPath
        model.runner = { args in
            guard let path else { return QuickRunOutput() }
            let r = await CommandemExec.capture(commandemPath: path, args)
            guard r.ok else {
                // Only a flag the binary does not know marks an old commandem.
                let text = (r.stderr + r.output).lowercased()
                return QuickRunOutput(data: nil, unknownFlag: text.contains("unknown flag"))
            }
            return QuickRunOutput(data: r.output.data(using: .utf8))
        }
        await model.open(project: project, agent: agent, profile: profile)
    }

    /// Runs `commandem <args>` and returns stdout as Data on success, nil on
    /// a non-zero exit or missing binary. CommandemExec.capture runs the
    /// subprocess off the main thread.
    private func runQuick(_ args: [String], timeout: TimeInterval? = nil, stdin: String? = nil) async -> Data? {
        guard let commandemPath else { return nil }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args, stdin: stdin, timeout: timeout)
        guard result.ok else { return nil }
        return result.output.data(using: .utf8)
    }
}
