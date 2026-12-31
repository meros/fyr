import AppKit
import Foundation
import FyrOffers
import UserNotifications

// Notifier shows fyrd's pushes as macOS notifications (decision 0037,
// V0.mac-notify). WKWebView has no Web Push, so the app is a push device of
// its own: it stores itself on the owner socket (POST /push/native) and
// reads its pushes there (GET /push/native/stream), one JSON line each.
// fyrd decides what to push, as for every device: presence, quiet hours,
// and this device's own settings. What a notification offers and what a press
// does are the front's too (decision 0057); Shelf keeps what is shown.
public final class Notifier: NSObject, UNUserNotificationCenterDelegate {
  // open shows the window on a path (a click on a notification).
  public var open: (String) -> Void = { _ in }
  // waits hears the list of what needs the owner, on the main thread.
  public var waits: (Waits) -> Void = { _ in }

  // shelf, categories and looking belong to work.
  private let work = DispatchQueue(label: "fyr.notifications")
  private var shelf = Shelf()
  private var categories: [String: UNNotificationCategory] = [:]

  private var endpoint: String? {
    get { UserDefaults.standard.string(forKey: "pushEndpoint") }
    set { UserDefaults.standard.set(newValue, forKey: "pushEndpoint") }
  }

  // The owner turned this device's notifications off in Settings. The app then
  // is a quiet device: it reads the list and shows no notification.
  private var off: Bool {
    get { UserDefaults.standard.bool(forKey: "pushOff") }
    set { UserDefaults.standard.set(newValue, forKey: "pushOff") }
  }
  private let wake = DispatchSemaphore(value: 0)
  private let streamLock = NSLock()
  private var activeStream: Owner.StreamControl?

  public override init() { super.init() }

  public func start() {
    let c = UNUserNotificationCenter.current()
    c.delegate = self
    c.requestAuthorization(options: [.alert, .sound, .badge]) { ok, err in
      if !ok { NSLog("Fyr: notifications not allowed: \(err.map { "\($0)" } ?? "the owner said no")") }
    }
    ScreenLock.onChange { [weak self] in self?.work.async { self?.lockMayHaveChanged() } }
    restore { Thread.detachNewThread { self.run() } }
  }

  // run keeps the stream open: it stores the device, reads, and starts
  // again after a pause when fyrd restarts or the link drops.
  private func run() {
    var pause: UInt32 = 1
    while true {
      do {
        let d = try register()
        pause = 1
        if d.deaf { // until this fyrd is a newer one, or they are turned on
          tell(.off)
          _ = wake.wait(timeout: .now() + 600)
          continue
        }
        try read(d.endpoint)
      } catch {
        NSLog("Fyr: notifications: \(error)")
      }
      missed()
      sleep(pause)
      pause = min(pause * 2, 30)
    }
  }

  private func isOff() -> Bool {
    streamLock.lock()
    defer { streamLock.unlock() }
    return off
  }

  private func setOff(_ value: Bool) {
    streamLock.lock()
    off = value
    streamLock.unlock()
  }

  private func beginStream() -> Owner.StreamControl {
    streamLock.lock()
    defer { streamLock.unlock() }
    let ctrl = Owner.StreamControl()
    activeStream = ctrl
    return ctrl
  }

  private func endStream(_ ctrl: Owner.StreamControl) {
    streamLock.lock()
    if activeStream === ctrl { activeStream = nil }
    streamLock.unlock()
  }

  private func stopStream() {
    streamLock.lock()
    let ctrl = activeStream
    activeStream = nil
    streamLock.unlock()
    ctrl?.cancel()
  }

  // The page's Settings asks through the window's fyrPush bridge
  // (pwa.ts): status, on and off, each answered with { on, endpoint?,
  // denied?, error? }.
  func status(_ reply: @escaping ([String: Any]) -> Void) {
    UNUserNotificationCenter.current().getNotificationSettings { st in
      reply(Device.status(endpoint: self.endpoint, off: self.isOff(), denied: st.authorizationStatus == .denied))
    }
  }

  func turnOn(_ reply: @escaping ([String: Any]) -> Void) {
    let center = UNUserNotificationCenter.current()
    center.requestAuthorization(options: [.alert, .sound, .badge]) { ok, err in
      guard ok else {
        center.getNotificationSettings { st in
          if st.authorizationStatus == .denied {
            reply(["on": false, "denied": true])
          } else if let err {
            reply(["on": false, "error": err.localizedDescription])
          } else {
            reply(["on": false, "denied": true])
          }
        }
        return
      }
      DispatchQueue.global().async {
        let was = self.isOff()
        self.setOff(false)
        do {
          let d = try self.register()
          self.wake.signal() // the loop, when it waits for a newer fyrd
          reply(["on": true, "endpoint": d.endpoint])
        } catch {
          self.setOff(was)
          reply(["on": false, "error": "\(error)"])
        }
      }
    }
  }

