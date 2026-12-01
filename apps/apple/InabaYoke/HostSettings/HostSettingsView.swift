import InabaAPI
import SwiftUI

/// One host's settings: about, system, usage, agents, modules, sharing, restart and upgrade.
/// Owned by the Host/Admin work; the hosts list links here.
struct HostSettingsView: View {
    let host: Inaba_V1_Host

    var body: some View {
        ContentUnavailableView("Host Settings", systemImage: "server.rack")
    }
}
