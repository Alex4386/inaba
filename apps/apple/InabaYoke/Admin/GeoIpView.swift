import InabaAPI
import SwiftUI

/// GeoIP, for administrators: whether the server names where sign-ins were used from, from which database, how it
/// stands, and an address to try (geoip-panel.tsx in the web UI, GeoIpScreen in the Android app). A database is uploaded
/// from the web UI: a phone rarely holds an MMDB file, and the web UI takes one of any size.
struct GeoIpView: View {
    @Environment(Session.self) private var session
    @State private var state: Inaba_V1_GeoIp?
    @State private var error = ""
    @State private var busy = false
    @State private var path = ""
    @State private var ip = ""
    @State private var found: String?
    @State private var problem: String?

    private var settings: Inaba_V1_GeoIpSettings { state?.settings ?? .init() }
    private var status: Inaba_V1_GeoIpStatus { state?.status ?? .init() }
    private var source: Inaba_V1_GeoIpSource { settings.source == .unspecified ? .dbIpLite : settings.source }
    /// A download runs on the server after the switch: its status is read again until it is over.
    private var waiting: Bool { settings.enabled && (status.updating || (!status.loaded && status.lastError.isEmpty)) }

    var body: some View {
        Form {
            Section {
                Toggle("Look Up Locations", isOn: Binding(get: { settings.enabled }, set: { on in Task { await save { $0.enabled = on } } }))
                Picker("Database", selection: Binding(get: { source }, set: { picked in Task { await save { $0.source = picked } } })) {
                    Text("DB-IP Lite").tag(Inaba_V1_GeoIpSource.dbIpLite)
                    Text("Uploaded File").tag(Inaba_V1_GeoIpSource.uploaded)
                    Text("File on the Server").tag(Inaba_V1_GeoIpSource.file)
                    // MaxMind is offered only when the server's configuration file sets up an account.
                    if !status.maxmindEdition.isEmpty || source == .maxmind {
                        Text("MaxMind \(status.maxmindEdition)").tag(Inaba_V1_GeoIpSource.maxmind)
                    }
                }
                if source == .file {
                    HStack {
                        TextField("Path", text: $path).textInputAutocapitalization(.never).autocorrectionDisabled()
                        Button("Save") { Task { await save { $0.path = path.trimmingCharacters(in: .whitespaces) } } }
                            .disabled(path.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                }
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Shows where sign-ins were used from, under each account’s sign-ins. Addresses are looked up on the server, in a database file kept there; none is sent anywhere.")
                    switch source {
                    case .maxmind: Text("Downloaded with the MaxMind account in the server’s configuration file (geoip.maxmind), and checked for a new release each day.")
                    case .file: Text("An MMDB file’s absolute path on the server, kept up to date by something else, such as geoipupdate.")
                    case .uploaded: status.hasUpload_p ? Text("The MMDB file uploaded in the web UI, under Administration › GeoIP.") : Text("No file is uploaded yet. Upload an MMDB file (GeoLite2 or GeoIP2 City or Country, DB-IP, IP2Location) in the web UI, under Administration › GeoIP.")
                    default: Text("DB-IP’s free city database, downloaded by the server at once and then each month.")
                    }
                }
            }
            .disabled(busy)
            Section {
                if status.updating {
                    HStack { Text("Downloading…"); Spacer(); ProgressView() }
                } else if status.loaded {
                    LabeledContent("Database") { Text(verbatim: status.databaseType) }
                    LabeledContent("Built") { Text(status.builtAt.date.formatted(date: .abbreviated, time: .omitted)) }
                    LabeledContent("Size") { Text(verbatim: Amount.bytes(status.fileBytes)) }
                    LabeledContent("Updated") { Text(status.updatedAt.date.formatted(date: .abbreviated, time: .shortened)) }
                } else {
                    Text("No database is open.").foregroundStyle(.secondary)
                }
            } header: {
                Text("Status")
            } footer: {
                if !status.lastError.isEmpty { Text(verbatim: status.lastError).foregroundStyle(.red) }
            }
            if status.loaded {
                Section {
                    HStack {
                        TextField("IP Address", text: $ip).textInputAutocapitalization(.never).autocorrectionDisabled().keyboardType(.numbersAndPunctuation)
                        Button("Look Up") { Task { await lookup() } }.disabled(ip.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                    if let found { Text(verbatim: found).foregroundStyle(.secondary) }
                } header: {
                    Text("Try an Address")
                } footer: {
                    LocationCreditLink(credit: status.hasCredit ? status.credit : nil)
                }
            }
        }
        .loading(state, error: error, retry: load)
        .navigationTitle("GeoIP")
        .refreshable { await load() }
        .task { await load() }
        .task(id: waiting) {
            while waiting && !Task.isCancelled {
                try? await Task.sleep(for: .seconds(3))
                await load()
            }
        }
        .onChange(of: settings.path, initial: true) { path = settings.path }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            state = try await inaba.admin.getGeoIp(request: Inaba_V1_GetGeoIpRequest()).value()
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func save(_ change: (inout Inaba_V1_GeoIpSettings) -> Void) async {
        guard let inaba = session.inaba else { return }
        var req = settings
        req.source = source
        change(&req)
        busy = true
        defer { busy = false }
        do {
            state = try await inaba.admin.setGeoIp(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func lookup() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_LookupGeoIpRequest()
        req.ip = ip.trimmingCharacters(in: .whitespaces)
        do {
            let r = try await inaba.admin.lookupGeoIp(request: req).value()
            found = r.localNetwork ? String(localized: "Local network") : r.location.isEmpty ? String(localized: "Not in the database") : r.location
        } catch {
            found = Problem.describe(error)
        }
    }
}
