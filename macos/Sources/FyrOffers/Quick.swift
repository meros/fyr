import Foundation

// Quick entry (decision 0057, 5): a new thread from one key.

public struct QuickProject: Codable, Equatable {
  public var ref: String
  public var name: String
  public var host: String
  public var online: Bool
  public var last: Bool?

  public init(ref: String, name: String, host: String, online: Bool, last: Bool? = nil) {
    self.ref = ref
    self.name = name
    self.host = host
    self.online = online
    self.last = last
  }

  // label names the host only when the projects are on several.
  public func label(among all: [QuickProject]) -> String {
    let several = Set(all.map(\.host)).count > 1
    return name + (several ? " · \(host)" : "") + (online ? "" : " (offline)")
  }

  // pick keeps the owner's choice while it is there, else takes the project
  // used last, else the first that can be reached.
  public static func pick(_ all: [QuickProject], chosen: String?) -> String? {
    if let chosen, all.contains(where: { $0.ref == chosen }) { return chosen }
    return (all.first { $0.last == true && $0.online } ?? all.first { $0.online } ?? all.first)?.ref
  }

  // read takes the list bare or as {"projects": [...]}.
  public static func read(_ d: Data) -> [QuickProject]? {
    struct Wrapped: Decodable { let projects: [QuickProject] }
    let dec = JSONDecoder()
    return (try? dec.decode([QuickProject].self, from: d)) ?? (try? dec.decode(Wrapped.self, from: d))?.projects
  }
}

public struct QuickImage: Equatable {
  public var mediaType: String
  public var data: Data
  public init(mediaType: String, data: Data) {
    self.mediaType = mediaType
    self.data = data
  }
}

// QuickDraft is what the owner has written. It lives until it was sent.
public struct QuickDraft {
  public static let maxImages = 4
  // The front takes 25 MB in all; base64 makes 3 bytes 4.
  public static let maxImageBytes = 18 * 1024 * 1024

  public private(set) var text = ""
  public private(set) var project: String?
  public private(set) var images: [QuickImage] = []
  public private(set) var sending = false
  // said is the line under the field: why it was not sent.
  public private(set) var said: String?
  private var commandId = UUID().uuidString

  public init(text: String = "") { self.text = text }

  public var isEmpty: Bool { trimmed.isEmpty && images.isEmpty }
  public var canSend: Bool { !sending && !isEmpty && project != nil }
  private var trimmed: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

  // A changed draft is another command; the same one sent again is the same
  // command, so a lost answer never starts two threads.
  private mutating func changed() {
    commandId = UUID().uuidString
    said = nil
  }

  public mutating func write(_ t: String) {
    guard t != text, !sending else { return }
    text = t
    changed()
  }

  public mutating func choose(_ ref: String?) {
    guard ref != project, !sending else { return }
    project = ref
    changed()
  }

  @discardableResult
  public mutating func attach(_ i: QuickImage) -> Bool {
    guard !sending else { return false }
    if images.count >= Self.maxImages {
      said = "At most \(Self.maxImages) pictures"
      return false
    }
    if images.reduce(i.data.count, { $0 + $1.data.count }) > Self.maxImageBytes {
      said = "The pictures are too large together"
      return false
    }
    images.append(i)
    changed()
    return true
  }

  public mutating func detach(_ i: Int) {
    guard images.indices.contains(i), !sending else { return }
    images.remove(at: i)
    changed()
  }

  // send is the body of POST /quick/thread; nil when there is nothing to send.
  public mutating func send() -> [String: Any]? {
    if !sending, !isEmpty, project == nil { said = "There is no project to start it in" }
    guard canSend, let project else { return nil }
    sending = true
    said = nil
    var b: [String: Any] = ["project": project, "text": trimmed, "commandId": commandId]
    if !images.isEmpty { b["images"] = images.map { ["mediaType": $0.mediaType, "data": $0.data.base64EncodedString()] } }
    return b
  }

  // answered says whether the thread started; only then the text goes.
  public mutating func answered(_ a: Answer) -> Bool {
    sending = false
    guard a.code == .done else {
      said = a.word.isEmpty ? "It was not sent" : a.word
      return false
    }
    let p = project
    self = QuickDraft()
    project = p
    return true
  }
}
