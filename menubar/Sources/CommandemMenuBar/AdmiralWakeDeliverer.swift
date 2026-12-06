import Foundation

// Delivery of the Lookout's wakes into the Admiral tab (Mission m-dba62cfd,
// design slice S8). Go owns the truth: wakes live in <support>/admiral/
// wakes.jsonl, the cursor (`delivered_seq`) and the owner's switch live in
// state.json, and `commandem admiral deliver|wakes|ack` is the only way this
// file touches them. The app never stores a cursor or the switch in
// preferences, so a relaunch cannot deliver a wake twice.
//
// Each poll: read the switch (cheap), and when a wake is newer than the cursor
// and the Lookout is not paused and the switch is on, send each wake to the
// Admiral chat in order. The cursor advances (`admiral ack`) only after the
// chat accepted the message. One failed send opens the tab and retries once;
// a second failure leaves the wake undelivered, names the reason in the tab
// header and stops, so order is kept and the next poll tries again.
//
// Everything slow runs through the injected async runner (a subprocess, off
// the main thread); the main actor only decodes small JSON and publishes.

struct AdmiralWake: Equatable {
    let seq: Int
    let escalations: [AdmiralEscalation]
    let coalesced: Int
}

struct AdmiralDeliverState: Equatable {
    var on: Bool
    var state: String
    var seq: Int
    var deliveredSeq: Int
}

enum AdmiralWakeDecode {
    static func object(_ r: CommandemExec.Result, key: String) -> [String: Any]? {
        guard r.ok, let data = r.output.data(using: .utf8),
              let root = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] else { return nil }
        return root[key] as? [String: Any]
    }

    static func deliverState(_ r: CommandemExec.Result) -> AdmiralDeliverState? {
        guard let o = object(r, key: "admiral_deliver") else { return nil }
        return AdmiralDeliverState(on: (o["on"] as? Bool) ?? true, state: (o["state"] as? String) ?? "",
                                   seq: (o["seq"] as? Int) ?? 0, deliveredSeq: (o["delivered_seq"] as? Int) ?? 0)
    }

    /// Wakes in seq order; a malformed record is skipped, never fatal.
    static func wakes(_ r: CommandemExec.Result) -> [AdmiralWake]? {
        guard r.ok, let data = r.output.data(using: .utf8),
              let root = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
              let list = root["wakes"] as? [Any] else { return nil }
        func str(_ v: Any?) -> String { (v as? String) ?? "" }
        return list.compactMap { raw -> AdmiralWake? in
            guard let w = raw as? [String: Any], let seq = w["seq"] as? Int, seq > 0 else { return nil }
            let esc: [AdmiralEscalation] = ((w["escalations"] as? [Any]) ?? []).compactMap { e in
                guard let e = e as? [String: Any] else { return nil }
                return AdmiralEscalation(id: str(e["id"]), trigger: str(e["trigger"]), level: (e["level"] as? Int) ?? 0,
                                         project: str(e["project"]), subject: str(e["subject"]),
                                         evidence: str(e["evidence"]), since: str(e["since"]), sourceRef: str(e["source_ref"]))
            }
            return AdmiralWake(seq: seq, escalations: esc, coalesced: (w["coalesced"] as? Int) ?? esc.count)
        }.sorted { $0.seq < $1.seq }
    }
}

enum AdmiralWakeMessage {
    /// The message sent to the Admiral: the Check now packet under the header
    /// "Lookout wake #N". It starts with the @ handle so it routes to the
    /// super binding like any turn typed in the tab.
    static func text(for wake: AdmiralWake, handle: String = AdmiralBranding.name) -> String {
        let lead = "@\(handle) Lookout wake #\(wake.seq)"
        if wake.escalations.isEmpty {
            return lead + ": no escalations are listed on this wake. Check the fleet and tell me if anything needs me."
        }
        return AdmiralWakePacket.packet(escalations: wake.escalations, lead: lead)
    }
}

enum AdmiralSendOutcome: Equatable {
    case accepted
    case failed(String)
}

@MainActor
final class AdmiralWakeDeliverer: ObservableObject {
    static let shared = AdmiralWakeDeliverer()

    /// Runs one `commandem admiral ...` argument list. Async and nonisolated,
    /// so it never runs on the main thread; tests inject a fake.
    typealias Runner = @Sendable (_ args: [String]) async -> CommandemExec.Result
    /// Sends the text to the Admiral chat. Accepted only once the chat took the
    /// message. `seq` lets a late acceptance be reported through `lateAccepted`.
    typealias Sender = @MainActor (_ text: String, _ seq: Int) async -> AdmiralSendOutcome

