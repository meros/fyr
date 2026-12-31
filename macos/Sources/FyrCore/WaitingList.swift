import FyrOffers
import SwiftUI

// The list of what needs the owner, in the menu bar's popover and in quick
// entry (decision 0057, 5): the inbox's rows in its order and words.
struct WaitingRows: View {
  let rows: [Waiting.Row]
  var picked: Int?
  var inset: CGFloat = 14
  let open: (Waiting.Row) -> Void

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      ForEach(Array(rows.enumerated()), id: \.offset) { i, r in
        Button { open(r) } label: { WaitingRow(row: r, picked: picked == i, inset: inset) }
          .buttonStyle(.plain)
      }
    }
  }
}

private struct WaitingRow: View {
  let row: Waiting.Row
  let picked: Bool
  let inset: CGFloat
  @State private var over = false

  var body: some View {
    HStack(spacing: 10) {
      VStack(alignment: .leading, spacing: 1) {
        Text(row.title.isEmpty ? "Untitled" : row.title).fontWeight(.semibold).lineLimit(1)
        if !row.subject.isEmpty { Text(row.subject).foregroundStyle(.secondary).lineLimit(1) }
      }
      Spacer(minLength: 0)
      Text(row.move).font(.caption.weight(.semibold)).lineLimit(1).fixedSize()
        .padding(.horizontal, 8).padding(.vertical, 3)
        .background(Color.orange.opacity(0.18), in: RoundedRectangle(cornerRadius: 6))
    }
    .padding(.horizontal, inset).padding(.vertical, 7)
    .background(picked || over ? Color.primary.opacity(0.08) : .clear)
    .contentShape(Rectangle())
    .onHover { over = $0 }
    .help(row.subject.isEmpty ? row.title : "\(row.title)\n\(row.subject)")
    .accessibilityElement(children: .ignore)
    .accessibilityLabel("\(row.move): \(row.title). \(row.subject)")
    .accessibilityAddTraits(.isButton)
  }
}

// MenuList is the popover of the menu-bar item.
struct MenuList: View {
  let waits: Notifier.Waits
  let key: String?
  let act: (Act) -> Void

  enum Act {
    case open(path: String)
    case newThread
    case openFyr
    case notificationSettings
    case more
  }

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      list
      Divider()
      HStack(spacing: 14) {
        Button("New thread…") { act(.newThread) }.help(key.map { "Also with \($0)" } ?? "")
        Button("Open Fyr") { act(.openFyr) }
        Spacer()
        Button { act(.more) } label: { Image(systemName: "ellipsis.circle") }
          .help("Pause, log, updates, quit").accessibilityLabel("More")
      }
      .buttonStyle(.borderless).foregroundStyle(.primary)
      .padding(.horizontal, 14).padding(.vertical, 9)
    }
    .frame(width: 360)
  }

  @ViewBuilder private var list: some View {
    switch waits {
    case .list(let w):
      Text(w.headline).fontWeight(.semibold).padding(.horizontal, 14).padding(.top, 11).padding(.bottom, 5)
      WaitingRows(rows: w.rows) { act(.open(path: $0.path)) }
      if let m = w.more { line(m) }
      if let l = w.workingLine { line(l) }
      Spacer().frame(height: 6)
    case .unknown: line("The list comes when Fyr has started").padding(.vertical, 6)
    case .unreachable: line("Fyr does not answer").padding(.vertical, 6)
    case .off:
      line("This Fyr is older than the app. The list comes when it has updated, or with this Mac's notifications on").padding(.top, 6)
      Button("Notification settings") { act(.notificationSettings) }
        .buttonStyle(.link).padding(.horizontal, 14).padding(.bottom, 8)
    }
  }

  private func line(_ s: String) -> some View {
    Text(s).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 14).padding(.vertical, 3)
  }
}
