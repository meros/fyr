import Foundation

// Card is one notification as it is drawn: what the shell gives macOS.
public struct Card: Equatable {
  public enum Button: Equatable {
    case press(Action)
    case reply(placeholder: String)
  }

  public enum Kind: String, Codable {
    case full // the front's words
    case hidden // the screen is locked: the neutral text, no action
    case refused // a press that did not go through, and why
  }

  public var push: Push
  public var kind: Kind
  public var title: String
  public var body: String
  public var buttons: [Button]
  // silent: it replaces one the owner has, so it makes no sound and shows no
  // banner (V0.no-interrupt).
  public var silent: Bool

  // quiet is news that asks nothing: no sound the first time either.
  public var quiet: Bool { push.state == "done" || push.state == "summary" }
  public var sounds: Bool { !silent && !quiet }

  // macOS lists at most ten actions of a category.
  static let maxButtons = 10

  static func full(_ p: Push, silent: Bool = false) -> Card {
    Card(push: p, kind: .full, title: p.title ?? "Fyr", body: p.body ?? "", buttons: buttons(p), silent: silent)
  }

  static func hidden(_ p: Push, silent: Bool = false) -> Card {
    Card(push: p, kind: .hidden, title: "Fyr", body: hiddenText(p), buttons: [], silent: silent)
  }

  public static func hiddenText(_ p: Push) -> String {
    if let t = p.private, !t.isEmpty { return t }
    return "Something waits for you"
  }

  // buttons are the front's actions in its order: macOS shows about two and
  // keeps the rest in Options. The reply goes after what finishes the job and
  // before what puts it off. Never some answers as if they were all: with too
  // many for a category, only Open and the reply are left.
  static func buttons(_ p: Push, limit: Int = maxButtons) -> [Button] {
    var acts = p.actions ?? []
    let reply = p.reply.map { Button.reply(placeholder: $0.placeholder) }
    let open = Action(id: "open", label: "Open", role: "open")
    if acts.count + (reply == nil ? 0 : 1) > limit { acts = [acts.first { !$0.writes } ?? open] }
    if p.complete == false, !acts.isEmpty {
      acts.removeAll { $0.role == "answer" }
      if !acts.contains(where: { !$0.writes }) { acts.insert(open, at: 0) }
    }
    var out = acts.map(Button.press)
    if let reply {
      let at = acts.lastIndex { $0.role == "answer" || $0.role == "settle" }.map { $0 + 1 } ?? min(1, out.count)
      out.insert(reply, at: at)
    }
    return out
  }

  // category names the set of buttons and the text macOS shows in their place
  // on a locked screen; macOS wants it registered before use. The same set has
  // the same name after a restart. "" is a notification with nothing to press.
  public var category: String {
    if buttons.isEmpty { return "" }
    var key = Card.hiddenText(push)
    for b in buttons {
      switch b {
      case .press(let a): key += "\u{1}\(a.id)\u{2}\(a.label)\u{2}\(a.role)\u{2}\(a.suggested ?? false)"
      case .reply(let p): key += "\u{1}reply\u{2}\(p)"
      }
    }
    var h: UInt64 = 0xcbf2_9ce4_8422_2325 // FNV-1a: Swift's own hash differs per process
    for b in key.utf8 { h = (h ^ UInt64(b)) &* 0x100_0000_01b3 }
    return "fyr." + String(h, radix: 16)
  }
}
