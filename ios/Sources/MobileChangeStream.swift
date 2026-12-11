import Foundation

// Live change notifications for the phone (Mission m-2eef1ff3). The Mac serves
// a ConnectRPC server stream, EventsService.Watch, only when `commandem web
// --events` is set (contract/proto/commandem/events/v1/events.proto). An event
// says THAT a topic changed, never what; the phone refetches the matching
// read. This file is the whole client: a decoder for the Connect JSON stream
// framing and the transport that opens it. It is hand-written on purpose:
// connect-swift would add SwiftProtobuf and a generated target to this
// logic-only package for one notify-only call (see
// docs/dependencies-and-migrations.md).

enum EventTopic: String, CaseIterable, Equatable, Hashable {
    case bridge, needsYou = "needs_you", lanes

    /// protojson writes the enum by name. Vocabulary: contract/vocab.json event_topics.
    init?(wire: String) {
        switch wire {
        case "TOPIC_BRIDGE", "bridge": self = .bridge
        case "TOPIC_NEEDS_YOU", "needs_you": self = .needsYou
        case "TOPIC_LANES", "lanes": self = .lanes
        default: return nil
        }
    }
}

enum ChangeEvent: Equatable {
    case hello(schemaVersion: Int, epoch: String)
    case changed(EventTopic, seq: UInt64)
    case ping
}

enum ChangeStreamError: Error, Equatable {
    /// 404: the Mac was not started with --events. Not an error to show.
    case notFound
    case status(Int)
    /// The stream ended with a Connect error (for example resource_exhausted).
    case remote(code: String, message: String)
    case badFrame
    case endedByServer
    case missedPings
}

/// One Connect envelope: a flag byte, a 4-byte big-endian length, the payload.
struct ConnectFrame: Equatable {
    var flags: UInt8
    var payload: Data
    var isEndStream: Bool { flags & 0x02 != 0 }
}

struct ConnectFrameDecoder {
    static let maxPayload = 1 << 20
    private var buffer: [UInt8] = []

    /// Feed bytes as they arrive; returns every complete frame.
    mutating func append(_ bytes: [UInt8]) throws -> [ConnectFrame] {
        buffer.append(contentsOf: bytes)
        var frames: [ConnectFrame] = []
        while buffer.count >= 5 {
            let length = buffer[1..<5].reduce(0) { ($0 << 8) | Int($1) }
            guard length <= Self.maxPayload else { throw ChangeStreamError.badFrame }
            guard buffer.count >= 5 + length else { break }
            frames.append(ConnectFrame(flags: buffer[0], payload: Data(buffer[5..<(5 + length)])))
            buffer.removeFirst(5 + length)
        }
        return frames
    }

    static func envelope(_ payload: Data, flags: UInt8 = 0) -> Data {
        var out = Data([flags])
        let n = UInt32(payload.count)
        out.append(contentsOf: [UInt8(n >> 24), UInt8((n >> 16) & 0xff), UInt8((n >> 8) & 0xff), UInt8(n & 0xff)])
        out.append(payload)
        return out
    }
}

enum ChangeEventDecoder {
    /// Decodes one data frame (protojson of the Event message). An unknown
    /// event kind or topic is skipped (nil), so a newer server stays readable.
    static func event(from payload: Data) throws -> ChangeEvent? {
        guard let object = try JSONSerialization.jsonObject(with: payload) as? [String: Any] else {
            throw ChangeStreamError.badFrame
        }
        if let hello = object["hello"] as? [String: Any] {
            return .hello(schemaVersion: (hello["schemaVersion"] as? Int) ?? (hello["schema_version"] as? Int) ?? 0,
                          epoch: hello["epoch"] as? String ?? "")
        }
        if let changed = object["changed"] as? [String: Any] {
            guard let topic = (changed["topic"] as? String).flatMap(EventTopic.init(wire:)) else { return nil }
            // protojson writes uint64 as a string; accept a number too.
            let seq = (changed["seq"] as? String).flatMap(UInt64.init) ?? (changed["seq"] as? NSNumber)?.uint64Value ?? 0
            return .changed(topic, seq: seq)
        }
        if object["ping"] != nil { return .ping }
        return nil
    }

