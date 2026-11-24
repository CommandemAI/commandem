import Foundation
import Security
import XCTest
@testable import Commandem

final class MobileTransportPolicyTests: XCTestCase {
    func testPlainHTTPIsAllowedOnlyToTailscaleAndLoopback() {
        let allowed = [
            "http://100.64.0.0:7375", "http://100.100.20.3:7375", "http://100.127.255.255",
            "http://127.0.0.1:7375", "http://127.8.9.10", "http://localhost:7375", "http://LOCALHOST",
            "http://[::1]:7375", "http://[fd7a:115c:a1e0::1]:7375",
            "http://[fd7a:115c:a1e0:ab12:4843:cd96:6263:1401]",
        ]
        for address in allowed {
            XCTAssertEqual(MobileTransportPolicy.verdict(for: URL(string: address)!), .allowed, address)
        }
        let refused = [
            "http://100.63.255.255", "http://100.128.0.0", "http://101.64.0.1",
            "http://192.168.4.35:7375", "http://10.0.0.2", "http://8.8.8.8",
            "http://studio-mac.local:7375", "http://mac.tailnet.ts.net", "http://example.com",
            "http://100.64.0.1.example.com", "http://localhost.example.com",
            "http://[fd7a:115c:a1e1::1]", "http://[fd7b:115c:a1e0::1]", "http://[fe80::1]",
            "http://[::ffff:100.64.0.1]", "ftp://100.64.0.1", "ws://127.0.0.1",
        ]
        for address in refused {
            guard case .refused(let reason) = MobileTransportPolicy.verdict(for: URL(string: address)!) else {
                XCTFail("\(address) must be refused")
                continue
            }
            XCTAssertFalse(reason.isEmpty)
            XCTAssertFalse(reason.contains("\u{2014}"))
        }
    }

    func testProjectSpecHasNoBlanketTransportException() throws {
        let spec = try String(contentsOf: IOSSourceTree.root.appendingPathComponent("project.yml"), encoding: .utf8)
        let live = spec.split(separator: "\n").filter { !$0.trimmingCharacters(in: .whitespaces).hasPrefix("#") }
        XCTAssertFalse(live.contains { $0.contains("NSAllowsArbitraryLoads") },
                       "the app must not disable App Transport Security for every host")
    }

    func testHTTPSIsAllowedToAnyHost() {
        for address in ["https://example.com", "https://192.168.4.35:7375", "https://studio-mac.local:7375"] {
            XCTAssertEqual(MobileTransportPolicy.verdict(for: URL(string: address)!), .allowed, address)
        }
    }

    func testRefusalNamesTheHostAndTheWayOut() {
        guard case .refused(let reason) = MobileTransportPolicy.verdict(for: URL(string: "http://192.168.4.35:7375")!) else {
            return XCTFail("expected a refusal")
        }
        XCTAssertTrue(reason.contains("192.168.4.35"))
        XCTAssertTrue(reason.contains("https://"))
        XCTAssertTrue(reason.contains("Tailscale"))
    }
}

