import SwiftUI
import UIKit

/// How to add a host, step by step: get inaba onto the machine, sign it in from its terminal, approve
/// it, and keep it running.
struct AddHostView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    private static let releases = URL(string: "https://github.com/Alex4386/inaba/releases")!

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Text("Any machine you code on can be a host. Four steps, one of them optional.")
                }
                step(1, Text("Download inaba from Releases")) {
                    Text("Linux, macOS or Windows, amd64 or arm64. Pick the one matching the machine, not the one you're holding.")
                    Link(destination: Self.releases) { Label("GitHub Releases", systemImage: "arrow.up.right.square") }
                }
                step(2, Text("Run This on That Machine")) {
                    CommandRow(command: "inaba login --server \(session.inaba?.server.absoluteString ?? "")")
                }
                step(3, Text("Open the Link It Prints and Approve")) {
                    Text("Check the code matches, approve, and it's signed in. Then bring it online, and it shows up here:")
                    CommandRow(command: "inaba connect")
                }
                step(4, Text("Make It Stay Up (Optional)")) {
                    Text("Runs it in the background and brings it back after a reboot: systemd on Linux, launchd on macOS, Task Scheduler on Windows. Changed your mind? inaba ezmode uninstall.")
                    CommandRow(command: "inaba ezmode install")
                }
            }
            .navigationTitle("Add a Host")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
        }
    }

    private func step(_ n: Int, _ title: Text, @ViewBuilder content: () -> some View) -> some View {
        Section {
            content()
        } header: {
            Label { title } icon: { Image(systemName: "\(n).circle.fill") }
                .font(.headline)
                .textCase(nil)
        }
    }
}

/// A command to type on another machine: shown whole, copied, or shared to that machine.
struct CommandRow: View {
    let command: String
    @State private var copied = false

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(verbatim: command)
                .font(.callout.monospaced())
                .textSelection(.enabled)
                .environment(\.layoutDirection, .leftToRight)
            Spacer(minLength: 8)
            Button(copied ? "Copied" : "Copy", systemImage: copied ? "checkmark" : "doc.on.doc") {
                UIPasteboard.general.string = command
                copied = true
            }
            .labelStyle(.iconOnly)
            .contentTransition(.symbolEffect(.replace))
            ShareLink(item: command) { Label("Share", systemImage: "square.and.arrow.up") }
                .labelStyle(.iconOnly)
        }
        .buttonStyle(.borderless)
        .task(id: copied) {
            guard copied else { return }
            try? await Task.sleep(for: .seconds(2))
            copied = false
        }
    }
}
