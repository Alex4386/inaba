import InabaAPI
import SwiftUI

/// What is searched for, kept while the results are away so the next look finds it still there.
@MainActor @Observable
final class FileSearch {
    enum Scope: Hashable { case all, names, contents }
    var query = ""
    var scope = Scope.all
    var caseSensitive = false
    var wholeWord = false
    var regex = false
    var filtered: Bool { caseSensitive || wholeWord || regex }
}

/// Files by name and lines by content, each shown as its call answers: names come at once, lines can take seconds.
struct FileSearchResults: View {
    @Environment(Session.self) private var session
    @Environment(FileRecents.self) private var recents: FileRecents?
    let host: Inaba_V1_Host
    let folder: FolderOf
    let readOnly: Bool
    let search: FileSearch
    @State private var names: [String]?
    @State private var matches: [Inaba_V1_GrepFilesResponse.Match]?
    @State private var truncated = false
    @State private var error = ""

    private var key: String {
        "\(search.query)\u{0}\(search.scope)\(search.caseSensitive)\(search.wholeWord)\(search.regex)"
    }

    /// The host sends lines in path order, so each file's lines are together.
    private var byFile: [(path: String, matches: [Inaba_V1_GrepFilesResponse.Match])] {
        var out: [(path: String, matches: [Inaba_V1_GrepFilesResponse.Match])] = []
        for m in matches ?? [] {
            if out.last?.path == m.path { out[out.count - 1].matches.append(m) } else { out.append((m.path, [m])) }
        }
        return out
    }

    var body: some View {
        List {
            // A failed half (a bad regular expression) is said above what the other found.
            if !error.isEmpty, found {
                Label { Text(verbatim: error) } icon: { Image(systemName: "exclamationmark.triangle") }
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if let names, !names.isEmpty {
                Section("Files") {
                    ForEach(names, id: \.self) { p in
                        link(p, line: nil) {
                            Label { Text(verbatim: p).lineLimit(1).truncationMode(.head) } icon: { Image(systemName: "doc") }
                        }
                    }
                }
            }
            ForEach(byFile, id: \.path) { file in
                Section {
                    ForEach(file.matches, id: \.line) { m in
                        link(file.path, line: Int(m.line)) { MatchRow(match: m) }
                    }
                } header: {
                    Text(verbatim: file.path).textCase(nil).lineLimit(1).truncationMode(.head)
                }
            }
            if truncated {
                Text("Only the first results are shown. Narrow the search to see the rest.").font(.footnote).foregroundStyle(.secondary)
            }
        }
        .overlay {
            if !error.isEmpty, !found {
                ContentUnavailableView("Can't Search", systemImage: "exclamationmark.triangle", description: Text(verbatim: error))
            } else if names?.isEmpty != false, matches?.isEmpty != false, (names != nil || search.scope == .contents), (matches != nil || search.scope == .names) {
                ContentUnavailableView.search(text: search.query)
            } else if names == nil, matches == nil {
                ProgressView()
            }
        }
        .task(id: key) { await run() }
    }

    private var found: Bool { names?.isEmpty == false || matches?.isEmpty == false }

    private func link(_ path: String, line: Int?, @ViewBuilder label: () -> some View) -> some View {
        NavigationLink {
            FileView(host: host, folder: folder, path: path, line: line, readOnly: readOnly).environment(recents)
        } label: {
            label()
        }
        .contextMenu { CopyPathButton(path: path) }
    }

    private func run() async {
        (names, matches, truncated, error) = (nil, nil, false, "")
        // Typed letters wait for the next before asking.
        try? await Task.sleep(for: .milliseconds(250))
        guard !Task.isCancelled, let files = session.inaba?.host(host.id).files else { return }
        let query = search.query
        await withTaskGroup(of: Void.self) { group in
            if search.scope != .contents {
                group.addTask { @MainActor in
                    var req = Inaba_V1_SearchFilesRequest()
                    folder.name(&req)
                    req.query = query
                    switch await files.searchFiles(request: req).result {
                    case .success(let r): if !Task.isCancelled { names = search.scope == .all ? Array(r.paths.prefix(5)) : r.paths }
                    case .failure(let e): if !Task.isCancelled { error = Problem.describe(e) }
                    }
                }
            }
            if search.scope != .names {
                group.addTask { @MainActor in
                    var req = Inaba_V1_GrepFilesRequest()
                    folder.name(&req)
                    req.query = query
                    (req.caseSensitive, req.wholeWord, req.regex) = (search.caseSensitive, search.wholeWord, search.regex)
                    switch await files.grepFiles(request: req).result {
                    case .success(let r): if !Task.isCancelled { (matches, truncated) = (r.matches, r.truncated) }
                    case .failure(let e): if !Task.isCancelled { error = Problem.describe(e) }
                    }
                }
            }
        }
    }
}

/// A line that matched: its number, and the line with the match marked.
struct MatchRow: View {
    let match: Inaba_V1_GrepFilesResponse.Match

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(verbatim: "\(match.line)").foregroundStyle(.secondary).monospacedDigit()
            Text(marked).lineLimit(2)
        }
        .font(.footnote.monospaced())
        .environment(\.layoutDirection, .leftToRight)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Line \(Int(match.line)): \(match.text)"))
    }

    private var marked: AttributedString {
        // The match is in UTF-16 units, as the host counts.
        let u = match.text.utf16
        let start = u.index(u.startIndex, offsetBy: min(Int(match.matchStart), u.count))
        let end = u.index(u.startIndex, offsetBy: min(max(Int(match.matchEnd), Int(match.matchStart)), u.count))
        var a = AttributedString(String(match.text[..<start]))
        var hit = AttributedString(String(match.text[start..<end]))
        hit.backgroundColor = .yellow.opacity(0.4)
        hit.inlinePresentationIntent = .stronglyEmphasized
        a.append(hit)
        a.append(AttributedString(String(match.text[end...])))
        return a
    }
}
