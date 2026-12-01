#if DEBUG
import AppKit
import Darwin
import SwiftUI

/// An opt-in, isolated native URL/scene probe. The request is checked before
/// ordinary application bootstrap; it never declares or registers a URL scheme.
@MainActor
enum WindowReuseNativeProbe {
    nonisolated static var requested: Bool {
        ProcessInfo.processInfo.environment["COMMANDEM_WINDOW_REUSE_PROBE"] != nil
            || HarnessPrefsIsolation.applicationBundle.bundleIdentifier?.hasPrefix("org.commandem.fixture.windowreuse.") == true
    }
    static var active: Bool { context != nil }
    private struct Context {
        let directory: URL
        let nonce: String
        let bundleID: String
    }
    private static var context: Context?
    private static var started = false
    private static var sequence = 0
    private static var callback = 0
    private static var openedOpposite = false
    private final class Marker {
        weak var window: NSWindow?
        weak var view: NSView?
        init(window: NSWindow, view: NSView) {
            self.window = window
            self.view = view
        }
    }
    private static var markers: [ObjectIdentifier: Marker] = [:]

    static func prepare(model: CommandemModel) {
        let env = ProcessInfo.processInfo.environment
        guard let root = env["COMMANDEM_WINDOW_REUSE_PROBE"], root.hasPrefix("/private/tmp/"),
              let nonce = env["COMMANDEM_WINDOW_REUSE_NONCE"],
              nonce.count == 32, nonce.allSatisfy({ $0.isHexDigit }),
              let bundleID = HarnessPrefsIsolation.applicationBundle.bundleIdentifier,
              bundleID == "org.commandem.fixture.windowreuse." + nonce,
              HarnessPrefsIsolation.applicationBundle.object(forInfoDictionaryKey: "WindowReuseFixtureNonce") as? String == nonce,
              HarnessPrefsIsolation.applicationBundle.object(forInfoDictionaryKey: "CFBundleURLTypes") == nil,
              HarnessPrefsIsolation.applicationBundle.object(forInfoDictionaryKey: "CFBundleDocumentTypes") == nil,
              HarnessPrefsIsolation.applicationBundle.object(forInfoDictionaryKey: "UTExportedTypeDeclarations") == nil,
              HarnessPrefsIsolation.applicationBundle.object(forInfoDictionaryKey: "UTImportedTypeDeclarations") == nil,
              HarnessPrefsIsolation.applicationBundle.bundleURL.path == root + "/WindowReuseFixture.app",
              env["COMMANDEM_HOME"] == root + "/support",
              env["COMMANDEM_SUPPORT_DIR"] == root + "/support",
              env["COMMANDEM_SOAK"] == "1",
              env["COMMANDEM_SNAPSHOT"] == nil, env["POLARIS_SNAPSHOT"] == nil,
              env["COMMANDEM_LIVE_SNAPSHOT"] == nil, env["POLARIS_LIVE_SNAPSHOT"] == nil
        else { refuse("invalid private fixture identity or isolation environment") }
        let directory = URL(fileURLWithPath: root, isDirectory: true)
        for path in [root, root + "/support"] {
            guard privateDirectoryIsCanonical(path)
            else { refuse("private fixture directory is missing, aliased, or not mode0700") }
        }
        context = Context(directory: directory, nonce: nonce, bundleID: bundleID)
        model.commandemPath = "/usr/bin/false"
        record("prepared", model: model)
    }

    static func privateDirectoryIsCanonical(_ path: String) -> Bool {
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: path),
              attrs[.type] as? FileAttributeType == .typeDirectory,
              (attrs[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              let resolved = path.withCString({ realpath($0, nil) }) else { return false }
        defer { free(resolved) }
        // Foundation rewrites /private/tmp to the system /tmp alias on macOS.
        // POSIX canonical spelling retains the real path and rejects aliases.
        return String(cString: resolved) == path
    }

    static func requireReady() {
        guard active else { refuse("probe lifecycle preceded validated bootstrap") }
    }

    static func attached(_ window: NSWindow, marker: NSView) {
        requireReady()
        let identity = ObjectIdentifier(window)
        if markers[identity] == nil {
            markers[identity] = Marker(window: window, view: marker)
        }
    }

    static func beforeURL(_ url: URL) {
        guard requested else { return }
        requireReady()
        guard let c = context, url.scheme == "commandem", url.host == "open",
              let token = url.pathComponents.dropFirst().first,
              ["first-" + c.nonce, "second-" + c.nonce].contains(token),
              url.pathComponents.count == 2, url.query == nil, url.fragment == nil
        else { refuse("unexpected URL in the private fixture") }
        callback += 1
        record("url-before", token: url.path, callback: callback)
    }

    static func afterURL(_ url: URL, model: CommandemModel) {
        guard requested else { return }
        requireReady()
        let ordinal = callback
        let token = url.path
        // SwiftUI may attach a newly created scene after delivering its URL.
        // The delayed census is an observation, not a routing replacement.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.4) {
            record("url-after", token: token, callback: ordinal, model: model)
        }
    }

