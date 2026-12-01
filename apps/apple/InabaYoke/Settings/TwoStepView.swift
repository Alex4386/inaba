import CoreImage.CIFilterBuiltins
import InabaAPI
import SwiftUI

/// Two-step sign-in: set up with an authenticator (Passwords can keep the codes), proved by a code; or turned off with one.
struct TwoStepView: View {
    @Environment(Session.self) private var session
    @Environment(\.openURL) private var openURL
    @State private var setup: Inaba_V1_BeginTotpResponse?
    @State private var qr: UIImage?
    @State private var code = ""
    @State private var busy = false
    @State private var error = ""
    @FocusState private var focused: Bool

    private var on: Bool { session.user?.totp ?? false }

    var body: some View {
        Form {
            if on {
                Section {
                    LabeledContent("Two-Step Sign-In") { Text("On") }
                } footer: {
                    Text("Signing in asks for a code from your authenticator app.")
                }
            } else if let setup {
                Section {
                    if let qr {
                        Image(uiImage: qr)
                            .interpolation(.none)
                            .resizable()
                            .scaledToFit()
                            .frame(maxWidth: 220)
                            .padding(8)
                            .background(.white, in: .rect(cornerRadius: 8))
                            .frame(maxWidth: .infinity)
                            .accessibilityLabel("QR code for an authenticator app")
                    }
                    if let url = URL(string: setup.url) {
                        Button("Set Up in Passwords", systemImage: "key.viewfinder") { openURL(url) }
                    }
                } footer: {
                    Text("Add it to Passwords or another authenticator app on this device, or scan the code from another device.")
                }
                Section {
                    Text(verbatim: setup.secret)
                        .font(.body.monospaced())
                        .textSelection(.enabled)
                    Button("Copy Key", systemImage: "doc.on.doc") { UIPasteboard.general.string = setup.secret }
                } header: {
                    Text("Setup Key")
                } footer: {
                    Text("To type into an authenticator app instead.")
                }
            } else if error.isEmpty {
                Section { ProgressView().frame(maxWidth: .infinity) }
            }
            if on || setup != nil {
                Section {
                    TextField(text: $code, prompt: Text(verbatim: "123456")) { Text("Code") }
                        .textContentType(.oneTimeCode)
                        .keyboardType(.numberPad)
                        .font(.title3.monospacedDigit())
                        .focused($focused)
                        .onChange(of: code) { _, c in
                            let digits = String(c.filter(\.isNumber).prefix(6))
                            if digits != c { code = digits }
                        }
                    Button(on ? "Turn Off" : "Turn On", role: on ? .destructive : nil) { Task { await submit() } }
                        .disabled(code.count != 6 || busy)
                } header: {
                    Text("Code")
                } footer: {
                    Text(on ? "Enter a code from your authenticator app to turn two-step sign-in off." : "Enter the code your authenticator app shows.")
                }
            }
            if !error.isEmpty {
                Section {
                    Text(verbatim: error).foregroundStyle(.red)
                    if !on && setup == nil {
                        Button("Try Again") { Task { await begin() } }
                    }
                }
            }
        }
        .navigationTitle("Two-Step Sign-In")
        .overlay { if busy { ProgressView() } }
        .task(id: on) { await begin() }
    }

    private func begin() async {
        (code, setup, qr) = ("", nil, nil)
        guard !on, let inaba = session.inaba else { return }
        do {
            let s = try await inaba.auth.beginTotp(request: Inaba_V1_BeginTotpRequest()).value()
            (setup, qr) = (s, Self.qr(s.url))  // drawn once, not on each digit typed
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func submit() async {
        guard let inaba = session.inaba else { return }
        busy = true
        defer { busy = false }
        do {
            if on {
                var req = Inaba_V1_DisableTotpRequest()
                req.code = code
                _ = try await inaba.auth.disableTotp(request: req).value()
            } else {
                var req = Inaba_V1_EnableTotpRequest()
                req.code = code
                _ = try await inaba.auth.enableTotp(request: req).value()
            }
            error = ""
            await session.refreshUser()
        } catch {
            self.error = Problem.describe(error)
            focused = true
        }
    }

    /// The otpauth:// address as a QR code, drawn by Core Image.
    static func qr(_ text: String) -> UIImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let out = filter.outputImage?.transformed(by: CGAffineTransform(scaleX: 8, y: 8)),
              let cg = CIContext().createCGImage(out, from: out.extent) else { return nil }
        return UIImage(cgImage: cg)
    }
}