final class TransportPinTests: XCTestCase {
    // Throwaway self-signed certificates made for this test with openssl; the
    // private keys were discarded. The expected pins were computed
    // independently:
    //   openssl x509 -pubkey -noout | openssl pkey -pubin -outform der \
    //     | openssl dgst -sha256 -binary | base64
    static let ecCertificate = "MIIBZzCCAQygAwIBAgIUWX6t2UfmLJyCVazntbaz0NlcPBEwCgYIKoZIzj0EAwIwGTEXMBUGA1UEAwwOY29tbWFuZGVtLXRlc3QwHhcNMjYxMTI0MjEyMTQzWhcNMzYxMTIxMjEyMTQzWjAZMRcwFQYDVQQDDA5jb21tYW5kZW0tdGVzdDBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABClF8tAHEFAv2xXTczDw7s0kY59jj7hzCpvVqmqffcybpJk/nUzWVIV3lnst3/IjRD451OxCjGiOrU/2rMsvoJejMjAwMB0GA1UdDgQWBBTe1G8qz4ZkOjOJ/oq58Q0z1feNsjAPBgNVHRMBAf8EBTADAQH/MAoGCCqGSM49BAMCA0kAMEYCIQC+krM8/WfP7EcNT6Z0YSgbwO9tYT7Fu/m803CeeTv41AIhAIY2ER8ioRdoZoRdSwS/8LbYWt42aenTXFLvLVmVuG7K"
    static let ecPin = "sha256/m2z/zTprxm0eYB8RG5P2Mx+GDHJhJinVEPXvKgrA+wc="
    static let rsaCertificate = "MIIC+jCCAeKgAwIBAgIUDAxh+q4K4e1DACq61Mac/she+tswDQYJKoZIhvcNAQELBQAwHTEbMBkGA1UEAwwSY29tbWFuZGVtLXRlc3QtcnNhMB4XDTI2MTEyNDIxMjE0M1oXDTM2MTEyMTIxMjE0M1owHTEbMBkGA1UEAwwSY29tbWFuZGVtLXRlc3QtcnNhMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA2Gv1CfFh/dT0dBpNMt1Bdo5XESrU4P1FYk9eUEU/jg61FMfVegeLXB26yWJAf+xmOXNdP5DL7tmPYSRDY3EOFm5s+uYSTJk0+ajEdIM4b3fqwV0dp9b1a90HylsAddIQAolrSjdc/1DY6h3KU2WRgEAM/djeMRHqEutPhatTWAYRkqq5n6945gRta3VyBX64WiRMrfYXdvw9GiWU3OtnrRIdAm5L8z63F/Byr0q9oH/16XPC+yNWDzDGFyCmjgSPlf4HlqCE2UUkjwiYA7apHnGtzbTV81DLvFIXbN0ZldNnRVa1s/RBj8xKDLkUapgrPdmpS7IP+daIXUISyL+TiwIDAQABozIwMDAdBgNVHQ4EFgQU7No9RURAsRt3092ojj7RQy/mNbQwDwYDVR0TAQH/BAUwAwEB/zANBgkqhkiG9w0BAQsFAAOCAQEAgZeovVrKdnczLxo0pZS0l5TvrP1SlY6cluTWgAygfQaexcFc5P1X7VPNt5k9FhcYjm26nBpWlMsQDKAJ71JFvoiATlUxGurFxrxEJ6hnAw6k/UgA3/UxKL52nYbMnyquCK4UScfu056YWx6hdBh8tdIy8wpAcDOE7kamku7UpS0pT+JxXjL9sIwsuvy59CuhVRBx05XR3w67AeA6EOLX175QTWu7vhbLf8BUQWPJOFTCh2J7rHiZw57ppTz+mfZvtCH0YfL5PgDql/OmDEVsq8YSIXWc5+ICPA2IbRIlPenM9BwUa9JEGzUxJY2nOJjat2slnxDoCiuvK0BE99Vnnw=="
    static let rsaPin = "sha256/ec7vruVkiuliHOkiR4S534lsYHDZXuVs+esGMSg9DWg="

    private func der(_ base64: String) -> Data { Data(base64Encoded: base64)! }

    private func trust(_ base64: String) throws -> SecTrust {
        let certificate = try XCTUnwrap(SecCertificateCreateWithData(nil, der(base64) as CFData))
        var trust: SecTrust?
        XCTAssertEqual(SecTrustCreateWithCertificates(certificate, SecPolicyCreateBasicX509(), &trust), errSecSuccess)
        return try XCTUnwrap(trust)
    }

    func testPinOfACertificateMatchesTheOpenSSLFingerprint() {
        XCTAssertEqual(TransportPin.pin(forCertificateDER: der(Self.ecCertificate))?.canonical, Self.ecPin)
        XCTAssertEqual(TransportPin.pin(forCertificateDER: der(Self.rsaCertificate))?.canonical, Self.rsaPin)
    }

    func testTruncatedOrForeignBytesYieldNoPin() {
        let whole = der(Self.ecCertificate)
        XCTAssertNil(TransportPin.pin(forCertificateDER: whole.prefix(40)))
        XCTAssertNil(TransportPin.pin(forCertificateDER: Data()))
        XCTAssertNil(TransportPin.pin(forCertificateDER: Data("not a certificate".utf8)))
    }

    func testPinTextParsing() {
        let standard = TransportPin(Self.ecPin)
        XCTAssertNotNil(standard)
        // URL-safe alphabet without padding, as a query value may carry it.
        XCTAssertEqual(TransportPin("sha256/m2z_zTprxm0eYB8RG5P2Mx-GDHJhJinVEPXvKgrA-wc"), standard)
        XCTAssertEqual(TransportPin("SHA256/m2z/zTprxm0eYB8RG5P2Mx+GDHJhJinVEPXvKgrA+wc="), standard)
        XCTAssertNil(TransportPin("m2z/zTprxm0eYB8RG5P2Mx+GDHJhJinVEPXvKgrA+wc="), "the algorithm prefix is required")
        XCTAssertNil(TransportPin("sha1/m2z/zTprxm0eYB8RG5P2Mx+GDHJhJinVEPXvKgrA+wc="))
        XCTAssertNil(TransportPin("sha256/AAAA"), "a pin must be a full 32-byte digest")
        XCTAssertNil(TransportPin("sha256/"))
    }

