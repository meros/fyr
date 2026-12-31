import Foundation

// HotKey is a key for the whole system: a key code of the keyboard and
// modifiers, as RegisterEventHotKey takes them.
public struct HotKey: Equatable {
  public struct Mods: OptionSet, Equatable {
    public let rawValue: UInt32 // Carbon's own bits
    public init(rawValue: UInt32) { self.rawValue = rawValue }
    public static let command = Mods(rawValue: 1 << 8)
    public static let shift = Mods(rawValue: 1 << 9)
    public static let option = Mods(rawValue: 1 << 11)
    public static let control = Mods(rawValue: 1 << 12)
  }

  public var code: UInt32
  public var mods: Mods
  public var name: String // the key as the owner reads it

  public init(code: UInt32, mods: Mods, name: String) {
    self.code = code
    self.mods = mods
    self.name = name
  }

  public static let standard = HotKey(code: 49, mods: [.control, .option], name: "Space")

  // A key for the whole system must not be one the owner types with: it needs
  // Control or Command, or it is a function key.
  public var usable: Bool { !mods.isDisjoint(with: [.control, .command]) || Self.functionKeys.contains(code) }
  static let functionKeys: Set<UInt32> = [122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111, 105, 107, 113, 106, 64, 79, 80, 90]

  public var shown: String {
    (mods.contains(.control) ? "⌃" : "") + (mods.contains(.option) ? "⌥" : "") + (mods.contains(.shift) ? "⇧" : "")
      + (mods.contains(.command) ? "⌘" : "") + name
  }

  // stored is the form in the app's settings; "off" is no key, and nothing
  // stored, or something unreadable, is the standard one.
  public var stored: String { "\(code):\(mods.rawValue):\(name)" }

  public static func read(_ s: String?) -> HotKey? {
    guard let s else { return standard }
    if s == "off" { return nil }
    let p = s.split(separator: ":", maxSplits: 2, omittingEmptySubsequences: false)
    guard p.count == 3, let c = UInt32(p[0]), let m = UInt32(p[1]), !p[2].isEmpty else { return standard }
    let k = HotKey(code: c, mods: Mods(rawValue: m), name: String(p[2]))
    return k.usable ? k : standard
  }
}
