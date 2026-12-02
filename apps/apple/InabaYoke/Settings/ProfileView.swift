import InabaAPI
import PhotosUI
import SwiftUI

/// How others see the account: its picture, its name, and for an administrator, stealth mode.
struct ProfileView: View {
    @Environment(Session.self) private var session
    @State private var name = ""
    @State private var photo: PhotosPickerItem?
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            if let user = session.user {
                Section {
                    HStack {
                        Spacer()
                        Avatar(user: user, size: 96)
                            .overlay { if busy { ProgressView() } }
                        Spacer()
                    }
                    PhotosPicker(selection: $photo, matching: .images) {
                        Label(user.avatarURL.isEmpty ? "Choose Photo" : "Change Photo", systemImage: "photo")
                    }
                    if !user.avatarURL.isEmpty {
                        Button("Remove Photo", systemImage: "trash", role: .destructive) { Task { await update { $0.avatar = "" } } }
                    }
                } footer: {
                    Text("Shown to everyone signed in to this server, beside where you are working.")
                }
                .disabled(busy)
                Section {
                    TextField(text: $name, prompt: Text(verbatim: user.name)) { Text("Display Name") }
                        .textContentType(.name)
                        .submitLabel(.done)
                        .onSubmit { Task { await saveName() } }
                    Button("Save") { Task { await saveName() } }
                        .disabled(busy || name.trimmingCharacters(in: .whitespacesAndNewlines) == user.displayName)
                        // The server counts code points, not what Swift calls characters.
                        .onChange(of: name) { _, n in if n.unicodeScalars.count > 64 { name = String(String.UnicodeScalarView(n.unicodeScalars.prefix(64))) } }
                } header: {
                    Text("Display Name")
                } footer: {
                    Text("What others see; your sign-in name when empty.")
                }
                if user.admin {
                    Section {
                        Toggle("Stealth Mode", isOn: Binding(get: { user.stealth }, set: { on in Task { await update { $0.stealth = on } } }))
                            .disabled(busy)
                    } footer: {
                        Text("Others don't see you in threads, projects or the sidebar, and you never take control of a thread by yourself. For administrators.")
                    }
                }
            }
            // At the foot of the account's own page, as the Settings app's account page has it. Not confirmed: signing
            // out loses nothing and ends nobody's work (decisions.md); the window goes back to the sign-in by itself.
            Section {
                Button("Sign Out", role: .destructive) { session.signOut() }
            } footer: {
                session.inaba?.tokenID == nil
                    ? Text("The API token you signed in with stays; revoke it in the web UI.")
                    : Text("Signing out revokes this device's API token.")
            }
        }
        .navigationTitle("Profile")
        .onAppear { name = session.user?.displayName ?? "" }
        .onChange(of: photo) { _, item in
            guard let item else { return }
            photo = nil
            Task { await pick(item) }
        }
        .problemAlert($problem)
    }

    private func saveName() async {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let user = session.user, n != user.displayName else { return }
        await update { $0.displayName = n }
    }

    private func pick(_ item: PhotosPickerItem) async {
        guard let data = try? await item.loadTransferable(type: Data.self), let avatar = Picture.dataURL(data) else {
            problem = String(localized: "That photo could not be read.")
            return
        }
        await update { $0.avatar = avatar }
    }

    private func update(_ change: (inout Inaba_V1_UpdateProfileRequest) -> Void) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_UpdateProfileRequest()
        change(&req)
        busy = true
        defer { busy = false }
        do {
            _ = try await inaba.auth.updateProfile(request: req).value()
            await session.refreshUser()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
