import AppKit
import FyrOffers
import SwiftUI

// QuickPanel is quick entry (decision 0057, 5): one key, write, Enter. It is a
// panel that takes the keyboard without making Fyr the active app, so the app
// the owner was in stays in front. It opens only from the owner's key or press,
// and closing it keeps what was written.
public final class QuickPanel: NSObject, NSWindowDelegate {
  public var open: (String?) -> Void = { _ in }
  private let model = QuickModel()
  private let notifier: Notifier
  private var panel: Panel?
  private var loading = false

  public init(notifier: Notifier) {
    self.notifier = notifier
    super.init()
    model.draft = QuickDraft(text: UserDefaults.standard.string(forKey: "quickText") ?? "")
    model.draft.choose(UserDefaults.standard.string(forKey: "quickProject"))
    model.start = { [weak self] in self?.send() }
    model.close = { [weak self] in self?.panel?.close() }
    model.openRow = { [weak self] r in
      self?.panel?.close()
      self?.open(r.path)
    }
    model.openFyr = { [weak self] in
      self?.panel?.close()
      self?.open(nil)
    }
  }

  // prepare builds the panel before it is needed, so that the key opens it at once.
  public func prepare() {
    if panel == nil { make() }
  }

  public func show(_ w: Notifier.Waits) {
    if case .list(let l) = w { model.waiting = l } else { model.waiting = nil }
  }

  // toggle: the key that opens it closes it.
  public func toggle() {
    if panel?.isVisible == true, panel?.isKeyWindow == true { panel?.close() } else { show() }
  }

  public func show() {
    prepare()
    guard let panel else { return }
    model.picked = nil
    place(panel)
    panel.makeKeyAndOrderFront(nil)
    panel.makeFirstResponder(model.field)
    load()
  }

  private func make() {
    let p = Panel(
      contentRect: NSRect(x: 0, y: 0, width: 560, height: 120), styleMask: [.nonactivatingPanel, .titled, .fullSizeContentView],
      backing: .buffered, defer: false)
    p.titleVisibility = .hidden
    p.titlebarAppearsTransparent = true
    for b in [NSWindow.ButtonType.closeButton, .miniaturizeButton, .zoomButton] { p.standardWindowButton(b)?.isHidden = true }
    p.isMovableByWindowBackground = true
    p.level = .floating
    p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
    p.hidesOnDeactivate = false
    p.isReleasedWhenClosed = false
    p.animationBehavior = .none
    p.setAccessibilityLabel("New thread")
    p.delegate = self
    let h = NSHostingController(rootView: QuickView(model: model))
    h.sizingOptions = .preferredContentSize
    if #available(macOS 13.3, *) { h.safeAreaRegions = [] } // no room for a title bar that shows nothing
    p.contentViewController = h
    p.setContentSize(h.view.fittingSize) // place centres it before its first layout
    panel = p
  }

  // On the screen the pointer is on, a fifth down from its top; the top stays
  // where it is while the panel grows.
  private func place(_ p: NSPanel) {
    let at = NSEvent.mouseLocation
    guard let f = (NSScreen.screens.first { $0.frame.contains(at) } ?? NSScreen.main)?.visibleFrame else { return }
    p.setFrameTopLeftPoint(NSPoint(x: f.midX - p.frame.width / 2, y: f.maxY - f.height / 5))
  }

  // load reads the projects while the owner already writes; the last list
  // stands meanwhile.
  private func load() {
    if loading { return }
    loading = true
    DispatchQueue.global().async {
      let http = (try? Owner.ask(socket: Owner.socket(data: Agent.data), method: "GET", route: "/quick/projects", timeout: 10)) ?? nil
      let all = http.flatMap { $0.status == 200 ? QuickProject.read($0.body) : nil }
      DispatchQueue.main.async {
        self.loading = false
        self.model.projectsSaid =
          all != nil ? nil : http == nil ? "Fyr does not answer" : http?.status == 404 ? "Quick entry needs a newer Fyr" : "The projects could not be read"
        self.model.noProject = all?.isEmpty == true
        if self.model.noProject { self.model.projectsSaid = "Fyr has no project yet. Add one in Fyr" }
        guard let all else { return }
        self.model.projects = all
        self.model.draft.choose(QuickProject.pick(all, chosen: self.model.draft.project))
      }
    }
  }

  private func send() {
    guard let body = model.draft.send() else { return }
    keep()
    DispatchQueue.global().async {
      let a = self.notifier.command("/quick/thread", timeout: 30) { ep in body.merging(["endpoint": ep]) { b, _ in b } }
      DispatchQueue.main.async {
        let started = self.model.draft.answered(a)
        self.model.locked = a.code == .locked
        self.keep()
        if started {
          self.panel?.close()
        } else if self.panel?.isVisible != true {
          // It was closed while it was sent: say it beside, and keep the text.
          self.notifier.say("The thread was not started", "\(self.model.draft.said ?? "") Your text is still in quick entry.")
        }
      }
    }
  }

