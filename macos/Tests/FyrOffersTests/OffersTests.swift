import Foundation
import XCTest

@testable import FyrOffers

final class OffersTests: XCTestCase {
  // The lines of docs/API-v0.md, as fyrd sends them.
  let question = """
    {"title":"Which colour?","body":"Blue or red","threadId":"t_1","host":"H","state":"asking","notice":"n1","actions":[{"id":"answer1","label":"Blue","role":"answer","suggested":true},{"id":"answer2","label":"Red","role":"answer"},{"id":"snooze","label":"Snooze 1 hour","role":"snooze"}],"reply":{"placeholder":"Answer in your own words"},"complete":true,"private":"Something waits for you"}
    """

  func push(_ s: String) throws -> Push {
    guard case .push(let p)? = Line.read(s) else { throw XCTSkip("no push in \(s)") }
    return p
  }

  func ids(_ b: [Card.Button]) -> [String] {
    b.map { if case .press(let a) = $0 { return a.id } else { return "reply" } }
  }

  func card(_ e: [Shelf.Effect], file: StaticString = #filePath, line: UInt = #line) -> Card? {
    guard e.count == 1, case .show(let c) = e[0] else {
      XCTFail("wanted one card, got \(e)", file: file, line: line)
      return nil
    }
    return c
  }

  // MARK: lines

