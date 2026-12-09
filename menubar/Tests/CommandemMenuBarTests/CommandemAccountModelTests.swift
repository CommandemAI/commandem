import AuthenticationServices
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The Mac side of the optional Commandem account, against a fake browser
/// session, a fake service and an in-memory token store. No Keychain, no
/// network, no real preferences.
@MainActor
final class CommandemAccountModelTests: XCTestCase {
    final class FakeStore: CommandemAccountTokenStore {
        var token: String?
        /// The origin the saved token was issued by.
        var origin: String? = "https://account.example.test"
        var refuses = false
        func load() -> CommandemAccountStoredSession? {
            token.map { CommandemAccountStoredSession(token: $0, origin: origin ?? "") }
        }
        func save(_ token: String, origin: String) -> Bool {
            if refuses { return false }
            self.token = token
            self.origin = origin
            return true
        }
        func delete() { token = nil }
    }

    final class FakeWeb: CommandemAccountWebSession {
        var opened: [URL] = []
        var schemes: [String] = []
        /// Builds the URL the browser comes back with from the URL it was sent to.
        var answer: (URL) throws -> URL = { _ in throw URLError(.badURL) }
        func authenticate(url: URL, callbackScheme: String) async throws -> URL {
            opened.append(url)
            schemes.append(callbackScheme)
            return try answer(url)
        }
    }

    final class FakeService: CommandemAccountTransport {
        var requests: [URLRequest] = []
        var answer: (URLRequest) throws -> (Data, Int) = { _ in (Data(), 500) }
        func send(_ request: URLRequest) async throws -> (Data, Int) {
            requests.append(request)
            return try answer(request)
        }
    }

    private let service = URL(string: "https://account.example.test")!
    private var store = FakeStore()
    private var web = FakeWeb()
    private var remote = FakeService()

    override func setUp() async throws {
        store = FakeStore()
        web = FakeWeb()
        remote = FakeService()
    }

    private func model() -> CommandemAccountModel {
        CommandemAccountModel(service: service, web: web, tokens: store, transport: remote)
    }

    private func query(_ url: URL) -> [String: String] {
        Dictionary((URLComponents(url: url, resolvingAgainstBaseURL: true)?.queryItems ?? []).map { ($0.name, $0.value ?? "") },
                   uniquingKeysWith: { first, _ in first })
    }

    private func body(_ request: URLRequest) -> [String: String] {
        (try? JSONSerialization.jsonObject(with: request.httpBody ?? Data())) as? [String: String] ?? [:]
    }

    /// The browser returns to the fixed address with the app's own state.
    private func returnsCode(_ code: String = "one-time-code") {
        web.answer = { [unowned self] url in
            URL(string: "commandem://account/callback?code=\(code)&state=\(self.query(url)["app_state"] ?? "")")!
        }
    }

