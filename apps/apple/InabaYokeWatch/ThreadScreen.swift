import InabaAPI
import SwiftUI

/// One thread.
struct ThreadScreen: View {
    let inaba: Inaba
    let item: WatchThread

    var body: some View {
        Text(verbatim: item.thread.title)
    }
}
