import AppKit
import Carbon.HIToolbox
import FyrOffers

// KeyCenter registers quick entry's key for the whole system (decision 0057,
// 5). RegisterEventHotKey asks for no permission; the app sees that key and no
// other.
public final class KeyCenter {
  public var pressed: () -> Void = {}
  private var ref: EventHotKeyRef?
  private var handler: EventHandlerRef?
  // failed says why the key does not work, for the key's own window.
  public private(set) var failed: String?

  public init() {}

  public var key: HotKey? {
    get { HotKey.read(UserDefaults.standard.string(forKey: "quickKey")) }
    set {
      UserDefaults.standard.set(newValue?.stored ?? "off", forKey: "quickKey")
      start()
    }
  }

  public func start() {
    stop()
    guard let k = key else { return }
    if handler == nil {
      var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
      InstallEventHandler(
        GetEventDispatcherTarget(),
        { _, _, me in
          guard let me else { return OSStatus(eventNotHandledErr) }
          let c = Unmanaged<KeyCenter>.fromOpaque(me).takeUnretainedValue()
          DispatchQueue.main.async { c.pressed() }
          return noErr
        }, 1, &spec, Unmanaged.passUnretained(self).toOpaque(), &handler)
    }
    let id = EventHotKeyID(signature: OSType(0x4659_5251), id: 1) // "FYRQ"
    let st = RegisterEventHotKey(k.code, k.mods.rawValue, id, GetEventDispatcherTarget(), 0, &ref)
    if st != noErr {
      ref = nil
      failed = "Another app uses \(k.shown). Choose another key."
      NSLog("Fyr: quick entry's key \(k.shown) was not registered: \(st)")
    }
  }

  // stop is for the time the owner chooses another key, too.
  public func stop() {
    if let ref { UnregisterEventHotKey(ref) }
    ref = nil
    failed = nil
  }

  // systemUses: macOS has the key for a shortcut of its own that is on
  // (Control-Option-Space is "select the next input source" by default). The
  // table counts it as on also when it does nothing, so this is only a hint.
  static func systemUses(_ k: HotKey) -> Bool {
    var list: Unmanaged<CFArray>?
    guard CopySymbolicHotKeys(&list) == noErr, let all = list?.takeRetainedValue() as? [[String: Any]] else { return false }
    return all.contains {
      ($0[kHISymbolicHotKeyEnabled as String] as? NSNumber)?.boolValue == true
        && ($0[kHISymbolicHotKeyCode as String] as? NSNumber)?.uint32Value == k.code
        && ($0[kHISymbolicHotKeyModifiers as String] as? NSNumber)?.uint32Value == k.mods.rawValue
    }
  }

  static func read(_ e: NSEvent) -> HotKey {
    var m: HotKey.Mods = []
    if e.modifierFlags.contains(.control) { m.insert(.control) }
    if e.modifierFlags.contains(.option) { m.insert(.option) }
    if e.modifierFlags.contains(.shift) { m.insert(.shift) }
    if e.modifierFlags.contains(.command) { m.insert(.command) }
    return HotKey(code: UInt32(e.keyCode), mods: m, name: name(e))
  }

  private static let names: [UInt16: String] = [
    49: "Space", 36: "Return", 48: "Tab", 51: "Delete", 53: "Esc", 117: "Forward Delete", 76: "Enter",
    123: "←", 124: "→", 125: "↓", 126: "↑", 115: "Home", 119: "End", 116: "Page Up", 121: "Page Down",
    122: "F1", 120: "F2", 99: "F3", 118: "F4", 96: "F5", 97: "F6", 98: "F7", 100: "F8", 101: "F9", 109: "F10",
    103: "F11", 111: "F12", 105: "F13", 107: "F14", 113: "F15", 106: "F16", 64: "F17", 79: "F18", 80: "F19", 90: "F20",
  ]

  private static func name(_ e: NSEvent) -> String {
    if let n = names[e.keyCode] { return n }
    let c = (e.characters(byApplyingModifiers: []) ?? "").uppercased()
    return c.isEmpty ? "Key \(e.keyCode)" : c
  }
}

// KeyWindow is where the owner changes the key or turns it off. It opens from
// the menu only.
public final class KeyWindow: NSObject, NSWindowDelegate {
  private let center: KeyCenter
  private var window: NSWindow?
  private let field = KeyField(frame: NSRect(x: 0, y: 0, width: 200, height: 30))
  private let note = NSTextField(wrappingLabelWithString: "")

  public init(_ c: KeyCenter) {
    center = c
    super.init()
  }