  func testReadsTheThreeKindsOfLine() throws {
    let p = try push(question)
    XCTAssertEqual(p.id, "H/t_1")
    XCTAssertEqual(p.actions?.count, 3)
    XCTAssertEqual(p.path, "/?open=H%2Ft_1")
    XCTAssertEqual(Line.read(#"{"type":"withdraw","notice":"n1","ref":"H/t_1","why":"Answered"}"#), .withdraw(notice: "n1", ref: "H/t_1"))
    guard case .waiting(let w)? = Line.read(#"{"type":"waiting","count":12,"working":2,"rows":[{"ref":"H/t_1","title":"T","move":"Answer","subject":"Which colour?"},{"ref":"H/w_1","title":"W","move":"Close","subject":"","url":"/?ws=H/w_1"}]}"#)
    else { return XCTFail("no waiting line") }
    XCTAssertEqual(w.badge, "12")
    XCTAssertEqual(w.more, "10 more in Fyr")
    XCTAssertEqual(w.rows.map(\.path), ["/?open=H%2Ft_1", "/?ws=H/w_1"])
    XCTAssertEqual(Waiting().badge, "")
  }

  func testAnUnknownLineIsNoNotification() {
    XCTAssertNil(Line.read(""))
    XCTAssertNil(Line.read("not json"))
    XCTAssertNil(Line.read(#"{"type":"later","title":"x"}"#))
    XCTAssertNil(Line.read(#"{"type":"withdraw"}"#))
  }

  // V0.mac-quiet-device: off keeps the device, without notifications.
  func testNotificationsOffIsAQuietDevice() throws {
    func reply(_ s: String, _ status: Int = 200) -> HTTPReply? { HTTPReply(Data("HTTP/1.0 \(status) X\r\n\r\n\(s)".utf8)) }
    let quiet = Device.body(endpoint: "native:1", name: "Fyr.app on host-a", cookie: "c", off: true)
    XCTAssertEqual(quiet["quiet"] as? Bool, true)
    XCTAssertEqual(quiet["offers"] as? Int, 1)
    XCTAssertEqual(quiet["endpoint"] as? String, "native:1")
    XCTAssertEqual(quiet["cookie"] as? String, "c")
    let on = Device.body(endpoint: nil, name: "x", cookie: nil, off: false)
    XCTAssertNil(on["quiet"])
    XCTAssertNil(on["cookie"])
    XCTAssertEqual(on["endpoint"] as? String, "")

    let new = reply(#"{"ok":true,"endpoint":"native:1","quiet":true}"#), old = reply(#"{"ok":true,"endpoint":"native:1"}"#)
    XCTAssertEqual(Device.read(new, off: true), Device(endpoint: "native:1"))
    XCTAssertEqual(Device.read(old, off: true), Device(endpoint: "native:1", deaf: true), "an older fyrd goes on sending")
    XCTAssertEqual(Device.read(old, off: false), Device(endpoint: "native:1"))
    XCTAssertNil(Device.read(reply("{}", 500), off: true))
    XCTAssertNil(Device.read(nil, off: true))
  }

  func testThePageRemovesOnlyADeviceThatCannotBeQuiet() {
    XCTAssertNil(Device.offReply(Device(endpoint: "native:1"))["endpoint"])
    XCTAssertNil(Device.offReply(nil)["endpoint"])
    XCTAssertEqual(Device.offReply(Device(endpoint: "native:1", deaf: true))["endpoint"] as? String, "native:1")
    XCTAssertEqual(Device.offReply(nil)["on"] as? Bool, false)
    let off = Device.status(endpoint: "native:1", off: true, denied: false)
    XCTAssertEqual(off["on"] as? Bool, false)
    XCTAssertEqual(off["endpoint"] as? String, "native:1", "what the window hides stays out of the list")
    XCTAssertEqual(Device.status(endpoint: "native:1", off: false, denied: false)["on"] as? Bool, true)
    XCTAssertEqual(Device.status(endpoint: nil, off: false, denied: true)["on"] as? Bool, false)
  }

  func testAPayloadWithoutAnOfferIsShownAsBefore() throws {
    var s = Shelf()
    let c = card(s.take(try push(#"{"title":"T","body":"B","threadId":"t_1","state":"done"}"#), locked: false))
    XCTAssertEqual(c?.title, "T")
    XCTAssertEqual(c?.buttons, [])
    XCTAssertEqual(c?.category, "")
    XCTAssertEqual(c?.sounds, false)
  }

  func testAnAddressOfAnotherOriginIsNotOpened() {
    XCTAssertEqual(openPath(ref: "a", url: "//evil.example"), "/?open=a")
    XCTAssertEqual(openPath(ref: "a", url: "https://evil.example"), "/?open=a")
    XCTAssertEqual(openPath(ref: "", url: nil), "/")
  }

  // MARK: buttons

  func testTheFrontsOrderIsKeptAndTheReplyComesBeforeSnooze() throws {
    XCTAssertEqual(ids(Card.buttons(try push(question))), ["answer1", "answer2", "reply", "snooze"])
    XCTAssertEqual(ids(Card.buttons(try push(#"{"threadId":"t","actions":[{"id":"settle","label":"Settle","role":"settle"},{"id":"open","label":"Open","role":"open"}],"reply":{"placeholder":"Reply"},"complete":true}"#))), ["settle", "reply", "open"])
    XCTAssertEqual(ids(Card.buttons(try push(#"{"threadId":"t","actions":[{"id":"open","label":"Open","role":"open"},{"id":"snooze","label":"S","role":"snooze"}],"reply":{"placeholder":"Reply"},"complete":false}"#))), ["open", "reply", "snooze"])
    XCTAssertEqual(ids(Card.buttons(try push(#"{"threadId":"t","actions":[{"id":"merge","label":"Merge","role":"merge"},{"id":"notNow","label":"Not now","role":"decline"},{"id":"open","label":"Look first","role":"open"}],"complete":true}"#))), ["merge", "notNow", "open"])
  }

  func testNeverSomeAnswersAsIfTheyWereAll() throws {
    let p = try push(question)
    XCTAssertEqual(ids(Card.buttons(p, limit: 3)), ["open", "reply"])
    XCTAssertEqual(ids(Card.buttons(p, limit: 4)).count, 4)
    var q = p
    q.complete = false
    XCTAssertEqual(ids(Card.buttons(q)), ["open", "reply", "snooze"], "not every choice there is: none of the answers")
  }

  func testOnlyOpenDoesNotWrite() {
    XCTAssertFalse(Action(id: "open", label: "", role: "open").writes)
    for r in ["answer", "merge", "decline", "settle", "snooze", "later"] {
      XCTAssertTrue(Action(id: "x", label: "", role: r).writes, r)
    }
  }

  func testACategoryIsNamedByItsButtons() throws {
    let a = Card.full(try push(question))
    XCTAssertEqual(a.category, Card.full(try push(question)).category)
    XCTAssertEqual(a.category, "fyr.\(a.category.dropFirst(4))")
    var q = try push(question)
    q.actions?[0].label = "Green"
    XCTAssertNotEqual(a.category, Card.full(q).category)
  }

  // MARK: the lock

  func testALockedScreenShowsTheNeutralTextAndNoAction() throws {
    var s = Shelf()
    let c = card(s.take(try push(question), locked: true))
    XCTAssertEqual(c?.title, "Fyr")
    XCTAssertEqual(c?.body, "Something waits for you")
    XCTAssertEqual(c?.buttons, [])
    XCTAssertEqual(c?.sounds, true)
    XCTAssertTrue(s.hasHidden)

    let real = card(s.unlocked())
    XCTAssertEqual(real?.title, "Which colour?")
    XCTAssertEqual(real?.buttons.count, 4)
    XCTAssertEqual(real?.sounds, false)
    XCTAssertFalse(s.hasHidden)
    XCTAssertEqual(s.unlocked(), [])
  }

  func testAPressOnALockedScreenSendsNothing() throws {
    var s = Shelf()
    let p = try push(question)
    _ = s.take(p, locked: false)
    let r = s.pressed(Press(push: p, action: "answer1"), locked: true)
    XCTAssertFalse(r.send)
    XCTAssertEqual(card(r.effects)?.kind, .hidden)
    XCTAssertTrue(s.pressed(Press(push: p, action: "answer1"), locked: false).send)
  }

  // MARK: withdraw and answers

  func testAWithdrawTakesOnlyTheNoticeItNames() throws {
    var s = Shelf()
    let p = try push(question)
    _ = s.take(p, locked: false)
    XCTAssertEqual(s.withdraw(notice: "n0"), [])
    XCTAssertEqual(s.withdraw(notice: "n1"), [.remove(id: "H/t_1")])
    XCTAssertEqual(s.withdraw(notice: "n1"), [])
  }

  func testAWithdrawAfterARestart() throws {
    var s = Shelf()
    s.restore(id: "H/t_1", try push(question), .hidden)
    XCTAssertTrue(s.hasHidden)
    XCTAssertEqual(s.withdraw(notice: "n1"), [.remove(id: "H/t_1")])
  }

  func testDoneClosesAndRefusedSaysWhyInSilence() throws {
    let p = try push(question)
    var s = Shelf()
    _ = s.take(p, locked: false)
    XCTAssertEqual(s.answered(Press(push: p, action: "answer1"), Answer(.done, "Answered: Blue"), locked: false), [.remove(id: "H/t_1")])

    for code in [Answer.Code.handled, .changed] {
      s = Shelf()
      _ = s.take(p, locked: false)
      let c = card(s.answered(Press(push: p, action: "answer1"), Answer(code, "Already answered"), locked: false))
      XCTAssertEqual(c?.body, "Already answered")
      XCTAssertEqual(c?.buttons, [])
      XCTAssertEqual(c?.sounds, false)
      XCTAssertEqual(s.withdraw(notice: "n1"), [], "the owner has not read the line yet")
    }
    // The withdraw may come before the press's answer.
    s = Shelf()
    _ = s.take(p, locked: false)
    _ = s.withdraw(notice: "n1")
    XCTAssertEqual(card(s.answered(Press(push: p, action: "answer1"), Answer(.handled, "Already answered"), locked: false))?.body, "Already answered")
  }

  func testAPressThatWasNotSentKeepsItsButtonsAndTheOwnersWords() throws {
    let p = try push(question)
    for code in [Answer.Code.offline, .unsure] {
      var s = Shelf()
      _ = s.take(p, locked: false)
      let c = card(s.answered(Press(push: p, action: "reply", text: "Green, please"), Answer(code, "H is offline"), locked: false))
      XCTAssertEqual(c?.buttons.count, 4)
      XCTAssertEqual(c?.body, "H is offline\nYou wrote: Green, please\nBlue or red")
      XCTAssertEqual(c?.sounds, false)
      // Withdrawn meanwhile: it went through.
      s = Shelf()
      _ = s.take(p, locked: false)
      _ = s.withdraw(notice: "n1")
      XCTAssertEqual(s.answered(Press(push: p, action: "answer1"), Answer(code, "x"), locked: false), [])
    }
  }

  func testALateAnswerNeverCoversANewerNotification() throws {
    let p = try push(question)
    var newer = p
    newer.notice = "n2"
    for code in [Answer.Code.done, .handled, .changed, .offline, .unsure] {
      var s = Shelf()
      _ = s.take(p, locked: false)
      _ = s.take(newer, locked: false)
      XCTAssertEqual(s.answered(Press(push: p, action: "answer1"), Answer(code, "x"), locked: false), [])
      XCTAssertEqual(s.cards["H/t_1"]?.push.notice, "n2")
    }
  }

  func testAReadOnlyClientOpensTheCard() throws {
    let p = try push(question)
    var s = Shelf()
    _ = s.take(p, locked: false)
    let e = s.answered(Press(push: p, action: "answer1"), Answer(.locked, "This device is read-only"), locked: false)
    XCTAssertEqual(e.last, .open(path: "/?open=H%2Ft_1"))
    XCTAssertEqual(e.count, 2)
  }

  func testAnAnswerThatComesAfterTheScreenLockedIsNeutral() throws {
    let p = try push(question)
    var s = Shelf()
    _ = s.take(p, locked: false)
    XCTAssertEqual(card(s.answered(Press(push: p, action: "answer1"), Answer(.offline, "x"), locked: true))?.body, "Something waits for you")
  }

  func testReadsThePressesAnswer() {
    func read(_ s: String) -> Answer? { Answer.read(HTTPReply(Data(s.utf8))) }
    XCTAssertEqual(read("HTTP/1.0 200 OK\r\nX: y\r\n\r\n{\"ok\":true,\"code\":\"done\",\"word\":\"Merging #7\"}"), Answer(.done, "Merging #7"))
    XCTAssertEqual(read("HTTP/1.0 200 OK\r\n\r\n{\"code\":\"newer\",\"word\":\"w\"}")?.code, .changed)
    XCTAssertNil(read("HTTP/1.0 404 Not Found\r\n\r\n{}"))
    XCTAssertEqual(read("HTTP/1.0 400 Bad Request\r\n\r\n{\"error\":\"no\"}"), Answer(.changed, "Fyr refused it: no"))
    XCTAssertEqual(read("HTTP/1.0 502 Bad Gateway\r\n\r\n")?.code, .unsure)
    XCTAssertEqual(read(""), .noAnswer)
  }

  func testThePressesBody() throws {
    let b = Press(push: try push(question), action: "reply", text: "Hi", commandId: "c1").body(endpoint: "native:1")
    XCTAssertEqual(b as? [String: String], ["endpoint": "native:1", "notice": "n1", "action": "reply", "text": "Hi", "commandId": "c1"])
  }

  // MARK: quick entry

  let projects = [
    QuickProject(ref: "A/p1", name: "Acme", host: "host-a", online: false, last: true),
    QuickProject(ref: "B/p2", name: "Garden", host: "host-b", online: true),
  ]

  func testTheProjectChooser() {
    XCTAssertEqual(QuickProject.pick(projects, chosen: nil), "B/p2")
    XCTAssertEqual(QuickProject.pick(projects, chosen: "A/p1"), "A/p1")
    XCTAssertEqual(QuickProject.pick(projects, chosen: "gone"), "B/p2")
    XCTAssertNil(QuickProject.pick([], chosen: nil))
    XCTAssertEqual(projects[0].label(among: projects), "Acme · host-a (offline)")
    XCTAssertEqual(projects[1].label(among: [projects[1]]), "Garden")
    XCTAssertEqual(QuickProject.read(Data(#"[{"ref":"A/p","name":"N","host":"h","online":true,"last":true}]"#.utf8))?.count, 1)
    XCTAssertEqual(QuickProject.read(Data(#"{"projects":[{"ref":"A/p","name":"N","host":"h","online":true}]}"#.utf8))?.count, 1)
    XCTAssertNil(QuickProject.read(Data("no".utf8)))
  }

  func testTheDraftStaysUntilItWasSent() {
    var d = QuickDraft(text: "  ")
    d.choose("B/p2")
    XCTAssertFalse(d.canSend)
    var none = QuickDraft(text: "Fix it")
    XCTAssertNil(none.send())
    XCTAssertEqual(none.said, "There is no project to start it in", "Enter never does nothing in silence")
    XCTAssertEqual(none.text, "Fix it")
    d.write("Fix it\n")
    let first = d.send()
    XCTAssertEqual(first?["text"] as? String, "Fix it")
    XCTAssertNil(d.send(), "one press, one thread")
    XCTAssertFalse(d.answered(Answer(.unsure, "No answer")))
    XCTAssertEqual(d.text, "Fix it\n")
    XCTAssertEqual(d.said, "No answer")
    let again = d.send()
    XCTAssertEqual(first?["commandId"] as? String, again?["commandId"] as? String, "the same draft is the same command")
    _ = d.answered(Answer(.offline, "x"))
    d.write("Fix that")
    XCTAssertNil(d.said)
    XCTAssertNotEqual(d.send()?["commandId"] as? String, first?["commandId"] as? String)
    XCTAssertTrue(d.answered(Answer(.done, "Started", ref: "B/t_9")))
    XCTAssertTrue(d.isEmpty)
    XCTAssertEqual(d.project, "B/p2")
  }

  func testTheDraftsPictures() {
    var d = QuickDraft(text: "Look")
    d.choose("B/p2")
    for _ in 0..<4 { XCTAssertTrue(d.attach(QuickImage(mediaType: "image/png", data: Data([1, 2, 3])))) }
    XCTAssertFalse(d.attach(QuickImage(mediaType: "image/png", data: Data([1]))))
    XCTAssertEqual(d.said, "At most 4 pictures")
    d.write("")
    XCTAssertTrue(d.canSend, "a picture says enough")
    d.detach(0)
    let sent = d.send()?["images"] as? [[String: String]]
    XCTAssertEqual(sent?.count, 3)
    XCTAssertEqual(sent?.first, ["mediaType": "image/png", "data": "AQID"])
    _ = d.answered(Answer(.offline, ""))
    XCTAssertFalse(d.attach(QuickImage(mediaType: "image/png", data: Data(count: QuickDraft.maxImageBytes))))
  }

  // MARK: the key

  func testTheKeyIsStoredChangedAndTurnedOff() {
    XCTAssertEqual(HotKey.read(nil), .standard)
    XCTAssertEqual(HotKey.standard.shown, "⌃⌥Space")
    XCTAssertNil(HotKey.read("off"))
    let k = HotKey(code: 41, mods: [.command, .shift], name: ":")
    XCTAssertEqual(HotKey.read(k.stored), k)
    XCTAssertEqual(HotKey.read("x"), .standard)
    XCTAssertFalse(HotKey(code: 0, mods: [.shift], name: "A").usable)
    XCTAssertFalse(HotKey(code: 0, mods: [.option], name: "A").usable, "Option writes characters")
    XCTAssertTrue(HotKey(code: 96, mods: [], name: "F5").usable)
  }
}
