import Foundation

// Device is this app as fyrd holds it, from POST /push/native. With its
// notifications off it is a quiet one (V0.native-quiet-device): it keeps the
// list of what waits and quick entry, and gets no notification.
public struct Device: Equatable {
  public var endpoint: String
  // deaf: the notifications are off, and fyrd is from before the quiet device
  // and would go on sending them. Then the app reads nothing.
  public var deaf: Bool

  public init(endpoint: String, deaf: Bool = false) {
    self.endpoint = endpoint
    self.deaf = deaf
  }

  public static func body(endpoint: String?, name: String, cookie: String?, off: Bool) -> [String: Any] {
    var b: [String: Any] = ["endpoint": endpoint ?? "", "device": name, "offers": offersVersion]
    if let cookie { b["cookie"] = cookie }
    if off { b["quiet"] = true }
    return b
  }

  public static func read(_ http: HTTPReply?, off: Bool) -> Device? {
    struct Out: Decodable { let endpoint: String?, quiet: Bool? }
    guard let http, http.status == 200, let out = try? JSONDecoder().decode(Out.self, from: http.body),
      let ep = out.endpoint, !ep.isEmpty
    else { return nil }
    return Device(endpoint: ep, deaf: off && out.quiet != true)
  }

  // What the window's page hears (pwa.ts). In the reply to "off" an endpoint
  // means "remove this device", so only one fyrd cannot keep quiet is named.
  // nil: fyrd did not answer, and hears it when the app reaches it again.
  public static func offReply(_ d: Device?) -> [String: Any] {
    guard let d, d.deaf else { return ["on": false] }
    return ["on": false, "endpoint": d.endpoint]
  }

  // In "status" the endpoint is there while the notifications are off too:
  // the page tells fyrd what this window hides, and the list leaves it out.
  public static func status(endpoint: String?, off: Bool, denied: Bool) -> [String: Any] {
    var r: [String: Any] = ["on": !off && endpoint != nil, "denied": denied]
    if let endpoint { r["endpoint"] = endpoint }
    return r
  }
}
