import Foundation

// Session signs the app in before its first page (V0.app-session-at-start),
// as internal/desktop/session.go does on Linux: it asks the front whether the
// cookie the window holds still works, and redeems a one-time link itself
// when it does not, so no sign-in page shows and no 401 is waited for (an
// install that observes answers none).
enum Session {
  static let cookie = "fyr_session"
  static let wait: TimeInterval = 4

  // The window's session cookie among all cookies, nil for none.
  static func held(in jar: [HTTPCookie], origin: URL) -> HTTPCookie? {
    let host = origin.host?.lowercased()
    return jar.first { $0.name == cookie && $0.domain.lowercased() == host }
  }

  // again is the session the app kept itself, as the front sets it
  // (internal/front/authmw.go setSession). WKWebView forgets the cookies of
  // localhost when the app quits, so on macOS 13 (V0.mac-loopback) each start
  // would sign in anew and leave one more device in Settings. nil for an
  // origin whose cookies WKWebView keeps.
  static func again(_ value: String?, origin: URL) -> HTTPCookie? {
    guard forgotten(origin), let value, !value.isEmpty else { return nil }
    return HTTPCookie(properties: [
      .name: cookie, .value: value, .domain: "localhost", .path: "/", HTTPCookiePropertyKey("HttpOnly"): "TRUE",
      .sameSitePolicy: HTTPCookieStringPolicy.sameSiteStrict, .expires: Date(timeIntervalSinceNow: 400 * 24 * 3600),
    ])
  }

  // now is the session to act as before the window has loaded: the cookie, or
  // the copy the app kept where WKWebView forgets it.
  static func now(in jar: [HTTPCookie], kept: String?, origin: URL) -> String? {
    (held(in: jar, origin: origin) ?? again(kept, origin: origin))?.value
  }

  static func forgotten(_ origin: URL) -> Bool { origin.host?.lowercased() == "localhost" }

  // state reads GET /auth/status: "in", "waiting" or "none"; nil for an answer that is none of Fyr's.
  static func state(_ data: Data?, status: Int?) -> String? {
    struct Out: Decodable { let state: String? }
    guard status == 200, let data, let s = (try? JSONDecoder().decode(Out.self, from: data))?.state, !s.isEmpty else { return nil }
    return s
  }

  static func request(_ method: String, _ path: String, origin: URL, have: String?, agent: String, body: Data? = nil) -> URLRequest? {
    guard let u = URL(string: path, relativeTo: origin)?.absoluteURL else { return nil }
    var r = URLRequest(url: u, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: wait)
    r.httpMethod = method
    r.httpShouldHandleCookies = false
    r.httpBody = body
    r.setValue("application/json", forHTTPHeaderField: "Content-Type")
    r.setValue("1", forHTTPHeaderField: "X-Fyr")
    r.setValue(agent, forHTTPHeaderField: "User-Agent") // names the device in Settings
    if let have { r.setValue("\(cookie)=\(have)", forHTTPHeaderField: "Cookie") }
    return r
  }

  // ensure returns a new session cookie when the held one does not work, and
  // nil when it does or when Fyr cannot tell; the page then loads as it is,
  // and a 401 or a failed load signs in as before. It blocks: call it off the
  // main thread.
  static func ensure(origin: URL, have: String?, agent: String, onceURL: () throws -> URL) -> HTTPCookie? {
    let cfg = URLSessionConfiguration.ephemeral
    Loopback.shared.use(in: cfg, for: origin)
    let net = URLSession(configuration: cfg)
    defer { net.finishTasksAndInvalidate() }
    func send(_ r: URLRequest?) -> (Data?, HTTPURLResponse?) {
      guard let r else { return (nil, nil) }
      let done = DispatchSemaphore(value: 0)
      var out: (Data?, HTTPURLResponse?) = (nil, nil)
      net.dataTask(with: r) { d, resp, _ in
        out = (d, resp as? HTTPURLResponse)
        done.signal()
      }.resume()
      done.wait()
      return out
    }
    let (body, status) = send(request("GET", "/auth/status", origin: origin, have: have, agent: agent))
    guard let s = state(body, status: status?.statusCode), s != "in" else { return nil }
    guard let link = try? onceURL(), Window.sameOrigin(link, origin), let token = link.fragment,
      let b = try? JSONEncoder().encode(["token": token])
    else { return nil }
    let (_, resp) = send(request("POST", "/auth/once", origin: origin, have: have, agent: agent, body: b))
    guard resp?.statusCode == 200, let fields = resp?.allHeaderFields as? [String: String] else { return nil }
    let minted: [HTTPCookie] = HTTPCookie.cookies(withResponseHeaderFields: fields, for: origin)
    return minted.first { $0.name == cookie && !$0.value.isEmpty }
  }
}
