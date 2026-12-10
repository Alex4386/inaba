import InabaAPI
import SwiftUI

/// A sign-in in full, a browser's or an app's: the device it is on, and every address it was used from, the server's
/// ListSignInAddresses (SignInDetail in the web UI's profile-panel.tsx, SignInPage in the Android app).
struct SignInDetailView: View {
    /// What the page shows of the sign-in, from its row in the list.
    struct Facts {
        var id, title, device, os, model, appVersion, createdIP: String
        var created: Date
    }

    let facts: Facts
    @Environment(Session.self) private var session
    @State private var read: Inaba_V1_ListSignInAddressesResponse?
    @State private var error = ""

    var body: some View {
        List {
            Section {
                fact("Device", facts.device)
                fact("System", facts.os)
                fact("Model", facts.model)
                fact("App Version", facts.appVersion)
                fact("Signed In From", facts.createdIP)
                LabeledContent("Signed In") { Text(facts.created.formatted(date: .abbreviated, time: .shortened)) }
            }
            Section {
                ForEach(read?.addresses ?? [], id: \.ip) { a in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: a.ip).monospaced()
                        let place = SignInPlace.text(a.location, local: a.localNetwork)
                        Group {
                            if !place.isEmpty { Text(verbatim: place) }
                            Text("First seen \(a.firstSeen.date.formatted(date: .abbreviated, time: .shortened)) · last seen \(a.lastSeen.date.formatted(date: .abbreviated, time: .shortened))")
                        }
                        .font(.caption).foregroundStyle(.secondary)
                    }
                    .accessibilityElement(children: .combine)
                }
            } header: {
                Text("Addresses")
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    Text("The addresses this sign-in was used from, the latest first.")
                    LocationCreditLink(credit: read?.hasLocationCredit == true ? read?.locationCredit : nil)
                }
            }
        }
        .loading(read, error: error, retry: load)
        .navigationTitle(Text(verbatim: facts.title))
        .refreshable { await load() }
        .task { await load() }
    }

    @ViewBuilder private func fact(_ label: LocalizedStringKey, _ value: String) -> some View {
        if !value.isEmpty { LabeledContent(label) { Text(verbatim: value) } }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ListSignInAddressesRequest()
        req.id = facts.id
        do {
            read = try await inaba.auth.listSignInAddresses(request: req).value()
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }
}

/// Where an address is, as the server says: its place, or that it is inside a network.
enum SignInPlace {
    static func text(_ location: String, local: Bool) -> String {
        local ? String(localized: "Local network") : location
    }
}

/// Whom the server's location database asks to be credited, under a list with its locations, linking to its page.
struct LocationCreditLink: View {
    let credit: Inaba_V1_LocationCredit?

    var body: some View {
        if let credit, !credit.text.isEmpty {
            if let url = URL(string: credit.url) { Link(credit.text, destination: url) } else { Text(verbatim: credit.text) }
        }
    }
}
