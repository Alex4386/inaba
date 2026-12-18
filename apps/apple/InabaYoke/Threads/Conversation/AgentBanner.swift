import InabaUI
import SwiftUI

/// The agent has a pane the person may take: said over it, the browser's, desktop's, device's and terminal's alike,
/// with Take Control for the thread's driver (nil take: not driving).
struct AgentBanner: View {
    let title: LocalizedStringKey
    var handing = false
    var take: (() -> Void)?

    var body: some View {
        HStack {
            HStack {
                Image(systemName: "sparkles")
                Text(title)
            }
            .font(.footnote)
            .frame(maxWidth: .infinity, alignment: .leading)
            if let take {
                Button(action: take) {
                    HStack(spacing: 6) {
                        if handing { ProgressView().controlSize(.mini) }
                        Text("Take Control")
                    }
                }
                .buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.small)
                .disabled(handing)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glass(in: .rect(cornerRadius: 12))
        .padding(.horizontal)
        .padding(.top, 4)
    }
}
