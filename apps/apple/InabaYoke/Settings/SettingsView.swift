import InabaAPI
import SwiftUI

/// The signed-in person's own settings: profile, security, tokens, sessions, notifications, language.
/// Owned by the Account work; Account links here.
struct SettingsView: View {
    var body: some View {
        ContentUnavailableView("Settings", systemImage: "gearshape")
    }
}
