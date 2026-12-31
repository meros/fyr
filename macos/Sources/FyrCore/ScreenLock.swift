import AppKit
import CoreGraphics

// ScreenLock says whether the owner is at this screen. isLocked is the check;
// the notifications at a change are only a hint that it is worth looking again
// (Apple documents them nowhere), and nothing depends on them.
enum ScreenLock {
  static var isLocked: Bool { locked(CGSessionCopyCurrentDictionary() as? [String: Any]) }

  // No session of the window server, or another user's on the screen: nobody
  // who may answer is there.
  static func locked(_ s: [String: Any]?) -> Bool {
    guard let s else { return true }
    if (s["kCGSSessionOnConsoleKey"] as? NSNumber)?.boolValue == false { return true }
    return (s["CGSSessionScreenIsLocked"] as? NSNumber)?.boolValue ?? false
  }

  static func onChange(_ f: @escaping () -> Void) {
    let d = DistributedNotificationCenter.default()
    for n in ["com.apple.screenIsLocked", "com.apple.screenIsUnlocked"] {
      d.addObserver(forName: Notification.Name(n), object: nil, queue: nil) { _ in f() }
    }
    NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.sessionDidBecomeActiveNotification, object: nil, queue: nil) { _ in f() }
  }
}
