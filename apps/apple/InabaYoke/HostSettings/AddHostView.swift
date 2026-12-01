import InabaAPI
import SwiftUI

/// How to add a host, step by step, and approving a machine or joining a host from here too.
/// onHost gets a host approved or joined, to open it.
struct AddHostView: View {
    @Environment(Session.self) private var session
    var onHost: (Inaba_V1_Host) -> Void = { _ in }

    private static let releases = URL(string: "https://github.com/Alex4386/inaba/releases")!
    private static let macApp = URL(string: "https://github.com/Alex4386/inaba/releases/latest")!

    var body: some View {
        Form {
            Section {
                Link(destination: Self.macApp) { Label("Download the Inaba App", systemImage: "arrow.down.circle") }
            } header: {
                Text("On a Mac?")
            } footer: {
                Text("It signs in and connects by itself: the steps below are for a terminal.")
            }
            Section {
                Link(destination: Self.releases) { Label("GitHub Releases", systemImage: "arrow.up.right.square") }
            } header: {
                Text("1. Download inaba")
            } footer: {
                Text("Linux, macOS or Windows, amd64 or arm64. Pick the one matching the machine, not the one you're holding.")
            }
            Section("2. Run This on That Machine") {
                CommandRow(command: "inaba login --server \(session.inaba?.server.absoluteString ?? "")")
            }
            Section {
                NavigationLink {
                    ApproveMachineView { host in if let host { onHost(host) } }
                } label: {
                    Label("Enter the Code", systemImage: "number")
                }
                CommandRow(command: "inaba connect")
            } header: {
                Text("3. Approve It, Then Bring It Online")
            } footer: {
                Text("Open the link it prints, or enter its code here. Check the code matches and approve; then run inaba connect, and it shows up in Hosts.")
            }
            Section {
                CommandRow(command: "inaba ezmode install")
            } header: {
                Text("4. Make It Stay Up (Optional)")
            } footer: {
                Text("Runs it in the background and brings it back after a reboot: systemd on Linux, launchd on macOS, Task Scheduler on Windows. inaba ezmode uninstall undoes it.")
            }
            Section {
                NavigationLink {
                    AcceptInviteView(onJoined: onHost)
                } label: {
                    Label("Join with an Invite", systemImage: "envelope.open")
                }
            } footer: {
                Text("Someone sent you an invite link to their host? Open it, or paste it here.")
            }
        }
        .navigationTitle("Add a Host")
    }
}

/// A command to run on the machine, to copy or send there.
private struct CommandRow: View {
    let command: String

    var body: some View {
        HStack {
            Text(verbatim: command).font(.callout.monospaced()).textSelection(.enabled)
            Spacer()
            Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = command }
                .labelStyle(.iconOnly).buttonStyle(.borderless)
            ShareLink(item: command) { Image(systemName: "square.and.arrow.up") }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("Share"))
        }
    }
}