    /// The end-of-stream frame: `{}` is a clean end, `{"error":{...}}` a failure.
    static func endError(from payload: Data) -> ChangeStreamError {
        guard let object = try? JSONSerialization.jsonObject(with: payload) as? [String: Any],
              let error = object["error"] as? [String: Any] else { return .endedByServer }
        return .remote(code: error["code"] as? String ?? "unknown", message: error["message"] as? String ?? "")
    }
}

/// Something that can open one stream. The app uses ConnectChangeStream; tests
/// use a fake.
protocol ChangeStreamOpening {
    func open() async throws -> AsyncThrowingStream<ChangeEvent, Error>
}

struct ConnectChangeStream: ChangeStreamOpening {
    static let path = "/commandem.events.v1.EventsService/Watch"
    let baseURL: String
    let token: String
    var session: URLSession?

    static func request(baseURL: String, token: String) throws -> URLRequest {
        var base = baseURL.trimmingCharacters(in: .whitespaces)
        if base.hasSuffix("/") { base.removeLast() }
        guard let url = URL(string: base + path) else { throw APIError.badURL }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        // Pings come every 20s, so 90s of silence is a dead connection.
        req.timeoutInterval = 90
        req.setValue("application/connect+json", forHTTPHeaderField: "Content-Type")
        req.setValue("application/connect+json", forHTTPHeaderField: "Accept")
        req.setValue("1", forHTTPHeaderField: "Connect-Protocol-Version")
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.httpBody = ConnectFrameDecoder.envelope(Data("{}".utf8))
        return req
    }

    /// Before the first frame a failure is a plain HTTP status.
    static func check(status: Int) throws {
        switch status {
        case 200: return
        case 404: throw ChangeStreamError.notFound
        default: throw ChangeStreamError.status(status)
        }
    }

    func open() async throws -> AsyncThrowingStream<ChangeEvent, Error> {
        let request = try Self.request(baseURL: baseURL, token: token)
        let (bytes, response) = try await MobileTransport.bytes(for: request, session: session)
        guard let http = response as? HTTPURLResponse else { throw ChangeStreamError.badFrame }
        try Self.check(status: http.statusCode)
        return AsyncThrowingStream { continuation in
            let reader = Task {
                var decoder = ConnectFrameDecoder()
                do {
                    for try await byte in bytes {
                        for frame in try decoder.append([byte]) {
                            if frame.isEndStream {
                                continuation.finish(throwing: ChangeEventDecoder.endError(from: frame.payload))
                                return
                            }
                            if let event = try ChangeEventDecoder.event(from: frame.payload) {
                                continuation.yield(event)
                            }
                        }
                    }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in reader.cancel() }
        }
    }
}

/// Resolves the active Mac at open time, so one feed survives a profile switch.
@MainActor
final class ActiveMacChangeOpener: ChangeStreamOpening {
    weak var api: CommandemAPI?

    func open() async throws -> AsyncThrowingStream<ChangeEvent, Error> {
        guard let api, api.configured, !api.demo else { throw ChangeStreamError.status(0) }
        return try await ConnectChangeStream(baseURL: api.baseURL, token: api.token).open()
    }
}

/// Owns the foreground subscription and the polling fallback. Views watch the
/// per-topic ticks and refetch their own read when one moves.
@MainActor
final class MobileChangeFeed: ObservableObject {
    enum State: Equatable { case idle, connecting, live, degraded, unsupported }

    nonisolated struct Timing {
        var pingInterval: TimeInterval = 20
        /// The old Bridge loop: 8s whenever no live stream has said hello.
        var pollInterval: TimeInterval = 8
        var backoffMin: TimeInterval = 1
        var backoffMax: TimeInterval = 60
    }

