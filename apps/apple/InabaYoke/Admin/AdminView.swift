import InabaAPI
import SwiftUI

/// The server's administration, for administrators: accounts, hosts, housekeeping. Owned by the Host/Admin work.
struct AdminView: View {
    var body: some View {
        ContentUnavailableView("Administration", systemImage: "person.badge.shield.checkmark")
    }
}
