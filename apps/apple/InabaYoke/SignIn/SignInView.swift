import AuthenticationServices
import InabaAPI
import InabaUI
import SwiftUI

/// The sign-in: the server, then its own sign-in page in the system's sign-in sheet, which offers
/// whatever the server does (password and two-step, passkey, single sign-on) and hands yoke back a code.
struct SignInView: View {
    @Environment(Session.self) private var session
    @Environment(\.webAuthenticationSession) private var webAuthenticationSession
    @State private var server = ""
    @State private var busy = false
    @State private var error = ""
    @State private var width: CGFloat = 0
    @FocusState private var focused: Bool

    /// A form a phone's width at most, centred on a wide screen, as Settings draws its own.
    private static let formWidth: CGFloat = 560

    var body: some View {
        NavigationStack {
            Form {
                if let reason = session.signedOutReason {
                    Section {
                        Label(reason, systemImage: "person.crop.circle.badge.exclamationmark")
                    }
                }
                Section {
                    TextField("Server", text: $server, prompt: Text(verbatim: "inaba.example.com"))
                        .textContentType(.URL)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($focused)
                        .submitLabel(.go)
                        .onSubmit(go)
                } header: {
                    welcome
                } footer: {
                    Text("The address inaba opens at in the browser.")
                }

                Section {
                } footer: {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Your server's sign-in page opens. Inaba Yoke keeps a sign-in for this device, not your password; it is listed under Signed-In Apps, in this app's settings and in your profile in the web UI, where it can be signed out.")
                        if !error.isEmpty {
                            Label(error, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red)
                        }
                        Link("Privacy Policy", destination: Links.privacy).font(.footnote).buttonStyle(.borderless)
                    }
                }
            }
            // The one confirming action at the bottom, tinted glass, as Add Project's Use This Folder.
            .bottomBar {
                Button(action: go) {
                    if busy { ProgressView().frame(maxWidth: .infinity) } else { Text("Sign In").frame(maxWidth: .infinity) }
                }
                .prominentGlassButton()
                .controlSize(.large)
                .disabled(server.isEmpty || busy)
                .accessibilityLabel(busy ? Text("Signing In") : Text("Sign In"))
                .frame(maxWidth: Self.formWidth)
                .padding()
            }
            .contentMargins(.horizontal, max(20, (width - Self.formWidth) / 2), for: .scrollContent)
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
            .navigationTitle("Sign In")
            .macInlineTitle()
            .onAppear {
                server = session.lastServer
                focused = server.isEmpty
            }
            .onChange(of: error) {
                guard !error.isEmpty else { return }
                AccessibilityNotification.Announcement(error).post()
            }
            .sensoryFeedback(.error, trigger: error) { _, new in !new.isEmpty }
        }
    }

    /// What yoke is, for someone who has just installed it: it needs a server, and where to get one.
    private var welcome: some View {
        VStack(spacing: 12) {
            if let icon = Links.icon {
                Image(uiImage: icon)
                    .resizable()
                    .frame(width: 80, height: 80)
                    // The Mac's icon has its own shape; the phone's is square, rounded as the home screen does.
                    .clipShape(.rect(cornerRadius: ProcessInfo.processInfo.isMacCatalystApp ? 0 : 18, style: .continuous))
                    .accessibilityHidden(true)
            }
            Text("Inaba Yoke connects to an inaba server you run yourself.")
                .font(.body)
                .foregroundStyle(.primary)
            Link("Don't have a server? Set one up", destination: Links.setUp)
                .font(.body)
                // Text, not a grey push button, in the Mac's form.
                .buttonStyle(.borderless)
        }
        .multilineTextAlignment(.center)
        .textCase(nil)
        .frame(maxWidth: .infinity)
        .padding(.bottom, 16)
    }

    private func go() {
        guard !server.isEmpty, !busy else { return }
        busy = true
        error = ""
        Task {
            defer { busy = false }
            do {
                if let why = try await session.whyNot(server: server) {
                    error = why
                    return
                }
                try await session.signIn(server: server) { url, scheme in
                    try await webAuthenticationSession.authenticate(using: url, callbackURLScheme: scheme, preferredBrowserSession: .shared)
                }
            } catch ASWebAuthenticationSessionError.canceledLogin {
                // Closing the sign-in sheet is a choice, not a failure.
            } catch {
                self.error = Problem.describe(error)
            }
        }
    }
}
