import AppKit
import Combine
import SwiftUI

// Account device linking, as the Mac app shows it.
//
// A phone signed in to the same Commandem account can ask this Mac to link it
// with no code; the Mac shows ONE confirm card and the owner clicks. All of
// the decision logic (assertion checks, nonce, key proof, scopes, the
// local setting) lives in the Go binary (`commandem link`); this file renders
// and shells it. The Mac stays the authority: nothing here sends policy,
// rules or approvals anywhere, and the toggle is a local setting that is off
// until the owner turns it on.

struct DeviceLinkPending: Equatable, Identifiable {
    let id: String
    let name: String
    let fingerprint: String
    /// The device key's full thumbprint. Dismissals are keyed by it, so a new
    /// request from the same key does not bring a closed panel back.
    var thumbprint: String = ""
    /// Commandem changed the name the phone sent (stacked marks, hidden
    /// characters, length); the card says so.
    var nameAltered: Bool = false

    var dismissKey: String { thumbprint.isEmpty ? fingerprint : thumbprint }
}

/// Which requests the floating panel still offers. Closing the panel is not a
/// decision; it hides that DEVICE KEY, not one request id.
struct DeviceLinkDismissals {
    private var keys: Set<String> = []
    mutating func dismiss(_ request: DeviceLinkPending) { keys.insert(request.dismissKey) }
    func open(_ pending: [DeviceLinkPending]) -> [DeviceLinkPending] { pending.filter { !keys.contains($0.dismissKey) } }
}

@MainActor
protocol DeviceLinkCLI {
    func run(_ args: [String]) async -> (ok: Bool, output: String)
}

struct CommandemDeviceLinkCLI: DeviceLinkCLI {
    func run(_ args: [String]) async -> (ok: Bool, output: String) {
        let r = await CommandemExec.capture(commandemPath: CommandemExec.commandemBinaryPath(), ["link"] + args, timeout: 20)
        return (r.ok, r.ok ? r.output : r.combined)
    }
}

@MainActor
final class DeviceLinkModel: ObservableObject {
    @Published private(set) var enabled = false
    @Published private(set) var pending: [DeviceLinkPending] = []
    @Published private(set) var problem: String?
    @Published private(set) var working = false
    /// How long a card ignores clicks after it appears. Snapshots use 0.
    private(set) var cardArmDelay: TimeInterval = 1.0

    private let cli: DeviceLinkCLI
    private let account: CommandemAccountModel
    private let macName: () -> String

    static let shared = DeviceLinkModel(account: .shared, cli: CommandemDeviceLinkCLI())

    init(account: CommandemAccountModel, cli: DeviceLinkCLI,
         macName: @escaping () -> String = { Host.current().localizedName ?? "This Mac" }) {
        self.account = account
        self.cli = cli
        self.macName = macName
        // Signing out of the account ends linking at once on this Mac.
        account.onSignedOut = { [weak self] in
            guard let self else { return }
            Task { await self.accountSignedOut() }
        }
    }

    /// Snapshot fixtures: fixed values, no process.
    convenience init(fixtureEnabled: Bool, pending: [DeviceLinkPending] = []) {
        self.init(account: CommandemAccountModel(fixture: .signedOut), cli: UnavailableLinkCLI())
        enabled = fixtureEnabled
        cardArmDelay = 0
        self.pending = pending
    }

    private struct Status: Decodable {
        struct Link: Decodable {
            let enabled: Bool
            let macDeviceId: String
            enum CodingKeys: String, CodingKey { case enabled; case macDeviceId = "mac_device_id" }
        }
        let link: Link
    }

    private struct Pending: Decodable {
        struct Request: Decodable {
            let id: String; let name: String; let fingerprint: String
            let thumbprint: String?; let nameAltered: Bool?
            enum CodingKeys: String, CodingKey { case id, name, fingerprint, thumbprint; case nameAltered = "name_altered" }
        }
        let requests: [Request]
    }

    private struct Keygen: Decodable {
        struct Key: Decodable {
            let name: String
            let publicKey: String
            let proof: String
            enum CodingKeys: String, CodingKey { case name, proof; case publicKey = "public_key" }
        }
        let key: Key
    }

    /// Reads the local setting, and the waiting cards when it is on.
    func refresh() async {
        let status = await cli.run(["status", "--json"])
        guard status.ok, let parsed = try? JSONDecoder().decode(Status.self, from: Data(status.output.utf8)) else { return }
        enabled = parsed.link.enabled
        guard enabled else {
            pending = []
            return
        }
        let waiting = await cli.run(["pending", "--json"])
        if waiting.ok, let parsed = try? JSONDecoder().decode(Pending.self, from: Data(waiting.output.utf8)) {
            let next = parsed.requests.map { DeviceLinkPending(id: $0.id, name: $0.name, fingerprint: $0.fingerprint, thumbprint: $0.thumbprint ?? "", nameAltered: $0.nameAltered ?? false) }
            if next != pending { pending = next }
        }
    }

