import AppKit
import Darwin
import Foundation
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Owned synthetic store routing only. No omission mount or shared value/domain
// query: the nil-hook healthy control contains no AppStorage property.
@MainActor
final class ChatComposerOwnedPreferencesWitnessTests: XCTestCase {
    private enum Invalid: Error { case admission, state }
    private struct Admission {
        let root: URL
        init() throws {
            let env = ProcessInfo.processInfo.environment
            guard let raw = env["COMMANDEM_LIMIT_RESUME_ASSEMBLED_ROOT"] else {
                throw XCTSkip("opt-in owned limit-resume assembled-window capture")
            }
            root = URL(fileURLWithPath: raw).standardizedFileURL
            func checked(_ url: URL, type: FileAttributeType, mode: UInt16) throws {
                let a = try FileManager.default.attributesOfItem(atPath: url.path)
                guard url.path == url.resolvingSymlinksInPath().path,
                      a[.type] as? FileAttributeType == type,
                      (a[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
                      (a[.posixPermissions] as? NSNumber)?.uint16Value == mode else { throw Invalid.admission }
            }
            let home = root.appendingPathComponent("home")
            let support = root.appendingPathComponent("state/commandem")
            for url in [root, home, support, root.appendingPathComponent("captures")] {
                try checked(url, type: .typeDirectory, mode: 0o700)
            }
            // Diagnostic only: classify raw strings without resolving/statting
            // either returned home. The original admission guard stays below.
            let nsHome = NSHomeDirectory()
            let fmHome = FileManager.default.homeDirectoryForCurrentUser.path
            let privateVarTmp = home.path.hasPrefix("/private/var/tmp/")
            let knownVarTmpAlias = privateVarTmp ? String(home.path.dropFirst("/private".count)) : ""
            let flags: [String: Bool] = [
                "env_home_exact": env["HOME"] == home.path,
                "env_cffixed_home_exact": env["CFFIXED_USER_HOME"] == home.path,
                "ns_home_exact": nsHome == home.path,
                "fm_home_exact": fmHome == home.path,
                "expected_home_private_var_tmp": privateVarTmp,
                "ns_home_known_var_tmp_alias": privateVarTmp && nsHome == knownVarTmpAlias,
                "fm_home_known_var_tmp_alias": privateVarTmp && fmHome == knownVarTmpAlias,
                "raw_root_private_var_tmp": raw.hasPrefix("/private/var/tmp/"),
                "url_root_known_var_tmp_alias_of_raw": raw.hasPrefix("/private/var/tmp/")
                    && root.path == String(raw.dropFirst("/private".count)),
                "env_owned_paths_match_restored_private_prefix": root.path.hasPrefix("/var/tmp/")
                    && env["HOME"] == "/private" + home.path
                    && env["CFFIXED_USER_HOME"] == "/private" + home.path
                    && ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
                        .allSatisfy({ env[$0] == "/private" + support.path }),
                "commandem_home_exact": env["COMMANDEM_HOME"] == support.path,
                "polaris_home_exact": env["POLARIS_HOME"] == support.path,
                "commandem_support_exact": env["COMMANDEM_SUPPORT_DIR"] == support.path,
                "polaris_support_exact": env["POLARIS_SUPPORT_DIR"] == support.path,
                "all_support_aliases_exact": ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
                    .allSatisfy({ env[$0] == support.path }),
                "claude_bin_false": env["COMMANDEM_CLAUDE_BIN"] == "/usr/bin/false",
                "codex_bin_false": env["COMMANDEM_CODEX_BIN"] == "/usr/bin/false",
                "gemini_bin_false": env["COMMANDEM_GEMINI_BIN"] == "/usr/bin/false",
                "all_provider_bins_false": ["COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"]
                    .allSatisfy({ env[$0] == "/usr/bin/false" }),
                "agent_run_empty_or_absent": env["COMMANDEM_AGENT_RUN"]?.isEmpty != false,
                "plugin_empty_or_absent": env["COMMANDEM_PLUGIN"]?.isEmpty != false,
                "commandem_isolate_absent": env["COMMANDEM_ISOLATE_COMPOSER"] == nil,
                "polaris_isolate_absent": env["POLARIS_ISOLATE_COMPOSER"] == nil
            ]
            let categories = flags.keys.sorted().map { "\($0)=\(flags[$0]!)" }.joined(separator: " ")
            print("LIMIT_RESUME_ADMISSION " + categories)
            guard env["HOME"] == home.path, env["CFFIXED_USER_HOME"] == home.path,
                  NSHomeDirectory() == home.path,
                  FileManager.default.homeDirectoryForCurrentUser.path == home.path,
                  ["COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]
                    .allSatisfy({ env[$0] == support.path }),
                  ["COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"]
                    .allSatisfy({ env[$0] == "/usr/bin/false" }),
                  env["COMMANDEM_AGENT_RUN"]?.isEmpty != false,
                  env["COMMANDEM_PLUGIN"]?.isEmpty != false,
                  env["COMMANDEM_ISOLATE_COMPOSER"] == nil,
                  env["POLARIS_ISOLATE_COMPOSER"] == nil else { throw Invalid.admission }
            let marker = root.appendingPathComponent("LIMIT_RESUME_ASSEMBLED_ADMISSION")
            try checked(marker, type: .typeRegular, mode: 0o600)
            guard try String(contentsOf: marker, encoding: .utf8)
                == "synthetic-owned-pane-settings-capture-only\n" else { throw Invalid.admission }
        }
    }

    private final class Observations {
        var values: [String: Bool] = [:]
        var removed = Set<String>()
        var hookCorrectDuringRemoval = true
    }
    private struct Leaf: View {
        @AppStorage("commandem.synthetic.composerOwnedPreferencesWitness") private var value = false
        let name: String
        let observations: Observations
        let owned: UserDefaults
        var body: some View {
            Text("Owned synthetic preference witness")
                .onAppear { observations.values[name] = value }
                .onDisappear {
                    observations.removed.insert(name)
                    observations.hookCorrectDuringRemoval = observations.hookCorrectDuringRemoval
                        && TestPrefsOverride.active === owned
                }
        }
    }
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ proposed: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -20000, y: -20000), size: proposed.size)
        }
    }
    private func mount(_ content: AnyView) -> (NSHostingView<AnyView>, OffscreenWindow) {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: content)
        host.frame = NSRect(x: 0, y: 0, width: 440, height: 240)
        let window = OffscreenWindow(contentRect: NSRect(x: -20000, y: -20000, width: 440, height: 240),
                                     styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.isRestorable = false
        window.contentView = host
        window.setIsVisible(true)
        host.layoutSubtreeIfNeeded()
        return (host, window)
    }
    private func barrier(_ host: NSView) async {
        host.layoutSubtreeIfNeeded()
        await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
            DispatchQueue.main.async { continuation.resume() }
        }
        host.layoutSubtreeIfNeeded()
    }
    private func unmount(_ host: NSHostingView<AnyView>, _ window: NSWindow) async {
        host.rootView = AnyView(EmptyView())
        await barrier(host)
        window.orderOut(nil)
        window.contentView = nil
        window.close()
        // Native teardown has finished; do not lay out a detached host.
        await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
            DispatchQueue.main.async { continuation.resume() }
        }
    }

    func testNestedHostsReadOnlyTheExplicitOwnedHookStore() async throws {
        let admission = try Admission() // Before either preferences or AppKit.
        let root = admission.root.appendingPathComponent("prefs-witness-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let a = try AppTestDriverOwnedPreferences(root: root.appendingPathComponent("A"))
        let b = try AppTestDriverOwnedPreferences(root: root.appendingPathComponent("B"))
        let key = "commandem.synthetic.composerOwnedPreferencesWitness"
        a.defaults.set(true, forKey: key)
        b.defaults.set(false, forKey: key)
        try a.installHook()
        let observations = Observations()
        let content = AnyView(IsolatedHost(key: "owned-outer") {
            VStack {
                Leaf(name: "outer", observations: observations, owned: a.defaults)
                IsolatedHost(key: "owned-inner") {
                    Leaf(name: "inner", observations: observations, owned: a.defaults)
                        .defaultAppStorage(TestPrefsOverride.defaults)
                }.frame(height: 80)
            }.defaultAppStorage(TestPrefsOverride.defaults)
        }.frame(width: 440, height: 240).defaultAppStorage(b.defaults))
        let (host, window) = mount(content)
        await barrier(host)
        XCTAssertEqual(observations.values, ["outer": true, "inner": true],
                       "Both actual nested hosts must read A despite the outer B decoy")
        XCTAssertTrue(a.defaults.bool(forKey: key))
        XCTAssertFalse(b.defaults.bool(forKey: key))
        await unmount(host, window)
        let retired = observations.removed == Set(["outer", "inner"])
            && observations.hookCorrectDuringRemoval && TestPrefsOverride.active === a.defaults
            && !window.isVisible && window.contentView == nil
        XCTAssertTrue(retired, "Owned hook must survive actual leaf removal and closed native window")
        guard retired else { throw Invalid.state } // Retain owned hook/domains on uncertainty.
        XCTAssertTrue(a.restoreHookAfterCleanup())
        XCTAssertTrue(a.removeOwnedDomainAfterCleanup(writersJoined: true, windowsClosed: true))
        XCTAssertTrue(b.removeOwnedDomainAfterCleanup(writersJoined: true, windowsClosed: true))
        // Leaves perform synchronous reads only; neither creates tasks/writers.
    }

    func testNilHookDoesNotPreventOrdinaryHostContent() async throws {
        _ = try Admission() // No synthetic or shared preference value is queried.
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = nil
        let observations = Observations()
        let content = AnyView(IsolatedHost(key: "nil-hook-healthy") {
            // Obtaining the default store for the modifier does not read a key.
            // A plain Text leaf deliberately has no AppStorage property.
            Text("Ordinary nil-hook host content")
                .onAppear { observations.values["plain"] = true }
                .onDisappear { observations.removed.insert("plain") }
                .defaultAppStorage(TestPrefsOverride.defaults)
        }.frame(width: 440, height: 240))
        let (host, window) = mount(content)
        await barrier(host)
        XCTAssertEqual(observations.values, ["plain": true])
        await unmount(host, window)
        let retired = observations.removed == Set(["plain"]) && !window.isVisible && window.contentView == nil
            && TestPrefsOverride.active == nil
        XCTAssertTrue(retired, "Nil-hook control must unmount before restoring the prior hook")
        guard retired else { throw Invalid.state }
        TestPrefsOverride.active = previous
    }
}
