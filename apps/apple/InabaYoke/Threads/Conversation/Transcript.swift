import InabaAPI
import InabaUI
import SwiftUI

/// The conversation, from the bottom: it follows new events while the reader is at the end, offers a way
/// back whenever they have scrolled up, and reads older turns in as they near the top.
struct Transcript: View {
    @Environment(Conversation.self) private var conversation
    @State private var near = true
    /// The reader is at the top, where older turns are read in. The spinner there stays drawn a little past the
    /// screen, so its being drawn does not say the reader is there.
    @State private var top = false
    /// Where the reader last was from the top: only going up leaves the bottom.
    @State private var at: CGFloat = 0
    @State private var height: CGFloat = 0
    @State private var seen: CGFloat = 0
    /// Where the conversation is scrolled to. Set to a view, it is placed once that view is laid out, so older turns
    /// read in above can be laid out first and the reader put back where they were.
    @State private var position = ScrollPosition(idType: String.self)
    @State private var scrolling = false
    @State private var glide = Glide()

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
            }
            .scrollTargetLayout()
            .padding()
            .frame(maxWidth: 780)
            .frame(maxWidth: .infinity)
            .background { GlideFinder(glide: glide) }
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
            defer { at = g.fromTop }
            // What grows after it is drawn (an image fetched, a long answer), and less of it seen (the keyboard, a
            // taller composer), keep a reader at the bottom there.
            if g.height != height || g.seen != seen {
                (height, seen) = (g.height, g.seen)
                if near { position.scrollTo(edge: .bottom) }
                return
            }
            // A conversation shorter than the screen is all in view: its bottom is always seen, whatever the offset.
            // Going down to the end, what comes in below meanwhile does not leave the reader behind.
            near = g.fromBottom < 80 || g.height <= g.seen || (near && g.fromTop >= at)
        }
        .onChange(of: near, initial: true) { _, near in conversation.following = near }
        .onChange(of: conversation.log.lastSeq) {
            if near { position.scrollTo(edge: .bottom) }
        }
        .onChange(of: conversation.sending.count) { _, n in
            if n > 0 {
                near = true
                position.scrollTo(edge: .bottom)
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
        // Whenever the reader is up from the end, as chat apps have it.
        .overlay(alignment: .bottomTrailing) {
            if !near {
                Button("Jump to Latest", systemImage: "arrow.down") {
                    near = true
                    glide.stop()
                    // Once the scroll view has settled: a scroll asked for in the same turn is dropped with the glide.
                    Task { withAnimation { position.scrollTo(edge: .bottom) } }
                }
                .labelStyle(.iconOnly)
                .glassButton()
                .buttonBorderShape(.circle)
                .controlSize(.large)
                .padding([.trailing, .bottom], 12)
                .transition(.scale.combined(with: .opacity))
            }
        }
        .animation(.snappy, value: near)
    }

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

/// Ends the glide a flick leaves the scroll view in. SwiftUI drops a scroll asked for meanwhile and has no way to end it.
@MainActor private final class Glide {
    weak var inside: UIView?

    func stop() {
        var view = inside?.superview
        while let v = view, !(v is UIScrollView) { view = v.superview }
        guard let scroll = view as? UIScrollView else { return }
        scroll.setContentOffset(scroll.contentOffset, animated: false)
    }
}

private struct GlideFinder: UIViewRepresentable {
    let glide: Glide

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        view.isUserInteractionEnabled = false
        glide.inside = view
        return view
    }

    func updateUIView(_ view: UIView, context: Context) {}
}