  // keep stores the text, so that an update of the app does not lose it.
  private func keep() {
    UserDefaults.standard.set(model.draft.text, forKey: "quickText")
    UserDefaults.standard.set(model.draft.project, forKey: "quickProject")
  }

  // Pressing anywhere else closes it. Closing gives up the keyboard too, so it is asked once.
  public func windowDidResignKey(_ n: Notification) {
    guard let p = panel, p.isVisible, !p.closing else { return }
    p.close()
  }
  public func windowWillClose(_ n: Notification) { keep() }

  final class Panel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
    override func cancelOperation(_ s: Any?) { close() }
    private(set) var closing = false
    override func close() {
      closing = true
      defer { closing = false }
      super.close()
    }
    // The content's new size moves the bottom edge, not the top.
    override func setContentSize(_ z: NSSize) {
      let top = NSPoint(x: frame.minX, y: frame.maxY)
      super.setContentSize(z)
      setFrameTopLeftPoint(top)
    }
  }
}

final class QuickModel: ObservableObject {
  @Published var draft = QuickDraft()
  @Published var projects: [QuickProject] = []
  @Published var projectsSaid: String?
  @Published var waiting: Waiting?
  @Published var picked: Int?
  @Published var locked = false
  @Published var noProject = false
  let field = QuickField(frame: .zero)
  var start: () -> Void = {}
  var close: () -> Void = {}
  var openRow: (Waiting.Row) -> Void = { _ in }
  var openFyr: () -> Void = {}

  // The list shows while nothing is written.
  var rows: [Waiting.Row] { draft.text.isEmpty && draft.images.isEmpty ? Array((waiting?.rows ?? []).prefix(5)) : [] }

  init() {
    field.model = self
  }

  func move(_ by: Int) -> Bool {
    guard !rows.isEmpty else { return false }
    let n = (picked ?? -1) + by
    picked = n < 0 ? nil : min(n, rows.count - 1)
    return true
  }

  func enter() {
    if let p = picked, rows.indices.contains(p) { openRow(rows[p]) } else { start() }
  }
}

struct QuickView: View {
  @ObservedObject var model: QuickModel

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      QuickText(field: model.field, text: model.draft.text, enabled: !model.draft.sending)
        .frame(height: height)
        .overlay(alignment: .topLeading) {
          if model.draft.text.isEmpty {
            Text(model.rows.isEmpty ? "Start something new" : "Start something new, or pick below")
              .font(.system(size: 17)).foregroundStyle(.tertiary).allowsHitTesting(false).accessibilityHidden(true)
          }
        }
        .padding(.horizontal, 18).padding(.vertical, 15)
      if !model.rows.isEmpty {
        Divider()
        WaitingRows(rows: model.rows, picked: model.picked, inset: 18) { model.openRow($0) }.padding(.vertical, 4)
      }
      if !model.draft.images.isEmpty { pictures }
      Divider()
      if let s = model.draft.said ?? model.projectsSaid {
        HStack {
          Text(s).foregroundStyle(.primary).fixedSize(horizontal: false, vertical: true)
          if model.locked || model.noProject { Button("Open Fyr") { model.openFyr() } }
        }.padding(.horizontal, 18).padding(.top, 9)
      }
      foot
    }
    .frame(width: 560)
  }

  // It grows with the text to about eight lines, then scrolls.
  private var height: CGFloat { min(max(QuickField.height(model.draft.text, width: 524), 24), 190) }

  private var pictures: some View {
    HStack(spacing: 8) {
      ForEach(Array(model.draft.images.enumerated()), id: \.offset) { i, p in
        if let n = NSImage(data: p.data) {
          Image(nsImage: n).resizable().aspectRatio(contentMode: .fill).frame(width: 56, height: 42).clipped().cornerRadius(5)
            .overlay(alignment: .topTrailing) {
              Button { model.draft.detach(i) } label: { Image(systemName: "xmark.circle.fill") }
                .buttonStyle(.plain).accessibilityLabel("Remove picture \(i + 1)")
            }
        }
      }
    }.padding(.horizontal, 18).padding(.bottom, 10)
  }

  private var foot: some View {
    HStack(spacing: 12) {
      Picker("Project", selection: Binding(get: { model.draft.project }, set: { model.draft.choose($0) })) {
        if model.draft.project == nil { Text("Project").tag(String?.none) }
        ForEach(model.projects, id: \.ref) { Text($0.label(among: model.projects)).tag(String?.some($0.ref)) }
      }
      .labelsHidden().fixedSize().disabled(model.draft.sending || model.projects.isEmpty)
      Spacer()
      Text(hint).foregroundStyle(.secondary).lineLimit(1)
      if model.draft.canSend { Button("Start") { model.start() } }
    }
    .padding(.horizontal, 18).padding(.vertical, 10)
  }

  private var hint: String {
    if model.draft.sending { return "Starting…" }
    if !model.rows.isEmpty { return "\(model.waiting?.headline ?? "") · ↓ to pick" }
    return "Enter starts it · Esc closes"
  }
}