    static func run(model: CommandemModel, open: @escaping () -> Void) async {
        requireReady()
        guard !started else { return }
        started = true
        let began = ProcessInfo.processInfo.systemUptime
        try? await Task.sleep(nanoseconds: 800_000_000)
        record("ready", model: model)
        while ProcessInfo.processInfo.systemUptime - began < 75 {
            guard let c = context else { refuse("lost fixture context") }
            let command = c.directory.appendingPathComponent("command.txt")
            if FileManager.default.fileExists(atPath: command.path) {
                guard let attributes = try? FileManager.default.attributesOfItem(atPath: command.path),
                      attributes[.type] as? FileAttributeType == .typeRegular,
                      (attributes[.size] as? NSNumber)?.intValue ?? 1024 < 128,
                      let value = try? String(contentsOf: command, encoding: .utf8)
                else { refuse("invalid fixture command file") }
                if value == "new-window " + c.nonce + "\n", !openedOpposite {
                    openedOpposite = true
                    open() // same SwiftUI creator as explicit New Window
                    try? await Task.sleep(nanoseconds: 800_000_000)
                    record("new-window-after", model: model)
                } else if value == "quit " + c.nonce + "\n" {
                    record("quit", model: model)
                    NSApp.terminate(nil)
                    return
                } else if value != "new-window " + c.nonce + "\n" {
                    refuse("unknown fixture command")
                }
            }
            try? await Task.sleep(nanoseconds: 100_000_000)
        }
        record("expired", model: model)
        exit(2)
    }

    private static func record(_ phase: String, token: String? = nil,
                               callback: Int? = nil, model: CommandemModel? = nil) {
        guard let c = context else { refuse("record without validated context") }
        sequence += 1
        let live = MainWindowRegistry.shared.liveWindows()
        let census: [[String: Any]] = markers.values.compactMap { marker in
            guard let window = marker.window, let view = marker.view,
                  let fixtureState = view.identifier?.rawValue,
                  !window.isReleasedWhenClosed,
                  NSApp.windows.contains(where: { $0 === window }) else { return nil }
            let frame = window.frame
            let contentID = window.contentView.map {
                String(UInt(bitPattern: Unmanaged.passUnretained($0).toOpaque()), radix: 16)
            } ?? "none"
            return ["number": window.windowNumber, "marker": fixtureState,
                    "content": contentID, "visible": window.isVisible,
                    "frame": [frame.origin.x, frame.origin.y, frame.width, frame.height]]
        }.sorted { ($0["number"] as! Int) < ($1["number"] as! Int) }
        var row: [String: Any] = [
            "schema": 1, "sequence": sequence, "phase": phase,
            "nonce": c.nonce, "bundle": c.bundleID,
            "pid": ProcessInfo.processInfo.processIdentifier,
            "uptime": ProcessInfo.processInfo.systemUptime,
            "windows": census, "registry": live.map(\.windowNumber).sorted()
        ]
        if let token { row["token"] = token }
        if let callback { row["callback"] = callback }
        if let model { row["navigation"] = model.pendingNavigation ?? "" }
        do {
            var data = try JSONSerialization.data(withJSONObject: row, options: [.sortedKeys])
            data.append(10)
            let path = c.directory.appendingPathComponent("events.jsonl")
            if !FileManager.default.fileExists(atPath: path.path) {
                guard FileManager.default.createFile(atPath: path.path, contents: nil,
                    attributes: [.posixPermissions: 0o600]) else { refuse("cannot create fixture receipt") }
            }
            guard let attributes = try? FileManager.default.attributesOfItem(atPath: path.path),
                  attributes[.type] as? FileAttributeType == .typeRegular,
                  (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o600,
                  (attributes[.referenceCount] as? NSNumber)?.intValue == 1,
                  (attributes[.size] as? NSNumber)?.intValue ?? 262_144 < 262_144
            else { refuse("invalid receipt file type, mode, links, or size") }
            let file = try FileHandle(forWritingTo: path)
            defer { try? file.close() }
            try file.seekToEnd()
            try file.write(contentsOf: data)
        } catch { refuse("fixture receipt write failed") }
    }

    private static func refuse(_ reason: String) -> Never {
        FileHandle.standardError.write(Data(("window-reuse-probe: " + reason + "\n").utf8))
        exit(78)
    }
}

struct WindowReuseNativeProbeView: View {
    let model: CommandemModel
    @Environment(\.openWindow) private var openWindow
    var body: some View {
        VStack {
            Text("Isolated native URL fixture")
            Text(model.pendingNavigation ?? "Ready")
            Button("New Window") { openWindow.requestMainWindow(because: "window-reuse-probe") }
        }
        .background(MarkerView())
        .task {
            await WindowReuseNativeProbe.run(model: model) {
                openWindow.requestMainWindow(because: "window-reuse-probe")
            }
        }
    }
    private struct MarkerView: NSViewRepresentable {
        func makeNSView(context: Context) -> NSView { MarkerNSView() }
        func updateNSView(_ nsView: NSView, context: Context) {}
        private final class MarkerNSView: NSView {
            override init(frame frameRect: NSRect) {
                super.init(frame: frameRect)
                identifier = NSUserInterfaceItemIdentifier("window-reuse-" + UUID().uuidString)
            }
            required init?(coder: NSCoder) { nil }
            override func viewDidMoveToWindow() {
                super.viewDidMoveToWindow()
                if let window {
                    MainActor.assumeIsolated {
                        window.isReleasedWhenClosed = false
                        WindowReuseNativeProbe.attached(window, marker: self)
                    }
                }
            }
        }
    }
}
#endif