  // openSettings opens macOS System Settings → Notifications so the owner
  // can allow Fyr when macOS has blocked notifications for the app.
  func openSettings() {
    DispatchQueue.main.async {
      if let u = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") {
        NSWorkspace.shared.open(u)
      }
    }
  }

  // turnOff makes this a quiet device; the stream goes on with the list. An
  // older fyrd cannot: then the app stops reading and the page removes the
  // device.
  func turnOff(_ reply: @escaping ([String: Any]) -> Void) {
    setOff(true)
    DispatchQueue.global().async {
      let d = try? self.register()
      if d?.deaf ?? true { self.stopStream() } // the loop registers again
      reply(Device.offReply(d))
    }
  }

  // register stores the app as a device that reads offers (decision 0057).
  // The window's session cookie ties it to the client the window signed in
  // as, so the read-only switch holds for its notifications too; without one
  // the earlier tie is kept. One at a time: fyrd ends with what the owner
  // chose last.
  @discardableResult
  private func register() throws -> Device {
    registering.lock()
    defer { registering.unlock() }
    let quiet = isOff()
    let b = Device.body(endpoint: endpoint, name: "Fyr.app on \(Host.current().localizedName ?? "this Mac")", cookie: sessionCookie, off: quiet)
    let reply = try Owner.ask(socket: Owner.socket(data: Agent.data), route: "/push/native", json: b, timeout: 5)
    guard let d = Device.read(reply, off: quiet) else { throw Owner.Failure(description: "no device from /push/native") }
    endpoint = d.endpoint
    return d
  }
  private let registering = NSLock()

  private var cookie: String?
  private var sessionCookie: String? {
    streamLock.lock()
    defer { streamLock.unlock() }
    return cookie
  }

  // signedIn tells fyrd the session the window has, when it is a new one.
  func signedIn(cookie new: String) {
    streamLock.lock()
    let same = cookie == new
    cookie = new
    streamLock.unlock()
    if same { return }
    DispatchQueue.global().async {
      do { try self.register() } catch { NSLog("Fyr: notifications: \(error)") }
    }
  }

  public static func encodeQueryValue(_ value: String) -> String { FyrOffers.encodeQueryValue(value) }

  // read follows the stream until it ends; an empty line is the 30 s sign of
  // life (90 s without one ends the read).
  private func read(_ ep: String) throws {
    let ctrl = beginStream()
    defer { endStream(ctrl) }
    let q = Self.encodeQueryValue(ep)
    try Owner.stream(socket: Owner.socket(data: Agent.data), route: "/push/native/stream?endpoint=\(q)", idle: 90, control: ctrl) { line in
      self.heard()
      guard let l = Line.read(line) else { return }
      switch l {
      case .push(let p):
        if self.isOff() { return } // it was on its way
        self.work.async { self.draw(self.shelf.take(p, locked: ScreenLock.isLocked)) }
      case .withdraw(let notice, _): self.work.async { self.draw(self.shelf.withdraw(notice: notice)) }
      case .waiting(let w): self.tell(.list(w))
      }
    }
  }

  // MARK: the list of what waits

  public enum Waits: Equatable {
    case unknown // nothing heard yet, or a fyrd from before the list
    case unreachable
    case off // and this fyrd has the list only with the notifications
    case list(Waiting)
  }

  private var misses = 0 // in a row, on the stream's thread

  private func heard() { misses = 0 }

  // A restart of fyrd is over in seconds and changes nothing here; a list
  // that nobody updates any more is not shown as if it were true.
  private func missed() {
    misses += 1
    if misses == 4 { tell(.unreachable) }
  }

  private func tell(_ w: Waits) { DispatchQueue.main.async { self.waits(w) } }

  // MARK: drawing

  // draw does what the shelf decided. On the work queue.
  private func draw(_ effects: [Shelf.Effect]) {
    let center = UNUserNotificationCenter.current()
    for e in effects {
      switch e {
      case .show(let c): show(c)
      case .remove(let id): center.removeDeliveredNotifications(withIdentifiers: [id])
      case .open(let path): DispatchQueue.main.async { self.open(path) }
      }
    }
    watchLock()
  }

  // show posts one notification per thread, which a newer one replaces.
  private func show(_ card: Card) {
    let c = UNMutableNotificationContent()
    c.title = card.title
    c.body = card.body
    if card.sounds { c.sound = .default }
    let p = card.push
    // ref, threadId and state are what clear reads; push is the whole offer,
    // so that a restarted app knows what macOS still shows.
    var info: [String: Any] = ["ref": p.ref, "threadId": p.threadId ?? "", "state": p.state ?? "", "kind": card.kind.rawValue, "silent": card.silent]
    if let d = try? JSONEncoder().encode(p) { info["push"] = d }
    c.userInfo = info
    if !p.ref.isEmpty { c.threadIdentifier = p.ref }
    // Passive goes to the list with no banner: a replaced one never alerts again.
    c.interruptionLevel = card.silent || card.quiet ? .passive : .active
    c.categoryIdentifier = card.category
    know(card)
    let id = p.id.isEmpty ? UUID().uuidString : p.id
    wait { done in
      UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: id, content: c, trigger: nil)) { err in
        if let err { NSLog("Fyr: notifications: \(err)") }
        done()
      }
    }
  }

  // know registers a card's set of buttons before it is used. macOS holds one
  // whole list of them, so those of the notifications still shown stay in it.
  private func know(_ card: Card) {
    let id = card.category
    guard !id.isEmpty, categories[id] == nil else { return }
    let used = Set(shelf.cards.values.map(\.category))
    categories = categories.filter { used.contains($0.key) }
    categories[id] = Self.category(card)
    let center = UNUserNotificationCenter.current()
    center.setNotificationCategories(Set(categories.values))
    wait { done in center.getNotificationCategories { _ in done() } } // it is taken once it can be read back
  }

  static let replyID = "reply"

  static func category(_ card: Card) -> UNNotificationCategory {
    let actions = card.buttons.map { b -> UNNotificationAction in
      switch b {
      case .press(let a):
        return UNNotificationAction(identifier: a.id, title: a.title, options: a.writes ? [.authenticationRequired] : [.foreground])
      case .reply(let placeholder):
        return UNTextInputNotificationAction(
          identifier: replyID, title: "Reply…", options: [.authenticationRequired], textInputButtonTitle: "Send",
          textInputPlaceholder: placeholder)
      }
    }
    return UNNotificationCategory(
      identifier: card.category, actions: actions, intentIdentifiers: [], hiddenPreviewsBodyPlaceholder: Card.hiddenText(card.push),
      options: [])
  }

  // wait lets one call of macOS end before the next, for at most 2 s.
  private func wait(_ f: (@escaping () -> Void) -> Void) {
    let s = DispatchSemaphore(value: 0)
    f { s.signal() }
    _ = s.wait(timeout: .now() + 2)
  }

  // restore reads what macOS still shows from before this start.
  private func restore(_ then: @escaping () -> Void) {
    UNUserNotificationCenter.current().getDeliveredNotifications { list in
      self.work.async {
        for n in list {
          let info = n.request.content.userInfo
          guard let d = info["push"] as? Data, let p = try? JSONDecoder().decode(Push.self, from: d) else { continue }
          self.shelf.restore(id: n.request.identifier, p, Card.Kind(rawValue: info["kind"] as? String ?? "") ?? .full)
        }
        for c in self.shelf.cards.values where !c.category.isEmpty { self.categories[c.category] = Self.category(c) }
        UNUserNotificationCenter.current().setNotificationCategories(Set(self.categories.values))
        self.watchLock()
        then()
      }
    }
  }

  // MARK: the lock

  // watchLock looks at the lock every 3 s while a notification waits for its
  // real text: the notification macOS sends at an unlock is no API, so it only
  // makes this faster.
  private func watchLock() {
    guard shelf.hasHidden, !watching else { return }
    watching = true
    work.asyncAfter(deadline: .now() + 3) {
      self.watching = false
      self.lockMayHaveChanged()
    }
  }

  private var watching = false
  private var looking = false

  private func lockMayHaveChanged() {
    guard shelf.hasHidden, !looking else { return }
    guard !ScreenLock.isLocked else { return watchLock() }
    looking = true
    // One the owner took away meanwhile does not come back.
    UNUserNotificationCenter.current().getDeliveredNotifications { list in
      let there = Set(list.map(\.request.identifier))
      self.work.async {
        self.looking = false
        for id in self.shelf.cards.keys where !there.contains(id) { self.shelf.forget(id) }
        self.draw(self.shelf.unlocked())
      }
    }
  }

  // MARK: a press

  private func press(_ p: Press) {
    work.async {
      let (send, effects) = self.shelf.pressed(p, locked: ScreenLock.isLocked)
      self.draw(effects)
      guard send else { return }
      DispatchQueue.global().async {
        let a = self.command("/push/native/act", timeout: 25) { p.body(endpoint: $0) }
        if a.code != .done { NSLog("Fyr: a press was not done: \(a.code.rawValue)") }
        self.work.async { self.draw(self.shelf.answered(p, a, locked: ScreenLock.isLocked)) }
      }
    }
  }

  // command sends one command and says how it went. It blocks. A front that no
  // longer knows this device gets it once more, with the same commandId.
  func command(_ route: String, timeout: Int, _ body: (String) -> [String: Any]) -> Answer {
    for _ in 0..<2 {
      let ep: String
      let http: HTTPReply?
      do {
        ep = try endpoint ?? register().endpoint
        http = try Owner.ask(socket: Owner.socket(data: Agent.data), route: route, json: body(ep), timeout: timeout)
      } catch { return .noFyr }
      if let a = Answer.read(http) { return a }
      do { try register() } catch { return .noFyr }
    }
    return Answer(.changed, "This Fyr does not take answers from a notification yet. Open Fyr")
  }

  // say shows one line of the app's own, for a press whose window is gone.
  func say(_ title: String, _ body: String) {
    let c = UNMutableNotificationContent()
    c.title = title
    c.body = body
    UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: "fyr.app.said", content: c, trigger: nil))
  }

  // clearSummaries removes delivered summary notifications when the owner opens Fyr.
  func clearSummaries() {
    clear(threadId: "", state: "summary")
  }

  // clear removes delivered notifications for threadId once the thread left
  // the state they were shown for (pwa.ts clearThreadNotification, push.ts
  // notificationIsStale), or all delivered summaries when state == "summary".
  func clear(threadId: String, state: String) {
    let center = UNUserNotificationCenter.current()
    if threadId.isEmpty && state == "summary" {
      center.getDeliveredNotifications { list in
        let ids = list.compactMap { n -> String? in
          let shown = n.request.content.userInfo["state"] as? String
          return shown == "summary" ? n.request.identifier : nil
        }
        if !ids.isEmpty { center.removeDeliveredNotifications(withIdentifiers: ids) }
        self.work.async { ids.forEach { self.shelf.forget($0) } }
      }
      return
    }
    guard !threadId.isEmpty else { return }
    center.getDeliveredNotifications { list in
      let ids = list.compactMap { n -> String? in
        let info = n.request.content.userInfo
        let tid = info["threadId"] as? String ?? ""
        let ref = info["ref"] as? String ?? n.request.identifier
        let matches = tid == threadId || ref == threadId || ref.hasSuffix("/\(threadId)")
        guard matches else { return nil }
        let shown = info["state"] as? String
        return Self.isStale(shown: shown, current: state) ? n.request.identifier : nil
      }
      if !ids.isEmpty { center.removeDeliveredNotifications(withIdentifiers: ids) }
      self.work.async { ids.forEach { self.shelf.forget($0) } }
    }
  }

  static func isStale(shown: String?, current state: String) -> Bool {
    guard let shown, !shown.isEmpty else { return state != "asking" && state != "failed" }
    if shown == "quota" { return state == "working" || state == "settled" || state == "archived" }
    return shown != state
  }

  // A click opens the thread in the window; an action is sent to the front.
  public func userNotificationCenter(
    _ c: UNUserNotificationCenter, didReceive r: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void
  ) {
    defer { done() }
    let info = r.notification.request.content.userInfo
    guard let d = info["push"] as? Data, let p = try? JSONDecoder().decode(Push.self, from: d) else {
      let path = openPath(ref: info["ref"] as? String ?? "", url: nil) // from before the offers, or the app's own line
      DispatchQueue.main.async { self.open(path) }
      return
    }
    switch r.actionIdentifier {
    case UNNotificationDismissActionIdentifier: return
    case Self.replyID:
      let text = ((r as? UNTextInputNotificationResponse)?.userText ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
      if text.isEmpty { // nothing to send: the question stays
        return work.async { self.draw(self.shelf.answered(Press(push: p, action: Self.replyID), Answer(.offline, "Nothing was written"), locked: ScreenLock.isLocked)) }
      }
      press(Press(push: p, action: Self.replyID, text: text))
    case let id where p.actions?.contains(where: { $0.id == id && $0.writes }) == true:
      press(Press(push: p, action: id))
    default: DispatchQueue.main.async { self.open(p.path) }
    }
  }

  // Shown while the app is in front too: fyrd already leaves out the thread
  // the owner is looking at (presence). One that replaces another goes to the
  // list only.
  public func userNotificationCenter(
    _ c: UNUserNotificationCenter, willPresent n: UNNotification,
    withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    let content = n.request.content
    if content.userInfo["silent"] as? Bool == true { return done([.list]) }
    done(content.sound != nil ? [.banner, .list, .sound] : [.banner, .list])
  }
}