    @Published private(set) var state: State = .idle
    @Published private(set) var bridgeTick = 0
    @Published private(set) var needsYouTick = 0
    @Published private(set) var lanesTick = 0
    @Published private(set) var statusTick = 0
    /// Owner steps ride the needs_you topic (no wire topic of their own): one tick per needs_you delivery.
    @Published private(set) var stepsTick = 0
    private(set) var lastEpoch: String?

    /// Quiet text for the degraded case only. Unsupported (404) is silent.
    var quietNote: String? {
        state == .degraded ? Self.degradedNote(timing) : nil
    }

    nonisolated static func degradedNote(_ timing: Timing = Timing()) -> String {
        "Updating every \(Int(timing.pollInterval.rounded()))s"
    }

    private let opener: ChangeStreamOpening
    private let timing: Timing
    private let random: () -> Double
    private let sleep: (TimeInterval) async throws -> Void
    private let onRefresh: ((Set<EventTopic>) -> Void)?
    private var runner: Task<Void, Never>?
    private var attempt = 0
    /// Virtual seconds since the last full refresh while no stream is live.
    private var sincePoll: TimeInterval = 0
    private var sawEvent = false

    init(opener: ChangeStreamOpening, timing: Timing = Timing(),
         random: @escaping () -> Double = { Double.random(in: 0...1) },
         sleep: @escaping (TimeInterval) async throws -> Void = { try await Task.sleep(nanoseconds: UInt64($0 * 1_000_000_000)) },
         onRefresh: ((Set<EventTopic>) -> Void)? = nil) {
        self.opener = opener
        self.timing = timing
        self.random = random
        self.sleep = sleep
        self.onRefresh = onRefresh
    }

    /// Equal jitter on an exponential delay, kept inside the 1 to 60 second
    /// window the server's 60 requests a minute limiter needs.
    nonisolated static func backoff(attempt: Int, timing: Timing = Timing(), random: Double) -> TimeInterval {
        let ceiling = min(timing.backoffMax, timing.backoffMin * pow(2, Double(min(attempt, 16))))
        let jittered = ceiling * (0.5 + 0.5 * min(max(random, 0), 1))
        return min(timing.backoffMax, max(timing.backoffMin, jittered))
    }

    /// Idempotent: call it whenever the app becomes active.
    func start() {
        guard runner == nil else { return }
        attempt = 0
        sincePoll = 0
        runner = Task { [weak self] in await self?.run() }
    }

    /// Foreground only: backgrounding ends the stream and every poll.
    func stop() {
        runner?.cancel()
        runner = nil
        state = .idle
    }

    private func deliver(_ topics: Set<EventTopic>) {
        sincePoll = 0
        if topics.contains(.bridge) { bridgeTick += 1 }
        if topics.contains(.needsYou) { needsYouTick += 1; stepsTick += 1 }
        if topics.contains(.lanes) { lanesTick += 1 }
        // One trigger for the Status read however many of its topics moved.
        if topics.contains(.needsYou) || topics.contains(.lanes) { statusTick += 1 }
        onRefresh?(topics)
    }

    private func run() async {
        while !Task.isCancelled {
            state = .connecting
            var wasLive = false
            do {
                let stream = try await openWhilePolling()
                wasLive = true
                try await consume(stream)
            } catch ChangeStreamError.notFound {
                state = .unsupported
                await pollQuietly()
                return
            } catch {
                if Task.isCancelled { return }
            }
            if Task.isCancelled { return }
            state = .degraded
            // Data may be a full silence window old: refresh at once.
            if wasLive { sincePoll = timing.pollInterval }
            let delay = Self.backoff(attempt: attempt, timing: timing, random: random())
            attempt += 1
            await degradedWait(delay)
        }
    }