  public func show() {
    if window == nil { make() }
    fill(nil)
    NSApp.activate(ignoringOtherApps: true)
    window?.center()
    window?.makeKeyAndOrderFront(nil)
    window?.makeFirstResponder(field)
  }

  private func make() {
    let w = NSWindow(contentRect: .zero, styleMask: [.titled, .closable], backing: .buffered, defer: false)
    w.title = "Quick Entry Key"
    w.isReleasedWhenClosed = false
    w.delegate = self
    let text = NSTextField(wrappingLabelWithString: "Press the keys that open quick entry from any app.")
    note.textColor = .secondaryLabelColor
    note.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
    for t in [text, note] { t.preferredMaxLayoutWidth = 320 }
    field.pressed = { [weak self] k in self?.choose(k) }
    let off = NSButton(title: "Turn Off", target: self, action: #selector(turnOff))
    let std = NSButton(title: "Use \(HotKey.standard.shown)", target: self, action: #selector(standard))
    let done = NSButton(title: "Done", target: self, action: #selector(close))
    let row = NSStackView(views: [off, std, done])
    let all = NSStackView(views: [text, field, note, row])
    all.orientation = .vertical
    all.alignment = .leading
    all.spacing = 12
    all.edgeInsets = NSEdgeInsets(top: 18, left: 20, bottom: 18, right: 20)
    field.widthAnchor.constraint(equalToConstant: 200).isActive = true
    field.heightAnchor.constraint(equalToConstant: 30).isActive = true
    all.widthAnchor.constraint(equalToConstant: 360).isActive = true
    w.contentView = all
    window = w
  }

  private func choose(_ k: HotKey) {
    guard k.usable else { return fill("Use Control or Command with another key.") }
    center.key = k
    fill(nil)
  }

  private func fill(_ why: String?) {
    let k = center.key
    field.shown = k?.shown ?? "Off"
    var s = why ?? center.failed ?? ""
    if s.isEmpty, let k, KeyCenter.systemUses(k) { s = "macOS has a shortcut of its own on this key. If quick entry does not open, choose another." }
    note.stringValue = s
  }

  @objc private func turnOff() {
    center.key = nil
    fill(nil)
  }

  @objc private func standard() {
    center.key = .standard
    fill(nil)
  }

  @objc private func close() { window?.close() }

  // The key itself must reach the field while this window is the key window.
  public func windowDidBecomeKey(_ n: Notification) { center.stop() }
  public func windowDidResignKey(_ n: Notification) { center.start() }
  public func windowWillClose(_ n: Notification) { center.start() }
}

final class KeyField: NSView {
  var pressed: (HotKey) -> Void = { _ in }
  var shown = "" { didSet { needsDisplay = true; setAccessibilityValue(shown) } }

  override init(frame: NSRect) {
    super.init(frame: frame)
    setAccessibilityElement(true)
    setAccessibilityRole(.textField)
    setAccessibilityLabel("Quick entry's key")
  }

  required init?(coder: NSCoder) { nil }

  override var acceptsFirstResponder: Bool { true }
  override func mouseDown(with e: NSEvent) { window?.makeFirstResponder(self) }

  override func draw(_ r: NSRect) {
    let p = NSBezierPath(roundedRect: bounds.insetBy(dx: 1, dy: 1), xRadius: 6, yRadius: 6)
    NSColor.textBackgroundColor.setFill()
    p.fill()
    (window?.firstResponder === self ? NSColor.keyboardFocusIndicatorColor : NSColor.separatorColor).setStroke()
    p.lineWidth = 2
    p.stroke()
    let s = NSAttributedString(string: shown, attributes: [.font: NSFont.systemFont(ofSize: 15), .foregroundColor: NSColor.labelColor])
    let z = s.size()
    s.draw(at: NSPoint(x: bounds.midX - z.width / 2, y: bounds.midY - z.height / 2))
  }

  override func performKeyEquivalent(with e: NSEvent) -> Bool {
    guard e.type == .keyDown, window?.firstResponder === self else { return false }
    take(e)
    return true
  }

  override func keyDown(with e: NSEvent) { take(e) }

  // Esc and Tab alone keep their meaning, so the window works from the keyboard.
  private func take(_ e: NSEvent) {
    let k = KeyCenter.read(e)
    if k.mods.isEmpty, k.code == UInt32(kVK_Escape) { window?.close(); return }
    if k.mods.isSubset(of: [.shift]), k.code == UInt32(kVK_Tab) {
      if k.mods.isEmpty { window?.selectNextKeyView(self) } else { window?.selectPreviousKeyView(self) }
      return
    }
    pressed(k)
  }
}
