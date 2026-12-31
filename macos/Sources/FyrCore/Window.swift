import AppKit
import WebKit

// SignInCooldown rate-limits automatic sign-in attempts on 401 or navigation
// failures, matching Linux desktop.Signin.Allow so a failing/revoked session
// cannot loop infinitely.
public struct SignInCooldown {
  public let gap: TimeInterval
  private var last: Date?

  public init(gap: TimeInterval = 30) {
    self.gap = gap
  }

  public mutating func allow(at now: Date = Date()) -> Bool {
    if let last, now.timeIntervalSince(last) < gap {
      return false
    }
    last = now
    return true
  }

  public mutating func record(at now: Date = Date()) {
    last = now
  }

  public mutating func reset() {
    last = nil
  }
}

// Window shows Fyr's page in a WKWebView (decision 0037). It loads the
// origin it signed in on before, with a session: Session makes one first when
// the old one is gone. A 401 later asks the owner socket for a one-time link. Links to other origins open in the browser.
public final class Window: NSObject, NSWindowDelegate, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandlerWithReply {
  public var notifier: Notifier?
  private var window: NSWindow?
  private var web: WKWebView!
  private var signingIn = false
  private var checkingSession = false // the first page waits for Session
  private var signInGen = 0
  private var signInCancel: DispatchSemaphore?
  private var signInCooldown = SignInCooldown(gap: 30)
  private var pendingPath: String?
  private var paints: [NSKeyValueObservation] = []
  private var line: NSView?

  public override init() { super.init() }

  // The origin of the last one-time link, e.g. http://fyr.localhost:7777, as
  // this macOS can load it (V0.mac-loopback).
  private var origin: URL? {
    get { UserDefaults.standard.url(forKey: "origin").map { Loopback.address($0) } }
    set { UserDefaults.standard.set(newValue, forKey: "origin") }
  }

  private var cachedSurfaceHex: String? {
    get { UserDefaults.standard.string(forKey: "surfaceHex") }
    set { UserDefaults.standard.set(newValue, forKey: "surfaceHex") }
  }

  private var cachedThemeMode: String? {
    get { UserDefaults.standard.string(forKey: "themeMode") }
    set { UserDefaults.standard.set(newValue, forKey: "themeMode") }
  }

  private var storedZoom: CGFloat {
    get {
      let z = UserDefaults.standard.double(forKey: "pageZoom")
      return (z >= 0.5 && z <= 2.5) ? CGFloat(z) : 1.0
    }
    set {
      let clamped = min(max(newValue, 0.5), 2.5)
      UserDefaults.standard.set(Double(clamped), forKey: "pageZoom")
    }
  }

  public func show(path: String? = nil) {
    notifier?.clearSummaries()
    if window == nil {
      make(initialPath: path)
    } else if let path {
      if signingIn || checkingSession || origin == nil {
        pendingPath = path
      } else if let o = origin, let u = Self.resolveURL(path: path, origin: o) {
        web.load(URLRequest(url: u))
      }
    } else if origin == nil && !signingIn {
      signIn()
    }
    NSApp.setActivationPolicy(.regular)
    window?.makeKeyAndOrderFront(nil)
    NSApp.activate(ignoringOtherApps: true)
  }

  public var isVisible: Bool { window?.isVisible ?? false }

  public func reload() { web?.reload() }

  public func zoomIn() { setZoom(storedZoom + 0.1) }
  public func zoomOut() { setZoom(storedZoom - 0.1) }
  public func zoomReset() { setZoom(1.0) }

  private func setZoom(_ z: CGFloat) {
    let clamped = min(max((z * 10).rounded() / 10, 0.5), 2.5)
    storedZoom = clamped
    web?.pageZoom = clamped
  }

  static func resolveURL(path: String, origin: URL) -> URL? {
    URL(string: path, relativeTo: origin)?.absoluteURL
  }

  private static func pathAndQuery(of url: URL) -> String {
    var p = url.path.isEmpty ? "/" : url.path
    if let q = url.query, !q.isEmpty { p += "?\(q)" }
    return p
  }

