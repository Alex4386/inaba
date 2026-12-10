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
    /// Where the conversation is scrolled to. Set to a view, it is placed once that view is laid out, so older turns
    /// read in above can be laid out first and the reader put back where they were.
    @State private var position = ScrollPosition(idType: String.self)
    @State private var scrolling = false

    private struct Geometry: Equatable {
        var height: CGFloat
        /// What is seen of it: the screen less the keyboard and the composer's bar, which change as the reader types.
        var seen: CGFloat
        var fromBottom: CGFloat
        var fromTop: CGFloat
    }

    var body: some View {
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
                        // Once each time the reader comes to rest at the top, as they are put back below what was
                        // read in; again as more is read while all of it is in view, so a short screen fills up;
                        // and once Find, which holds it back, is closed.
                        .task(id: "\(top && !scrolling) \(height <= seen ? conversation.log.firstSeq : 0) \(conversation.findQuery.isEmpty) \(conversation.olderTries)") {
                            guard top, !scrolling else { return }
                            let (anchor, from) = (position.viewID(type: String.self) ?? conversation.blocks.first?.key, conversation.log.firstSeq)
                            await conversation.loadOlder()
                            if let anchor, conversation.log.firstSeq != from { position.scrollTo(id: anchor, anchor: .top) }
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
            .scrollTargetLayout()
            .padding()
            .frame(maxWidth: 780)
            .frame(maxWidth: .infinity)
        }
        .scrollPosition($position, anchor: .top)
        .defaultScrollAnchor(.bottom)
        .scrollDismissesKeyboard(.interactively)
        // Placing the reader while they scroll would fight them.
        .onScrollPhaseChange { _, phase in scrolling = phase.isScrolling }
        // The visible rect runs under the bars at either end, so what is seen of the conversation is that less the
        // insets the bars and keyboard put there.
        .onScrollGeometryChange(for: Geometry.self) { g in
            let v = g.visibleRect, i = g.contentInsets
            return Geometry(height: g.contentSize.height, seen: v.height - i.top - i.bottom,
                            fromBottom: g.contentSize.height - (v.maxY - i.bottom), fromTop: v.minY + i.top)
        } action: { _, g in
            top = g.fromTop < 300
            // What grows after it is drawn (an image fetched, a long answer), and less of it seen (the keyboard, a
            // taller composer), keep a reader at the bottom there, rather than leave them "behind" without scrolling.
            if g.height != height || g.seen != seen {
                (height, seen) = (g.height, g.seen)
                if near { position.scrollTo(id: Self.bottom, anchor: .bottom) }
                return
            }
            // A conversation shorter than the screen is all in view: its bottom is always seen, whatever the offset.
            near = g.fromBottom < 80 || g.height <= g.seen
            if near { behind = false }
        }
        .onChange(of: near, initial: true) { _, near in conversation.following = near }
        .onChange(of: conversation.log.lastSeq) { _, seq in
            // Older turns read in above are not news.
            let grew = seq != followed
            followed = seq
            if near { position.scrollTo(id: Self.bottom, anchor: .bottom) } else if grew { behind = true }
        }
        .onChange(of: conversation.sending.count) { _, n in
            if n > 0 {
                near = true
                position.scrollTo(id: Self.bottom, anchor: .bottom)
            }
        }
        .onChange(of: conversation.findTarget) { _, key in
            guard let key else { return }
            withAnimation { position.scrollTo(id: key, anchor: .center) }
        }
        .onChange(of: conversation.goTarget) { _, key in
            guard let key else { return }
            withAnimation { position.scrollTo(id: key, anchor: .center) }
        }
        .overlay(alignment: .bottom) {
            if behind {
                Button {
                    withAnimation { position.scrollTo(id: Self.bottom, anchor: .bottom) }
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

    private static let bottom = "bottom"

    @ViewBuilder private var empty: some View {
        let c = conversation
        if c.outdated {
            ContentUnavailableView("Update inaba on this host to see the conversation.", systemImage: "arrow.down.circle")
                .padding(.top, 60)
        } else if !c.loaded, let error = c.streamError {
            ContentUnavailableView {
                Label(c.host.online ? "Can't Reach \(c.host.name)" : "\(c.host.name) Is Offline", systemImage: c.host.online ? "exclamationmark.triangle" : "moon.zzz")
            } description: {
                Text(verbatim: error)
            } actions: {
                Button("Try Again") { c.retry() }
            }
            .padding(.top, 60)
        } else if !c.loaded || c.moreAbove {
            VStack(spacing: 8) {
                ProgressView()
                Text("Loading the conversation…")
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