    func testDelegateAcceptsThePinnedKeyAndRefusesAnyOther() throws {
        let pins = TransportPinStore()
        let delegate = MobileTransportDelegate(pins: pins)
        let mac = URL(string: "https://100.100.20.3:7375")!
        pins.set(TransportPin(Self.ecPin), for: mac)

        XCTAssertEqual(delegate.verdict(trust: try trust(Self.ecCertificate), host: "100.100.20.3", port: 7375), .match)
        XCTAssertFalse(pins.consumeMismatch(for: mac))

        // A different certificate on the pinned endpoint: an interception.
        XCTAssertEqual(delegate.verdict(trust: try trust(Self.rsaCertificate), host: "100.100.20.3", port: 7375), .mismatch)
        XCTAssertTrue(pins.consumeMismatch(for: mac), "the refusal is recorded so the error can name its cause")
        XCTAssertFalse(pins.consumeMismatch(for: mac), "and is reported once")

        // No pin for this endpoint: the system's own trust rules apply.
        XCTAssertEqual(delegate.verdict(trust: try trust(Self.ecCertificate), host: "100.100.20.3", port: 443), .noPin)
        XCTAssertEqual(delegate.verdict(trust: try trust(Self.ecCertificate), host: "example.com", port: 7375), .noPin)
    }

    func testPinStoreFollowsTheSavedProfiles() {
        let pins = TransportPinStore()
        let now = Date()
        pins.replaceAll(with: [
            MacConnectionProfile(id: "a", name: "A", baseURL: "https://100.100.20.3:7375", lastUsedAt: now, pin: Self.ecPin),
            MacConnectionProfile(id: "b", name: "B", baseURL: "https://Studio.Example", lastUsedAt: now, pin: Self.rsaPin),
            MacConnectionProfile(id: "c", name: "C", baseURL: "http://100.100.20.9:7375", lastUsedAt: now),
        ])
        XCTAssertEqual(pins.pin(forKey: "100.100.20.3:7375"), TransportPin(Self.ecPin))
        XCTAssertEqual(pins.pin(forKey: "studio.example:443"), TransportPin(Self.rsaPin))
        XCTAssertNil(pins.pin(forKey: "100.100.20.9:7375"))
        pins.replaceAll(with: [])
        XCTAssertNil(pins.pin(forKey: "100.100.20.3:7375"), "a removed Mac's pin is dropped")
    }
}

@MainActor
final class MobileTransportWiringTests: XCTestCase {
    override func setUp() {
        super.setUp()
        TransportRecordingProtocol.reset()
        // Both registrations: the first reaches URLSession.shared, so a
        // client that bypasses the transport is caught here and never
        // touches the network.
        URLProtocol.registerClass(TransportRecordingProtocol.self)
        MobileTransport.useSession(protocolClasses: [TransportRecordingProtocol.self])
    }

    override func tearDown() {
        URLProtocol.unregisterClass(TransportRecordingProtocol.self)
        MobileTransport.useSession(protocolClasses: [])
        MobileTransport.pins.replaceAll(with: [])
        super.tearDown()
    }

