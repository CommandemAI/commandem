import CryptoKit
import Foundation
import Security

// Transport rules for talking to a paired Mac. The bearer token can dispatch
// agents, so it travels over TLS by default. A Mac serves a self-signed
// certificate; the pairing QR carries the SHA-256 of that certificate's
// SubjectPublicKeyInfo (`pin=sha256/<base64>`) and the phone accepts only
// that key for that host. Plain HTTP is allowed only where the network
// itself already encrypts or never leaves the device: Tailscale addresses
// and loopback.

enum MobileTransportPolicy {
    enum Verdict: Equatable {
        case allowed
        case refused(String)
    }

    static func verdict(for url: URL) -> Verdict {
        let host = normalizedHost(url.host ?? "")
        switch url.scheme?.lowercased() {
        case "https":
            return .allowed
        case "http":
            if isPlainHTTPAllowedHost(host) { return .allowed }
            let shown = host.isEmpty ? "this address" : host
            return .refused("Plain HTTP is not allowed to \(shown). Use an https:// address, a Tailscale address (100.x.y.z), or scan the pairing QR on your Mac again.")
        default:
            return .refused("The Mac address must start with https://.")
        }
    }

    /// True for loopback and for addresses inside Tailscale's ranges
    /// (100.64.0.0/10 and fd7a:115c:a1e0::/48). Names are never trusted,
    /// except the literal `localhost`: a DNS name can point anywhere.
    static func isPlainHTTPAllowedHost(_ rawHost: String) -> Bool {
        let host = normalizedHost(rawHost)
        if host == "localhost" { return true }
        if let v4 = ipv4Bytes(host) {
            if v4[0] == 127 { return true }
            return v4[0] == 100 && (v4[1] & 0xC0) == 64
        }
        if let v6 = ipv6Bytes(host) {
            let loopback = v6[0..<15].allSatisfy { $0 == 0 } && v6[15] == 1
            if loopback { return true }
            return Array(v6[0..<6]) == [0xfd, 0x7a, 0x11, 0x5c, 0xa1, 0xe0]
        }
        return false
    }

    static func normalizedHost(_ raw: String) -> String {
        var host = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if host.hasPrefix("[") && host.hasSuffix("]") {
            host = String(host.dropFirst().dropLast())
        }
        return host
    }

    private static func ipv4Bytes(_ host: String) -> [UInt8]? {
        var address = in_addr()
        guard host.withCString({ inet_pton(AF_INET, $0, &address) }) == 1 else { return nil }
        return withUnsafeBytes(of: &address) { Array($0) }
    }

    private static func ipv6Bytes(_ host: String) -> [UInt8]? {
        var address = in6_addr()
        guard host.withCString({ inet_pton(AF_INET6, $0, &address) }) == 1 else { return nil }
        return withUnsafeBytes(of: &address) { Array($0) }
    }
}

/// A SHA-256 digest of a certificate's DER SubjectPublicKeyInfo.
struct TransportPin: Equatable {
    let digest: Data

    /// Parses `sha256/<base64>`. Standard and URL-safe base64 are accepted,
    /// with or without padding, because the value rides in a URL query.
    init?(_ raw: String) {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let prefix = "sha256/"
        guard trimmed.lowercased().hasPrefix(prefix) else { return nil }
        var body = String(trimmed.dropFirst(prefix.count))
            .replacingOccurrences(of: "-", with: "+")
            .replacingOccurrences(of: "_", with: "/")
            .replacingOccurrences(of: " ", with: "+")
        while body.count % 4 != 0 { body.append("=") }
        guard let data = Data(base64Encoded: body), data.count == 32 else { return nil }
        digest = data
    }

    init(digest: Data) {
        self.digest = digest
    }

    var canonical: String { "sha256/" + digest.base64EncodedString() }