  // openInBrowser signs the default browser in with its own one-time link,
  // else opens the origin it signed in on before. With neither, fyrd's
  // address is unknown (it may listen anywhere), so it says why instead of
  // guessing one.
  public func openInBrowser() {
    let data = Agent.data
    DispatchQueue.global().async {
      var link: URL?
      var why = ""
      do { link = try Owner.onceURL(data: data) } catch { why = "\(error)" }
      DispatchQueue.main.async {
        if let u = link ?? self.origin, Self.isAllowedExternalURL(u) { NSWorkspace.shared.open(u); return }
        let a = NSAlert()
        a.messageText = "Fyr does not answer"
        a.informativeText = "\(why)\n\nThe log is in \(Self.logPath)."
        a.runModal()
      }
    }
  }

  // The agent's log file, as the owner reads it (~ for the home folder).
  public static var logPath: String { (Agent.log as NSString).abbreviatingWithTildeInPath }

  private func make(initialPath: String? = nil) {
    let cfg = WKWebViewConfiguration()
    cfg.websiteDataStore = .default() // the session cookie and the page's own storage persist
    Loopback.shared.use(in: cfg.websiteDataStore)
    // Settings → Devices names this session "The Fyr app on macOS" (internal/front/auth.go BrowserName).
    cfg.applicationNameForUserAgent = "FyrDesktop/mac"
    cfg.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "fyrPush") // V0.mac-notify
    web = WKWebView(frame: NSRect(x: 0, y: 0, width: 1200, height: 800), configuration: cfg)
    web.navigationDelegate = self
    web.uiDelegate = self
    web.allowsBackForwardNavigationGestures = true
    web.pageZoom = storedZoom
    let w = NSWindow(
      contentRect: web.frame, styleMask: [.titled, .closable, .miniaturizable, .resizable],
      backing: .buffered, defer: false)
    w.title = "Fyr"
    // A standard title bar without a title, in the page's background
    // (--surface), which follows the page's own theme as well as the system's.
    w.titlebarAppearsTransparent = true
    w.titleVisibility = .hidden
    w.appearance = Self.appearance(for: cachedThemeMode)
    let surface = Self.initialSurface(appearance: w.appearance, cachedHex: cachedSurfaceHex)
    w.backgroundColor = surface
    web.underPageBackgroundColor = surface
    web.isHidden = true
    paints = [
      web.observe(\.underPageBackgroundColor) { [weak self] _, _ in self?.paint() },
      web.observe(\.title) { [weak self] w, _ in self?.updateBadge(w.title) },
    ]
    // A hairline under the title bar in the page's --line: the container
    // shows through the one point above the page.
    let box = NSView(frame: web.frame)
    box.wantsLayer = true
    box.layer?.backgroundColor = surface.cgColor
    web.frame = NSRect(x: 0, y: 0, width: box.bounds.width, height: box.bounds.height - 1)
    web.autoresizingMask = [.width, .height]
    box.addSubview(web)
    line = box
    w.contentView = box
    w.delegate = self
    w.isReleasedWhenClosed = false
    w.setFrameAutosaveName("Fyr") // the size and place are restored
    if !w.setFrameUsingName("Fyr") { w.center() }
    window = w
    // Fallback reveal so the view is never stuck hidden if a load hangs.
    DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { [weak self] in self?.revealWeb() }
    if let o = origin {
      loadSignedIn(o, path: initialPath)
    } else {
      pendingPath = initialPath
      signIn()
    }
  }

  // loadSignedIn loads the first page once the window has a session that works
  // (V0.app-session-at-start). Nothing shows meanwhile.
  private func loadSignedIn(_ o: URL, path: String?) {
    checkingSession = true
    let store = web.configuration.websiteDataStore.httpCookieStore
    let data = Agent.data
    let finish: () -> Void = { [weak self] in
      guard let self else { return }
      self.checkingSession = false
      let p = self.pendingPath ?? path // a notification opened a thread meanwhile
      self.pendingPath = nil
      self.web.load(URLRequest(url: p.flatMap { Self.resolveURL(path: $0, origin: o) } ?? o))
    }
    store.getAllCookies { jar in
      let held = Session.held(in: jar, origin: o)
      let kept = held == nil ? Session.again(UserDefaults.standard.string(forKey: "session"), origin: o) : nil
      let have = (held ?? kept)?.value
      DispatchQueue.global().async {
        let new = Session.ensure(origin: o, have: have, agent: Self.sessionAgent) { Loopback.address(try Owner.onceURL(data: data)) } ?? kept
        DispatchQueue.main.async {
          guard let new else { return finish() }
          store.setCookie(new, completionHandler: finish)
        }
      }
    }
  }

  // Names the device as the page's own user agent does: "The Fyr app on macOS".
  static let sessionAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) FyrDesktop/mac"

  // keep copies the session of an origin whose cookies do not outlive the app.
  private func keep() {
    guard let o = origin, Session.forgotten(o) else { return }
    web.configuration.websiteDataStore.httpCookieStore.getAllCookies { jar in
      if let v = Session.held(in: jar, origin: o)?.value { UserDefaults.standard.set(v, forKey: "session") }
    }
  }

  // tie tells the notifier which session the window has (decision 0057): the
  // notifications act as the client the window signed in as. It needs no window.
  public func tie() {
    guard let o = origin, let n = notifier else { return }
    let store = web?.configuration.websiteDataStore ?? .default()
    store.httpCookieStore.getAllCookies { jar in
      let kept = UserDefaults.standard.string(forKey: "session")
      if let c = Session.now(in: jar, kept: kept, origin: o), !c.isEmpty { n.signedIn(cookie: c) }
    }
  }

  private func revealWeb() {
    if web?.isHidden == true { web.isHidden = false }
  }

  private static func appearance(for theme: String?) -> NSAppearance? {
    switch theme {
    case "dark": return NSAppearance(named: .darkAqua)
    case "light": return NSAppearance(named: .aqua)
    default: return nil
    }
  }

  private static func initialSurface(appearance: NSAppearance?, cachedHex: String?) -> NSColor {
    if let cachedHex, let c = hexColor(cachedHex) { return c }
    let eff = appearance ?? NSApp.effectiveAppearance
    let dark = eff.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
    return hexColor(dark ? "#161412" : "#f9f6f1") ?? (dark ? .black : .white)
  }

  private func paint() {
    window?.backgroundColor = web.underPageBackgroundColor
    line?.layer?.backgroundColor = NSColor.separatorColor.cgColor
    let js = """
      (() => {
        const d = document.documentElement;
        const s = getComputedStyle(d);
        return {
          theme: d.getAttribute('data-theme') || '',
          surface: s.getPropertyValue('--surface').trim(),
          line: s.getPropertyValue('--line').trim()
        };
      })()
      """
    web.evaluateJavaScript(js) { [weak self] v, _ in
      guard let self, let dict = v as? [String: Any] else { return }
      let theme = dict["theme"] as? String ?? ""
      let surface = dict["surface"] as? String ?? ""
      let lineHex = dict["line"] as? String ?? ""
      self.cachedThemeMode = theme.isEmpty ? nil : theme
      self.window?.appearance = Self.appearance(for: theme.isEmpty ? nil : theme)
      if let sc = Self.hexColor(surface) {
        self.cachedSurfaceHex = surface
        self.window?.backgroundColor = sc
      }
      if let lc = Self.hex(lineHex) {
        self.line?.layer?.backgroundColor = lc
      }
    }
  }

  static func hexColor(_ s: String) -> NSColor? {
    guard let cg = hex(s) else { return nil }
    return NSColor(cgColor: cg)
  }

  // hex reads "#rrggbb", the form the page's colour tokens take.
  static func hex(_ s: String) -> CGColor? {
    guard s.count == 7, s.hasPrefix("#"), let n = UInt32(s.dropFirst(), radix: 16) else { return nil }
    return CGColor(
      srgbRed: CGFloat(n >> 16 & 255) / 255, green: CGFloat(n >> 8 & 255) / 255, blue: CGFloat(n & 255) / 255, alpha: 1)
  }

  // The page sets document.title to "(N) Fyr" for N Your-move items (web/src/app.tsx);
  // mirror N onto the Dock badge (decision 0037).
  private func updateBadge(_ title: String?) {
    let label = Self.badge(for: title)
    DispatchQueue.main.async { NSApp.dockTile.badgeLabel = label }
  }

  static func badge(for title: String?) -> String? {
    guard let t = title, t.hasPrefix("("), let end = t.firstIndex(of: ")") else { return nil }
    let inner = t[t.index(after: t.startIndex)..<end]
    guard let n = Int(inner), n > 0 else { return nil }
    return "\(n)"
  }

  private func cancelSignIn() {
    signInGen += 1
    signInCancel?.signal()
    signInCancel = nil
    signingIn = false
  }

  // signIn waits up to 30 s for fyrd (it may be starting) and loads a
  // one-time link from the owner socket.
  private func signIn(force: Bool = false) {
    if signingIn && !force { return }
    cancelSignIn()
    signInCooldown.record()
    signingIn = true
    let gen = signInGen
    let cancel = DispatchSemaphore(value: 0)
    signInCancel = cancel
    web.loadHTMLString(
      page("Starting Fyr…", "<p class=\"row\"><span class=\"spin\" aria-hidden=\"true\"></span>Waiting for Fyr to answer…</p>"),
      baseURL: nil)
    revealWeb()
    Loopback.shared.use(in: web.configuration.websiteDataStore) // a proxy that stopped starts again
    let data = Agent.data
    DispatchQueue.global().async { [weak self] in
      var last: Error?
      for _ in 0..<30 {
        do {
          let u = Loopback.address(try Owner.onceURL(data: data))
          DispatchQueue.main.async { [weak self] in
            guard let self, self.signInGen == gen else { return }
            self.signingIn = false
            self.signInCancel = nil
            self.origin = URL(string: "/", relativeTo: u)?.absoluteURL
            self.web.load(URLRequest(url: u))
          }
          return
        } catch { last = error }
        if cancel.wait(timeout: .now() + 1) == .success { return }
      }
      DispatchQueue.main.async { [weak self] in
        guard let self, self.signInGen == gen else { return }
        self.signingIn = false
        self.signInCancel = nil
        let why = Self.html(last.map { "\($0)" } ?? "")
        self.web.loadHTMLString(
          self.page("Fyr does not answer", "<p>\(why)</p><p>The log is in \(Self.html(Self.logPath)).</p><p><a href=\"fyr-shell:retry\">Try again</a></p>"),
          baseURL: nil)
      }
    }
  }

  static func html(_ s: String) -> String {
    s.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;")
  }

  private func page(_ title: String, _ body: String) -> String {
    """
    <!doctype html><meta charset="utf-8"><meta name="color-scheme" content="light dark"><style>
    body{font:15px/1.5 -apple-system,sans-serif;margin:20vh auto;max-width:34em;padding:0 24px;color:#1f1b16;background:#f9f6f1}
    h2{font-size:18px;font-weight:600;margin:0 0 10px}
    p{color:#6e665e;margin:.6em 0}
    a{color:#2f63a8}
    .row{display:flex;align-items:center;gap:10px}
    .spin{width:14px;height:14px;border:2px solid currentColor;border-top-color:transparent;border-radius:50%;display:inline-block;animation:s .9s linear infinite}
    @keyframes s{to{transform:rotate(360deg)}}
    @media (prefers-reduced-motion:reduce){.spin{animation:none;border-top-color:currentColor;opacity:.5}}
    @media (prefers-color-scheme:dark){body{color:#eee8e0;background:#161412}p{color:#a39b92}a{color:#8eb8f5}}
    </style><h2>\(title)</h2>\(body)
    """
  }

  // isFyr: the link is on the origin Fyr signed in on (scheme, host and
  // port), as internal/desktop External decides on Linux. Any other site, a
  // dev server on localhost too, opens in the default browser.
  private func isFyr(_ u: URL) -> Bool { Self.sameOrigin(u, origin) }

  static func sameOrigin(_ u: URL, _ o: URL?) -> Bool {
    guard let o, let h = u.host, let oh = o.host else { return false }
    return u.scheme?.lowercased() == o.scheme?.lowercased() && h.lowercased() == oh.lowercased() && u.port == o.port
  }

  // isAllowedExternalURL restricts external opens via NSWorkspace to http,
  // https (with a host), and mailto, blocking file://, ssh://, smb://, and
  // arbitrary custom URI schemes.
  static func isAllowedExternalURL(_ u: URL) -> Bool {
    guard let scheme = u.scheme?.lowercased() else { return false }
    switch scheme {
    case "http", "https":
      return !(u.host ?? "").isEmpty
    case "mailto":
      return true
    default:
      return false
    }
  }

  // canHandlePushMessage mirrors Linux chrome.go: only Fyr's own main frame
  // may invoke the native push bridge.
  static func canHandlePushMessage(isMainFrame: Bool, url: URL?, origin: URL?) -> Bool {
    guard isMainFrame, let url else { return false }
    return sameOrigin(url, origin)
  }

  // MARK: WKNavigationDelegate

  public func webView(
    _ w: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
  ) {
    guard let u = a.request.url else { return decisionHandler(.cancel) }
    let scheme = u.scheme?.lowercased() ?? ""
    if scheme == "fyr-shell" {
      decisionHandler(.cancel)
      if u.absoluteString == "fyr-shell:retry" { signIn(force: true) }
      return
    }
    if ["about", "data", "blob"].contains(scheme) || isFyr(u) || a.targetFrame?.isMainFrame == false {
      return decisionHandler(.allow)
    }
    decisionHandler(.cancel)
    if Self.isAllowedExternalURL(u) {
      NSWorkspace.shared.open(u) // another site: the default browser
    }
  }

  public func webView(
    _ w: WKWebView, decidePolicyFor r: WKNavigationResponse, decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void
  ) {
    if r.isForMainFrame, (r.response as? HTTPURLResponse)?.statusCode == 401 {
      if signingIn {
        decisionHandler(.cancel)
        return
      }
      if signInCooldown.allow() {
        if pendingPath == nil, let u = r.response.url, isFyr(u), !u.path.hasPrefix("/auth/") {
          let p = Self.pathAndQuery(of: u)
          if p != "/" { pendingPath = p }
        }
        decisionHandler(.cancel)
        signIn()
        return
      }
    }
    decisionHandler(.allow)
  }

  public func webView(_ w: WKWebView, didFailProvisionalNavigation n: WKNavigation!, withError e: Error) {
    if (e as NSError).code == NSURLErrorCancelled { return }
    revealWeb()
    if signingIn { return }
    if signInCooldown.allow() {
      signIn() // fyrd is down or moved to another port: the owner socket knows
      return
    }
    let why = Self.html(e.localizedDescription)
    w.loadHTMLString(
      page("Fyr does not answer", "<p>\(why)</p><p>The log is in \(Self.html(Self.logPath)).</p><p><a href=\"fyr-shell:retry\">Try again</a></p>"),
      baseURL: nil)
  }

  public func webView(_ w: WKWebView, didFinish n: WKNavigation!) {
    revealWeb()
    paint()
    keep()
    if let u = w.url, isFyr(u) { tie() }
    if let next = pendingPath, let o = origin, let cur = w.url, isFyr(cur), !cur.path.hasPrefix("/auth/") {
      pendingPath = nil
      if let target = Self.resolveURL(path: next, origin: o), target.absoluteString != cur.absoluteString {
        w.load(URLRequest(url: target))
      }
    }
  }

  public func webViewWebContentProcessDidTerminate(_ w: WKWebView) { w.reload() }

  // MARK: WKUIDelegate

  // target=_blank and window.open: the default browser (allowlisted schemes only).
  public func webView(
    _ w: WKWebView, createWebViewWith c: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures: WKWindowFeatures
  ) -> WKWebView? {
    if let u = a.request.url, Self.isAllowedExternalURL(u) { NSWorkspace.shared.open(u) }
    return nil
  }

  public func webView(
    _ w: WKWebView, runOpenPanelWith p: WKOpenPanelParameters, initiatedByFrame f: WKFrameInfo,
    completionHandler: @escaping ([URL]?) -> Void
  ) {
    let panel = NSOpenPanel()
    panel.allowsMultipleSelection = p.allowsMultipleSelection
    panel.canChooseDirectories = p.allowsDirectories
    panel.beginSheetModal(for: window!) { completionHandler($0 == .OK ? panel.urls : nil) }
  }

  public func webView(
    _ w: WKWebView, runJavaScriptAlertPanelWithMessage m: String, initiatedByFrame f: WKFrameInfo,
    completionHandler: @escaping () -> Void
  ) {
    let a = NSAlert()
    a.messageText = m
    a.beginSheetModal(for: window!) { _ in completionHandler() }
  }

  public func webView(
    _ w: WKWebView, runJavaScriptConfirmPanelWithMessage m: String, initiatedByFrame f: WKFrameInfo,
    completionHandler: @escaping (Bool) -> Void
  ) {
    let a = NSAlert()
    a.messageText = m
    a.addButton(withTitle: "OK")
    a.addButton(withTitle: "Cancel")
    a.beginSheetModal(for: window!) { completionHandler($0 == .alertFirstButtonReturn) }
  }

  public func webView(
    _ w: WKWebView, runJavaScriptTextInputPanelWithPrompt p: String, defaultText d: String?, initiatedByFrame f: WKFrameInfo,
    completionHandler: @escaping (String?) -> Void
  ) {
    let a = NSAlert()
    a.messageText = p
    let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 280, height: 24))
    field.stringValue = d ?? ""
    a.accessoryView = field
    a.addButton(withTitle: "OK")
    a.addButton(withTitle: "Cancel")
    a.beginSheetModal(for: window!) { completionHandler($0 == .alertFirstButtonReturn ? field.stringValue : nil) }
  }

  // MARK: WKScriptMessageHandlerWithReply

  // fyrPush: the page's notification settings for this device (pwa.ts),
  // answered by the notifier. Only Fyr's own main frame may ask.
  public func userContentController(
    _ uc: WKUserContentController, didReceive m: WKScriptMessage, replyHandler: @escaping (Any?, String?) -> Void
  ) {
    guard Self.canHandlePushMessage(isMainFrame: m.frameInfo.isMainFrame, url: m.frameInfo.request.url, origin: origin),
      let op = (m.body as? [String: Any])?["op"] as? String
    else {
      return replyHandler(nil, "not available")
    }
    // V0.passkey-step-up: the owner socket confirms this window's own session, so approving or adding a device and
    // pairing a host work here with no passkey (the owner's choice; the phone confirms with its passkey).
    if op == "confirm" {
      guard let o = origin else { return replyHandler(nil, "not signed in") }
      let data = Agent.data
      web.configuration.websiteDataStore.httpCookieStore.getAllCookies { jar in
        let cookie = Session.held(in: jar, origin: o)?.value ?? ""
        DispatchQueue.global().async {
          let r: (Any?, String?)
          do { r = (["ok": true, "until": try Owner.confirm(data: data, cookie: cookie)], nil) } catch { r = (nil, "\(error)") }
          DispatchQueue.main.async { replyHandler(r.0, r.1) }
        }
      }
      return
    }
    guard let n = notifier else { return replyHandler(nil, "not available") }
    let reply: ([String: Any]) -> Void = { r in DispatchQueue.main.async { replyHandler(r, nil) } }
    switch op {
    case "status": n.status(reply)
    case "on": n.turnOn(reply)
    case "off": n.turnOff(reply)
    case "settings":
      n.openSettings()
      reply(["on": false])
    case "clear":
      if let body = m.body as? [String: Any],
        let threadId = body["threadId"] as? String,
        let state = body["state"] as? String
      {
        n.clear(threadId: threadId, state: state)
      }
      reply(["on": true])
    default: replyHandler(nil, "unknown op \(op)")
    }
  }

  // MARK: NSWindowDelegate

  // Closing the window keeps the app in the menu bar, without a Dock icon.
  public func windowWillClose(_ n: Notification) {
    cancelSignIn()
    NSApp.setActivationPolicy(.accessory)
  }
}
