import InabaAPI
import SwiftUI

/// The host's instructions to its threads' agents, for every project, as the web UI's: saved whole, in order.
struct InstructionsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var loaded: Inaba_V1_Instructions?
    @State private var error = ""
    @State private var editing: Inaba_V1_Instruction?
    @State private var deleting: Inaba_V1_Instruction?
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                ForEach(loaded?.host ?? [], id: \.id) { i in
                    InstructionRow(instruction: i, edit: { editing = i }, delete: { deleting = i }) { on in
                        var next = i
                        next.enabled = on
                        Task { do { try await put(next) } catch { problem = Problem.describe(error) } }
                    }
                }
            } footer: {
                Text("What this host's threads' agents are told on top of their own instructions, in this order, for every project; a project can go without some. A thread gets them when its agent starts, from agents that take instructions of inaba's.")
            }
        }
        .overlay {
            if loaded?.host.isEmpty == true {
                ContentUnavailableView {
                    Label("No Instructions", systemImage: "text.quote")
                } actions: {
                    Button("Add Instruction") { editing = .blank }
                }
            }
        }
        .loading(loaded, error: error) { await load() }
        .navigationTitle("Instructions")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add Instruction", systemImage: "plus") { editing = .blank }
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .sheet(item: Binding(get: { editing.map(EditingInstruction.init) }, set: { editing = $0?.instruction })) { e in
            SheetStack { InstructionEditor(instruction: e.instruction, footer: "Told to the agents of every project that does not go without it.") { try await put($0) } }
        }
        .confirmationDialog(Text("Delete \(deleting?.name ?? "")?"), isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { i in
            Button("Delete", role: .destructive) {
                Task { do { try await save((loaded?.host ?? []).filter { $0.id != i.id }) } catch { problem = Problem.describe(error) } }
            }
        } message: { _ in
            Text("Threads stop being told it the next time their agent starts.")
        }
        .problemAlert($problem)
    }


    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).instructions.getInstructions(request: Inaba_V1_GetInstructionsRequest()).result {
        case .success(let r): (loaded, error) = (r, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    /// Saves the host's list whole; throws so an editor stays open on a failure.
    private func save(_ host: [Inaba_V1_Instruction]) async throws {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SaveHostInstructionsRequest()
        req.host = host
        loaded = try await inaba.host(self.host.id).instructions.saveHostInstructions(request: req).value()
    }

    /// In place of the one with its id, or added at the end.
    private func put(_ i: Inaba_V1_Instruction) async throws {
        let host = loaded?.host ?? []
        try await save(i.id.isEmpty ? host + [i] : host.map { $0.id == i.id ? i : $0 })
    }
}

/// An instruction being edited, for a sheet; a new one has no id.
struct EditingInstruction: Identifiable {
    let instruction: Inaba_V1_Instruction
    var id: String { instruction.id }
}

extension Inaba_V1_Instruction {
    /// A new one, on.
    static var blank: Self {
        var i = Self()
        i.enabled = true
        return i
    }
}

/// One instruction in a list, the host's or a project's own: tapped to edit, switched on and off, swiped to delete.
struct InstructionRow: View {
    let instruction: Inaba_V1_Instruction
    let edit: () -> Void
    let delete: () -> Void
    let turn: (Bool) -> Void

    var body: some View {
        HStack(spacing: 12) {
            Button(action: edit) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: instruction.name).foregroundStyle(.primary)
                    Text(verbatim: instruction.text).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
            }
            Spacer()
            Toggle("Turned On", isOn: Binding(get: { instruction.enabled }, set: turn))
                .labelsHidden()
        }
        .swipeActions {
            Button("Delete", role: .destructive, action: delete)
            Button("Edit", action: edit)
        }
        .contextMenu {
            Button("Edit", systemImage: "pencil", action: edit)
            Button("Delete", systemImage: "trash", role: .destructive, action: delete)
        }
    }
}

struct InstructionEditor: View {
    let instruction: Inaba_V1_Instruction
    let footer: LocalizedStringKey
    let save: (Inaba_V1_Instruction) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var text = ""
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            Section {
                TextField("Name", text: $name)
            } footer: {
                Text(footer)
            }
            // Markdown, as agents read it: written in the files' editor, which colours its syntax.
            Section("What the Agent Is Told") {
                CodeView(text: text, path: "instructions.md", draft: $text, prose: true)
                    .frame(minHeight: 320)
                    .listRowInsets(EdgeInsets())
                    .accessibilityLabel(Text("What the Agent Is Told"))
            }
        }
        .navigationTitle(instruction.id.isEmpty ? "Add Instruction" : "Edit Instruction")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    ConfirmButton("Save") { Task { await submit() } }
                        .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
        .onAppear { (name, text) = (instruction.name, instruction.text) }
        .problemAlert($problem)
    }

    private func submit() async {
        var i = instruction
        (i.name, i.text) = (name, text)
        busy = true
        defer { busy = false }
        do {
            try await save(i)
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