    static func pin(forCertificateDER der: Data) -> TransportPin? {
        guard let spki = subjectPublicKeyInfo(inCertificateDER: der) else { return nil }
        return TransportPin(digest: Data(SHA256.hash(data: spki)))
    }

    /// Walks the X.509 structure far enough to return the complete
    /// SubjectPublicKeyInfo element, so every key type hashes the same way
    /// the Mac hashes it.
    static func subjectPublicKeyInfo(inCertificateDER der: Data) -> Data? {
        let bytes = [UInt8](der)
        guard let certificate = element(bytes, at: 0), certificate.tag == 0x30,
              let tbs = element(bytes, at: certificate.contentStart), tbs.tag == 0x30 else { return nil }
        var cursor = tbs.contentStart
        guard let first = element(bytes, at: cursor) else { return nil }
        if first.tag == 0xA0 { cursor = first.end } // explicit version
        // serialNumber, signature, issuer, validity, subject
        for _ in 0..<5 {
            guard let next = element(bytes, at: cursor), next.end <= tbs.end else { return nil }
            cursor = next.end
        }
        guard let spki = element(bytes, at: cursor), spki.tag == 0x30, spki.end <= tbs.end else { return nil }
        return Data(bytes[spki.start..<spki.end])
    }

    private struct Element {
        let tag: UInt8
        let start: Int
        let contentStart: Int
        let end: Int
    }

    private static func element(_ bytes: [UInt8], at offset: Int) -> Element? {
        guard offset >= 0, offset + 2 <= bytes.count else { return nil }
        let tag = bytes[offset]
        var index = offset + 1
        var length = Int(bytes[index])
        index += 1
        if length & 0x80 != 0 {
            let count = length & 0x7F
            guard count >= 1, count <= 4, index + count <= bytes.count else { return nil }
            length = 0
            for _ in 0..<count {
                length = (length << 8) | Int(bytes[index])
                index += 1
            }
        }
        guard index + length <= bytes.count else { return nil }
        return Element(tag: tag, start: offset, contentStart: index, end: index + length)
    }
}

/// Pins by endpoint (`host:port`). Read from URLSession's delegate queue and
/// written from the main actor, so every access takes the lock.
final class TransportPinStore: @unchecked Sendable {
    private let lock = NSLock()
    private var pins: [String: TransportPin] = [:]
    private var mismatches: Set<String> = []

    static func key(host: String, port: Int) -> String {
        "\(MobileTransportPolicy.normalizedHost(host)):\(port)"
    }

    static func key(for url: URL) -> String? {
        guard let host = url.host, !host.isEmpty else { return nil }
        let fallback = url.scheme?.lowercased() == "http" ? 80 : 443
        return key(host: host, port: url.port ?? fallback)
    }

    func pin(forKey key: String) -> TransportPin? {
        lock.lock(); defer { lock.unlock() }
        return pins[key]
    }

    func set(_ pin: TransportPin?, for url: URL) {
        guard let key = Self.key(for: url) else { return }
        lock.lock(); defer { lock.unlock() }
        pins[key] = pin
    }

    func replaceAll(with profiles: [MacConnectionProfile]) {
        var fresh: [String: TransportPin] = [:]
        for profile in profiles {
            guard let raw = profile.pin, let pin = TransportPin(raw),
                  let url = URL(string: profile.baseURL), let key = Self.key(for: url) else { continue }
            fresh[key] = pin
        }
        lock.lock(); defer { lock.unlock() }
        pins = fresh
    }

    func noteMismatch(key: String) {
        lock.lock(); defer { lock.unlock() }
        mismatches.insert(key)
    }

    func consumeMismatch(for url: URL) -> Bool {
        guard let key = Self.key(for: url) else { return false }
        lock.lock(); defer { lock.unlock() }
        return mismatches.remove(key) != nil
    }
}

enum TransportPinVerdict: Equatable {
    case noPin
    case match
    case mismatch
}

