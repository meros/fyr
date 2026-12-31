import AppKit
import FyrOffers
import SwiftUI
import UserNotifications
import XCTest

@testable import FyrCore

// Decision 0057 on the Mac: what needs AppKit.
final class OffersAppTests: XCTestCase {
  let waiting = Waiting(
    count: 12, working: 6,
    rows: [
      .init(ref: "H/t_1", title: "Export of invoices", move: "Answer", subject: "Which date format should the export use?"),
      .init(ref: "H/t_2", title: "Faster start of the inbox", move: "Merge", subject: "Low risk · checks passed"),
      .init(ref: "H/t_3", title: "A title that is far too long to fit on one line of the list in the menu bar", move: "Unblock", subject: "The provider refused the run three times and the last answer was that the account has no more quota until Friday"),
    ])

  func testACategorysActions() throws {
    guard case .push(let p)? = Line.read(#"{"title":"Q","body":"B","threadId":"t","state":"asking","notice":"n","actions":[{"id":"answer1","label":"Blue","role":"answer","suggested":true},{"id":"answer2","label":"Red","role":"answer"},{"id":"snooze","label":"Snooze 1 hour","role":"snooze"},{"id":"open","label":"Open","role":"open"}],"reply":{"placeholder":"Your words"},"complete":true,"private":"Something waits for you"}"#)
    else { return XCTFail("no push") }
    var s = Shelf()
    guard case .show(let card)? = s.take(p, locked: false).first else { return XCTFail("no card") }
    let c = Notifier.category(card)
    XCTAssertEqual(c.identifier, card.category)
    XCTAssertEqual(c.hiddenPreviewsBodyPlaceholder, "Something waits for you")
    XCTAssertEqual(c.actions.map(\.title), ["Blue (suggested)", "Red", "Reply…", "Snooze 1 hour", "Open"])
    for a in c.actions {
      XCTAssertEqual(a.options.contains(.authenticationRequired), a.identifier != "open", a.identifier)
      XCTAssertEqual(a.options.contains(.foreground), a.identifier == "open", a.identifier)
    }
    XCTAssertEqual((c.actions[2] as? UNTextInputNotificationAction)?.textInputPlaceholder, "Your words")
  }

  func testTheLock() {
    XCTAssertTrue(ScreenLock.locked(nil))
    XCTAssertFalse(ScreenLock.locked(["kCGSSessionOnConsoleKey": 1]))
    XCTAssertTrue(ScreenLock.locked(["kCGSSessionOnConsoleKey": 1, "CGSSessionScreenIsLocked": 1]))
    XCTAssertTrue(ScreenLock.locked(["kCGSSessionOnConsoleKey": 0]))
  }

  func testAKeyIsRegisteredAndReleased() {
    let old = UserDefaults.standard.string(forKey: "quickKey")
    defer { UserDefaults.standard.set(old, forKey: "quickKey") }
    let a = KeyCenter(), b = KeyCenter()
    a.key = HotKey(code: 111, mods: [.control, .option, .command, .shift], name: "F12")
    XCTAssertNil(a.failed)
    a.stop()
    b.start()
    XCTAssertNil(b.failed)
    b.key = nil
    XCTAssertNil(b.key)
  }

  func testTheClipboardsPictures() throws {
    let b = NSPasteboard(name: .init("fyr.test"))
    b.clearContents()
    b.setString("text", forType: .string)
    XCTAssertEqual(QuickField.pictures(b), [])
    let tiff = try XCTUnwrap(NSImage(systemSymbolName: "star", accessibilityDescription: nil)?.tiffRepresentation)
    b.clearContents()
    b.setData(tiff, forType: .tiff)
    XCTAssertEqual(QuickField.pictures(b).map(\.mediaType), ["image/png"])
  }

  func testTheListOfQuickEntryGoesWhenSomethingIsWritten() {
    let m = QuickModel()
    m.waiting = waiting
    XCTAssertEqual(m.rows.count, 3)
    XCTAssertTrue(m.move(1))
    XCTAssertEqual(m.picked, 0)
    m.field.insertText("Fix it", replacementRange: NSRange(location: 0, length: 0))
    XCTAssertEqual(m.draft.text, "Fix it")
    XCTAssertEqual(m.rows, [])
    XCTAssertNil(m.picked)
  }

  func testTheFieldGrowsWithTheText() {
    let one = QuickField.height("A", width: 524)
    XCTAssertEqual(QuickField.height("", width: 524), one)
    XCTAssertGreaterThan(QuickField.height("A\n", width: 524), one)
    XCTAssertGreaterThan(QuickField.height(String(repeating: "word ", count: 60), width: 524), 2 * one)
  }

  // A panel that takes the keyboard and does not make the app the active one.
  func testQuickEntryDoesNotActivateTheApp() {
    _ = NSApplication.shared
    let q = QuickPanel(notifier: Notifier())
    q.prepare()
    let p = NSApp.windows.first { $0 is QuickPanel.Panel }
    XCTAssertEqual(p?.styleMask.contains(.nonactivatingPanel), true)
    XCTAssertEqual(p?.isVisible, false, "it opens only from the owner's press")
    // The panel is as high as what is in it: no empty strip for the hidden title bar.
    let bare = NSHostingView(rootView: QuickView(model: QuickModel()))
    XCTAssertEqual(p?.frame.height ?? 0, bare.fittingSize.height, accuracy: 1)
  }

  // The windows as pictures, for a person to look at: FYR_SHOTS=<folder> swift test.
  func testDrawsTheWindows() throws {
    _ = NSApplication.shared
    let empty = QuickModel(), full = QuickModel(), failed = QuickModel()
    let projects = [
      QuickProject(ref: "H/p", name: "Acme", host: "host-a", online: true, last: true),
      QuickProject(ref: "H/q", name: "Garden", host: "host-b", online: false),
    ]
    for m in [empty, full, failed] {
      m.projects = projects
      m.draft.choose("H/p")
    }
    empty.waiting = waiting
    full.draft.write("The export forgets the time zone, fix it")
    let pic = try XCTUnwrap(NSImage(systemSymbolName: "photo", accessibilityDescription: nil)?.tiffRepresentation)
    full.draft.attach(QuickImage(mediaType: "image/png", data: pic))
    failed.draft.write(String(repeating: "A long text that goes over several lines. ", count: 8))
    _ = failed.draft.send()
    _ = failed.draft.answered(Answer(.locked, "This device is read-only. Open Fyr to unlock it"))
    failed.locked = true
    let views: [(String, AnyView)] = [
      ("list", AnyView(MenuList(waits: .list(waiting), key: "⌃⌥Space") { _ in })),
      ("list-empty", AnyView(MenuList(waits: .list(Waiting()), key: nil) { _ in })),
      ("list-off", AnyView(MenuList(waits: .off, key: nil) { _ in })),
      ("list-down", AnyView(MenuList(waits: .unreachable, key: nil) { _ in })),
      ("quick-empty", AnyView(QuickView(model: empty))),
      ("quick-written", AnyView(QuickView(model: full))),
      ("quick-refused", AnyView(QuickView(model: failed))),
    ]
    let out = ProcessInfo.processInfo.environment["FYR_SHOTS"]
    for (name, v) in views {
      for (mode, look) in [("light", NSAppearance.Name.aqua), ("dark", .darkAqua)] {
        let h = NSHostingView(rootView: v.background(Color(nsColor: .windowBackgroundColor)))
        let w = NSWindow(contentRect: .zero, styleMask: [.borderless], backing: .buffered, defer: false)
        w.isReleasedWhenClosed = false
        w.appearance = NSAppearance(named: look)
        w.contentView = h
        w.setContentSize(h.fittingSize)
        h.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        XCTAssertGreaterThan(h.fittingSize.height, 40, name)
        let r = try XCTUnwrap(h.bitmapImageRepForCachingDisplay(in: h.bounds))
        h.cacheDisplay(in: h.bounds, to: r)
        if let out { try r.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: "\(out)/\(name)-\(mode).png")) }
      }
    }
  }
}
