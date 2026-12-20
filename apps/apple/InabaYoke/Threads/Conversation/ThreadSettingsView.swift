import InabaAPI
import InabaUI
import SwiftUI
import UIKit

/// A thread's own settings and what it runs on: the language its agent talks in, whether it goes on after a usage
/// limit, and the agent session it goes on with, with the command that takes it up at a terminal on the host.
struct ThreadSettingsView: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.dismiss) private var dismiss
    @Environment(\.watching) private var watching
    /// Read again as it opens: only GetThread says how to resume the session.
    @State private var read: Inaba_V1_Thread?

    // The languages the web UI is in, as it offers them.
    private static let languages = [("en", "English"), ("ko", "한국어"), ("ja", "日本語"), ("zh-Hans", "简体中文"), ("zh-Hant", "繁體中文")]

    var body: some View {
        let thread = conversation.thread
        let native = read.map(\.nativeSessionID).flatMap { $0.isEmpty ? nil : $0 } ?? thread.nativeSessionID
        let resume = read?.resumeCommand ?? []
        NavigationStack {
            Form {
                Section {
                    Picker("Language", selection: Binding(get: { thread.language }, set: { l in Task { _ = await conversation.update { $0.language = l } } })) {
                        Text("Whatever I write in").tag("")
                        ForEach(Self.languages, id: \.0) { Text(verbatim: $0.1).tag($0.0) }
                        // One set elsewhere, as by an API call, is shown as itself.
                        if !thread.language.isEmpty, !Self.languages.contains(where: { $0.0 == thread.language }) {
                            Text(verbatim: thread.language).tag(thread.language)
                        }
                    }
                    // Agents still working in the background end with the session a language change closes.
                    .disabled(conversation.working || watching)
                } header: {
                    Text("General")
                } footer: {
                    Text(conversation.working ? "Wait for the turn to end, or stop it" : "The language its agent talks to you in. Changed between turns; the agent picks it up on the next one.")
                }
                AutoResumeSection(host: conversation.host, threadID: thread.id, disabled: watching)
                AutoContinueSection(host: conversation.host, threadID: thread.id, disabled: watching)
                Section("Session") {
                    LabeledContent("Agent") {
                        VStack(alignment: .trailing) {
                            Text(verbatim: conversation.providerName(thread.provider))
                            Text(thread.mode == .terminal ? "Runs in its terminal." : "Runs in the chat.").font(.caption)
                        }
                    }
                    if native.isEmpty {
                        LabeledContent("Agent Session") { Text("None yet: it starts with the first message.") }
                    } else {
                        CopyRow(title: "Agent Session", value: native)
                    }
                    if !resume.isEmpty {
                        CopyRow(title: "Resume at a Terminal", value: resume.map(Self.quoted).joined(separator: " "))
                    }
                    CopyRow(title: thread.worktree ? "Folder (a worktree of its own)" : "Folder (the project's)", value: thread.cwd)
                    CopyRow(title: "Thread ID", value: thread.id)
                    if thread.hasCreatedAt {
                        LabeledContent("Started") { Text(thread.createdAt.date, format: .dateTime) }
                    }
                }
                // A page of its own, as in a project's settings: its host list would run into the rows above.
                Section {
                    NavigationLink {
                        // Held to the seat, as any change to the thread; the server checks it too.
                        Form { ReachSection(host: conversation.host, threadID: thread.id, disabled: watching) }
                            .navigationTitle("Reach Other Threads")
                    } label: {
                        Label("Reach Other Threads", systemImage: "point.3.connected.trianglepath.dotted")
                    }
                }
            }
            .navigationTitle("Thread Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .close) { CloseButton { dismiss() } } }
        }
        .problemAlert(conversation)
        .task {
            var req = Inaba_V1_GetThreadRequest()
            req.threadID = conversation.id
            read = try? await conversation.service.getThread(request: req).value()
        }
    }

    /// An argument as a POSIX shell takes it.
    static func quoted(_ arg: String) -> String {
        arg.isEmpty || arg.contains(where: { !($0.isLetter || $0.isNumber || "-_./=:@%+,".contains($0)) })
            ? "'" + arg.replacingOccurrences(of: "'", with: "'\\''") + "'" : arg
    }
}

/// A value to read and copy: an id, a folder, a command.
struct CopyRow: View {
    let title: LocalizedStringKey
    let value: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
            HStack {
                Text(verbatim: value)
                    .font(.footnote.monospaced())
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .environment(\.layoutDirection, .leftToRight)
                Spacer()
                Button { UIPasteboard.general.string = value } label: { Image(systemName: "doc.on.doc") }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(Text("Copy"))
            }
        }
    }
}
