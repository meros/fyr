import AppKit
import Carbon.HIToolbox
import UserNotifications

// The spike of decision 0057: what macOS does with notification actions, on a
// real Mac. macos/spike/notify/run.sh builds it and starts it; it writes what
// it sees to ~/Library/Logs/fyr-spike.log. It talks to no Fyr.
let log = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Logs/fyr-spike.log")
let clock = ISO8601DateFormatter()

func say(_ s: String) {
  let l = "\(clock.string(from: Date())) locked=\(locked()) \(s)\n"
  print(l, terminator: "")
  if let h = try? FileHandle(forWritingTo: log) {
    h.seekToEndOfFile()
    h.write(Data(l.utf8))
    try? h.close()
  } else {
    try? Data(l.utf8).write(to: log)
  }
}

func locked() -> Bool {
  ((CGSessionCopyCurrentDictionary() as? [String: Any])?["CGSSessionScreenIsLocked"] as? NSNumber)?.boolValue ?? false
}

final class Spike: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
  var item: NSStatusItem!
  var key: EventHotKeyRef?
  let center = UNUserNotificationCenter.current()

  func applicationDidFinishLaunching(_ n: Notification) {
    say("start: macOS \(ProcessInfo.processInfo.operatingSystemVersionString)")
    center.delegate = self
    categories()
    item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    item.button?.title = "Fyr spike"
    let m = NSMenu()
    for (t, a) in [
      ("1. Show 2, 3 and 5 buttons", #selector(buttons)),
      ("2. In 15 s: lock the Mac now", #selector(later)),
      ("3. Replace one (listen: does it alert again?)", #selector(replace)),
      ("Quit the spike", #selector(quit)),
    ] {
      let i = NSMenuItem(title: t, action: a, keyEquivalent: "")
      i.target = self
      m.addItem(i)
    }
    item.menu = m
    // (4) do the notifications of the lock still come?
    for n in ["com.apple.screenIsLocked", "com.apple.screenIsUnlocked"] {
      DistributedNotificationCenter.default().addObserver(forName: .init(n), object: nil, queue: .main) { _ in say("4: heard \(n)") }
    }
    // (5) does the key work, and does macOS ask for a permission?
    var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
    InstallEventHandler(GetEventDispatcherTarget(), { _, _, _ in say("5: the key was pressed"); return noErr }, 1, &spec, nil, nil)
    let st = RegisterEventHotKey(49, UInt32(controlKey | optionKey), EventHotKeyID(signature: 1, id: 1), GetEventDispatcherTarget(), 0, &key)
    say("5: RegisterEventHotKey Control-Option-Space: status \(st), accessibility trusted \(AXIsProcessTrusted())")
    center.requestAuthorization(options: [.alert, .sound]) { ok, e in
      say("allowed: \(ok) \(e.map { "\($0)" } ?? "")")
      self.settings()
      // --auto: the steps that need no hand, one after the other (a Mac in CI).
      if CommandLine.arguments.contains("--auto") {
        DispatchQueue.main.async {
          self.buttons()
          DispatchQueue.main.asyncAfter(deadline: .now() + 30) { self.replace() }
        }
      }
    }
  }

  func settings() {
    center.getNotificationSettings { s in
      say("alert style: \(["none", "temporary (banner)", "persistent (alert)"][min(s.alertStyle.rawValue, 2)]), previews: \(s.showPreviewsSetting.rawValue) (0 always, 1 when unlocked, 2 never)")
    }
  }

  func categories() {
    func act(_ i: Int, _ auth: Bool = true) -> UNNotificationAction {
      UNNotificationAction(identifier: "a\(i)", title: "Answer \(i)", options: auth ? [.authenticationRequired] : [])
    }
    func reply(_ auth: Bool) -> UNNotificationAction {
      UNTextInputNotificationAction(
        identifier: "reply", title: "Reply…", options: auth ? [.authenticationRequired] : [], textInputButtonTitle: "Send",
        textInputPlaceholder: "Your words")
    }
    func cat(_ id: String, _ a: [UNNotificationAction]) -> UNNotificationCategory {
      UNNotificationCategory(
        identifier: id, actions: a, intentIdentifiers: [], hiddenPreviewsBodyPlaceholder: "Something waits for you", options: [.customDismissAction])
    }
    center.setNotificationCategories([
      cat("two", [act(1), act(2)]), cat("three", [act(1), act(2), act(3)]), cat("five", [act(1), act(2), act(3), reply(true), act(5)]),
      cat("auth", [act(1), reply(true)]), cat("free", [act(1, false), reply(false)]),
    ])
  }

  func post(_ id: String, _ title: String, _ body: String, _ cat: String, passive: Bool = false, after: TimeInterval? = nil) {
    let c = UNMutableNotificationContent()
    c.title = title
    c.body = body
    c.categoryIdentifier = cat
    c.interruptionLevel = passive ? .passive : .active
    if !passive { c.sound = .default }
    center.add(UNNotificationRequest(identifier: id, content: c, trigger: after.map { UNTimeIntervalNotificationTrigger(timeInterval: $0, repeats: false) })) { e in
      say("posted \(id)\(e.map { ": \($0)" } ?? "")")
    }
  }

  @objc func buttons() {
    settings()
    post("two", "Two answers", "Answer 1 and 2", "two")
    DispatchQueue.main.asyncAfter(deadline: .now() + 1) { self.post("three", "Three answers", "Answer 1, 2 and 3", "three") }
    DispatchQueue.main.asyncAfter(deadline: .now() + 2) { self.post("five", "Five", "Answer 1, 2, 3, a reply, 5", "five") }
  }

  @objc func later() {
    say("2: lock the Mac now")
    post("auth", "Needs the unlock", "Press Answer 1, then try Reply, while locked", "auth", after: 15)
    post("free", "Does not need the unlock", "Press Answer 1, then try Reply, while locked", "free", after: 17)
  }

  @objc func replace() {
    post("same", "First", "The first text", "two")
    DispatchQueue.main.asyncAfter(deadline: .now() + 12) { self.post("same", "Second", "Replaced as active: did it alert again?", "two") }
    DispatchQueue.main.asyncAfter(deadline: .now() + 24) { self.post("same", "Third", "Replaced as passive: did it alert again?", "two", passive: true) }
  }

  @objc func quit() { NSApp.terminate(nil) }

  func userNotificationCenter(_ c: UNUserNotificationCenter, didReceive r: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void) {
    let t = (r as? UNTextInputNotificationResponse)?.userText
    say("pressed \(r.actionIdentifier) on \(r.notification.request.identifier)\(t.map { " with text \"\($0)\"" } ?? "")")
    done()
  }

  func userNotificationCenter(
    _ c: UNUserNotificationCenter, willPresent n: UNNotification, withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    say("shown while the spike is the active app: \(n.request.identifier)")
    done([.banner, .list, .sound])
  }
}

let app = NSApplication.shared
let spike = Spike()
app.delegate = spike
app.setActivationPolicy(.accessory)
app.run()