    struct Undelivered: Equatable {
        let seq: Int
        let reason: String
    }

    @Published private(set) var deliverOn = true
    @Published private(set) var undelivered: Undelivered?
    @Published private(set) var controlError: String?
    private(set) var pendingWakeCount: Int?

    var runner: Runner
    var send: Sender
    var retryDelay: Duration
    var pollInterval: Duration

    /// Highest wake handed to the chat in this process. A wake at or below it
    /// is never sent again; only its ack is retried.
    private var highestSent = 0
    private var polling = false
    private var loop: Task<Void, Never>?

    init(runner: @escaping Runner = { _ in
             CommandemExec.Result(ok: false, output: "", stderr: "delivery not configured", exitCode: -1)
         },
         send: @escaping Sender = { _, _ in .failed("delivery not configured") },
         retryDelay: Duration = .seconds(8), pollInterval: Duration = .seconds(20)) {
        self.runner = runner
        self.send = send
        self.retryDelay = retryDelay
        self.pollInterval = pollInterval
    }

    func setStateForPreview(on: Bool, undelivered: Undelivered?) {
        deliverOn = on
        self.undelivered = undelivered
    }

    /// App-lifetime poll. The main actor only awaits; the runner does the work.
    func start() {
        guard loop == nil else { return }
        loop = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                await self.pollOnce()
                try? await Task.sleep(for: self.pollInterval)
            }
        }
    }

    func stop() { loop?.cancel(); loop = nil }

    /// One poll. Returns how many wakes were delivered and acked.
    @discardableResult
    func pollOnce() async -> Int {
        guard !polling else { return 0 }
        polling = true
        defer { polling = false }
        guard let sw = AdmiralWakeDecode.deliverState(await runner(["admiral", "deliver", "--json"])) else { return 0 }
        deliverOn = sw.on
        pendingWakeCount = max(0, sw.seq - sw.deliveredSeq)
        if sw.seq <= sw.deliveredSeq {
            undelivered = nil
            return 0
        }
        // Paused or switched off: never deliver, leave the cursor where it is.
        guard sw.on, sw.state != "paused" else { return 0 }
        guard let wakes = AdmiralWakeDecode.wakes(await runner(["admiral", "wakes", "--json", "--since", String(sw.deliveredSeq)])) else { return 0 }
        var delivered = 0
        for wake in wakes {
            guard await deliver(wake) else { return delivered }
            delivered += 1
            pendingWakeCount = max(0, wakes.count - delivered)
        }
        undelivered = nil
        return delivered
    }

    /// True when the wake was sent (now or earlier) and its ack landed.
    private func deliver(_ wake: AdmiralWake) async -> Bool {
        if wake.seq > highestSent {
            var outcome = await send(AdmiralWakeMessage.text(for: wake), wake.seq)
            if case .failed = outcome {
                // App-owned background startup can become ready during the retry.
                try? await Task.sleep(for: retryDelay)
                outcome = await send(AdmiralWakeMessage.text(for: wake), wake.seq)
            }
            if case .failed(let why) = outcome {
                undelivered = Undelivered(seq: wake.seq, reason: why)
                return false
            }
            highestSent = max(highestSent, wake.seq)
        }
        let ack = await runner(["admiral", "ack", String(wake.seq)])
        if !ack.ok {
            let why = ack.stderr.split(whereSeparator: \.isNewline).first.map(String.init) ?? "exit code \(ack.exitCode)"
            undelivered = Undelivered(seq: wake.seq, reason: "sent, but the delivery record failed: " + why)
            return false
        }
        return true
    }

    /// A send that reported failure (timeout) and then went through anyway.
    /// Remember it so the next poll acks instead of sending a duplicate.
    func lateAccepted(seq: Int) {
        highestSent = max(highestSent, seq)
    }

    /// The header toggle. The verb refuses inside an unattended agent run; the
    /// switch then snaps back to what Go says and the reason is shown.
    func setDeliver(_ on: Bool) async {
        controlError = nil
        let r = await runner(["admiral", "deliver", on ? "on" : "off"])
        if r.ok {
            deliverOn = on
        } else {
            controlError = r.stderr.split(whereSeparator: \.isNewline).first.map(String.init) ?? "exit code \(r.exitCode)"
        }
    }
}
