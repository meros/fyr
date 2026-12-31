import Foundation

// The lines of GET /push/native/stream (decision 0057, docs/API-v0.md). The
// front decides what a notification offers; the app draws it and sends back
// which action was pressed. It holds no rule about threads, merges or devices.

// offersVersion is the version of the contract this app reads.
public let offersVersion = 1

public struct Action: Codable, Equatable {
  public var id: String
  public var label: String
  public var role: String
  public var suggested: Bool?

  public init(id: String, label: String, role: String, suggested: Bool? = nil) {
    self.id = id
    self.label = label
    self.role = role
    self.suggested = suggested
  }

  // title is the button's text: macOS has no look for the suggested one.
  public var title: String { suggested == true ? "\(label) (suggested)" : label }

  // open is the one action the app does itself; every other one writes, one
  // with a role this build does not know too.
  public var writes: Bool { role != "open" }
}

public struct ReplyField: Codable, Equatable {
  public var placeholder: String
  public init(placeholder: String) { self.placeholder = placeholder }
}

// Push is one notification: today's payload and the offer beside it.
public struct Push: Codable, Equatable {
  public var title: String?
  public var body: String?
  public var threadId: String?
  public var host: String?
  public var state: String?
  public var url: String?
  public var notice: String?
  public var actions: [Action]?
  public var reply: ReplyField?
  public var complete: Bool?
  public var `private`: String?

  public init() {}

  public var ref: String {
    let t = threadId ?? "", h = host ?? ""
    return t.isEmpty ? "" : (h.isEmpty ? t : "\(h)/\(t)")
  }

  // id is the notification's identifier: one per thread, which a newer push
  // replaces; a summary per title, a workspace per address.
  public var id: String {
    if !ref.isEmpty { return ref }
    if state == "summary" { return "summary:\(title ?? "Fyr")" }
    if let url, !url.isEmpty { return "url:\(url)" }
    return ""
  }

  // path is what a click opens in the window.
  public var path: String { openPath(ref: ref, url: url) }
}

// openPath is the page for a thread or, with url, for a workspace. An address
// that is not a path on Fyr's own origin is left out.
public func openPath(ref: String, url: String?) -> String {
  if let url, url.hasPrefix("/"), !url.hasPrefix("//"), !url.hasPrefix("/\\") { return url }
  return ref.isEmpty ? "/" : "/?open=" + encodeQueryValue(ref)
}

// RFC 3986 unreserved characters: percent-encode &, =, +, spaces, and all
// other delimiters so query values cannot break or inject query parameters.
private let queryValueAllowed = CharacterSet(
  charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")

public func encodeQueryValue(_ value: String) -> String {
  value.addingPercentEncoding(withAllowedCharacters: queryValueAllowed) ?? value
}

// Waiting is what needs the owner: count is all of it, rows the first ones in
// the inbox's order and words.
public struct Waiting: Codable, Equatable {
  public struct Row: Codable, Equatable {
    public var ref: String
    public var title: String
    public var move: String
    public var subject: String
    public var url: String?

    public init(ref: String, title: String, move: String, subject: String, url: String? = nil) {
      self.ref = ref
      self.title = title
      self.move = move
      self.subject = subject
      self.url = url
    }

    public var path: String { openPath(ref: ref, url: url) }
  }

  public var count: Int
  public var working: Int
  public var rows: [Row]

  public init(count: Int = 0, working: Int = 0, rows: [Row] = []) {
    self.count = count
    self.working = working
    self.rows = rows
  }

  // badge is the number beside the menu-bar icon.
  public var badge: String { count > 0 ? "\(count)" : "" }

  // more says what the rows leave out; the list never looks complete when it is not.
  public var more: String? { count > rows.count ? "\(count - rows.count) more in Fyr" : nil }

  public var headline: String {
    switch count {
    case ...0: return "Nothing waits for you"
    case 1: return "1 waits for you"
    default: return "\(count) wait for you"
    }
  }

  public var workingLine: String? {
    working > 0 ? (working == 1 ? "1 thread works" : "\(working) threads work") : nil
  }
}

public enum Line: Equatable {
  case push(Push)
  case withdraw(notice: String, ref: String)
  case waiting(Waiting)

  // read is nil for a sign of life, for what is no JSON, and for a kind this
  // build does not know: that must not become an empty notification.
  public static func read(_ s: String) -> Line? {
    guard !s.isEmpty else { return nil }
    struct Kind: Decodable { let type: String?, notice: String?, ref: String? }
    let d = Data(s.utf8), dec = JSONDecoder()
    guard let k = try? dec.decode(Kind.self, from: d) else { return nil }
    switch k.type ?? "" {
    case "": return (try? dec.decode(Push.self, from: d)).map(Line.push)
    case "withdraw": return k.notice.flatMap { $0.isEmpty ? nil : .withdraw(notice: $0, ref: k.ref ?? "") }
    case "waiting": return (try? dec.decode(Waiting.self, from: d)).map(Line.waiting)
    default: return nil
    }
  }
}