final class MobileTransportDelegate: NSObject, URLSessionDelegate {
    let pins: TransportPinStore

    init(pins: TransportPinStore) {
        self.pins = pins
    }

    /// The whole pin decision for one TLS handshake. A known pin replaces the
    /// system trust decision in both directions: the pinned self-signed key
    /// is accepted, and any other key is refused even if a public authority
    /// signed it.
    func verdict(trust: SecTrust, host: String, port: Int) -> TransportPinVerdict {
        let key = TransportPinStore.key(host: host, port: port)
        guard let expected = pins.pin(forKey: key) else { return .noPin }
        // Builds the chain; the result is ignored because the pin decides.
        _ = SecTrustEvaluateWithError(trust, nil)
        guard let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate],
              let leaf = chain.first,
              let actual = TransportPin.pin(forCertificateDER: SecCertificateCopyData(leaf) as Data),
              actual == expected else {
            pins.noteMismatch(key: key)
            return .mismatch
        }
        return .match
    }

    func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge,
                    completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        let space = challenge.protectionSpace
        guard space.authenticationMethod == NSURLAuthenticationMethodServerTrust,
              let trust = space.serverTrust else {
            completionHandler(.performDefaultHandling, nil)
            return
        }
        switch verdict(trust: trust, host: space.host, port: space.port) {
        case .noPin:
            completionHandler(.performDefaultHandling, nil)
        case .match:
            completionHandler(.useCredential, URLCredential(trust: trust))
        case .mismatch:
            completionHandler(.cancelAuthenticationChallenge, nil)
        }
    }
}

/// The one session every request to a Mac goes through.
enum MobileTransport {
    static let pins = TransportPinStore()
    static let pinMismatchMessage = "This Mac's certificate does not match the one saved when you paired, so nothing was sent. Scan the pairing QR on your Mac again."

    private static let lock = NSLock()
    private static var current: URLSession = makeSession()

    static var session: URLSession {
        lock.lock(); defer { lock.unlock() }
        return current
    }

    static func makeSession(protocolClasses: [AnyClass] = []) -> URLSession {
        let configuration = URLSessionConfiguration.default
        if !protocolClasses.isEmpty {
            configuration.protocolClasses = protocolClasses + (configuration.protocolClasses ?? [])
        }
        return URLSession(configuration: configuration,
                          delegate: MobileTransportDelegate(pins: pins), delegateQueue: nil)
    }

    /// Test seam: stub protocols registered with `URLProtocol.registerClass`
    /// reach only `URLSession.shared`, so a test installs its stub here.
    static func useSession(protocolClasses: [AnyClass]) {
        let fresh = makeSession(protocolClasses: protocolClasses)
        lock.lock(); defer { lock.unlock() }
        current = fresh
    }

    static func check(_ request: URLRequest) throws {
        guard let url = request.url else { throw APIError.badURL }
        if case .refused(let reason) = MobileTransportPolicy.verdict(for: url) {
            throw APIError.message(reason)
        }
    }

    static func data(for request: URLRequest,
                     session: URLSession? = nil) async throws -> (Data, URLResponse) {
        try check(request)
        do {
            return try await (session ?? self.session).data(for: request)
        } catch {
            throw explained(error, request: request)
        }
    }

    static func bytes(for request: URLRequest,
                      session: URLSession? = nil) async throws -> (URLSession.AsyncBytes, URLResponse) {
        try check(request)
        do {
            return try await (session ?? self.session).bytes(for: request)
        } catch {
            throw explained(error, request: request)
        }
    }

    /// A refused pin surfaces from URLSession as a bare "cancelled". Replace
    /// it with the cause so the owner knows to pair again.
    private static func explained(_ error: Error, request: URLRequest) -> Error {
        guard let url = request.url, (error as? URLError)?.code == .cancelled,
              pins.consumeMismatch(for: url) else { return error }
        return APIError.message(pinMismatchMessage)
    }
}
