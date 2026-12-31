import AppKit
import FyrOffers
import SwiftUI

// MenuBar is the menu-bar item (decision 0057, 5): the icon and the number of
// things that need the owner. A click opens the list; a right click, or More
// in the list, the menu. Nothing opens by itself: a new list changes the
// number, and the rows of a popover that is open.
public final class MenuBar: NSObject, NSPopoverDelegate {
  public var open: (String?) -> Void = { _ in }
  public var newThread: () -> Void = {}
  public var key: () -> HotKey? = { nil }

  private let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
  private let menu: NSMenu
  private let popover = NSPopover()
  private var waits: Notifier.Waits = .unknown
  private var closed = Date.distantPast

  public init(icon: NSImage?, menu: NSMenu) {
    self.menu = menu
    super.init()
    popover.behavior = .transient
    popover.animates = false
    popover.delegate = self
    if let b = item.button {
      b.image = icon
      b.imagePosition = .imageLeading
      b.target = self
      b.action = #selector(clicked)
      b.sendAction(on: [.leftMouseUp, .rightMouseUp])
    }
    label()
  }

  public func show(_ w: Notifier.Waits) {
    waits = w
    label()
    if popover.isShown { fill() }
  }

  private func label() {
    guard let b = item.button else { return }
    var n = "", said = "Fyr"
    if case .list(let w) = waits { (n, said) = (w.badge, "Fyr: \(w.headline)") }
    b.title = n
    b.toolTip = said
    b.setAccessibilityLabel(said)
  }

  @objc private func clicked() {
    let e = NSApp.currentEvent
    if e?.type == .rightMouseUp || e?.modifierFlags.contains(.control) == true { return showMenu() }
    guard !popover.isShown, let b = item.button else { return popover.performClose(nil) }
    // The press on the item closed it a moment ago: a click outside a transient popover does.
    if Date().timeIntervalSince(closed) < 0.3 { return }
    fill()
    popover.show(relativeTo: b.bounds, of: b, preferredEdge: .minY)
    popover.contentViewController?.view.window?.makeKey() // the owner's own click: Tab and Esc work in it
  }

  public func popoverDidClose(_ n: Notification) { closed = Date() }

  private func fill() {
    let v = MenuList(waits: waits, key: key()?.shown) { [weak self] in self?.act($0) }
    if let h = popover.contentViewController as? NSHostingController<MenuList> {
      h.rootView = v
    } else {
      let h = NSHostingController(rootView: v)
      h.sizingOptions = .preferredContentSize
      popover.contentViewController = h
    }
  }

  private func act(_ a: MenuList.Act) {
    popover.performClose(nil)
    switch a {
    case .open(let path): open(path)
    case .openFyr: open(nil)
    case .notificationSettings: open("/?settings")
    case .newThread: newThread()
    case .more: DispatchQueue.main.async { self.showMenu() }
    }
  }

  private func showMenu() {
    if popover.isShown { popover.performClose(nil) }
    item.menu = menu // only while it shows: with a menu the item sends no click
    item.button?.performClick(nil)
    item.menu = nil
  }
}
