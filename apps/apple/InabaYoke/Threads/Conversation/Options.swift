import InabaAPI
import InabaUI
import SwiftUI

/// Which of the agent's options go where: the model, its effort, its switches and the access mode in one place.
struct OptionGroups {
    let model: Inaba_V1_SessionOption?
    let effort: Inaba_V1_SessionOption?
    let switches: [Inaba_V1_SessionOption]
    let mode: Inaba_V1_SessionOption?
    let rest: [Inaba_V1_SessionOption]

    init(_ options: [Inaba_V1_SessionOption]) {
        let model = options.first { $0.category == "model" && !$0.boolean }
        let isSwitch = { (o: Inaba_V1_SessionOption) in o.boolean && (o.category == "model_config" || o.category == "speed") }
        self.model = model
        effort = model == nil ? nil : options.first { $0.category == "thought_level" && !$0.boolean }
        switches = model == nil ? [] : options.filter(isSwitch)
        mode = model == nil ? nil : options.first { $0.category == "mode" && !$0.boolean }
        let grouped = Set([model, effort, mode].compactMap { $0?.id } + switches.map(\.id))
        // The options people reach for most come first; the agent's own order breaks ties.
        let order = ["model", "thought_level", "mode"]
        let rank = { (o: Inaba_V1_SessionOption) in (order.firstIndex(of: o.category) ?? order.count) }
        rest = options.enumerated().filter { !grouped.contains($0.element.id) }.sorted { (rank($0.element), $0.offset) < (rank($1.element), $1.offset) }.map(\.element)
    }
}

/// The model and the agent's settings, by the send button, where the eye ends up before sending: the system's
/// pull-down menu (a pop-up button on the Mac) with the model and its effort to pick at once, and the sheet with
/// the rest (searching models, favorites, switches, the mode, the provider) one item down.
// Given values, not the conversation: read from it, the menu was drawn again on every event of a running turn,
// and a tap on it then often opened nothing. Equal values, the same menu.
struct OptionsButton: View, Equatable {
    let options: [Inaba_V1_SessionOption]
    /// Option ids being set, which the label shows as loading.
    let pending: Set<String>
    let switching: Bool
    /// The agent's name, when it has no model to show.
    let agent: String
    let pick: (_ option: String, _ value: String) -> Void
    let showAll: () -> Void

    static func == (a: Self, b: Self) -> Bool {
        (a.options, a.pending, a.switching, a.agent) == (b.options, b.pending, b.switching, b.agent)
    }

