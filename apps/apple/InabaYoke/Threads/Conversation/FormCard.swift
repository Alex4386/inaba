import InabaAPI
import InabaUI
import SwiftUI

/// A form the agent asks the person to fill in, such as its questions; once answered, what was answered.
struct FormCard: View {
    @Environment(\.watching) private var watching
    @Environment(Conversation.self) private var conversation
    @Environment(\.openURL) private var openURL
    let form: ThreadLog.Form
    @State private var filling = false
    @State private var sending: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if !(form.answer == "accept" && form.url == nil) {
                Label { Text(verbatim: form.message) } icon: { Image(systemName: "questionmark.bubble") }
                    .font(.subheadline)
            }
            if let answer = form.answer {
                answered(answer)
            } else if let url = form.url {
                // Stacked when side by side would cut the names short, as at large text sizes.
                ViewThatFits {
                    HStack { urlButtons(url) }
                    VStack(alignment: .leading) { urlButtons(url) }
                }
                .disabled(sending != nil || watching)
            } else {
                ViewThatFits {
                    HStack { answerButtons }
                    VStack(alignment: .leading) { answerButtons }
                }
                .disabled(sending != nil || watching)
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(form.answer == nil ? AnyShapeStyle(.blue.opacity(0.1)) : AnyShapeStyle(.clear), in: .rect(cornerRadius: 12))
        .sheet(isPresented: $filling) {
            FormSheet(form: form) { content in send("accept", content) }
        }
    }

    @ViewBuilder private func urlButtons(_ url: String) -> some View {
        if let web = FormSchema.webURL(url) {
            Button {
                openURL(web)
                send("accept")
            } label: {
                Label("Open \(web.host() ?? url)", systemImage: "arrow.up.forward.square")
            }
            .buttonStyle(.borderedProminent)
        }
        Button("Skip") { send("decline") }.buttonStyle(.bordered)
    }

    @ViewBuilder private var answerButtons: some View {
        Button("Answer…") { filling = true }.buttonStyle(.borderedProminent)
        Button("Skip") { send("decline") }.buttonStyle(.bordered)
        if sending != nil { ProgressView() }
    }

    @ViewBuilder private func answered(_ answer: String) -> some View {
        if form.url != nil {
            Text(answer == "accept" ? "opened" : answer == "decline" ? "skipped" : "cancelled").font(.caption).foregroundStyle(.secondary)
        } else if answer == "accept" {
            let pairs = form.pairs
            if pairs.isEmpty {
                Text(verbatim: form.message).font(.subheadline).foregroundStyle(.secondary)
            } else {
                // Each question, then its answer, set apart from the next.
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(Array(pairs.enumerated()), id: \.offset) { i, p in
                        if i > 0 { Divider() }
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: p.question).font(.subheadline).foregroundStyle(.secondary)
                            Text(verbatim: p.answer)
                        }
                    }
                }
            }
        } else {
            Text(answer == "decline" ? "skipped" : "cancelled").font(.caption).foregroundStyle(.secondary)
        }
    }

    private func send(_ option: String, _ content: Google_Protobuf_Struct? = nil) {
        guard sending == nil else { return }
        sending = option
        Task {
            await conversation.respond(form.requestID, option, content: content)
            sending = nil
        }
    }
}

/// The form itself, built from the agent's schema: picks, several picks, switches, text and numbers.
struct FormSheet: View {
    @Environment(\.dismiss) private var dismiss
    let form: ThreadLog.Form
    let submit: (Google_Protobuf_Struct) -> Void
    @State private var answers: [String: FormSchema.Answer] = [:]

    var body: some View {
        let fields = form.fields
        let keys = Set(fields.map(\.key))
        // A question's own answer (key_custom, "Other") is typed in that question's section, not asked as one more.
        let asked = fields.filter { !($0.key.hasSuffix(Self.custom) && keys.contains(String($0.key.dropLast(Self.custom.count)))) }
        NavigationStack {
            Form {
                if !form.message.isEmpty { Section { Text(verbatim: form.message) } }
                ForEach(asked) { f in field(f, custom: fields.first { $0.key == f.key + Self.custom }) }
            }
            .navigationTitle("Questions")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { CancelButton { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    ConfirmButton("Submit") {
                        submit(FormSchema.content(fields, answers))
                        dismiss()
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private static let custom = "_custom"

    /// The question above its choices, as it is read first: its short name small, the question itself as the heading.
    private func question(_ f: FormSchema.Field) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            if f.description != nil { Text(verbatim: f.label).font(.caption).foregroundStyle(.secondary) }
            // Color.primary: a header's own style would make .primary its secondary grey.
            Text(verbatim: f.description ?? f.label).font(.headline).foregroundStyle(Color.primary)
        }
        .textCase(nil)
        .padding(.bottom, 4)
    }

    @ViewBuilder private func other(_ custom: FormSchema.Field?) -> some View {
        if let custom {
            // The app's own word, in the person's language: the agent's prompt for it is English whatever they speak.
            TextField("Other", text: Binding(get: { text(custom.key) }, set: { answers[custom.key] = .text($0) }), axis: .vertical)
        }
    }

    @ViewBuilder private func field(_ f: FormSchema.Field, custom: FormSchema.Field?) -> some View {
        if let choices = f.choices, f.multiple {
            Section {
                ForEach(choices, id: \.value) { c in
                    let picked = picks(f.key)
                    Button {
                        answers[f.key] = .picks(picked.contains(c.value) ? picked.filter { $0 != c.value } : picked + [c.value])
                    } label: {
                        HStack {
                            choice(c)
                            Spacer()
                            if picked.contains(c.value) { Image(systemName: "checkmark").foregroundStyle(.tint) }
                        }
                    }
                    .foregroundStyle(.primary)
                    .accessibilityAddTraits(picked.contains(c.value) ? .isSelected : [])
                }
                other(custom)
            } header: {
                question(f)
            }
        } else if let choices = f.choices {
            Section {
                Picker(selection: Binding(get: { text(f.key) }, set: { answers[f.key] = .text($0) })) {
                    ForEach(choices, id: \.value) { c in choice(c).tag(c.value) }
                } label: {
                    Text(verbatim: f.label)
                }
                .pickerStyle(.inline)
                .labelsHidden()
                other(custom)
            } header: {
                question(f)
            }
        } else if f.type == "boolean" {
            Section {
                Toggle(isOn: Binding(get: { if case .flag(let b) = answers[f.key] { b } else { false } }, set: { answers[f.key] = .flag($0) })) {
                    Text(verbatim: f.label)
                }
            } header: {
                if f.description != nil { question(f) }
            }
        } else {
            Section {
                TextField(text: Binding(get: { text(f.key) }, set: { answers[f.key] = .text($0) }), axis: .vertical) {
                    Text(verbatim: f.label)
                }
                .keyboardType(f.numeric ? .decimalPad : .default)
            } header: {
                question(f)
            }
        }
    }

    private func choice(_ c: FormSchema.Choice) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: c.title)
            if let d = c.description, d != c.title { Text(verbatim: d).font(.caption).foregroundStyle(.secondary) }
        }
    }

    private func text(_ key: String) -> String { if case .text(let s) = answers[key] { s } else { "" } }
    private func picks(_ key: String) -> [String] { if case .picks(let l) = answers[key] { l } else { [] } }
}
