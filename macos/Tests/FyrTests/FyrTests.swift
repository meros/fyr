import Darwin
import Foundation
import Network
import XCTest
@testable import FyrCore

final class FyrTests: XCTestCase {
  func testWindowResolveURLAndSameOrigin() throws {
    let origin = try XCTUnwrap(URL(string: "http://fyr.localhost:7777"))

    XCTAssertEqual(
      Window.resolveURL(path: "/?open=t_1", origin: origin)?.absoluteString,
      "http://fyr.localhost:7777/?open=t_1"
    )
    XCTAssertEqual(
      Window.resolveURL(path: "/?settings", origin: origin)?.absoluteString,
      "http://fyr.localhost:7777/?settings"
    )

    XCTAssertTrue(Window.sameOrigin(try XCTUnwrap(URL(string: "http://FYR.localhost:7777/path")), origin))
    XCTAssertFalse(Window.sameOrigin(try XCTUnwrap(URL(string: "http://fyr.localhost:8888/")), origin))
    XCTAssertFalse(Window.sameOrigin(try XCTUnwrap(URL(string: "https://fyr.localhost:7777/")), origin))
    XCTAssertFalse(Window.sameOrigin(try XCTUnwrap(URL(string: "https://example.com/")), origin))
    XCTAssertFalse(Window.sameOrigin(try XCTUnwrap(URL(string: "http://fyr.localhost:7777/")), nil))
  }

  func testWindowAllowedExternalURL() throws {
    let allowed = [
      "https://github.com/meros/fyr/pull/1",
      "HTTPS://example.com/path?a=1",
      "http://fyr.localhost:8888/",
      "mailto:user@example.com",
      "MAILTO:user@example.com",
    ]
    for raw in allowed {
      let u = try XCTUnwrap(URL(string: raw), "invalid URL: \(raw)")
      XCTAssertTrue(Window.isAllowedExternalURL(u), "expected allowed: \(raw)")
    }

    let blocked = [
      "file:///etc/passwd",
      "FILE:///etc/passwd",
      "ssh://host-a.example.com",
      "smb://host-a.example.com/share",
      "javascript:alert(1)",
      "fyr-shell:retry",
      "custom+app://open",
      "http:",
      "https:",
    ]
    for raw in blocked {
      let u = try XCTUnwrap(URL(string: raw), "invalid URL: \(raw)")
      XCTAssertFalse(Window.isAllowedExternalURL(u), "expected blocked: \(raw)")
    }
  }

  func testWindowCanHandlePushMessageRequiresMainFrameAndSameOrigin() throws {
    let origin = try XCTUnwrap(URL(string: "http://fyr.localhost:7777"))
    let same = try XCTUnwrap(URL(string: "http://fyr.localhost:7777/?open=t_1"))
    let other = try XCTUnwrap(URL(string: "https://example.com/"))

    XCTAssertTrue(Window.canHandlePushMessage(isMainFrame: true, url: same, origin: origin))
    XCTAssertFalse(Window.canHandlePushMessage(isMainFrame: false, url: same, origin: origin))
    XCTAssertFalse(Window.canHandlePushMessage(isMainFrame: true, url: other, origin: origin))
    XCTAssertFalse(Window.canHandlePushMessage(isMainFrame: true, url: nil, origin: origin))
    XCTAssertFalse(Window.canHandlePushMessage(isMainFrame: true, url: same, origin: nil))
  }

  func testSignInCooldownRateLimitsLoops() {
    var gate = SignInCooldown(gap: 30)
    let t0 = Date(timeIntervalSince1970: 1_700_000_000)

    XCTAssertTrue(gate.allow(at: t0))
    XCTAssertFalse(gate.allow(at: t0.addingTimeInterval(1)))
    XCTAssertFalse(gate.allow(at: t0.addingTimeInterval(29.9)))
    XCTAssertTrue(gate.allow(at: t0.addingTimeInterval(30)))
    XCTAssertFalse(gate.allow(at: t0.addingTimeInterval(35)))

    gate.record(at: t0.addingTimeInterval(100))
    XCTAssertFalse(gate.allow(at: t0.addingTimeInterval(120)))
    XCTAssertTrue(gate.allow(at: t0.addingTimeInterval(130)))

    gate.reset()
    XCTAssertTrue(gate.allow(at: t0.addingTimeInterval(131)))
  }

