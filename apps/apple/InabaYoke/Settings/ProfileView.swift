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
        guard let data = try? await item.loadTransferable(type: Data.self), let image = UIImage(data: data),
              let jpeg = Self.square(image, side: 256).jpegData(compressionQuality: 0.85) else {
            problem = String(localized: "That photo could not be read.")
            return
        }
        await update { $0.avatar = "data:image/jpeg;base64," + jpeg.base64EncodedString() }
    }

    /// The middle of the picture, as a square of side points, as the web UI crops it.
    static func square(_ image: UIImage, side: CGFloat) -> UIImage {
        let scale = max(side / image.size.width, side / image.size.height)
        let size = CGSize(width: image.size.width * scale, height: image.size.height * scale)
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        return UIGraphicsImageRenderer(size: CGSize(width: side, height: side), format: format).image { _ in
            image.draw(in: CGRect(x: (side - size.width) / 2, y: (side - size.height) / 2, width: size.width, height: size.height))
        }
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
