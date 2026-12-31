import Foundation

// Shelf is what the app's notifications show now, by identifier. Every change
// goes through it, so a late answer never covers a newer notification and a
// withdraw never takes one it does not name. It decides; Notifier does.
public struct Shelf {
  public enum Effect: Equatable {
    case show(Card)
    case remove(id: String)
    case open(path: String) // the owner pressed, and must finish it in the window
  }

  public private(set) var cards: [String: Card] = [:]

  public init() {}

  // hasHidden: something shows the neutral text and gets its real one after the unlock.
  public var hasHidden: Bool { cards.values.contains { $0.kind == .hidden } }

  // restore puts back a notification macOS still shows from before a restart.
  public mutating func restore(id: String, _ p: Push, _ kind: Card.Kind) {
    guard cards[id] == nil else { return }
    var c = kind == .hidden ? Card.hidden(p) : Card.full(p)
    c.kind = kind
    cards[id] = c
  }

  public mutating func take(_ p: Push, locked: Bool) -> [Effect] {
    set(locked ? .hidden(p) : .full(p))
  }

  // unlocked gives the neutral ones their real text, with no second alert.
  public mutating func unlocked() -> [Effect] {
    cards.values.filter { $0.kind == .hidden }.sorted { $0.push.id < $1.push.id }
      .flatMap { set(.full($0.push, silent: true)) }
  }

  public mutating func withdraw(notice: String) -> [Effect] {
    // A refused press keeps its line: the owner has not read it yet.
    let ids = cards.filter { $0.value.push.notice == notice && $0.value.kind != .refused }.map(\.key).sorted()
    ids.forEach { cards[$0] = nil }
    return ids.map { .remove(id: $0) }
  }

  // forget is for one that is gone from the screen: dismissed, or cleared by the page.
  public mutating func forget(_ id: String) { cards[id] = nil }

  // pressed is the app's own look at the lock, beside macOS's: false puts the
  // notification back in its neutral text and sends nothing.
  public mutating func pressed(_ p: Press, locked: Bool) -> (send: Bool, effects: [Effect]) {
    guard locked else { return (true, []) }
    guard isCurrent(p.push) else { return (false, []) }
    return (false, set(.hidden(p.push, silent: true)))
  }

  // answered is what a press's answer changes. macOS takes a notification away
  // when one of its actions is pressed, so one that stays is shown again.
  public mutating func answered(_ p: Press, _ a: Answer, locked: Bool) -> [Effect] {
    let id = p.push.id
    let gone = cards[id] == nil, current = isCurrent(p.push)
    switch a.code {
    case .done:
      guard current else { return [] }
      cards[id] = nil
      return [.remove(id: id)]
    case .handled, .changed:
      guard current else { return [] } // a newer one says more
      return refuse(p, a, buttons: [], locked: locked)
    case .offline, .unsure, .locked:
      // The notice still stands, so its buttons stay; unless it was withdrawn
      // meanwhile, which says that the press or another one went through.
      let show = current && !gone ? refuse(p, a, buttons: Card.buttons(p.push), locked: locked) : []
      return show + (a.code == .locked ? [.open(path: p.push.path)] : [])
    }
  }

  private mutating func refuse(_ p: Press, _ a: Answer, buttons: [Card.Button], locked: Bool) -> [Effect] {
    var c = Card.full(p.push, silent: true)
    c.kind = .refused
    c.buttons = buttons
    var lines = [a.word.isEmpty ? "It was not sent" : a.word]
    // What the owner typed is not lost with a press that failed.
    if let t = p.text, !t.isEmpty { lines.append("You wrote: \(t)") }
    if !buttons.isEmpty, let b = p.push.body, !b.isEmpty { lines.append(b) }
    c.body = lines.joined(separator: "\n")
    if locked { c = .hidden(p.push, silent: true) }
    return set(c)
  }

  private func isCurrent(_ p: Push) -> Bool {
    guard let c = cards[p.id] else { return true }
    return c.push.notice == p.notice
  }

  private mutating func set(_ c: Card) -> [Effect] {
    if !c.push.id.isEmpty { cards[c.push.id] = c }
    return [.show(c)]
  }
}
