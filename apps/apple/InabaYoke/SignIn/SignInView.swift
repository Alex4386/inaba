import AuthenticationServices
import InabaAPI
import InabaUI
import SwiftUI

/// The sign-in: the server, then its single sign-on when it has one, a name and password, or an API
/// token for an account that signs in by passkey. Two-step sign-in asks for its code when the server says so.
struct SignInView: View {
    @Environment(Session.self) private var session
    @Environment(\.webAuthenticationSession) private var webAuthenticationSession
    /// The server's single sign-on, by its name, once the server has said it has one.
    @State private var sso: String?
    @State private var server = ""
    @State private var method = Method.password
    @State private var username = ""
    @State private var password = ""
    @State private var totp = ""
    @State private var needsCode = false
    @State private var token = ""
    @State private var busy = false
    @State private var error = ""
    @FocusState private var field: Field?

    enum Method: String, CaseIterable, Identifiable {
        case password = "Password", token = "API Token"
        var id: Self { self }
    }

    enum Field { case server, username, password, code, token }

    private var ready: Bool {
        !server.isEmpty && (method == .password ? !username.isEmpty && !password.isEmpty && (!needsCode || totp.count >= 6) : !token.isEmpty)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Server", text: $server, prompt: Text("inaba.example.com"))
                        .textContentType(.URL)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($field, equals: .server)
                        .submitLabel(.next)
                        .onSubmit { field = method == .password ? .username : .token }
                } footer: {
                    Text("The address inaba opens at in the browser.")
                }

                if let sso {
                    Section {
                        Button(action: signInWithSSO) {
                            Label("Sign In with \(sso)", systemImage: "person.badge.key")
                                .frame(maxWidth: .infinity)
                        }
                        .prominentGlassButton()
                        .controlSize(.large)
                        .disabled(busy)
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets())
                    } footer: {
                        Text("Or sign in with your name and password below.")
                    }
                }

                Section {
                    Picker("Sign in with", selection: $method) {
                        ForEach(Method.allCases) { Text($0.rawValue).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets())
                }

                if method == .password {
                    Section {
                        TextField("Username", text: $username)
                            .textContentType(.username)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .focused($field, equals: .username)
                            .submitLabel(.next)
                            .onSubmit { field = .password }
                        SecureField("Password", text: $password)
                            .textContentType(.password)
                            .focused($field, equals: .password)
                            .submitLabel(needsCode ? .next : .go)
                            .onSubmit { needsCode ? (field = .code) : go() }
                        if needsCode {
                            TextField("Verification code", text: $totp)
                                .textContentType(.oneTimeCode)
                                .keyboardType(.numberPad)
                                .focused($field, equals: .code)
                        }
                    } footer: {
                        Text(needsCode ? "The code from your authenticator app." : "yoke keeps an API token for this device, not your password. It is listed under API tokens in the web UI, where it can be revoked.")
                    }
                } else {
                    Section {
                        SecureField("API token", text: $token)
                            .textContentType(.password)
                            .focused($field, equals: .token)
                            .submitLabel(.go)
                            .onSubmit(go)
                    } footer: {
                        Text("Make one in the web UI, under your account's API tokens.")
                    }
                }

                Section {
                    Button(action: go) {
                        HStack {
                            Text("Sign In")
                            if busy {
                                Spacer()
                                ProgressView()
                            }
                        }
                    }
                    .disabled(!ready || busy)
                } footer: {
                    if !error.isEmpty { Text(error).foregroundStyle(.red) }
                }
            }
            .navigationTitle("Sign In")
            .onAppear {
                server = session.lastServer
                field = server.isEmpty ? .server : .username
            }
            // Asked again as the address is typed, a moment after it stops changing.
            .task(id: server) {
                forgetCode()
                // A moment after typing stops; a newer address cancels this one, which then says nothing.
                guard (try? await Task.sleep(for: .milliseconds(500))) != nil else { return }
                let config = await session.config(server: server)
                guard !Task.isCancelled else { return }
                sso = config?.oidcEnabled == true ? (config!.oidcName.isEmpty ? "Single Sign-On" : config!.oidcName) : nil
            }
            .onChange(of: method) { error = ""; forgetCode() }
            .onChange(of: username) { forgetCode() }
        }
    }

    /// Another account, server or way in asks for its own two-step code, if any.
    private func forgetCode() {
        (needsCode, totp) = (false, "")
    }

    private func signInWithSSO() {
        busy = true
        error = ""
        Task {
            defer { busy = false }
            do {
                try await session.signIn(server: server) { url, scheme in
                    try await webAuthenticationSession.authenticate(using: url, callbackURLScheme: scheme, preferredBrowserSession: .shared)
                }
            } catch ASWebAuthenticationSessionError.canceledLogin {
                // Closing the sign-in sheet is a choice, not a failure.
            } catch let e as ConnectError {
                error = e.message ?? e.localizedDescription
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func go() {
        guard ready, !busy else { return }
        busy = true
        error = ""
        Task {
            defer { busy = false }
            do {
                if method == .password {
                    try await session.signIn(server: server, username: username, password: password, totp: totp)
                } else {
                    try await session.signIn(server: server, token: token)
                }
            } catch let e as ConnectError where e.code == .failedPrecondition && !needsCode {
                // Two-step sign-in is on: the server asks for the code.
                needsCode = true
                field = .code
            } catch let e as ConnectError {
                error = e.message ?? e.localizedDescription
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