private struct QuickText: NSViewRepresentable {
  let field: QuickField
  let text: String
  let enabled: Bool

  func makeNSView(context: Context) -> NSScrollView {
    let s = NSScrollView()
    s.drawsBackground = false
    s.automaticallyAdjustsContentInsets = false // else the panel's title bar pushes the text down
    s.hasVerticalScroller = true
    s.autohidesScrollers = true
    s.documentView = field
    return s
  }

  func updateNSView(_ v: NSScrollView, context: Context) {
    if field.string != text { field.string = text }
    field.isEditable = enabled
  }
}

// QuickField is the text. Enter sends, Shift-Enter and Option-Enter make a new
// line, the arrows pick a row while nothing is written.
final class QuickField: NSTextView {
  weak var model: QuickModel?

  private var kept: NSTextStorage? // a text view does not hold the storage it is made with

  override convenience init(frame: NSRect) {
    let storage = NSTextStorage(), layout = NSLayoutManager()
    let box = NSTextContainer(size: NSSize(width: 524, height: CGFloat.greatestFiniteMagnitude))
    storage.addLayoutManager(layout)
    layout.addTextContainer(box)
    self.init(frame: frame, textContainer: box)
    kept = storage
    font = .systemFont(ofSize: 17)
    textColor = .labelColor
    drawsBackground = false
    isRichText = false
    allowsUndo = true
    textContainerInset = .zero
    box.lineFragmentPadding = 0
    box.widthTracksTextView = true
    isVerticallyResizable = true
    autoresizingMask = [.width]
    isAutomaticQuoteSubstitutionEnabled = false // what is written goes to an agent as it is
    isAutomaticDashSubstitutionEnabled = false
    isAutomaticTextReplacementEnabled = false
    setAccessibilityLabel("What to start")
  }

  override init(frame: NSRect, textContainer: NSTextContainer?) { super.init(frame: frame, textContainer: textContainer) }
  required init?(coder: NSCoder) { nil }

  // height is the text's own: the view is laid out before the field has a
  // draft from before a restart.
  static func height(_ s: String, width: CGFloat) -> CGFloat {
    let t = s.hasSuffix("\n") || s.isEmpty ? s + " " : s
    let r = NSAttributedString(string: t, attributes: [.font: NSFont.systemFont(ofSize: 17)])
      .boundingRect(with: NSSize(width: width, height: .greatestFiniteMagnitude), options: [.usesLineFragmentOrigin, .usesFontLeading])
    return ceil(r.height)
  }

  override func didChangeText() {
    super.didChangeText()
    model?.picked = nil
    model?.draft.write(string)
  }

  override func keyDown(with e: NSEvent) {
    guard !hasMarkedText() else { return super.keyDown(with: e) } // an input method is writing
    switch e.keyCode {
    case 36, 76:
      if e.modifierFlags.contains(.shift) || e.modifierFlags.contains(.option) { return insertNewlineIgnoringFieldEditor(nil) }
      if model?.draft.sending != true { model?.enter() }
    case 125 where model?.move(1) == true, 126 where model?.move(-1) == true: return
    case 53: model?.close()
    default: super.keyDown(with: e)
    }
  }

  // The app is not the active one, so its Edit menu may not hear these.
  override func performKeyEquivalent(with e: NSEvent) -> Bool {
    let m = e.modifierFlags.intersection([.command, .shift, .option, .control])
    guard window?.firstResponder === self, m == .command || m == [.command, .shift] else { return super.performKeyEquivalent(with: e) }
    switch (e.charactersIgnoringModifiers?.lowercased(), m.contains(.shift)) {
    case ("v", false): paste(nil)
    case ("c", false): copy(nil)
    case ("x", false): cut(nil)
    case ("a", false): selectAll(nil)
    case ("z", false): undoManager?.undo()
    case ("z", true): undoManager?.redo()
    default: return super.performKeyEquivalent(with: e)
    }
    return true
  }

  // Text is pasted as text; a picture, or a picture file, becomes an attachment.
  override func paste(_ s: Any?) {
    let found = Self.pictures(.general)
    guard !found.isEmpty else { return pasteAsPlainText(s) }
    for i in found where model?.draft.attach(i) != true { break }
  }

  static func pictures(_ b: NSPasteboard) -> [QuickImage] {
    let files = (b.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL]) ?? []
    let read = files.compactMap { u -> QuickImage? in
      let kinds = ["png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"]
      guard let k = kinds[u.pathExtension.lowercased()], let d = try? Data(contentsOf: u) else { return nil }
      return QuickImage(mediaType: k, data: d)
    }
    if !read.isEmpty { return read }
    if b.string(forType: .string) != nil { return [] } // a table or a page also carries a picture of itself
    if let d = b.data(forType: .png) { return [QuickImage(mediaType: "image/png", data: d)] }
    if let t = b.data(forType: .tiff), let d = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) {
      return [QuickImage(mediaType: "image/png", data: d)]
    }
    return []
  }
}
