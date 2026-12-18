import InabaAPI
import InabaUI
import SwiftUI

/// The signed-in person's own settings, in one place: who they are and on which server, security, tokens, sessions,
/// usage across its hosts, notifications, language, signing out, about yoke and the server (versions, source, license, privacy policy,
/// support), and for an administrator, the server's administration.
struct SettingsView: View {
    private static let repository = URL(string: "https://github.com/Alex4386/inaba")!
    /// How many taps on App Version bring out the Debug row, as Android's build number does its developer options.
    private static let debugTaps = 7

    @Environment(Session.self) private var session
    @Environment(\.openURL) private var openURL
    /// Goes to a host, from administration's lists.
    var onOpenHost: (Inaba_V1_Host) -> Void = { _ in }
    @AppStorage(AgentLanguageSetting.key) private var agentLanguage = "interface"
    @AppStorage(TerminalTheme.key) private var terminalTheme = TerminalTheme.global
    @AppStorage(Haptics.key) private var hapticFeedback = false
    /// The Debug row, shown once App Version has been tapped debugTaps times in a row, and from then on.
    @AppStorage("debugMenu") private var debugMenu = false
    @State private var versionTaps = 0
    @AppStorage("browserUnderKeyboard") private var browserUnderKeyboard = true
    @State private var serverVersion = ""

    /// The server as it was typed: its port too, which tells two servers on one machine apart.
    private var server: String {
        guard let url = session.inaba?.server else { return "" }
        return [url.host(), url.port.map(String.init)].compactMap { $0 }.joined(separator: ":")
    }

    var body: some View {
        Form {
            if let user = session.user {
                Section {
                    NavigationLink { ProfileView() } label: { ProfileHeader(user: user) }
                    LabeledContent("Server") { Text(verbatim: server) }
                }
                Section {
                    // How the account signs in is changed on the server's website, not here.
                    if let web = session.inaba?.server.appending(path: "ui/") {
                        // A row like the others beside it, not a blue link: the arrow says it leaves yoke.
                        Button { openURL(web) } label: {
                            LabeledContent {
                                Image(systemName: "arrow.up.forward").foregroundStyle(.secondary)
                            } label: {
                                Label("Password and Sign-In", systemImage: "key")
                            }
                        }
                        .buttonStyle(.plain)
                    }
                    NavigationLink { SessionsView() } label: { Label("Signed-In Browsers", systemImage: "macbook.and.iphone") }
                    NavigationLink { AppsView() } label: { Label("Signed-In Apps", systemImage: "apps.iphone") }
                    NavigationLink { TokensView() } label: { Label("API Tokens", systemImage: "key.horizontal") }
                } header: {
                    Text("Security")
                } footer: {
                    if user.oidc {
                        Text("This account signs in through your identity provider, which keeps its password and second step.")
                    } else {
                        Text("Change the password, two-step sign-in and passkeys on the server's website, under Settings > Profile.")
                    }
                }
            }
            Section {
                NavigationLink { UsageAcrossHostsView() } label: { Label("Usage", systemImage: "chart.bar") }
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
            Section("Appearance") {
                Picker(selection: $terminalTheme) {
                    Text("Follow Global").tag(TerminalTheme.global)
                    Text("System").tag(TerminalTheme.system)
                    Text("Light").tag(TerminalTheme.light)
                    Text("Dark").tag(TerminalTheme.dark)
                } label: {
                    Label("Terminal Theme", systemImage: "apple.terminal")
                }
            }
            if !ProcessInfo.processInfo.isMacCatalystApp {
                Section {
                    Toggle(isOn: $browserUnderKeyboard) { Label("Page Under Keyboard", systemImage: "keyboard") }
                } header: {
                    Text("Browser")
                } footer: {
                    Text("On, the keyboard covers the page's foot and the page keeps its size. Off, the page is fitted above the keyboard and is asked for a smaller window.")
                }
            }
            // Only where the device can be felt: an iPhone, not an iPad or a Mac.
            if Haptics.available {
                Section {
                    Toggle(isOn: $hapticFeedback) { Label("Haptic Feedback", systemImage: "iphone.radiowaves.left.and.right") }
                } header: {
                    Text("Haptics")
                } footer: {
                    Text("Feel the agent's answer as it comes in, a light tap as you send, and another as the turn finishes, asks for you or fails.")
                }
            }
            Section("About") {
                LabeledContent("App Version") { Text(verbatim: Links.version) }
                    .contentShape(Rectangle())
                    .onTapGesture {
                        versionTaps += 1
                        if versionTaps >= Self.debugTaps { debugMenu = true }
                    }
                if !serverVersion.isEmpty { LabeledContent("Server Version") { Text(verbatim: serverVersion) } }
                Link("Source Code", destination: Self.repository)
                Link("License", destination: Self.repository.appending(path: "blob/main/LICENSE"))
                Link("Third-Party Notices", destination: Self.repository.appending(path: "blob/main/THIRD_PARTY_NOTICES.txt"))
                Link("Privacy Policy", destination: Links.privacy)
                Link("Support", destination: Links.support)
            }
            if session.user?.admin == true {
                Section {
                    NavigationLink { AdministrationView(onOpenHost: onOpenHost) } label: { Label("Administration", systemImage: "lock.shield") }
                }
            }
            if debugMenu {
                // In English only: not for people, so not in the string catalog.
                Section {
                    NavigationLink { DebugView() } label: { Label { Text(verbatim: "Debug") } icon: { Image(systemName: "ladybug") } }
                }
            }
        }
        .navigationTitle("Settings")
        .task { await session.refreshUser() }
        .task { serverVersion = await session.config(server: session.inaba?.server.absoluteString ?? "")?.version ?? "" }
    }
}

/// The server's administration, for administrators: one row at the foot of Settings, its pages behind it.
private struct AdministrationView: View {
    var onOpenHost: (Inaba_V1_Host) -> Void

    var body: some View {
        List {
            NavigationLink { AdminOverviewView(onOpenHost: onOpenHost) } label: { Label("Overview", systemImage: "gauge.with.dots.needle.33percent") }
            NavigationLink { AccountsView(onOpenHost: onOpenHost) } label: { Label("Accounts", systemImage: "person.2") }
            NavigationLink { AdminHostsView(onOpenHost: onOpenHost) } label: { Label("Hosts", systemImage: "server.rack") }
            NavigationLink { HousekeepingView() } label: { Label("Housekeeping", systemImage: "trash.slash") }
            NavigationLink { GeoIpView() } label: { Label("GeoIP", systemImage: "mappin.and.ellipse") }
            NavigationLink { McpEndpointView() } label: { Label("MCP Connections", systemImage: "point.3.connected.trianglepath.dotted") }
        }
        .navigationTitle("Administration")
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

/// Developers' tools, behind one row in Settings that tapping App Version brings out.
private struct DebugView: View {
    @AppStorage("debugMenu") private var debugMenu = false

    var body: some View {
        Form {
            Section {
                ForEach(LiveActivities.samples, id: \.self) { name in
                    Button { LiveActivities.demo(name) } label: { Text(verbatim: name) }
                }
                Button(role: .destructive) { LiveActivities.endDemo() } label: { Text(verbatim: "End Samples") }
            } header: { Text(verbatim: "Live Activity Samples") }
            Section {
                Button { debugMenu = false } label: { Text(verbatim: "Hide Debug") }
            }
        }
        .navigationTitle(Text(verbatim: "Debug"))
    }
}
