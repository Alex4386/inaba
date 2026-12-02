import InabaAPI
import InabaUI
import SwiftUI

/// The conversation, from the bottom: it follows new events while the reader is at the end, offers a jump
/// back once they have scrolled up, and reads older turns in as they near the top.
struct Transcript: View {
    @Environment(Conversation.self) private var conversation
    @State private var near = true
    /// The reader is at the top, where older turns are read in. The spinner there stays drawn a little past the
    /// screen, so its being drawn does not say the reader is there.
    @State private var top = false
    @State private var behind = false
    @State private var height: CGFloat = 0
    @State private var seen: CGFloat = 0
    @State private var followed: UInt64 = 0

    private struct Geometry: Equatable {
        var height: CGFloat
        /// What is seen of it: the screen less the keyboard and the composer's bar, which change as the reader types.
        var seen: CGFloat
        var fromBottom: CGFloat
        var fromTop: CGFloat
    }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 16) {
                    if conversation.log.items.isEmpty { empty }
                    if conversation.moreAbove, !conversation.log.items.isEmpty, let why = conversation.olderError {
                        VStack(spacing: 6) {
                            Text("Earlier messages could not be read.").font(.footnote)
                            Text(verbatim: why).font(.caption).foregroundStyle(.secondary)
                            Button("Try Again") { conversation.retryOlder() }.controlSize(.small)
                        }
                        .frame(maxWidth: .infinity)
                    } else if conversation.moreAbove, !conversation.log.items.isEmpty {
                        ProgressView()
                            .frame(maxWidth: .infinity)
                            .accessibilityLabel(Text("Loading the conversation…"))
                            // Again whenever more was read and the reader is still at the top, so a short screen
                            // fills up, and once Find, which holds it back, is closed.
                            .task(id: "\(conversation.first ?? 0) \(conversation.replaying) \(conversation.findQuery.isEmpty) \(conversation.olderTries) \(top)") {
                                // Once what was just read in has been laid out, and the reader moved down past it.
                                try? await Task.sleep(for: .milliseconds(150))
                                guard top, !Task.isCancelled else { return }
                                let (anchor, from) = (conversation.blocks.first?.key, conversation.first)
                                await conversation.loadOlder()
                                if let anchor, conversation.first != from { proxy.scrollTo(anchor, anchor: .top) }
                            }
                    }
                    ForEach(conversation.blocks, id: \.key) { b in
                        Group {
                            switch b.block {
                            case .work(let turn, let work): WorkLog(key: b.key, turn: turn, work: work)
                            case .item(let item): ItemRow(item: item)
                            }
                        }
                        .id(b.key)
                    }
                    ForEach(conversation.sending) { SendingBubble(sending: $0) }
                    Color.clear.frame(height: 1).id(Self.bottom)
                }
                .padding()
                .frame(maxWidth: 780)
                .frame(maxWidth: .infinity)
            }
            .defaultScrollAnchor(.bottom)
            .scrollDismissesKeyboard(.interactively)
            .onScrollGeometryChange(for: Geometry.self) { g in
                Geometry(height: g.contentSize.height, seen: g.containerSize.height - g.contentInsets.bottom,
                         fromBottom: g.contentSize.height - g.contentOffset.y - g.containerSize.height + g.contentInsets.bottom,
                         fromTop: g.contentOffset.y + g.contentInsets.top)
            } action: { _, g in
                top = g.fromTop < 300
                // What grows after it is drawn (an image fetched, a long answer), and less of it seen (the keyboard, a
                // taller composer), keep a reader at the bottom there, rather than leave them "behind" without scrolling.
                if g.height != height || g.seen != seen {
                    (height, seen) = (g.height, g.seen)
                    if near { proxy.scrollTo(Self.bottom, anchor: .bottom) }
                    return
                }
                // A conversation shorter than the screen is all in view: its bottom is always seen, whatever the offset.
                near = g.fromBottom < 80 || g.height <= g.seen
                if near { behind = false }
            }
            .onChange(of: conversation.log.lastSeq) { _, seq in
                // Older turns read in above are not news.
                let grew = seq != followed
                followed = seq
                if near { proxy.scrollTo(Self.bottom, anchor: .bottom) } else if grew { behind = true }
            }
            .onChange(of: conversation.sending.count) { _, n in
                if n > 0 {
                    near = true
                    proxy.scrollTo(Self.bottom, anchor: .bottom)
                }
            }
            .onChange(of: conversation.findTarget) { _, key in
                guard let key else { return }
                withAnimation { proxy.scrollTo(key, anchor: .center) }
            }
            .overlay(alignment: .bottom) {
                if behind {
                    Button {
                        withAnimation { proxy.scrollTo(Self.bottom, anchor: .bottom) }
                        behind = false
                    } label: {
                        Label("Jump to Latest", systemImage: "arrow.down")
                    }
                    .glassButton()
                    .buttonBorderShape(.capsule)
                    .padding(.bottom, 8)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                }
            }
            .animation(.snappy, value: behind)
        }
    }

    private static let bottom = "bottom"

    @ViewBuilder private var empty: some View {
        let c = conversation
        if c.log.lastSeq == 0, let error = c.streamError {
            ContentUnavailableView {
                Label(c.host.online ? "Can't Reach \(c.host.name)" : "\(c.host.name) Is Offline", systemImage: c.host.online ? "exclamationmark.triangle" : "moon.zzz")
            } description: {
                Text(verbatim: error)
            } actions: {
                Button("Try Again") { c.retry() }
            }
            .padding(.top, 60)
        } else if c.log.lastSeq < c.thread.lastSeq || c.moreAbove {
            VStack(spacing: 8) {
                ProgressView()
                Text("Loading the conversation…")
                let from = c.first ?? 1
                if c.received > 0, c.thread.lastSeq >= from {
                    Text((Double(c.received - min(c.received, from)) / Double(c.thread.lastSeq - from + 1)).formatted(.percent.precision(.fractionLength(0))))
                        .font(.caption.monospacedDigit())
                }
            }
            .foregroundStyle(.secondary)
            .frame(maxWidth: .infinity)
            .padding(.top, 80)
            .accessibilityElement(children: .combine)
        } else {
            ContentUnavailableView("No Messages", systemImage: "bubble.left.and.text.bubble.right", description: Text("Send a message to start."))
                .padding(.top, 60)
        }
    }
}
