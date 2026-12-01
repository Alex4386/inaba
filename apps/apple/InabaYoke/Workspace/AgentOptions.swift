import InabaAPI
import SwiftUI

/// The agent a new thread starts with, and what that agent offers: model, effort, switches, access mode
/// and the rest, as it offered them the last time it ran on the host. Changes are kept in chosen.
struct AgentOptions: View {
    let providers: [Inaba_V1_Provider]
    @Binding var providerID: String
    @Binding var chosen: [String: String]
    @Binding var terminalMode: Bool
    let provider: Inaba_V1_Provider?
    /// The agent starts in its terminal, where its CLI has its own settings.
    let inTerminal: Bool

    var body: some View {
        Picker("Agent", selection: Binding(get: { provider?.id ?? "" }, set: { providerID = $0; chosen = [:] })) {
            ForEach(providers, id: \.id) { p in
                Label { Text(verbatim: p.shownName) } icon: {
                    Image(systemName: p.structured ? "text.bubble" : "apple.terminal")
                }
                .tag(p.id)
            }
        }
        // A terminal wants a keyboard and a wide screen, so an iPhone starts agents in the chat.
        if let provider, provider.structured, provider.terminal, UIDevice.current.userInterfaceIdiom != .phone {
            Toggle("Start in Its Terminal", isOn: $terminalMode)
        }
        if !inTerminal, let provider {
            SessionOptionRows(options: provider.options, chosen: $chosen)
        }
    }
}

/// What an agent offers (model, effort, switches, access mode and the rest), its own values changed by those in chosen:
/// for a new thread, and for a project's new-thread defaults.
struct SessionOptionRows: View {
    let options: [Inaba_V1_SessionOption]
    @Binding var chosen: [String: String]

    var body: some View {
        ForEach(ordered, id: \.id) { o in option(o) }
    }

    // The options people reach for most come first; the agent's own order breaks ties.
    private var ordered: [Inaba_V1_SessionOption] {
        let rank = { (o: Inaba_V1_SessionOption) in ["model", "thought_level", "mode"].firstIndex(of: o.category) ?? 3 }
        return options.enumerated().sorted { (rank($0.element), $0.offset) < (rank($1.element), $1.offset) }.map(\.element)
    }

    private func value(_ o: Inaba_V1_SessionOption) -> Binding<String> {
        Binding(get: { chosen[o.id] ?? o.value }, set: { chosen[o.id] = $0 })
    }

    @ViewBuilder private func option(_ o: Inaba_V1_SessionOption) -> some View {
        if o.boolean {
            Toggle(isOn: Binding(get: { value(o).wrappedValue == "true" }, set: { value(o).wrappedValue = $0 ? "true" : "false" })) {
                Text(verbatim: o.name)
            }
            .help(o.description_p)
        } else if o.category == "model" {
            NavigationLink {
                ModelList(option: o, value: value(o))
            } label: {
                LabeledContent {
                    Text(verbatim: o.choices.first { $0.value == value(o).wrappedValue }?.name ?? value(o).wrappedValue)
                } label: {
                    Text(verbatim: o.name)
                }
            }
        } else {
            Picker(selection: value(o)) {
                ForEach(o.choices, id: \.value) { c in Text(verbatim: c.name).tag(c.value) }
            } label: {
                Text(verbatim: o.name)
            }
            .help(o.description_p)
        }
    }
}

/// The models an agent offers: searched, starred, and favorites alone.
struct ModelList: View {
    let option: Inaba_V1_SessionOption
    @Binding var value: String
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var onlyFavorites = false
    // Favorites are one's own, so they stay on this device.
    @AppStorage("favoriteModels") private var stored = ""

    private var favorites: Set<String> { Set(stored.split(separator: "\n").map(String.init)) }

    var body: some View {
        List {
            ForEach(shown, id: \.value) { c in
                Button {
                    value = c.value
                    dismiss()
                } label: {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: c.name)
                            if !c.description_p.isEmpty { Text(verbatim: c.description_p).font(.caption).foregroundStyle(.secondary) }
                        }
                        Spacer()
                        if favorites.contains(c.value) { Image(systemName: "star.fill").foregroundStyle(.yellow).accessibilityLabel("Favorite") }
                        if c.value == value { Image(systemName: "checkmark").foregroundStyle(.tint).accessibilityLabel("Selected") }
                    }
                }
                .foregroundStyle(.primary)
                .swipeActions(edge: .leading) {
                    let on = favorites.contains(c.value)
                    Button(on ? "Unfavorite" : "Favorite", systemImage: on ? "star.slash" : "star") { toggle(c.value) }.tint(.yellow)
                }
                .contextMenu {
                    let on = favorites.contains(c.value)
                    Button(on ? "Unfavorite" : "Favorite", systemImage: on ? "star.slash" : "star") { toggle(c.value) }
                }
            }
        }
        .overlay {
            if shown.isEmpty {
                if onlyFavorites && query.isEmpty {
                    ContentUnavailableView("No Favorites", systemImage: "star", description: Text("Swipe right on a model to star it."))
                } else {
                    ContentUnavailableView.search(text: query)
                }
            }
        }
        .searchable(text: $query, prompt: Text("Search Models"))
        .navigationTitle(Text(verbatim: option.name))
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Toggle(isOn: $onlyFavorites) { Label("Favorites Only", systemImage: onlyFavorites ? "star.fill" : "star") }
            }
        }
    }

    private var shown: [Inaba_V1_SessionOption.Choice] {
        let q = query.trimmingCharacters(in: .whitespaces)
        return option.choices.filter { c in
            (!onlyFavorites || favorites.contains(c.value)) && (q.isEmpty || c.name.localizedStandardContains(q) || c.value.localizedStandardContains(q))
        }
    }

    private func toggle(_ model: String) {
        var f = favorites
        if f.contains(model) { f.remove(model) } else { f.insert(model) }
        stored = f.sorted().joined(separator: "\n")
    }
}
