import InabaAPI
import SwiftUI

/// Changing the password; the system can suggest a strong one and keep it in Passwords.
struct PasswordView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var current = ""
    @State private var new = ""
    @State private var again = ""
    @State private var busy = false
    @State private var error = ""
    @State private var changed = false

    private var mismatch: Bool { !again.isEmpty && new != again }
    private var ready: Bool { !current.isEmpty && Password.valid(new) && new == again && !busy }

    var body: some View {
        Form {
            Section {
                SecureField("Current Password", text: $current).textContentType(.password)
            }
            Section {
                SecureField("New Password", text: $new).textContentType(.newPassword)
                SecureField("New Password Again", text: $again).textContentType(.newPassword)
                    .onSubmit { Task { await change() } }
            } footer: {
                if mismatch {
                    Text("The new passwords are not the same.").foregroundStyle(.red)
                } else if !error.isEmpty {
                    Text(verbatim: error).foregroundStyle(.red)
                } else {
                    Text("At least \(Password.minimum) characters. Your other browsers will be signed out.")
                }
            }
        }
        .navigationTitle("Change Password")
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else { ConfirmButton("Change") { Task { await change() } }.disabled(!ready) }
            }
        }
        .alert("Password Changed", isPresented: $changed) {
            Button("OK") { dismiss() }
        }
    }

    private func change() async {
        guard ready, let inaba = session.inaba else { return }
        var req = Inaba_V1_ChangePasswordRequest()
        (req.currentPassword, req.newPassword) = (current, new)
        busy = true
        defer { busy = false }
        do {
            _ = try await inaba.auth.changePassword(request: req).value()
            error = ""
            changed = true
        } catch {
            self.error = Problem.describe(error)
        }
    }
}
