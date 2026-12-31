import Foundation
import Network
import WebKit

// Loopback takes the app to fyrd without the system's resolver
// (V0.mac-loopback). WKWebView and URLSession ask it for fyr.localhost, and
// macOS before 26 does not know the names under localhost (WebKit bug 160504).
//
// From macOS 14 the app is its own proxy for that one name: a CONNECT to
// fyr.localhost:PORT becomes a connection to this Mac's PORT, and the page
// keeps its origin (decision 0028). It holds no right: whoever can reach the
// listener can reach the port itself. macOS 13 cannot give a web view a
// proxy, so there the app's own origin is http://localhost:PORT.
final class Loopback {
  static let host = "fyr.localhost"
  static let shared = Loopback()

  private let queue = DispatchQueue(label: "fyr.loopback")
  private let lock = NSLock()
  private var listener: NWListener?

  static var canProxy: Bool {
    if #available(macOS 14.0, *) { return true }
    return false
  }

  // address is u as this app can load it.
  static func address(_ u: URL, proxied: Bool = canProxy) -> URL {
    guard !proxied, u.host?.lowercased() == host, var c = URLComponents(url: u, resolvingAgainstBaseURL: true) else { return u }
    c.host = "localhost"
    return c.url ?? u
  }

  // port is the proxy's, started when it does not run; nil when it cannot.
  func port() -> UInt16? {
    lock.lock()
    defer { lock.unlock() }
    if let l = listener, case .ready = l.state, let p = l.port { return p.rawValue }
    listener?.cancel()
    listener = nil
    let on = NWParameters.tcp
    on.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
    guard let l = try? NWListener(using: on) else { return nil }
    let up = DispatchSemaphore(value: 0)
    l.stateUpdateHandler = { s in
      switch s {
      case .ready, .failed, .cancelled: up.signal()
      default: break
      }
    }
    l.newConnectionHandler = { [queue] c in
      c.start(queue: queue)
      Self.greet(c, Data(), queue)
    }
    l.start(queue: queue)
    guard up.wait(timeout: .now() + 2) == .success, case .ready = l.state, let p = l.port else {
      l.cancel()
      return nil
    }
    listener = l
    return p.rawValue
  }

  // proxy names fyr.localhost only: every other address goes its usual way.
  @available(macOS 14.0, *)
  func proxy() -> ProxyConfiguration? {
    guard let p = port().flatMap(NWEndpoint.Port.init(rawValue:)) else { return nil }
    var c = ProxyConfiguration(httpCONNECTProxy: .hostPort(host: "127.0.0.1", port: p), tlsOptions: nil)
    c.matchDomains = [Self.host]
    return c
  }

  func use(in store: WKWebsiteDataStore) {
    if #available(macOS 14.0, *), let p = proxy() { store.proxyConfigurations = [p] }
  }

  // The system's own proxies are never used: the request carries the owner's token.
  func use(in cfg: URLSessionConfiguration, for origin: URL) {
    if #available(macOS 14.0, *), origin.host?.lowercased() == Self.host, let p = proxy() {
      cfg.proxyConfigurations = [p] // an empty connectionProxyDictionary would turn it off
    } else {
      cfg.connectionProxyDictionary = [:]
    }
  }

  // target reads the port of "CONNECT fyr.localhost:PORT HTTP/1.1"; nil for anything else.
  static func target(_ head: String) -> UInt16? {
    let words = head.prefix { !$0.isNewline }.split(separator: " ")
    guard words.count == 3, words[0] == "CONNECT" else { return nil }
    let to = words[1].split(separator: ":")
    guard to.count == 2, to[0].lowercased() == host, let p = UInt16(to[1]), p > 0 else { return nil }
    return p
  }

  private static func greet(_ c: NWConnection, _ had: Data, _ queue: DispatchQueue) {
    c.receive(minimumIncompleteLength: 1, maximumLength: 8192) { d, _, end, err in
      let got = had + (d ?? Data())
      guard let sep = got.range(of: Data("\r\n\r\n".utf8)) else {
        if end || err != nil || got.count > 8192 { return c.cancel() }
        return greet(c, got, queue)
      }
      guard let p = target(String(decoding: got[..<sep.lowerBound], as: UTF8.self)), let port = NWEndpoint.Port(rawValue: p) else {
        return refuse(c, "403 Forbidden")
      }
      dial(c, port, first: Data(got[sep.upperBound...]), queue)
    }
  }

  private static func dial(_ c: NWConnection, _ port: NWEndpoint.Port, first: Data, _ queue: DispatchQueue) {
    let to = NWParameters.tcp
    to.preferNoProxies = true
    let up = NWConnection(host: "localhost", port: port, using: to) // fyrd listens on 127.0.0.1 or ::1
    var open = false
    up.stateUpdateHandler = { s in
      switch s {
      case .ready where !open:
        open = true
        c.send(content: Data("HTTP/1.1 200 OK\r\n\r\n".utf8), completion: .contentProcessed { _ in
          if !first.isEmpty { up.send(content: first, completion: .contentProcessed { _ in }) }
          let both = Both { c.cancel(); up.cancel() }
          pump(c, up, both)
          pump(up, c, both)
        })
      case .waiting where !open, .failed where !open: // waiting: refused now, and it would try again
        up.cancel()
        refuse(c, "502 Bad Gateway")
      default: break
      }
    }
    up.start(queue: queue)
  }

  private static func refuse(_ c: NWConnection, _ status: String) {
    c.send(content: Data("HTTP/1.1 \(status)\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".utf8), completion: .contentProcessed { _ in c.cancel() })
  }

  // Both closes the pair when each direction has ended, or at once on an error.
  // It runs on the proxy's queue only.
  private final class Both {
    private var left = 2
    private let close: () -> Void
    init(_ close: @escaping () -> Void) { self.close = close }
    func ended(broken: Bool) {
      left = broken ? 0 : left - 1
      if left <= 0 { close() }
    }
  }

  private static func pump(_ from: NWConnection, _ to: NWConnection, _ both: Both) {
    from.receive(minimumIncompleteLength: 1, maximumLength: 65536) { d, _, end, err in
      let last = end || err != nil
      let next: (NWError?) -> Void = { failed in
        if last || failed != nil { return both.ended(broken: err != nil || failed != nil) }
        pump(from, to, both) // only now: a slow reader slows the sender
      }
      if last {
        to.send(content: d, contentContext: .finalMessage, isComplete: true, completion: .contentProcessed(next))
      } else {
        to.send(content: d, completion: .contentProcessed(next))
      }
    }
  }
}
