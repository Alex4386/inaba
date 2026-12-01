import InabaClient
import SwiftUI

/// Hosts, a host's threads, a thread: three columns on iPad, a stack on iPhone, as the split view
/// collapses by itself.
struct RootView: View {
    @Environment(Session.self) private var session
    @State private var host: Inaba_V1_Host?
    @State private var thread: Inaba_V1_Thread?
    @State private var account = false

    var body: some View {
        NavigationSplitView {
            HostsList(selection: $host)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button("Account", systemImage: "person.crop.circle") { account = true }
                    }
                }
        } content: {
            if let host {
                ThreadsList(host: host, selection: $thread)
            } else {
                ContentUnavailableView("No Host Selected", systemImage: "server.rack", description: Text("Pick a host to see its threads."))
            }
        } detail: {
            if let host, let thread {
                ThreadView(host: host, thread: thread)
            } else {
                ContentUnavailableView("No Thread Selected", systemImage: "bubble.left.and.text.bubble.right")
            }
        }
        .onChange(of: host?.id) { thread = nil }
        .sheet(isPresented: $account) { AccountView() }
    }
}