    private func assertRefused(_ work: () async throws -> Void, file: StaticString = #filePath, line: UInt = #line) async {
        do {
            try await work()
            XCTFail("expected a refusal", file: file, line: line)
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("Plain HTTP is not allowed"),
                          "got: \(error.localizedDescription)", file: file, line: line)
        }
        XCTAssertEqual(TransportRecordingProtocol.requests.count, 0,
                       "a refused address must not receive the token", file: file, line: line)
    }

    func testEveryRequestPathRefusesPlainHTTPToANonLocalHost() async {
        let api = CommandemAPI(baseURL: "http://192.168.4.35:7375", token: "tok-tok-tok", demo: false)
        await assertRefused { _ = try await api.status() }
        await assertRefused { try await api.dispatch(action: "ack", project: "p") }
        await assertRefused { _ = try await api.sessions(project: "p") }
        await assertRefused { try await api.connect(url: "http://example.com", token: "tok-tok-tok") }
        await assertRefused { try await api.pair(url: "http://example.com", code: "123456789", name: "phone") }
        await assertRefused {
            for try await _ in api.chatStream(project: "p", resume: "", message: "hi", idempotencyKey: "k") {}
        }
    }

    func testTailscaleHTTPAndAnyHTTPSStillConnect() async throws {
        TransportRecordingProtocol.body = Data(#"{"projects":[]}"#.utf8)
        for base in ["http://100.100.20.3:7375", "https://studio.example:7375", "http://[fd7a:115c:a1e0::5]:7375"] {
            let api = CommandemAPI(baseURL: base, token: "tok-tok-tok", demo: false)
            _ = try? await api.status()
        }
        XCTAssertEqual(TransportRecordingProtocol.requests.compactMap { $0.url?.host }.count, 3)
    }

    func testPairingPayloadCarriesAnOptionalPin() throws {
        let old = try XCTUnwrap(PairingPayload("commandem://pair?u=https://100.100.20.3:7375&c=123456789"))
        XCTAssertNil(old.pin, "a QR made before pins existed still parses")

        let pin = TransportPinTests.ecPin
        let escaped = pin.addingPercentEncoding(withAllowedCharacters: .alphanumerics)!
        for encoded in [pin, escaped] {
            let payload = try XCTUnwrap(PairingPayload("commandem://pair?u=https://100.100.20.3:7375&c=123456789&pin=\(encoded)"))
            XCTAssertEqual(payload.pin, TransportPin(pin), encoded)
            XCTAssertEqual(payload.url, "https://100.100.20.3:7375")
            XCTAssertEqual(payload.code, "123456789")
        }
        XCTAssertNil(PairingPayload("commandem://pair?u=https://100.100.20.3:7375&c=123456789&pin=sha256/short"),
                     "a damaged pin fails the scan instead of silently pairing unpinned")
    }

    func testPairingPinsTheExchangeAndSavesThePinOnTheProfile() async throws {
        TransportRecordingProtocol.body = Data(#"{"token":"device-token-device-token","name":"phone"}"#.utf8)
        let api = CommandemAPI(baseURL: "", token: "", demo: false)
        let pin = try XCTUnwrap(TransportPin(TransportPinTests.ecPin))
        try await api.pair(url: "https://100.100.20.3:7375", code: "123456789", name: "phone", pin: pin)
        XCTAssertEqual(api.activeProfile?.pin, pin.canonical)
        XCTAssertEqual(MobileTransport.pins.pin(forKey: "100.100.20.3:7375"), pin)

        // Pairing the same Mac again without a pin keeps the saved one.
        try await api.pair(url: "https://100.100.20.3:7375", code: "123456789", name: "phone")
        XCTAssertEqual(api.activeProfile?.pin, pin.canonical)

        api.removeProfileLocally(try XCTUnwrap(api.activeProfileID))
        XCTAssertNil(MobileTransport.pins.pin(forKey: "100.100.20.3:7375"))
    }

    func testAFailedPairingDoesNotLeaveItsPinBehind() async {
        TransportRecordingProtocol.status = 403
        let api = CommandemAPI(baseURL: "", token: "", demo: false)
        let pin = TransportPin(TransportPinTests.ecPin)
        try? await api.pair(url: "https://100.100.20.3:7375", code: "000000000", name: "phone", pin: pin)
        XCTAssertNil(MobileTransport.pins.pin(forKey: "100.100.20.3:7375"))
    }

    func testProfilesSavedBeforePinsStillDecode() throws {
        let legacy = Data(#"[{"id":"a","name":"Mac","baseURL":"http://100.100.20.3:7375","lastUsedAt":0}]"#.utf8)
        let decoded = try JSONDecoder().decode([MacConnectionProfile].self, from: legacy)
        XCTAssertNil(decoded.first?.pin)
        var pinned = decoded[0]
        pinned.pin = TransportPinTests.ecPin
        let round = try JSONDecoder().decode(MacConnectionProfile.self, from: JSONEncoder().encode(pinned))
        XCTAssertEqual(round.pin, TransportPinTests.ecPin)
    }
}

final class TransportRecordingProtocol: URLProtocol {
    private static let lock = NSLock()
    private static var recorded: [URLRequest] = []
    private static var responseBody = Data("{}".utf8)
    private static var responseStatus = 200

    static var requests: [URLRequest] { lock.lock(); defer { lock.unlock() }; return recorded }
    static var body: Data {
        get { lock.lock(); defer { lock.unlock() }; return responseBody }
        set { lock.lock(); responseBody = newValue; lock.unlock() }
    }
    static var status: Int {
        get { lock.lock(); defer { lock.unlock() }; return responseStatus }
        set { lock.lock(); responseStatus = newValue; lock.unlock() }
    }

    static func reset() {
        lock.lock(); defer { lock.unlock() }
        recorded = []
        responseBody = Data("{}".utf8)
        responseStatus = 200
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        Self.lock.lock()
        Self.recorded.append(request)
        Self.lock.unlock()
        let response = HTTPURLResponse(url: request.url!, statusCode: Self.status, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Self.body)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}