    /// The toggle. Turning it on registers this Mac's key with the account
    /// service and records the setting; turning it off clears the setting
    /// and forgets this Mac at the service.
    func setEnabled(_ on: Bool) async {
        problem = nil
        working = true
        defer { working = false }
        if on {
            guard case .signedIn(let identity) = account.state, let origin = account.serviceOrigin else {
                problem = "Sign in to your Commandem account first."
                return
            }
            let name = macName()
            let made = await cli.run(["keygen", "--account-id", identity.id, "--name", name, "--role", "mac", "--json"])
            guard made.ok, let key = try? JSONDecoder().decode(Keygen.self, from: Data(made.output.utf8)),
                  let deviceID = await account.registerDevice(role: "mac", name: key.key.name, publicKey: key.key.publicKey, proof: key.key.proof) else {
                problem = "Could not register this Mac with your account. Linking stays off."
                return
            }
            let set = await cli.run(["config", "--enable", "--service-url", origin, "--account-id", identity.id, "--mac-device-id", deviceID])
            guard set.ok else {
                problem = "Could not save the setting. Linking stays off."
                return
            }
            await refresh()
        } else {
            let status = await cli.run(["status", "--json"])
            let macID = (try? JSONDecoder().decode(Status.self, from: Data(status.output.utf8)))?.link.macDeviceId ?? ""
            let off = await cli.run(["config", "--disable", "--sign-out"])
            guard off.ok else {
                problem = "Could not save the setting."
                return
            }
            enabled = false
            pending = []
            if !macID.isEmpty { await account.removeDevice(id: macID) }
        }
    }

    func allow(_ request: DeviceLinkPending, dispatch: Bool) async {
        problem = nil
        let r = await cli.run(["allow", request.id] + (dispatch ? ["--scope", "dispatch"] : []))
        if !r.ok { problem = "That request is no longer waiting." }
        await refresh()
    }

    func deny(_ request: DeviceLinkPending) async {
        problem = nil
        _ = await cli.run(["deny", request.id])
        await refresh()
    }

    /// Account sign-out or deletion: forget the account locally and turn
    /// linking off, so a later sign-in starts from an honest, visible "off".
    func accountSignedOut() async {
        _ = await cli.run(["config", "--disable", "--sign-out"])
        pending = []
        await refresh()
    }
}

private struct UnavailableLinkCLI: DeviceLinkCLI {
    func run(_ args: [String]) async -> (ok: Bool, output: String) { (false, "") }
}

/// The one-click card. The same view is shown in a floating panel when a phone
/// asks and in the account settings.
struct DeviceLinkConfirmCard: View {
    let request: DeviceLinkPending
    let onAllow: (Bool) -> Void
    let onDeny: () -> Void
    /// Buttons ignore clicks for this long after the card appears or its
    /// content changes, so a click aimed at one request cannot land on another.
    let armDelay: TimeInterval
    @State private var armed: Bool

    init(request: DeviceLinkPending, armDelay: TimeInterval = 1.0, onAllow: @escaping (Bool) -> Void, onDeny: @escaping () -> Void) {
        self.request = request
        self.armDelay = armDelay
        self.onAllow = onAllow
        self.onDeny = onDeny
        _armed = State(initialValue: armDelay <= 0)
    }

    static let alteredHint = "Name changed by Commandem: the phone sent characters that cannot be shown safely."

    static func title(_ name: String) -> String { "Link this phone (\(name))?" }
    static let explain = "It is signed in to your Commandem account and asked to link with this Mac. Check that the key matches the one your phone shows."
    static let scopes = "Allow gives read access: status and activity. Dispatch also lets it start and stop work, still within this Mac's limits."

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label(Self.title(request.name), systemImage: "iphone.badge.checkmark").font(.headline)
                .fixedSize(horizontal: false, vertical: true)
            Text(Self.explain).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if request.nameAltered {
                Label(Self.alteredHint, systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: 6) {
                Text("Key").font(.caption).foregroundStyle(.secondary)
                Text(request.fingerprint).font(.system(.callout, design: .monospaced)).textSelection(.enabled)
            }
            HStack(spacing: 8) {
                Button("Allow") { onAllow(false) }.buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
                Button("Allow and let it dispatch") { onAllow(true) }
                Button("Deny", role: .destructive) { onDeny() }.keyboardShortcut(.cancelAction)
            }
            .disabled(!armed)
            Text(Self.scopes).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
        .task(id: request) {
            guard armDelay > 0 else { return }
            armed = false
            try? await Task.sleep(nanoseconds: UInt64(armDelay * 1_000_000_000))
            if !Task.isCancelled { armed = true }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 10).fill(Color.accentColor.opacity(0.10)))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(Color.accentColor.opacity(0.35)))
    }
}