    /// open() can hang before the response headers; the poll must not wait on
    /// it. The poll runs beside the connect and ends when the connect answers.
    private func openWhilePolling() async throws -> AsyncThrowingStream<ChangeEvent, Error> {
        let opener = self.opener, sleep = self.sleep, poll = timing.pollInterval
        let opening = Task { try await opener.open() }
        let poller = Task { [weak self] in
            while !Task.isCancelled {
                do { try await sleep(poll) } catch { return }
                if Task.isCancelled { return }
                await self?.pollIfNotLive()
            }
        }
        defer { poller.cancel() }
        return try await withTaskCancellationHandler {
            try await opening.value
        } onCancel: {
            opening.cancel()
        }
    }

    /// Reads one stream until it ends or goes silent for two ping intervals.
    private func consume(_ stream: AsyncThrowingStream<ChangeEvent, Error>) async throws {
        sawEvent = false
        let interval = timing.pingInterval
        let sleep = self.sleep
        let poll = timing.pollInterval
        try await withThrowingTaskGroup(of: Void.self) { group in
            group.addTask { [weak self] in
                for try await event in stream { await self?.handle(event) }
                throw ChangeStreamError.endedByServer
            }
            group.addTask { [weak self] in
                var misses = 0
                while true {
                    try await sleep(interval)
                    let seen = await self?.takeSawEvent() ?? false
                    misses = seen ? 0 : misses + 1
                    if misses >= 2 { throw ChangeStreamError.missedPings }
                }
            }
            // Connected is not live: until `hello` arrives the stream proves
            // nothing, so the poll keeps running beside it.
            group.addTask { [weak self] in
                while true {
                    try await sleep(poll)
                    await self?.pollIfNotLive()
                }
            }
            defer { group.cancelAll() }
            try await group.next()
        }
    }

    private func pollIfNotLive() {
        if state != .live { deliver(Set(EventTopic.allCases)) }
    }

    private func takeSawEvent() -> Bool {
        defer { sawEvent = false }
        return sawEvent
    }

    private func handle(_ event: ChangeEvent) {
        sawEvent = true
        switch event {
        case .hello(_, let epoch):
            // Every connect refetches everything, whether or not the epoch
            // moved: there is no replay, so anything may have changed.
            lastEpoch = epoch
            state = .live
            deliver(Set(EventTopic.allCases))
        case .changed(let topic, _):
            deliver([topic])
        case .ping:
            attempt = 0
        }
    }

    /// Sleeps `delay` seconds in total, refreshing everything each poll interval.
    private func degradedWait(_ delay: TimeInterval) async {
        var remaining = delay
        while remaining > 0, !Task.isCancelled {
            if sincePoll >= timing.pollInterval { deliver(Set(EventTopic.allCases)); continue }
            let step = min(remaining, timing.pollInterval - sincePoll)
            do { try await sleep(step) } catch { return }
            if Task.isCancelled { return }
            remaining -= step
            sincePoll += step
        }
    }

    /// The server has no stream: poll every interval, silently, for good.
    private func pollQuietly() async {
        while !Task.isCancelled {
            do { try await sleep(timing.pollInterval) } catch { return }
            if Task.isCancelled { return }
            deliver(Set(EventTopic.allCases))
        }
    }
}

/// One guarded load for a view fed by several triggers (a timer, a pull to
/// refresh, a change tick). A trigger that arrives while a load runs never
/// starts a second fetch beside it: it marks one trailing rerun (what changed
/// mid-fetch is read once after) and waits for the whole chain.
@MainActor
final class GuardedLoad: ObservableObject {
    /// A view sets this once it is installed, so the closure sees live state.
    var work: () async -> Void
    private var inflight: Task<Void, Never>?
    private var rerun = false

    init(_ work: @escaping () async -> Void = {}) { self.work = work }

    func trigger() async {
        if let running = inflight {
            rerun = true
            await running.value
            return
        }
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            repeat {
                self.rerun = false
                await self.work()
            } while self.rerun
            self.inflight = nil
        }
        inflight = task
        await task.value
    }
}
