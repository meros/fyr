import Foundation

// Press is one press of a notification's action, as POST /push/native/act
// takes it. A repeat with the same commandId changes nothing.
public struct Press: Equatable {
  public var push: Push
  public var action: String
  public var text: String?
  public var commandId: String

  public init(push: Push, action: String, text: String? = nil, commandId: String = UUID().uuidString) {
    self.push = push
    self.action = action
    self.text = text
    self.commandId = commandId
  }

  public func body(endpoint: String) -> [String: Any] {
    var b: [String: Any] = ["endpoint": endpoint, "notice": push.notice ?? "", "action": action, "commandId": commandId]
    if let text { b["text"] = text }
    return b
  }
}

// Answer is what the front said to a press or to a new thread.
public struct Answer: Equatable {
  public enum Code: String {
    case done, handled, changed, locked, offline, unsure
  }

  public var code: Code
  public var word: String
  public var ref: String?

  public init(_ code: Code, _ word: String, ref: String? = nil) {
    self.code = code
    self.word = word
    self.ref = ref
  }

  // The front cannot be reached: nothing was sent.
  public static let noFyr = Answer(.offline, "Fyr does not answer. Nothing was sent")
  // It was sent, and no answer came.
  public static let noAnswer = Answer(.unsure, "No answer from Fyr. Try again or open Fyr")

  // read is nil when the front no longer knows this device (404): the app
  // registers again and sends the same command once more.
  public static func read(_ http: HTTPReply?) -> Answer? {
    guard let http else { return noAnswer }
    struct Out: Decodable { let code: String?, word: String?, ref: String?, error: String? }
    let out = try? JSONDecoder().decode(Out.self, from: http.body)
    switch http.status {
    case 200:
      guard let out, let raw = out.code else { return noAnswer }
      // A code of a newer front: it did not say done, so it is not done.
      return Answer(Code(rawValue: raw) ?? .changed, out.word ?? "", ref: out.ref)
    case 404: return nil
    case 400..<500: return Answer(.changed, "Fyr refused it: \(out?.error ?? "status \(http.status)")")
    default: return noAnswer
    }
  }
}

// HTTPReply is a whole HTTP/1.x reply as it is read off the owner socket.
public struct HTTPReply: Equatable {
  public var status: Int
  public var body: Data

  public init?(_ raw: Data) {
    guard let sep = raw.range(of: Data("\r\n\r\n".utf8)) else { return nil }
    let first = String(decoding: raw[..<sep.lowerBound], as: UTF8.self).components(separatedBy: "\r\n").first ?? ""
    let words = first.split(separator: " ")
    guard words.count >= 2, words[0].hasPrefix("HTTP/1."), let s = Int(words[1]) else { return nil }
    status = s
    body = Data(raw[sep.upperBound...])
  }
}