    var body: some View {
        let groups = OptionGroups(options)
        let current = groups.model.flatMap { m in m.choices.first { $0.value == m.value }?.name ?? m.value }
        let effort = groups.effort.flatMap { e in e.value == "default" ? nil : e.choices.first { $0.value == e.value }?.name }
        Menu {
            ForEach([groups.model, groups.effort].compactMap { $0 }, id: \.id) { o in
                Picker(selection: Binding(get: { o.value }, set: { pick(o.id, $0) })) {
                    ForEach(o.choices, id: \.value) { c in Text(verbatim: c.name).tag(c.value) }
                } label: {
                    Text(verbatim: o.name)
                }
                .pickerStyle(.menu)
                .disabled(pending.contains(o.id))
            }
            Divider()
            Button("All Options…", systemImage: "slider.horizontal.3", action: showAll)
        } label: {
            if !pending.isEmpty || switching {
                ProgressView()
            } else {
                // One line, cut short if long, at the size of the controls beside it.
                Text(verbatim: [current ?? agent, effort].compactMap { $0 }.joined(separator: " · "))
                    .font(.caption)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
        }
        .glassButton()
        .buttonBorderShape(.capsule)
        .controlSize(.small)
        .accessibilityLabel(Text("Model and Options"))
        .accessibilityValue(Text(verbatim: [current, effort].compactMap { $0 }.joined(separator: ", ")))
    }
}

/// The model (searchable, with favorites), its effort, its switches, the mode, the rest of the agent's
/// options, and the provider to hand the conversation to between turns.
struct OptionsSheet: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.dismiss) private var dismiss
    @AppStorage("favoriteModels") private var favoritesText = ""
    @State private var query = ""
    @State private var more = false
    @State private var onlyFavorites = false

    private var favorites: [String] { favoritesText.split(separator: "\n").map(String.init) }

    var body: some View {
        let groups = OptionGroups(conversation.options)
        NavigationStack {
            Form {
                if let model = groups.model { modelSection(model) }
                if let effort = groups.effort { picker(effort, style: .inline) }
                if !groups.switches.isEmpty || groups.mode != nil {
                    Section {
                        ForEach(groups.switches, id: \.id) { toggle($0) }
                        if let mode = groups.mode { picker(mode, style: .menu, sectioned: false) }
                    }
                }
                ForEach(groups.rest, id: \.id) { o in
                    if o.boolean { Section { toggle(o) } } else { picker(o, style: .menu) }
                }
                providerSection
            }
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: Text("Search Models"))
            .navigationTitle("Model and Options")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .close) { CloseButton { dismiss() } }
                if groups.model != nil {
                    ToolbarItem(placement: .topBarLeading) {
                        Toggle(isOn: $onlyFavorites) { Label("Favorites", systemImage: onlyFavorites ? "star.fill" : "star") }
                            .toggleStyle(.button)
                    }
                }
            }
        }
        .problemAlert(conversation)
        .presentationDetents([.medium, .large])
    }

    private func modelSection(_ model: Inaba_V1_SessionOption) -> some View {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        let matching = model.choices.filter {
            (!onlyFavorites || favorites.contains($0.value)) && (q.isEmpty || $0.name.lowercased().contains(q) || $0.value.lowercased().contains(q))
        }
        let listed = more || !q.isEmpty || onlyFavorites ? matching : Array(matching.prefix(4))
        return Section {
            if listed.isEmpty {
                Text(onlyFavorites && favorites.isEmpty ? "No favorites yet. Swipe a model to keep it here." : "No model matches.").foregroundStyle(.secondary)
            }
            ForEach(Array(listed.enumerated()), id: \.element.value) { i, c in
                let starred = favorites.contains(c.value)
                Button {
                    conversation.pick(model.id, c.value)
                    dismiss()
                } label: {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: c.name)
                            if !c.description_p.isEmpty { Text(verbatim: c.description_p).font(.caption).foregroundStyle(.secondary) }
                        }
                        Spacer()
                        if starred { Image(systemName: "star.fill").foregroundStyle(.yellow).accessibilityLabel(Text("Favorite")) }
                        if c.value == model.value { Image(systemName: "checkmark").foregroundStyle(.tint) }
                    }
                }
                .foregroundStyle(.primary)
                .accessibilityAddTraits(c.value == model.value ? .isSelected : [])
                .keyboardShortcut(i < 4 && q.isEmpty && !onlyFavorites ? KeyboardShortcut(KeyEquivalent(Character("\(i + 1)")), modifiers: .command) : nil)
                .swipeActions {
                    Button(starred ? "Unfavorite" : "Favorite", systemImage: starred ? "star.slash" : "star") { toggleFavorite(c.value) }.tint(.yellow)
                }
            }
            if !more, q.isEmpty, !onlyFavorites, matching.count > 4 {
                Button("Show More") { more = true }
            }
        } header: {
            Text(verbatim: model.name.isEmpty ? String(localized: "Model") : model.name)
        }
    }

    private func toggleFavorite(_ value: String) {
        let now = favorites
        favoritesText = (now.contains(value) ? now.filter { $0 != value } : now + [value]).joined(separator: "\n")
    }

    private func toggle(_ o: Inaba_V1_SessionOption) -> some View {
        Toggle(isOn: Binding(get: { o.value == "true" }, set: { conversation.pick(o.id, $0 ? "true" : "false") })) {
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: o.name)
                if !o.description_p.isEmpty { Text(verbatim: o.description_p).font(.caption).foregroundStyle(.secondary) }
            }
        }
        .disabled(conversation.pendingOptions[o.id] != nil)
    }

    private enum Style { case inline, menu }

    @ViewBuilder private func picker(_ o: Inaba_V1_SessionOption, style: Style, sectioned: Bool = true) -> some View {
        let p = Picker(selection: Binding(get: { o.value }, set: { conversation.pick(o.id, $0) })) {
            ForEach(o.choices, id: \.value) { c in Text(verbatim: c.name).tag(c.value) }
        } label: {
            Text(verbatim: o.name)
        }
        if sectioned {
            Section {
                if style == .inline { p.pickerStyle(.inline).labelsHidden() } else { p.pickerStyle(.menu) }
            } header: {
                if style == .inline { Text(verbatim: o.name) }
            } footer: {
                if !o.description_p.isEmpty { Text(verbatim: o.description_p) }
            }
        } else {
            p.pickerStyle(.menu)
        }
    }

    /// Another provider takes over only between turns; mid-turn the thread keeps its own.
    @ViewBuilder private var providerSection: some View {
        let choices = conversation.providers.filter(\.structured)
        if choices.count > 1 {
            Section {
                Picker(selection: Binding(get: { conversation.switchingProvider ?? conversation.thread.provider }, set: { conversation.switchProvider($0) })) {
                    ForEach(choices, id: \.id) { p in Text(verbatim: p.shownName).tag(p.id) }
                } label: {
                    Text("Agent")
                }
                .disabled(conversation.busy || conversation.switchingProvider != nil)
            } footer: {
                Text(conversation.busy ? "Wait for the turn to end, or stop it" : "The new agent gets the conversation so far with your next message.")
            }
        }
    }
}