  // V0.app-session-at-start
  func testSessionFindsTheWindowsCookieAndReadsTheStatus() throws {
    let o = URL(string: "http://fyr.localhost:7777/")!
    func cookie(_ name: String, _ domain: String) -> HTTPCookie {
      HTTPCookie(properties: [.name: name, .value: "v", .domain: domain, .path: "/"])!
    }
    XCTAssertNil(Session.held(in: [cookie("fyr_session", "other.localhost"), cookie("x", "fyr.localhost")], origin: o))
    XCTAssertEqual(Session.held(in: [cookie("fyr_session", "fyr.localhost")], origin: o)?.value, "v")
    XCTAssertEqual(Session.state(Data(#"{"state":"in"}"#.utf8), status: 200), "in")
    XCTAssertEqual(Session.state(Data(#"{"state":"none"}"#.utf8), status: 200), "none")
    XCTAssertNil(Session.state(Data("<html>".utf8), status: 200))
    XCTAssertNil(Session.state(Data(#"{"state":"none"}"#.utf8), status: 502))
    let r = Session.request("POST", "/auth/once", origin: o, have: "abc", agent: "UA")!
    XCTAssertEqual(r.url?.absoluteString, "http://fyr.localhost:7777/auth/once")
    XCTAssertEqual(r.value(forHTTPHeaderField: "Cookie"), "fyr_session=abc")
    XCTAssertEqual(r.value(forHTTPHeaderField: "X-Fyr"), "1")
  }

  // No Fyr at the origin: no session is made and no link is asked for.
  func testSessionLeavesAnOriginThatDoesNotAnswer() {
    var asked = false
    let c = Session.ensure(origin: URL(string: "http://127.0.0.1:1/")!, have: nil, agent: "UA") {
      asked = true
      return URL(string: "http://127.0.0.1:1/auth/once#t")!
    }
    XCTAssertNil(c)
    XCTAssertFalse(asked)
  }

  // V0.mac-loopback: fyr.localhost answers whatever the system's resolver
  // says, on the origin itself where macOS lets the app carry it. On a macOS
  // 15 this fails without the proxy.
  func testLoopbackReachesFyrWithoutTheResolver() throws {
    let served = DispatchQueue(label: "served")
    let l = try NWListener(using: .tcp, on: .any)
    let up = expectation(description: "listening")
    l.stateUpdateHandler = { if case .ready = $0 { up.fulfill() } }
    var asked: [String] = []
    l.newConnectionHandler = { c in
      c.start(queue: served)
      c.receive(minimumIncompleteLength: 1, maximumLength: 65536) { d, _, _, _ in
        asked.append(String(decoding: d ?? Data(), as: UTF8.self))
        let body = #"{"state":"in"}"#
        c.send(
          content: Data("HTTP/1.1 200 OK\r\nContent-Length: \(body.utf8.count)\r\nConnection: close\r\n\r\n\(body)".utf8),
          contentContext: .finalMessage, isComplete: true, completion: .contentProcessed { _ in })
      }
    }
    l.start(queue: served)
    defer { l.cancel() }
    wait(for: [up], timeout: 5)
    let port = try XCTUnwrap(l.port).rawValue
    let origin = Loopback.address(URL(string: "http://fyr.localhost:\(port)/")!)
    XCTAssertNil(Session.ensure(origin: origin, have: "abc", agent: "UA") { throw Owner.Failure(description: "no link is needed") })
    let head = served.sync { asked }
    XCTAssertEqual(head.count, 1)
    XCTAssertTrue(head.first?.contains("GET /auth/status HTTP/1.1") ?? false)
    XCTAssertTrue(head.first?.contains("Host: \(origin.host!):\(port)") ?? false)
  }

  func testLoopbackTakesOnlyFyrsNameAndPort() {
    XCTAssertEqual(Loopback.target("CONNECT fyr.localhost:7777 HTTP/1.1\r\nHost: x"), 7777)
    for bad in ["CONNECT example.com:443 HTTP/1.1", "CONNECT fyr.localhost HTTP/1.1", "CONNECT fyr.localhost:0 HTTP/1.1", "GET http://fyr.localhost:7777/ HTTP/1.1", ""] {
      XCTAssertNil(Loopback.target(bad), bad)
    }
  }

  // macOS 13 has no proxy for a web view: the app's own origin is localhost.
  func testLoopbackAddressWithoutAProxy() {
    let link = URL(string: "http://fyr.localhost:7777/auth/once#tok")!
    XCTAssertEqual(Loopback.address(link, proxied: true), link)
    XCTAssertEqual(Loopback.address(link, proxied: false).absoluteString, "http://localhost:7777/auth/once#tok")
    let other = URL(string: "http://127.0.0.1:7777/")!
    XCTAssertEqual(Loopback.address(other, proxied: false), other)
  }

  // On localhost the app keeps the session itself: WKWebView forgets it.
  func testSessionComesBackOnLocalhostOnly() throws {
    let local = URL(string: "http://localhost:7777/")!
    let c = try XCTUnwrap(Session.again("abc", origin: local))
    XCTAssertEqual(Session.held(in: [c], origin: local)?.value, "abc")
    XCTAssertTrue(c.isHTTPOnly)
    XCTAssertEqual(c.sameSitePolicy, .sameSiteStrict)
    XCTAssertFalse(c.isSecure)
    XCTAssertNil(Session.again(nil, origin: local))
    XCTAssertNil(Session.again("abc", origin: URL(string: "http://fyr.localhost:7777/")!))
    // Notifications sign in before the window has loaded: the cookie first, then the copy.
    XCTAssertEqual(Session.now(in: [c], kept: "old", origin: local), "abc")
    XCTAssertEqual(Session.now(in: [], kept: "old", origin: local), "old")
    XCTAssertNil(Session.now(in: [], kept: "old", origin: URL(string: "http://fyr.localhost:7777/")!))
  }

  func testWindowBadgeAndHTML() {
    XCTAssertEqual(Window.badge(for: "(3) Fyr"), "3")
    XCTAssertNil(Window.badge(for: "(0) Fyr"))
    XCTAssertNil(Window.badge(for: "Fyr"))
    XCTAssertNil(Window.badge(for: nil))
    XCTAssertEqual(Window.html("a < b & c"), "a &lt; b &amp; c")
  }

  func testUpdaterPickRelease() {
    let releases: [[String: Any]] = [
      [
        "tag_name": "app-draft123",
        "draft": true,
        "assets": [["name": "Fyr.app.zip", "browser_download_url": "https://example.com/draft.zip"]],
      ],
      [
        "tag_name": "build-abc123",
        "draft": false,
        "assets": [["name": "fyrd-darwin-arm64", "browser_download_url": "https://example.com/fyrd"]],
      ],
      [
        "tag_name": "app-insecure",
        "draft": false,
        "assets": [["name": "Fyr.app.zip", "browser_download_url": "http://example.com/insecure.zip"]],
      ],
      [
        "tag_name": "app-1234567890ab",
        "draft": false,
        "assets": [["name": "Fyr.app.zip", "browser_download_url": "https://example.com/Fyr.app.zip"]],
      ],
    ]
    let picked = Updater.pickRelease(releases)
    XCTAssertEqual(picked?.tag, "app-1234567890ab")
    XCTAssertEqual(picked?.version, "1234567890ab")
    XCTAssertEqual(picked?.zipURL.absoluteString, "https://example.com/Fyr.app.zip")

    let versioned: [[String: Any]] = [
      [
        "tag_name": "v1.2.3",
        "draft": false,
        "assets": [["name": "Fyr.app.zip", "browser_download_url": "https://example.com/v1.2.3.zip"]],
      ]
    ]
    let pickedV = Updater.pickRelease(versioned)
    XCTAssertEqual(pickedV?.tag, "v1.2.3")
    XCTAssertEqual(pickedV?.version, "v1.2.3")

    XCTAssertNil(Updater.pickRelease([]))
  }

  func testUpdaterRunDrainsLargeStderrWithoutDeadlock() {
    // Emit >64 KB on stderr (128 KB) and exit non-zero; reading stderr before
    // waitUntilExit avoids pipe buffer deadlock.
    XCTAssertThrowsError(
      try Updater.run("/bin/sh", ["-c", "dd if=/dev/zero bs=1024 count=128 2>/dev/null | tr '\\0' 'x' >&2; exit 1"])
    ) { err in
      let msg = "\(err)"
      XCTAssertTrue(msg.contains("xxxx"), "expected drained stderr in error, got: \(msg.prefix(80))")
    }
  }

  func testNotifierEncodeQueryValue() {
    XCTAssertEqual(Notifier.encodeQueryValue("native:a&b=c+d e/f%g"), "native%3Aa%26b%3Dc%2Bd%20e%2Ff%25g")
    XCTAssertEqual(Notifier.encodeQueryValue("abc-123_456.789~"), "abc-123_456.789~")
  }

  func testNotifierIsStale() {
    XCTAssertFalse(Notifier.isStale(shown: nil, current: "asking"))
    XCTAssertFalse(Notifier.isStale(shown: nil, current: "failed"))
    XCTAssertTrue(Notifier.isStale(shown: nil, current: "working"))

    XCTAssertTrue(Notifier.isStale(shown: "quota", current: "working"))
    XCTAssertTrue(Notifier.isStale(shown: "quota", current: "settled"))
    XCTAssertTrue(Notifier.isStale(shown: "quota", current: "archived"))
    XCTAssertFalse(Notifier.isStale(shown: "quota", current: "asking"))

    XCTAssertFalse(Notifier.isStale(shown: "asking", current: "asking"))
    XCTAssertTrue(Notifier.isStale(shown: "asking", current: "working"))
  }

  func testOwnerStreamControlCancelsBlockingRead() throws {
    let sockPath = "/tmp/fyr-test-\(UUID().uuidString.prefix(8)).sock"
    Darwin.unlink(sockPath)
    defer { Darwin.unlink(sockPath) }

    let srv = Darwin.socket(AF_UNIX, SOCK_STREAM, 0)
    XCTAssertGreaterThanOrEqual(srv, 0)
    defer { Darwin.close(srv) }

    var addr = sockaddr_un()
    addr.sun_family = sa_family_t(AF_UNIX)
    let bytes = Array(sockPath.utf8)
    withUnsafeMutableBytes(of: &addr.sun_path) { p in
      for (i, b) in bytes.enumerated() { p[i] = b }
      p[bytes.count] = 0
    }
    let bound = withUnsafePointer(to: &addr) {
      $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
        Darwin.bind(srv, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
      }
    }
    XCTAssertEqual(bound, 0)
    XCTAssertEqual(Darwin.listen(srv, 1), 0)

    let connected = expectation(description: "server sent headers")
    let finished = expectation(description: "stream exited on cancel")
    var clientFD: Int32 = -1
    defer { if clientFD >= 0 { Darwin.close(clientFD) } }

    DispatchQueue.global().async {
      clientFD = Darwin.accept(srv, nil, nil)
      guard clientFD >= 0 else { return }
      var req = [UInt8](repeating: 0, count: 1024)
      _ = Darwin.read(clientFD, &req, req.count)
      let resp = Array("HTTP/1.0 200 OK\r\n\r\n".utf8)
      _ = resp.withUnsafeBytes { Darwin.write(clientFD, $0.baseAddress, resp.count) }
      connected.fulfill()
    }

    let ctrl = Owner.StreamControl()
    DispatchQueue.global().async {
      _ = try? Owner.stream(socket: sockPath, route: "/push/native/stream", idle: 30, control: ctrl) { _ in }
      finished.fulfill()
    }

    wait(for: [connected], timeout: 3)
    ctrl.cancel()
    wait(for: [finished], timeout: 3)
  }
}