/// The setting, shown under the account email when signed in.
struct DeviceLinkSettingsRow: View {
    @ObservedObject var model: DeviceLinkModel

    static let label = "Link my devices through my Commandem account"
    static let detail = "Off by default. A phone signed in to this account asks here, and you confirm each new device with one click, no code. Your rules, limits and approvals stay on this Mac. Code pairing still works."

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Toggle(isOn: Binding(get: { model.enabled }, set: { on in Task { await model.setEnabled(on) } })) {
                Text(Self.label).font(.callout.weight(.medium))
            }
            .disabled(model.working)
            Text(Self.detail).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if let problem = model.problem {
                Label(problem, systemImage: "exclamationmark.triangle").font(.caption).foregroundStyle(.orange)
            }
            ForEach(model.pending) { request in
                DeviceLinkConfirmCard(request: request, armDelay: model.cardArmDelay,
                                      onAllow: { dispatch in Task { await model.allow(request, dispatch: dispatch) } },
                                      onDeny: { Task { await model.deny(request) } })
            }
        }
        .task { await model.refresh() }
    }
}

/// Keeps the card in front of the owner without opening settings: a small
/// floating panel that appears when a request is waiting, never takes focus,
/// and goes away when the last request is answered or times out.
@MainActor
final class DeviceLinkWatcher {
    static let shared = DeviceLinkWatcher(model: .shared)
    private let model: DeviceLinkModel
    private var panel: NSPanel?
    private var dismissals = DeviceLinkDismissals()
    private var shown: DeviceLinkPending?
    private var watching: Task<Void, Never>?
    private var subscription: AnyCancellable?

    init(model: DeviceLinkModel) { self.model = model }

    static func start() {
        guard CommandemAccountModel.shared.isAvailable else { return }
        shared.begin()
    }

    private func begin() {
        guard watching == nil else { return }
        subscription = model.$pending.receive(on: RunLoop.main).sink { [weak self] _ in self?.sync() }
        watching = Task { [model] in
            var ticks = 0
            while !Task.isCancelled {
                // Waiting cards need a quick look; the setting only a slow one.
                if model.enabled || ticks % 20 == 0 { await model.refresh() }
                ticks += 1
                try? await Task.sleep(nanoseconds: 3_000_000_000)
            }
        }
    }

    private func sync() {
        let open = dismissals.open(model.pending)
        guard let first = open.first else {
            panel?.orderOut(nil)
            panel = nil
            shown = nil
            return
        }
        // Same card already on screen: leave it (and its click delay) alone.
        if panel != nil, shown == first { return }
        shown = first
        let card = DeviceLinkConfirmCard(request: first,
            onAllow: { [model] dispatch in Task { await model.allow(first, dispatch: dispatch) } },
            onDeny: { [model] in Task { await model.deny(first) } })
            .padding(12).frame(width: 440)
        let host = NSHostingView(rootView: card)
        host.frame.size = host.fittingSize
        let target = panel ?? NSPanel(contentRect: NSRect(origin: .zero, size: host.fittingSize),
                                      styleMask: [.titled, .closable, .utilityWindow], backing: .buffered, defer: false)
        target.title = "Link a phone"
        target.contentView = host
        target.setContentSize(host.fittingSize)
        target.level = .floating
        target.hidesOnDeactivate = false
        target.isReleasedWhenClosed = false
        target.delegate = PanelCloseTracker.shared
        PanelCloseTracker.shared.onClose = { [weak self] in
            // Closing the panel is not a decision: the request keeps waiting
            // in settings until it times out, but the panel does not return.
            self?.dismissals.dismiss(first)
            self?.panel = nil
            self?.shown = nil
        }
        if panel == nil {
            panel = target
            target.center()
        }
        target.requestFocus(.orderFrontRegardless, because: "device-link")
    }
}

private final class PanelCloseTracker: NSObject, NSWindowDelegate {
    static let shared = PanelCloseTracker()
    var onClose: (() -> Void)?
    func windowWillClose(_ notification: Notification) { onClose?() }
}
