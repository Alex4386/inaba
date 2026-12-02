import InabaAPI
import SwiftUI

/// How to add a host: the install script in one line, the steps by hand a level down, and joining
/// a host from here too. onHost gets a host approved or joined, to open it.
struct AddHostView: View {
    @Environment(Session.self) private var session
    var onHost: (Inaba_V1_Host) -> Void = { _ in }

    var body: some View {
        Form {
            Section {
                CommandRow(command: "curl -fsSL \(server)/install.sh | sh", label: Text("macOS and Linux"))
                CommandRow(command: "irm \(server)/install.ps1 | iex", label: Text(verbatim: "Windows"))
            } header: {
                Text("Run This on That Machine")
            } footer: {
                Text("It installs inaba and signs it in: approve the link it prints, and it runs in the background from then on. On a Mac it installs the Inaba app, which walks you through. Run it again to update.")
            }
            Section {
                NavigationLink {
                    ManualSetupView(onHost: onHost)
                } label: {
                    Label("Set Up by Hand", systemImage: "list.number")
                }
            } footer: {
                Text("To do it step by step.")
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

    private var server: String { session.inaba?.server.absoluteString ?? "" }
}

/// Adding a host step by step, where the install script does not go, and approving the machine from here.
private struct ManualSetupView: View {
    @Environment(Session.self) private var session
    let onHost: (Inaba_V1_Host) -> Void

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
        }
        .navigationTitle("Set Up by Hand")
    }
}

/// A command to run on the machine, to copy or send there, under the label of the systems it is for.
private struct CommandRow: View {
    let command: String
    var label: Text?

    var body: some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                if let label { label.font(.caption).foregroundStyle(.secondary) }
                Text(verbatim: command).font(.callout.monospaced()).textSelection(.enabled)
            }
            Spacer()
            Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = command }
                .labelStyle(.iconOnly).buttonStyle(.borderless)
            ShareLink(item: command) { Image(systemName: "square.and.arrow.up") }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("Share"))
        }
    }
}
