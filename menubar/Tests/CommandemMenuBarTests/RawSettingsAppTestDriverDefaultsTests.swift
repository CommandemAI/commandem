// External supported-suite component calibration. UNCOMPILED / UNRUN.
// Synthetic SwiftUI root/sheet only; no real Settings lifecycle claim.
#if DEBUG
import AppKit
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class RawSettingsAppTestDriverDefaultsTests: XCTestCase {
    private func freshRoot() -> URL {
        URL(fileURLWithPath: "/synthetic/raw-driver/" + UUID().uuidString, isDirectory: true)
    }
    private func fresh() throws -> AppTestDriverOwnedPreferences {
        try AppTestDriverOwnedPreferences(root: freshRoot())
    }
    private func seed(_ store: AppTestDriverOwnedPreferences, _ name: String) {
        store.defaults.set(name, forKey: AgentIdentityPrefs.key)
    }
    private func remove(_ store: AppTestDriverOwnedPreferences) {
        XCTAssertTrue(store.removeOwnedDomainAfterCleanup(writersJoined: true, windowsClosed: true))
    }
    private func json(_ name: String) throws -> Data {
        try JSONSerialization.data(withJSONObject: ["settings": ["agent_name": name]])
    }
    private func adopt(into defaults: UserDefaults) throws {
        try PrefsSync().adoptSavedSettingsJSON(json("First"), previousJSON: json("Initial"), defaults: defaults)
    }

    @MainActor
    private final class Presentation: ObservableObject { @Published var presented = false }
    @MainActor
    private final class Observations {
        var root: String?, sheet: String?
        var rootIDs = Set<UUID>(), sheetIDs = Set<UUID>()
        func record(_ kind: String, _ value: String, _ id: UUID) {
            if kind == "root" { root = value; rootIDs.insert(id) }
            else { sheet = value; sheetIDs.insert(id) }
        }
        func matches(_ wanted: String) -> Bool { root == wanted && sheet == wanted }
    }
    @MainActor
    private struct SheetWitness: View {
        @AppStorage("commandem.agentName") private var name = ""
        @State private var identity = UUID()
        let observations: Observations
        var body: some View {
            Text(name).frame(width: 240, height: 100)
                .onAppear { observations.record("sheet", name, identity) }
                .onChange(of: name) { _, next in observations.record("sheet", next, identity) }
        }
    }
    @MainActor
    private struct ComponentRoot: View {
        @AppStorage("commandem.agentName") private var name = ""
        @State private var identity = UUID()
        @ObservedObject var presentation: Presentation
        let observations: Observations
        var body: some View {
            Text(name).frame(width: 300, height: 180)
                .onAppear { observations.record("root", name, identity) }
                .onChange(of: name) { _, next in observations.record("root", next, identity) }
                .sheet(isPresented: $presentation.presented) { SheetWitness(observations: observations) }
        }
    }
    @MainActor
    private final class Mounted {
        let presentation = Presentation(), observations = Observations()
        let window: NSWindow
        let host: NSHostingView<AnyView>
        init(target: UserDefaults?, outerDecoy: UserDefaults) {
            _ = NSApplication.shared
            let component = ComponentRoot(presentation: presentation, observations: observations)
            // An omitted inner store remains under this OWNED decoy.
            let inner: AnyView
            if let target { inner = AnyView(component.defaultAppStorage(target)) }
            else { inner = AnyView(component) }
            host = NSHostingView(rootView: AnyView(inner.defaultAppStorage(outerDecoy)))
            window = NSWindow(contentRect: NSRect(x: -20000, y: -20000, width: 300, height: 180),
                              styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.isRestorable = false
            window.contentView = host; window.setIsVisible(true)
        }
        func close() {
            presentation.presented = false
            if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil); sheet.close() }
            window.contentView = nil; window.orderOut(nil); window.close()
        }
    }
    private func observe(_ predicate: () -> Bool) -> Bool {
        let deadline = Date().addingTimeInterval(1)
        while !predicate(), Date() < deadline {
            RunLoop.current.run(until: min(deadline, Date().addingTimeInterval(0.01)))
        }
        return predicate()
    }
    private func mount(_ a: AppTestDriverOwnedPreferences?, decoy b: AppTestDriverOwnedPreferences,
                       expected: String) throws -> Mounted {
        let m = Mounted(target: a?.defaults, outerDecoy: b.defaults)
        guard observe({ m.observations.root == expected }) else {
            m.close(); throw Calibration.rootNotObserved
        }
        m.presentation.presented = true
        guard observe({ m.observations.matches(expected) && m.window.attachedSheet != nil }) else {
            m.close(); throw Calibration.sheetNotObserved
        }
        return m
    }
    private enum Calibration: Error { case rootNotObserved, sheetNotObserved }

    func testOwnedSuiteNameIsDeterministicAndFresh() throws {
        let root = freshRoot(), a = try AppTestDriverOwnedPreferences(root: root)
        defer { remove(a) }
        XCTAssertEqual(a.suiteName, AppTestDriverOwnedPreferences.suiteName(root: root))
        XCTAssertTrue(a.suiteName.hasPrefix("commandem.debug.raw-driver."))
        XCTAssertEqual(a.suiteName.count, "commandem.debug.raw-driver.".count + 64)
        XCTAssertTrue(a.initialDomainAbsent)
        seed(a, "Initial")
        XCTAssertEqual(a.defaults.persistentDomain(forName: a.suiteName)?[AgentIdentityPrefs.key] as? String, "Initial")
    }
    func testPreexistingOwnedDomainRefusesWithoutRemoval() throws {
        let root = freshRoot(), a = try AppTestDriverOwnedPreferences(root: root)
        defer { remove(a) }
        seed(a, "Sentinel")
        let before = a.defaults.persistentDomain(forName: a.suiteName) as NSDictionary?
        XCTAssertThrowsError(try AppTestDriverOwnedPreferences(root: root)) { error in
            XCTAssertTrue(error is AppTestDriverOwnedPreferences.Refusal)
        }
        XCTAssertEqual(a.defaults.persistentDomain(forName: a.suiteName) as NSDictionary?, before)
    }
    func testHookRestoresExactPriorOwnedStore() throws {
        let a = try fresh(), b = try fresh(), prior = TestPrefsOverride.active
        defer { TestPrefsOverride.active = prior; remove(a); remove(b) }
        seed(a, "Initial"); seed(b, "Decoy")
        TestPrefsOverride.active = b.defaults
        try a.installHook()
        XCTAssertTrue(TestPrefsOverride.active === a.defaults)
        XCTAssertEqual(AgentIdentityPrefs.name, "Initial")
        XCTAssertTrue(a.restoreHookAfterCleanup())
        XCTAssertTrue(TestPrefsOverride.active === b.defaults)
        XCTAssertEqual(AgentIdentityPrefs.name, "Decoy")
    }
    func testForeignHookIsNotClobbered() throws {
        let a = try fresh(), b = try fresh(), prior = TestPrefsOverride.active
        defer { TestPrefsOverride.active = prior; remove(b) }
        TestPrefsOverride.active = b.defaults
        try a.installHook()
        TestPrefsOverride.active = b.defaults
        XCTAssertFalse(a.restoreHookAfterCleanup())
        XCTAssertTrue(TestPrefsOverride.active === b.defaults)
        // Not restored => helper refuses deletion; explicit recovery is ONLY
        // our two owned fixtures, never a production/default domain.
        XCTAssertFalse(a.removeOwnedDomainAfterCleanup(writersJoined: true, windowsClosed: true))
        TestPrefsOverride.active = a.defaults
        XCTAssertTrue(a.restoreHookAfterCleanup()); remove(a)
    }
    func testComponentRootAndSheetObserveRealSavedAdoption() throws {
        let a = try fresh(), b = try fresh(), prior = TestPrefsOverride.active
        seed(a, "Initial"); seed(b, "Decoy"); TestPrefsOverride.active = b.defaults
        try a.installHook()
        let m: Mounted
        do { m = try mount(a, decoy: b, expected: "Initial") }
        catch { _ = a.restoreHookAfterCleanup(); TestPrefsOverride.active = prior; remove(a); remove(b); throw error }
        defer { m.close(); XCTAssertTrue(a.restoreHookAfterCleanup()); TestPrefsOverride.active = prior; remove(a); remove(b) }
        let rootIDs = m.observations.rootIDs, sheetIDs = m.observations.sheetIDs
        XCTAssertEqual(AgentIdentityPrefs.name, "Initial")
        try adopt(into: a.defaults)
        XCTAssertTrue(observe { m.observations.matches("First") }, "INSTRUMENT_INVALID: normal AppStorage update was not observed")
        XCTAssertEqual(m.observations.rootIDs, rootIDs); XCTAssertEqual(m.observations.sheetIDs, sheetIDs)
        XCTAssertEqual(rootIDs.count, 1); XCTAssertEqual(sheetIDs.count, 1)
        XCTAssertEqual(AgentIdentityPrefs.name, "First")
        XCTAssertEqual(b.defaults.string(forKey: AgentIdentityPrefs.key), "Decoy")
    }
    func testOmittedInnerStoreObservesOwnedDecoy() throws {
        let a = try fresh(), b = try fresh(), prior = TestPrefsOverride.active
        seed(a, "Initial"); seed(b, "Decoy"); TestPrefsOverride.active = b.defaults
        defer { TestPrefsOverride.active = prior; remove(a); remove(b) }
        let m = try mount(nil, decoy: b, expected: "Decoy"); defer { m.close() }
        XCTAssertFalse(m.observations.matches("Initial")); XCTAssertTrue(m.observations.matches("Decoy"))
        XCTAssertEqual(AgentIdentityPrefs.name, "Decoy")
    }
    func testWrongExplicitAdopterLeavesTargetViewsUnchanged() throws {
        let a = try fresh(), b = try fresh(), prior = TestPrefsOverride.active
        seed(a, "Initial"); seed(b, "Decoy"); TestPrefsOverride.active = b.defaults
        defer { TestPrefsOverride.active = prior; remove(a); remove(b) }
        let m = try mount(a, decoy: b, expected: "Initial"); defer { m.close() }
        try adopt(into: b.defaults)
        XCTAssertEqual(b.defaults.string(forKey: AgentIdentityPrefs.key), "First")
        XCTAssertEqual(a.defaults.string(forKey: AgentIdentityPrefs.key), "Initial")
        // Inverted observation uses the same one-second component budget;
        // cached Initial immediately after the write cannot qualify this opposite.
        XCTAssertFalse(observe { m.observations.root != "Initial" || m.observations.sheet != "Initial" })
        XCTAssertFalse(m.observations.matches("First")); XCTAssertTrue(m.observations.matches("Initial"))
    }
    func testWrongHookReadsOwnedDecoy() throws {
        let a = try fresh(), b = try fresh(), prior = TestPrefsOverride.active
        seed(a, "Initial"); seed(b, "Decoy"); TestPrefsOverride.active = b.defaults
        defer { TestPrefsOverride.active = prior; remove(a); remove(b) }
        let m = try mount(a, decoy: b, expected: "Initial"); defer { m.close() }
        XCTAssertTrue(m.observations.matches("Initial"))
        XCTAssertFalse(AgentIdentityPrefs.name == "Initial"); XCTAssertEqual(AgentIdentityPrefs.name, "Decoy")
    }
}
#endif
