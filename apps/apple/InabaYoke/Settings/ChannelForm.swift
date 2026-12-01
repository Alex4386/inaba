import InabaAPI
import SwiftUI

/// Adding a channel: its kind and where it delivers, then which events; or changing one's label and
/// events, as where it delivers is set once. A webhook's signing secret is shown once.
struct ChannelForm: View {
    enum Mode: Identifiable {
        case create
        case edit(Inaba_V1_NotificationChannel)
        var id: String {
            if case .edit(let c) = self { return c.id }
            return ""
        }
    }

    let mode: Mode
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var kind = ChannelKind.webhook
    @State private var fields: [String: String] = [:]
    @State private var label = ""
    @State private var events = Set(ChannelEvents.all)
    @State private var automationsOnly = false
    @State private var busy = false
    @State private var error = ""
    @State private var secret = ""

    private var existing: Inaba_V1_NotificationChannel? {
        if case .edit(let c) = mode { return c }
        return nil
    }

    private var ready: Bool {
        !busy && !events.isEmpty && (existing != nil || kind.fields.allSatisfy { $0.optional || !(fields[$0.key] ?? "").trimmingCharacters(in: .whitespaces).isEmpty })
    }

    var body: some View {
        NavigationStack {
            Form {
                if !secret.isEmpty {
                    SecretSection(title: "Signing Secret", secret: secret, footer: "Check each delivery's X-Inaba-Signature-256 with this secret. Copy it now; it is not shown again.")
                } else {
                    delivery
                    Section {
                        TextField(text: $label, prompt: Text(verbatim: kind.title)) { Text("Label") }
                            .onChange(of: label) { _, l in if l.unicodeScalars.count > 64 { label = String(String.UnicodeScalarView(l.unicodeScalars.prefix(64))) } }
                    } header: {
                        Text("Label")
                    }
                    Section {
                        ForEach(ChannelEvents.all, id: \.self) { e in
                            Toggle(ChannelKind.event(e), isOn: Binding(get: { events.contains(e) }, set: { on in
                                if on { events.insert(e) } else { events.remove(e) }
                            }))
                        }
                        Toggle("Only threads automations started", isOn: $automationsOnly)
                    } header: {
                        Text("Events")
                    } footer: {
                        if events.isEmpty { Text("Choose at least one event.") }
                    }
                    if !error.isEmpty {
                        Section { Text(verbatim: error).foregroundStyle(.red) }
                    }
                }
            }
            .navigationTitle(existing == nil ? "Add Channel" : "Edit Channel")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if secret.isEmpty {
                    ToolbarItem(placement: .cancellationAction) { CancelButton { dismiss() } }
                    ToolbarItem(placement: .confirmationAction) {
                        if busy { ProgressView() } else {
                            ConfirmButton(existing == nil ? "Add" : "Save") { Task { await save() } }.disabled(!ready)
                        }
                    }
                } else {
                    ToolbarItem(placement: .confirmationAction) { ConfirmButton("Done") { dismiss() } }
                }
            }
        }
        .interactiveDismissDisabled(!secret.isEmpty)
        .onAppear {
            guard let c = existing else { return }
            (kind, label, events, automationsOnly) = (ChannelKind(c), c.label, ChannelEvents.chosen(c.events), c.automationsOnly)
        }
    }

    @ViewBuilder private var delivery: some View {
        if existing == nil {
            Section {
                Picker("Kind", selection: $kind) {
                    ForEach(ChannelKind.allCases) { k in Label(k.title, systemImage: k.symbol).tag(k) }
                }
                .onChange(of: kind) { fields = [:] }
            } footer: {
                Text(kind.help)
            }
            Section {
                ForEach(kind.fields, id: \.key) { f in
                    let text = Binding(get: { fields[f.key] ?? "" }, set: { fields[f.key] = $0 })
                    Group {
                        if f.secure {
                            SecureField(text: text, prompt: Text(verbatim: f.placeholder)) { Text(f.label) }
                        } else {
                            TextField(text: text, prompt: Text(verbatim: f.placeholder)) { Text(f.label) }
                                .keyboardType(f.url ? .URL : .default)
                        }
                    }
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                }
            } header: {
                Text("Where It Delivers")
            }
        } else {
            Section {
                LabeledContent("Kind") { Label(kind.title, systemImage: kind.symbol) }
            } footer: {
                Text("Where a channel delivers is set when it is added. To change it, add a new one.")
            }
        }
    }

    private func save() async {
        guard ready, let inaba = session.inaba else { return }
        var req = Inaba_V1_NotificationChannel()
        (req.label, req.events, req.automationsOnly) = (label.trimmingCharacters(in: .whitespaces), ChannelEvents.wire(events), automationsOnly)
        busy = true
        defer { busy = false }
        do {
            if let c = existing {
                (req.id, req.enabled) = (c.id, c.enabled)
                _ = try await inaba.notifications.updateChannel(request: req).value()
                dismiss()
            } else {
                req.config = kind.config(fields)
                let made = try await inaba.notifications.createChannel(request: req).value()
                if made.secret.isEmpty { dismiss() } else { secret = made.secret }
            }
        } catch {
            self.error = Problem.describe(error)
        }
    }
}
