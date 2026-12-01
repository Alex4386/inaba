import InabaAPI
import QuickLook
import SwiftUI
import UniformTypeIdentifiers

/// What a message attached: images as thumbnails that open in Quick Look, other files as chips.
/// seq names the message, to fetch images the event stream left out; nil for one not sent yet.
struct AttachmentStrip: View {
    let attachments: [Inaba_V1_Attachment]
    let seq: UInt64?

    var body: some View {
        FlowRow {
            ForEach(Array(attachments.enumerated()), id: \.offset) { i, a in
                if a.mimeType.hasPrefix("image/"), a.path.isEmpty {
                    SentImage(attachment: a, seq: seq, index: i)
                } else {
                    FileChip(attachment: a)
                }
            }
        }
    }
}

/// Lays its children out in rows, from the trailing edge, wrapping as they fill.
struct FlowRow: Layout {
    var spacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let rows = arrange(proposal.width ?? .infinity, subviews)
        return CGSize(width: rows.map(\.width).max() ?? 0, height: rows.reduce(0) { $0 + $1.height } + spacing * CGFloat(max(0, rows.count - 1)))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        for row in arrange(bounds.width, subviews) {
            var x = bounds.maxX - row.width
            for i in row.items {
                let size = subviews[i].sizeThatFits(.unspecified)
                subviews[i].place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(size))
                x += size.width + spacing
            }
            y += row.height + spacing
        }
    }

    private func arrange(_ width: CGFloat, _ subviews: Subviews) -> [(items: [Int], width: CGFloat, height: CGFloat)] {
        var rows: [(items: [Int], width: CGFloat, height: CGFloat)] = []
        for (i, s) in subviews.enumerated() {
            let size = s.sizeThatFits(.unspecified)
            if let last = rows.last, last.width + spacing + size.width <= width {
                rows[rows.count - 1] = (last.items + [i], last.width + spacing + size.width, max(last.height, size.height))
            } else {
                rows.append(([i], size.width, size.height))
            }
        }
        return rows
    }
}

/// A file the host saved for the agent, or one pointed at by path: its name, and size when known.
struct FileChip: View {
    let attachment: Inaba_V1_Attachment

    var body: some View {
        let size = attachment.data.isEmpty ? Int(attachment.size) : attachment.data.count
        Label {
            HStack(spacing: 4) {
                Text(verbatim: attachment.name.isEmpty ? attachment.path : attachment.name).lineLimit(1).truncationMode(.middle)
                if size > 0 { Text(size.formatted(.byteCount(style: .file))).foregroundStyle(.secondary).monospacedDigit() }
            }
        } icon: {
            Image(systemName: "doc")
        }
        .font(.caption)
        .padding(.horizontal, 8)
        .padding(.vertical, 5)
        .frame(maxWidth: 240)
        .background(.fill.tertiary, in: .rect(cornerRadius: 8))
    }
}

/// An image's bytes drawn as a square of side points: scaled down once, off the main thread, rather than decoded
/// in full each time the view around it is drawn again, as on every key typed in the composer.
struct Thumbnail: View {
    let data: Data
    let side: CGFloat
    @Environment(\.displayScale) private var scale
    @State private var image: UIImage?

    var body: some View {
        Group {
            if let image { Image(uiImage: image).resizable().scaledToFill() } else { Rectangle().fill(.fill.tertiary) }
        }
        .frame(width: side, height: side)
        .clipped()
        .task(id: data) {
            guard let full = UIImage(data: data) else { return }
            // The shorter side fills the square.
            let k = side * scale / max(1, min(full.size.width, full.size.height))
            image = k < 1 ? await full.byPreparingThumbnail(ofSize: CGSize(width: full.size.width * k, height: full.size.height * k)) ?? full : full
        }
    }
}

/// An image sent with a message, fetched when the stream left its bytes out; tapped, it opens in Quick Look,
/// which shares and saves it.
struct SentImage: View {
    @Environment(Conversation.self) private var conversation
    let attachment: Inaba_V1_Attachment
    let seq: UInt64?
    let index: Int
    @State private var loaded: Inaba_V1_Attachment?
    @State private var error: String?
    @State private var preview: URL?
    @ScaledMetric private var side = 140.0

    var body: some View {
        let shown = attachment.data.isEmpty ? loaded : attachment
        Group {
            if let shown {
                Button {
                    preview = Self.file(shown)
                } label: {
                    Thumbnail(data: shown.data, side: side).clipShape(.rect(cornerRadius: 10))
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("Open \(name)"))
            } else if let error {
                Label(name, systemImage: "exclamationmark.circle").font(.caption).foregroundStyle(.red).help(error)
            } else {
                // The size of a shown image at most, so the conversation does not jump as it arrives.
                ProgressView().frame(width: side, height: side).background(.fill.tertiary, in: .rect(cornerRadius: 10))
                    .accessibilityLabel(Text(verbatim: name))
            }
        }
        .quickLookPreview($preview)
        .task(id: seq) {
            guard attachment.data.isEmpty, let seq, loaded == nil else { return }
            do { loaded = try await conversation.attachment(seq: seq, index: index) } catch { self.error = Problem.describe(error) }
        }
    }

    private var name: String { attachment.name.isEmpty ? String(localized: "Image") : attachment.name }

    /// Quick Look reads files: the image, written where the system cleans up.
    static func file(_ a: Inaba_V1_Attachment) -> URL? {
        let ext = UTType(mimeType: a.mimeType)?.preferredFilenameExtension ?? "png"
        let name = a.name.isEmpty ? "image.\(ext)" : a.name
        let url = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).appending(path: name)
        do {
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try a.data.write(to: url)
            return url
        } catch {
            return nil
        }
    }
}
