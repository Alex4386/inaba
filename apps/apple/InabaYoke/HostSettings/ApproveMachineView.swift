import InabaAPI
import InabaUI
import SwiftUI

/// What `inaba login` links to (/ui/device?code=…): checking a machine's code, then approving it as a host, or not.
/// onDone gets the approved host, to open it; nil when denied or left.
struct ApproveMachineView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var code: String
    var onDone: (Inaba_V1_Host?) -> Void = { _ in }
    @State private var login: Inaba_V1_HostLogin?
    @State private var name = ""
    @State private var shared = false
    @State private var busy = false
    @State private var error = ""
    @State private var result: Inaba_V1_Host??
    @FocusState private var focused: Bool

    init(code: String = "", onDone: @escaping (Inaba_V1_Host?) -> Void = { _ in }) {
        _code = State(initialValue: code)
        self.onDone = onDone
    }

    private var canShare: Bool { session.user?.may(.manageHosts) ?? false }

    var body: some View {
        Group {
            if let result {
                done(result)
            } else if let login {
                confirm(login)
            } else {
                enter
            }
        }
        .navigationTitle("Connect a Host")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if HostAdmin.deviceCode(code) != nil { await look() } else { focused = true }
        }
    }

    private var enter: some View {
        Form {
            Section {
                TextField("Code", text: $code, prompt: Text(verbatim: "BCDF-GHJK"))
                    .font(.title.monospaced())
                    .multilineTextAlignment(.center)
                    .textInputAutocapitalization(.characters)
                    .autocorrectionDisabled()
                    .focused($focused)
                    .submitLabel(.continue)
                    .onSubmit { Task { await look() } }
                    .onChange(of: code) { _, c in if c.count > 9 { code = String(c.prefix(9)) } }
            } footer: {
                Text("Enter the code the Inaba app or inaba login shows on the machine.")
            }
            if !error.isEmpty { Section { Label { Text(verbatim: error) } icon: { Image(systemName: "exclamationmark.triangle.fill") }.foregroundStyle(.red) } }
            Section {
                Button { Task { await look() } } label: {
                    HStack { Text("Continue"); if busy { Spacer(); ProgressView() } }
                }
                .disabled(busy || HostAdmin.deviceCode(code) == nil)
            }
        }
    }

    private func confirm(_ l: Inaba_V1_HostLogin) -> some View {
        Form {
            Section {
                HStack(spacing: 12) {
                    Image(systemName: "laptopcomputer").font(.title2).foregroundStyle(.secondary)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: l.name.isEmpty ? String(localized: "Unnamed machine") : l.name).font(.headline)
                        if !l.address.isEmpty { Text("From \(l.address)").font(.caption).foregroundStyle(.secondary) }
                    }
                    Spacer()
                    Text(verbatim: l.userCode).font(.title3.monospaced().weight(.semibold))
                        .accessibilityLabel(Text("Code \(l.userCode.map(String.init).joined(separator: " "))"))
                }
                .accessibilityElement(children: .combine)
            } footer: {
                Text("Check that the code matches the one on the machine. Approve only a machine you set up: it will run agents for you.")
            }
            Section("Host Name") {
                TextField("Host Name", text: $name)
            }
            if canShare {
                Section {
                    Picker("Who Can Use It", selection: $shared) {
                        Text("Only Me").tag(false)
                        Text("Everyone").tag(true)
                    }
                    .pickerStyle(.segmented)
                } header: {
                    Text("Who Can Use It")
                } footer: {
                    Text(shared ? "Every account on this server. You can remove the host later." : "A host of your own. You can remove the host later.")
                }
            }
            if !error.isEmpty { Section { Label { Text(verbatim: error) } icon: { Image(systemName: "exclamationmark.triangle.fill") }.foregroundStyle(.red) } }
            Section {
                // Bordered, not glass: they sit in the form's content, not in a bar.
                VStack(spacing: 8) {
                    Button { Task { await act(approve: true) } } label: {
                        Text("Approve").frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(busy || name.trimmingCharacters(in: .whitespaces).isEmpty)
                    Button(role: .destructive) { Task { await act(approve: false) } } label: {
                        Text("Deny").frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .disabled(busy)
                }
                .controlSize(.large)
            }
            .listRowBackground(Color.clear)
            .listRowInsets(EdgeInsets())
        }
    }

    private func done(_ host: Inaba_V1_Host?) -> some View {
        ContentUnavailableView {
            if let host {
                Label("\(host.name) Is Connected", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
            } else {
                Label("Sign-In Denied", systemImage: "hand.raised.fill")
            }
        } description: {
            Text(host == nil ? "The machine was told no. Nothing was added." : "The machine is signed in. The Inaba app connects by itself; from a terminal, run inaba connect.")
        } actions: {
            Button(host == nil ? "Done" : "Open Host") {
                onDone(host)
                // Pushed from Add a Host, nobody else takes it away when denied.
                if host == nil { dismiss() }
            }.buttonStyle(.borderedProminent)
        }
    }

    private func look() async {
        guard let inaba = session.inaba, let c = HostAdmin.deviceCode(code) else { return }
        (busy, error) = (true, "")
        defer { busy = false }
        var req = Inaba_V1_GetHostLoginRequest()
        req.userCode = c
        switch await inaba.hosts.getHostLogin(request: req).result {
        case .success(let l): (login, name) = (l, l.name)
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func act(approve: Bool) async {
        guard let inaba = session.inaba, let login else { return }
        (busy, error) = (true, "")
        defer { busy = false }
        do {
            if approve {
                var req = Inaba_V1_ApproveHostLoginRequest()
                (req.userCode, req.name, req.shared) = (login.userCode, name.trimmingCharacters(in: .whitespaces), canShare && shared)
                result = .some(try await inaba.hosts.approveHostLogin(request: req).value())
            } else {
                var req = Inaba_V1_DenyHostLoginRequest()
                req.userCode = login.userCode
                _ = try await inaba.hosts.denyHostLogin(request: req).value()
                result = .some(nil)
            }
        } catch {
            self.error = Problem.describe(error)
        }
    }
}