    private func grants(token: String = "session-token") {
        remote.answer = { request in
            switch request.url?.path {
            case "/auth/app/token":
                return (Data(#"{"schema_version":1,"token":"\#(token)","account":{"id":"acct1","email":"owner@example.org","created":"x","emails":[],"identities":[]}}"#.utf8), 200)
            case "/v1/me":
                return (Data(#"{"schema_version":1,"account":{"id":"acct1","email":"owner@example.org"}}"#.utf8), 200)
            default:
                return (Data(), 204)
            }
        }
    }

    func testSignInUsesPKCEAndKeepsOnlyTheSessionToken() async {
        returnsCode()
        grants()
        let m = model()
        await m.signIn(with: .github)

        XCTAssertEqual(m.state, .signedIn(.init(id: "acct1", email: "owner@example.org")))
        XCTAssertNil(m.problem)
        XCTAssertEqual(store.token, "session-token")
        XCTAssertEqual(web.schemes, ["commandem"])
        let start = web.opened[0]
        XCTAssertEqual(start.host, "account.example.test")
        XCTAssertEqual(start.scheme, "https")
        XCTAssertEqual(start.path, "/auth/login/github")
        let sent = query(start)
        XCTAssertEqual(Set(sent.keys), ["app_challenge", "app_state"], "nothing about this Mac or its work goes in the sign-in URL")
        // The exchange carries the verifier whose SHA-256 the browser was given.
        let exchange = remote.requests[0]
        XCTAssertEqual(exchange.url?.path, "/auth/app/token")
        XCTAssertEqual(exchange.httpMethod, "POST")
        XCTAssertNil(exchange.value(forHTTPHeaderField: "Authorization"))
        let posted = body(exchange)
        XCTAssertEqual(posted["code"], "one-time-code")
        XCTAssertEqual(CommandemAccountModel.challenge(for: posted["code_verifier"] ?? ""), sent["app_challenge"])
        XCTAssertNotEqual(posted["code_verifier"], sent["app_challenge"], "the verifier itself never goes through the browser")
        XCTAssertGreaterThanOrEqual((posted["code_verifier"] ?? "").count, 43)
        XCTAssertNotEqual(posted["code_verifier"], sent["app_state"])
    }

    func testEachSignInUsesAFreshVerifierAndState() async {
        returnsCode()
        grants()
        let first = model(), second = model()
        await first.signIn(with: .apple)
        await second.signIn(with: .google)
        XCTAssertEqual(web.opened.map(\.path), ["/auth/login/apple", "/auth/login/google"])
        XCTAssertNotEqual(query(web.opened[0])["app_challenge"], query(web.opened[1])["app_challenge"])
        XCTAssertNotEqual(query(web.opened[0])["app_state"], query(web.opened[1])["app_state"])
    }

    func testAReturnThatIsNotOursIsRefused() async {
        grants()
        let wrong: [(String, (URL) -> URL)] = [
            ("wrong state", { _ in URL(string: "commandem://account/callback?code=c&state=someone-elses")! }),
            ("no state", { _ in URL(string: "commandem://account/callback?code=c")! }),
            ("no code", { [unowned self] url in URL(string: "commandem://account/callback?state=\(self.query(url)["app_state"]!)")! }),
            ("another host", { [unowned self] url in URL(string: "commandem://pair/callback?code=c&state=\(self.query(url)["app_state"]!)")! }),
            ("another path", { [unowned self] url in URL(string: "commandem://account/other?code=c&state=\(self.query(url)["app_state"]!)")! }),
            ("another scheme", { [unowned self] url in URL(string: "https://account/callback?code=c&state=\(self.query(url)["app_state"]!)")! }),
        ]
        for (name, answer) in wrong {
            web.answer = answer
            let m = model()
            await m.signIn(with: .google)
            XCTAssertEqual(m.state, .signedOut, name)
            XCTAssertNotNil(m.problem, name)
            XCTAssertNil(store.token, name)
        }
        XCTAssertTrue(remote.requests.isEmpty, "a refused return must never reach the token exchange")
    }

    func testClosingTheBrowserSheetIsNotAnError() async {
        web.answer = { _ in throw ASWebAuthenticationSessionError(.canceledLogin) }
        let m = model()
        await m.signIn(with: .apple)
        XCTAssertEqual(m.state, .signedOut)
        XCTAssertNil(m.problem)
        web.answer = { _ in throw URLError(.notConnectedToInternet) }
        await m.signIn(with: .apple)
        XCTAssertEqual(m.state, .signedOut)
        XCTAssertNotNil(m.problem)
    }

    func testARefusedExchangeOrKeychainLeavesNobodySignedIn() async {
        returnsCode()
        remote.answer = { _ in (Data("invalid or expired code".utf8), 400) }
        let m = model()
        await m.signIn(with: .google)
        XCTAssertEqual(m.state, .signedOut)
        XCTAssertNil(store.token)
        XCTAssertNotNil(m.problem)

        grants()
        store.refuses = true
        await m.signIn(with: .google)
        XCTAssertEqual(m.state, .signedOut, "a token that could not be kept must not read as signed in")
        XCTAssertNil(store.token)

        store.refuses = false
        remote.answer = { _ in (Data(#"{"token":"","account":{"id":"a","email":"e@example.org"}}"#.utf8), 200) }
        await m.signIn(with: .google)
        XCTAssertEqual(m.state, .signedOut)
    }

    func testRestoreAsksTheServiceAndForgetsADeadSession() async {
        store.token = "saved"
        grants()
        let m = model()
        await m.restore()
        XCTAssertEqual(m.state, .signedIn(.init(id: "acct1", email: "owner@example.org")))
        XCTAssertEqual(remote.requests[0].value(forHTTPHeaderField: "Authorization"), "Bearer saved")
        XCTAssertEqual(remote.requests[0].url?.path, "/v1/me")

        // The service no longer knows the session: forget it here too.
        remote.answer = { _ in (Data(), 401) }
        let gone = model()
        await gone.restore()
        XCTAssertEqual(gone.state, .signedOut)
        XCTAssertNil(store.token)

        // Offline is not signed out: the token is kept for next time.
        store.token = "saved"
        remote.answer = { _ in throw URLError(.notConnectedToInternet) }
        let offline = model()
        await offline.restore()
        XCTAssertEqual(store.token, "saved")
        XCTAssertNotNil(offline.problem)

        // With no saved session nothing is asked.
        store.token = nil
        remote.requests = []
        await model().restore()
        XCTAssertTrue(remote.requests.isEmpty)
    }

    func testSignOutForgetsTheTokenEvenWhenTheServiceIsUnreachable() async {
        returnsCode()
        grants()
        let m = model()
        await m.signIn(with: .google)
        remote.requests = []
        await m.signOut()
        XCTAssertEqual(m.state, .signedOut)
        XCTAssertNil(store.token)
        XCTAssertNil(m.problem)
        XCTAssertEqual(remote.requests.map { $0.url?.path }, ["/auth/logout"])
        XCTAssertEqual(remote.requests[0].value(forHTTPHeaderField: "Authorization"), "Bearer session-token")

        await m.signIn(with: .google)
        remote.answer = { _ in throw URLError(.notConnectedToInternet) }
        await m.signOut()
        XCTAssertEqual(m.state, .signedOut)
        XCTAssertNil(store.token, "an unreachable service must not keep the token on this Mac")
        XCTAssertNotNil(m.problem)
    }

    func testDeleteDoesNothingWithoutConfirmation() async {
        returnsCode()
        grants()
        let m = model()
        await m.signIn(with: .google)
        let identity = CommandemAccountIdentity(id: "acct1", email: "owner@example.org")
        remote.requests = []
        remote.answer = { _ in (Data(), 204) }
        await m.deleteAccount()
        XCTAssertEqual(m.state, .signedIn(identity))
        XCTAssertEqual(store.token, "session-token")
        XCTAssertTrue(remote.requests.isEmpty, "no delete request without the owner's confirmation")
    }

    func testDeleteOnlySignsOutWhenTheServiceConfirms() async {
        returnsCode()
        grants()
        let m = model()
        await m.signIn(with: .google)
        let identity = CommandemAccountIdentity(id: "acct1", email: "owner@example.org")

        for status in [409, 500, 0] {
            remote.answer = { _ in
                if status == 0 { throw URLError(.timedOut) }
                return (Data(), status)
            }
            await m.deleteAccount(confirmed: true)
            XCTAssertEqual(m.state, .signedIn(identity), "status \(status)")
            XCTAssertEqual(store.token, "session-token", "status \(status)")
            XCTAssertEqual(m.problem?.contains("only Owner"), status == 409, "status \(status)")
        }

        remote.requests = []
        remote.answer = { _ in (Data(), 204) }
        await m.deleteAccount(confirmed: true)
        XCTAssertEqual(m.state, .signedOut)
        XCTAssertNil(store.token)
        XCTAssertNil(m.problem)
        XCTAssertEqual(remote.requests[0].url?.path, "/v1/account/delete")
        XCTAssertEqual(body(remote.requests[0]), ["confirm": "delete"])
    }

    // Behavioral test: it uses only API that exists without the change. After the service
    // confirms a delete, the visible Commandem account section must say what was deleted.
    private final class NonKeyWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect { rect }
    }

    /// Every accessibility label, title and value in the hosted view (the same walk
    /// ChatAlertDockTests uses). SwiftUI only builds that tree when accessibility is enabled.
    private func axText<V: View>(of view: V) -> String {
        _ = NSApplication.shared
        let size = CGSize(width: 760, height: 260)
        let host = NSHostingView(rootView: AnyView(view.frame(width: size.width, height: size.height)
            .environment(\.accessibilityEnabled, true)))
        host.frame = CGRect(origin: .zero, size: size)
        let win = NonKeyWindow(contentRect: CGRect(x: -10000, y: -10000, width: size.width, height: size.height),
                               styleMask: .borderless, backing: .buffered, defer: false)
        win.isReleasedWhenClosed = false
        win.animationBehavior = .none
        win.contentView = host
        win.orderFront(nil) // offscreen and never key: no activation
        defer { win.orderOut(nil); win.contentView = nil; win.close() }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.2))
        host.layoutSubtreeIfNeeded()
        var pending: [NSObject] = [host], seen = Set<ObjectIdentifier>(), out: [String] = []
        while !pending.isEmpty, seen.count < 3000 {
            let object = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            for name in ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"] {
                let sel = NSSelectorFromString(name)
                guard object.responds(to: sel), let raw = object.perform(sel)?.takeUnretainedValue() else { continue }
                if let a = raw as? NSAttributedString { out.append(a.string) } else if let n = raw as? NSString { out.append(n as String) }
            }
            if let accessible = object as? any NSAccessibilityProtocol {
                pending += (accessible.accessibilityChildren() ?? []).compactMap { $0 as? NSObject }
                pending += (accessible.accessibilityContents() ?? []).compactMap { $0 as? NSObject }
                pending += (accessible.accessibilityChildrenInNavigationOrder() ?? []).compactMap { $0 as? NSObject }
            }
            pending += (object.accessibilityAttributeValue(.children) as? [Any] ?? []).compactMap { $0 as? NSObject }
            if let view = object as? NSView { pending += view.subviews }
        }
        return out.filter { !$0.isEmpty }.joined(separator: "\n")
    }

    func testAfterDeleteTheVisibleSectionSaysTheAccountWasDeleted() async {
        returnsCode()
        grants()
        let m = model()
        await m.signIn(with: .google)
        remote.answer = { _ in (Data(), 204) }
        await m.deleteAccount(confirmed: true)
        XCTAssertEqual(m.state, .signedOut)
        let text = axText(of: CommandemAccountSection(model: m))
        XCTAssertTrue(text.contains("Optional. One identity"),
                      "control: the extraction must see the signed-out copy, or this test proves nothing: \(text)")
        XCTAssertTrue(text.contains("Your Commandem account is deleted. Its sign-in links no longer work."),
                      "the owner is told what was deleted: \(text)")
    }

    /// After a successful delete the owner sees what was deleted, in the web
    /// page's words (78f65a108); a failure shows its error and no confirmation.
    /// The confirmation clears on the next action.
    func testDeleteConfirmsWhatWasDeletedAndAFailureShowsItsError() async {
        returnsCode()
        grants()
        let m = model()
        await m.signIn(with: .google)
        XCTAssertNil(m.confirmation)

        remote.answer = { _ in (Data(), 500) }
        await m.deleteAccount(confirmed: true)
        XCTAssertNil(m.confirmation, "a failed delete confirms nothing")
        XCTAssertEqual(m.problem, "The account was not deleted. Try again.")

        remote.answer = { _ in (Data(), 204) }
        await m.deleteAccount(confirmed: true)
        XCTAssertEqual(m.state, .signedOut)
        XCTAssertNil(m.problem)
        XCTAssertEqual(m.confirmation, "Your Commandem account is deleted. Its sign-in links no longer work.")

        await m.signIn(with: .google)
        XCTAssertNil(m.confirmation, "the next action clears the confirmation")
    }

    func testNothingHappensWithoutAConfiguredService() async {
        let m = CommandemAccountModel(service: nil, web: web, tokens: store, transport: remote)
        store.token = "stale"
        XCTAssertFalse(m.isAvailable)
        await m.signIn(with: .google)
        await m.restore()
        XCTAssertTrue(web.opened.isEmpty)
        XCTAssertTrue(remote.requests.isEmpty)
        XCTAssertEqual(m.state, .signedOut)
    }

    func testServiceURLMustBeAnHTTPSOrigin() {
        let url: ([String: String], String?) -> URL? = { CommandemAccountConfig.serviceURL(environment: $0, stored: $1) }
        XCTAssertNil(url([:], nil), "no hosted service exists yet, so nothing is configured by default")
        XCTAssertEqual(url(["COMMANDEM_ACCOUNT_URL": "https://account.example.test"], nil)?.host, "account.example.test")
        XCTAssertEqual(url([:], "https://account.example.test/")?.host, "account.example.test")
        XCTAssertEqual(url(["COMMANDEM_ACCOUNT_URL": "https://a.example.test"], "https://b.example.test")?.host, "a.example.test")
        for bad in ["http://account.example.test", "https://account.example.test/path", "https://user:pw@account.example.test",
                    "https://account.example.test?x=1", "account.example.test", "commandem://account"] {
            XCTAssertNil(url(["COMMANDEM_ACCOUNT_URL": bad], "https://fallback.example.test"), bad)
        }
    }

    /// M2 of the 2026-11-24 review: a saved token is sent only to the origin
    /// that issued it, so a changed preference cannot collect it.
    func testTokenIsOnlySentToTheOriginThatIssuedIt() async {
        store.token = "saved"
        store.origin = "https://account.example.test"
        grants()
        let elsewhere = CommandemAccountModel(service: URL(string: "https://evil.example")!, web: web, tokens: store, transport: remote)
        await elsewhere.restore()
        XCTAssertTrue(remote.requests.isEmpty, "the token went to another origin")
        XCTAssertEqual(elsewhere.state, .signedOut)
        XCTAssertEqual(store.token, "saved", "the right origin must still find its token")

        // Signing out, deleting and a fresh sign-in against the wrong origin send nothing either.
        await elsewhere.signOut()
        await elsewhere.deleteAccount(confirmed: true)
        XCTAssertTrue(remote.requests.isEmpty)

        // A session saved with no origin (an older build) is never trusted.
        store.origin = nil
        await model().restore()
        XCTAssertTrue(remote.requests.isEmpty)

        // The origin of a new sign-in is recorded with its token.
        store.token = nil
        returnsCode()
        await model().signIn(with: .google)
        XCTAssertEqual(store.origin, "https://account.example.test")
    }

    func testReleaseBuildsIgnorePreferenceAndEnvironmentOverrides() {
        let env = ["COMMANDEM_ACCOUNT_URL": "https://evil.example"]
        func url(_ stored: String?, overrides: Bool, production: String?) -> URL? {
            CommandemAccountConfig.serviceURL(environment: env, stored: stored, allowOverrides: overrides, production: production)
        }
        XCTAssertNil(url("https://evil.example", overrides: false, production: nil), "an override was honored in a release build")
        XCTAssertEqual(url("https://evil.example", overrides: false, production: "https://account.example.test")?.host, "account.example.test")
        XCTAssertEqual(url(nil, overrides: true, production: "https://account.example.test")?.host, "evil.example", "debug builds keep the override")
    }

    func testCopyIsPlainAndSaysOptional() {
        let copy = [CommandemAccountSection.title, CommandemAccountSection.pitch,
                    CommandemAccountSection.privacy, CommandemAccountSection.separation]
        for text in copy {
            XCTAssertFalse(text.contains("\u{2014}") || text.contains("\u{2013}"), text)
        }
        XCTAssertTrue(CommandemAccountSection.pitch.hasPrefix("Optional."))
        XCTAssertTrue(CommandemAccountSection.privacy.contains("Keychain"))
        XCTAssertEqual(CommandemAccountProvider.allCases.map(\.label), ["Apple", "Google", "GitHub"])
    }
}
