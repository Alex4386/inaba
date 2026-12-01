import InabaAPI
import InabaUI
import SwiftUI

/// The signed-in person's own settings: profile, security, tokens, sessions, notifications, language.
/// Pushed inside a NavigationStack (Account's).
struct SettingsView: View {
    @Environment(Session.self) private var session
    @Environment(\.openURL) private var openURL
    @AppStorage(AgentLanguageSetting.key) private var agentLanguage = "interface"

    var body: some View {
        Form {
            if let user = session.user {
                Section {
                    NavigationLink { ProfileView() } label: { ProfileHeader(user: user) }
                }
                Section {
                    if !user.oidc {
                        NavigationLink { PasswordView() } label: { Label("Password", systemImage: "key") }
                        NavigationLink { TwoStepView() } label: {
                            LabeledContent {
                                Text(user.totp ? "On" : "Off")
                            } label: {
                                Label("Two-Step Sign-In", systemImage: "lock.shield")
                            }
                        }
                    }
                    NavigationLink { PasskeysView() } label: { Label("Passkeys", systemImage: "person.badge.key") }
                    NavigationLink { SessionsView() } label: { Label("Signed-In Browsers", systemImage: "macbook.and.iphone") }
                    NavigationLink { TokensView() } label: { Label("API Tokens", systemImage: "key.horizontal") }
                } header: {
                    Text("Security")
                } footer: {
                    if user.oidc { Text("This account signs in through your identity provider, which keeps its password and second step.") }
                }
            }
            Section("Notifications") {
                NavigationLink { DevicesView() } label: { Label("Devices", systemImage: "iphone.gen3") }
                NavigationLink { ChannelsView() } label: { Label("Channels", systemImage: "bell.badge") }
                NavigationLink { MutedView() } label: { Label("Muted", systemImage: "bell.slash") }
            }
            Section {
                // The Mac has no Settings app page for an app to open, so yoke there chooses as the Mac app does.
                if ProcessInfo.processInfo.isMacCatalystApp {
                    LanguagePicker()
                } else {
                    Button {
                        if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                    } label: {
                        LabeledContent {
                            Text(verbatim: Locale.current.localizedString(forIdentifier: AgentLanguageSetting.interface) ?? AgentLanguageSetting.interface)
                        } label: {
                            Label("Language", systemImage: "globe")
                        }
                    }
                    .foregroundStyle(.primary)
                }
                Picker(selection: $agentLanguage) {
                    Text("Same as Inaba Yoke").tag("interface")
                    Text("Whatever I Write In").tag("auto")
                    ForEach(AgentLanguage.languages, id: \.tag) { Text(verbatim: $0.name).tag($0.tag) }
                } label: {
                    Label("Agent Language", systemImage: "character.bubble")
                }
            } header: {
                Text("Language")
            } footer: {
                if ProcessInfo.processInfo.isMacCatalystApp {
                    Text("The agent language is what new threads' agents talk to you in: their replies, plans and titles. Code and commit messages follow the project.")
                } else {
                    Text("Inaba Yoke's own language is set in the Settings app. The agent language is what new threads' agents talk to you in: their replies, plans and titles. Code and commit messages follow the project.")
                }
            }
        }
        .navigationTitle("Settings")
        .task { await session.refreshUser() }
    }
}

/// yoke's own language on the Mac, chosen as System Settings › Language & Region › Applications
/// chooses it. Mac Catalyst has no way for an app to relaunch itself, so it says when it applies.
private struct LanguagePicker: View {
    @State private var choice = AppLanguage.chosen() ?? ""
    @State private var told = false

    var body: some View {
        Picker(selection: $choice) {
            Text("System Default").tag("")
            ForEach(AppLanguage.localizations(), id: \.self) { Text(verbatim: AppLanguage.name($0)).tag($0) }
        } label: {
            Label("Language", systemImage: "globe")
        }
        .onChange(of: choice) {
            AppLanguage.choose(choice.isEmpty ? nil : choice)
            told = true
        }
        .alert("Inaba Yoke will not use the new language until relaunched.", isPresented: $told) {
            Button("OK") {}
        }
    }
}

/// The account as others see it: picture, name, sign-in name, and whether it is an administrator.
struct ProfileHeader: View {
    let user: Inaba_V1_User

    var body: some View {
        HStack(spacing: 14) {
            Avatar(user: user, size: 56)
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: user.shownName).font(.headline)
                HStack(spacing: 6) {
                    Text(verbatim: "@\(user.name)").font(.subheadline).foregroundStyle(.secondary)
                    if user.admin {
                        Text("Admin")
                            .font(.caption.weight(.semibold))
                            .padding(.horizontal, 6)
                            .padding(.vertical, 1)
                            .background(.tint.opacity(0.15), in: .capsule)
                            .foregroundStyle(.tint)
                    }
                }
            }
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
    }
}
