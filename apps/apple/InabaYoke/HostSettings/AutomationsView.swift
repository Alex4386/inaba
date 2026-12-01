import InabaAPI
import SwiftUI

/// A host's automations: messages sent to a thread on a schedule, from a webhook, or by hand.
struct AutomationsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    var onOpenThread: (String) -> Void = { _ in }
    @State private var automations: [Inaba_V1_Automation]?
    @State private var threads: [Inaba_V1_Thread] = []
    @State private var error = ""
    @State private var editing: Inaba_V1_Automation?
    @State private var deleting: Inaba_V1_Automation?
    @State private var secret: Secret?
    /// A new automation's secret, shown once its editor has gone: one sheet at a time.
    @State private var pendingSecret: Secret?
    @State private var ran: Inaba_V1_AutomationRun?
    @State private var problem: String?

    struct Secret: Identifiable {
        let url: URL
        let secret: String
        var id: String { secret }
    }

    var body: some View {
        List {
            ForEach(automations ?? [], id: \.id) { a in
                NavigationLink {
                    AutomationRunsView(automation: a, threads: threads, onOpenThread: onOpenThread)
                } label: {
                    AutomationRow(automation: a, target: target(a), enabled: Binding(get: { a.enabled }, set: { on in Task { await setEnabled(a, on) } }))
                }
                .swipeActions(edge: .leading) {
                    Button("Run Now", systemImage: "play.fill") { Task { await run(a) } }.tint(.green)
                }
                .swipeActions {
                    Button("Delete", systemImage: "trash", role: .destructive) { deleting = a }
                    Button("Edit", systemImage: "pencil") { editing = a }
                }
                .contextMenu {
                    Button("Run Now", systemImage: "play") { Task { await run(a) } }
                    Button("Edit", systemImage: "pencil") { editing = a }
                    if a.webhook {
                        Button("Copy Webhook URL", systemImage: "link") { if let u = hookURL(a) { UIPasteboard.general.url = u } }
                        Button("New Secret", systemImage: "key") { Task { await rotate(a) } }
                    }
                    Button("Delete", systemImage: "trash", role: .destructive) { deleting = a }
                }
            }
        }
        .overlay {
            if automations?.isEmpty == true {
                ContentUnavailableView {
                    Label("No Automations", systemImage: "clock.arrow.2.circlepath")
                } description: {
                    Text("Send a thread a message on a schedule, when a webhook is called, or by hand.")
                } actions: {
                    Button("Create Automation") { editing = Self.blank }
                }
            }
        }
        .loading(automations, error: error) { await load() }
        .navigationTitle("Automations")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("New Automation", systemImage: "plus") { editing = Self.blank }.keyboardShortcut("n")
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .sheet(item: Binding(get: { editing.map(Editing.init) }, set: { editing = $0?.automation }), onDismiss: {
            secret = pendingSecret
            pendingSecret = nil
        }) { e in
            SheetStack { AutomationEditor(host: host, automation: e.automation, threads: threads) { try await save($0) } }
        }
        .sheet(item: $secret) { s in
            SheetStack { WebhookSecretView(secret: s) }.presentationDetents([.medium, .large])
        }
        .confirmationDialog(Text("Delete \(deleting?.name ?? "")?"), isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { a in
            Button("Delete", role: .destructive) { Task { await delete(a) } }
        } message: { _ in
            Text("It stops running, and its webhook stops working.")
        }
        .alert("Run Started", isPresented: Binding(get: { ran != nil }, set: { if !$0 { ran = nil } }), presenting: ran) { r in
            if !r.threadID.isEmpty { Button("Open Thread") { onOpenThread(r.threadID) } }
            Button("OK", role: .cancel) {}
        } message: { r in
            if !r.error.isEmpty { Text(verbatim: r.error) }
        }
        .problemAlert($problem)
    }

    private struct Editing: Identifiable {
        let automation: Inaba_V1_Automation
        var id: String { automation.id }
    }

    private static var blank: Inaba_V1_Automation {
        var a = Inaba_V1_Automation()
        a.enabled = true
        return a
    }

    private func target(_ a: Inaba_V1_Automation) -> String {
        if !a.threadID.isEmpty {
            let t = threads.first { $0.id == a.threadID }
            return t.map { $0.title.isEmpty ? String(localized: "Untitled") : $0.title } ?? String(localized: "A thread")
        }
        return String(localized: "New \(a.newThread.provider) thread each run")
    }

    private func hookURL(_ a: Inaba_V1_Automation) -> URL? {
        session.inaba.map { HostAdmin.webhookURL(server: $0.server, host: host.id, automation: a.id) }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let h = inaba.host(host.id)
        switch await h.automation.listAutomations(request: Inaba_V1_ListAutomationsRequest()).result {
        case .success(let r): (automations, error) = (r.automations, "")
        case .failure(let e): error = Problem.describe(e)
        }
        if let r = try? await h.threads.listThreads(request: Inaba_V1_ListThreadsRequest()).value() { threads = r.threads }
    }

    /// Saves an automation, new or changed; throws so the editor stays open on a failure.
    private func save(_ a: Inaba_V1_Automation) async throws {
        guard let inaba = session.inaba else { return }
        let svc = inaba.host(host.id).automation
        if a.id.isEmpty {
            let r = try await svc.createAutomation(request: a).value()
            if !r.webhookSecret.isEmpty, let u = hookURL(r.automation) { pendingSecret = Secret(url: u, secret: r.webhookSecret) }
        } else {
            _ = try await svc.updateAutomation(request: a).value()
        }
        await load()
    }

    private func setEnabled(_ a: Inaba_V1_Automation, _ on: Bool) async {
        var next = a
        next.enabled = on
        do { try await save(next) } catch { problem = Problem.describe(error) }
    }

    private func run(_ a: Inaba_V1_Automation) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_RunAutomationRequest()
        req.id = a.id
        do {
            ran = try await inaba.host(host.id).automation.runAutomation(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
        await load()
    }

    private func rotate(_ a: Inaba_V1_Automation) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_RotateWebhookSecretRequest()
        req.id = a.id
        do {
            let r = try await inaba.host(host.id).automation.rotateWebhookSecret(request: req).value()
            if let u = hookURL(a) { secret = Secret(url: u, secret: r.webhookSecret) }
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func delete(_ a: Inaba_V1_Automation) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteAutomationRequest()
        req.id = a.id
        do {
            _ = try await inaba.host(host.id).automation.deleteAutomation(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
        await load()
    }
}

/// When an automation runs, said for a person.
enum AutomationSchedule {
    static let weekdays: [LocalizedStringResource] = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]

    static func summary(_ a: Inaba_V1_Automation) -> String {
        switch a.schedule.when {
        case .everyMinutes(let m): return String(localized: "Every \(m) min")
        case .daily(let d) where d.weekdays.isEmpty: return String(localized: "Daily at \(d.at)")
        case .daily(let d):
            let days = d.weekdays.compactMap { Int($0) < weekdays.count ? String(localized: weekdays[Int($0)]) : nil }.formatted(.list(type: .and, width: .narrow))
            return String(localized: "At \(d.at) on \(days)")
        case .onceAt(let t): return String(localized: "Once at \(t.date.formatted(date: .abbreviated, time: .shortened))")
        case nil: return String(localized: "By hand")
        }
    }
}

private struct AutomationRow: View {
    let automation: Inaba_V1_Automation
    let target: String
    @Binding var enabled: Bool

    var body: some View {
        HStack {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(verbatim: automation.name).font(.body.weight(.medium))
                    if automation.webhook {
                        Text("Webhook").font(.caption2.weight(.semibold)).padding(.horizontal, 6).padding(.vertical, 2)
                            .background(.quaternary, in: .capsule)
                    }
                }
                Text(verbatim: "\(AutomationSchedule.summary(automation)) · \(target)").font(.caption).foregroundStyle(.secondary)
                if automation.hasNextRun, automation.enabled {
                    Text("Next \(automation.nextRun.date, format: .relative(presentation: .named))").font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer()
            Toggle("Turned On", isOn: $enabled).labelsHidden()
        }
        .accessibilityElement(children: .combine)
        // Combined, the switch is not reachable on its own; activating the row opens it.
        .accessibilityAction(named: Text(enabled ? "Turn Off" : "Turn On")) { enabled.toggle() }
    }
}

/// An automation's latest runs: when, what started it, and the thread it went to or why it did not.
private struct AutomationRunsView: View {
    let automation: Inaba_V1_Automation
    let threads: [Inaba_V1_Thread]
    let onOpenThread: (String) -> Void

    var body: some View {
        List {
            Section {
                LabeledContent("When") { Text(verbatim: AutomationSchedule.summary(automation)) }
                if automation.hasNextRun { LabeledContent("Next Run") { Text(automation.nextRun.date, format: .dateTime) } }
                Text(verbatim: automation.prompt).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
            }
            Section("Runs") {
                ForEach(Array(automation.runs.enumerated()), id: \.offset) { _, r in
                    VStack(alignment: .leading, spacing: 3) {
                        HStack {
                            Text(r.time.date, format: .dateTime)
                            Spacer()
                            Text(trigger(r.trigger)).font(.caption).foregroundStyle(.secondary)
                        }
                        if !r.error.isEmpty {
                            Text(verbatim: r.error).font(.caption).foregroundStyle(.red)
                        } else if !r.threadID.isEmpty {
                            Button("Open Thread") { onOpenThread(r.threadID) }.font(.caption)
                        }
                    }
                    .accessibilityElement(children: .combine)
                }
                if automation.runs.isEmpty { Text("It has not run yet.").foregroundStyle(.secondary) }
            }
        }
        .navigationTitle(Text(verbatim: automation.name))
    }

    private func trigger(_ t: String) -> LocalizedStringKey {
        switch t {
        case "schedule": "Schedule"
        case "webhook": "Webhook"
        default: "By hand"
        }
    }
}

/// A webhook's address and secret, shown once.
private struct WebhookSecretView: View {
    let secret: AutomationsView.Secret

    var body: some View {
        Form {
            Section("Address") {
                Text(verbatim: secret.url.absoluteString).font(.footnote.monospaced()).textSelection(.enabled)
                Button("Copy Address", systemImage: "doc.on.doc") { UIPasteboard.general.url = secret.url }
            }
            Section {
                Text(verbatim: secret.secret).font(.footnote.monospaced()).textSelection(.enabled)
                Button("Copy Secret", systemImage: "doc.on.doc") { UIPasteboard.general.string = secret.secret }
            } header: {
                Text("Secret")
            } footer: {
                Text("Shown only now. Send it as a Bearer token, or sign the body with it as GitHub does (X-Hub-Signature-256).")
            }
        }
        .navigationTitle("Webhook")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Making or changing an automation: its message, where it goes, and when it runs.
private struct AutomationEditor: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let automation: Inaba_V1_Automation
    let threads: [Inaba_V1_Thread]
    let save: (Inaba_V1_Automation) async throws -> Void

    enum Trigger: Hashable { case hand, every, daily, once }

    @State private var name = ""
    @State private var prompt = ""
    @State private var existing = false
    @State private var threadID = ""
    @State private var provider = ""
    @State private var projectID = ""
    @State private var worktree = false
    @State private var chosen: [String: String] = [:]
    @State private var trigger = Trigger.hand
    @State private var every = 60
    @State private var at = Calendar.current.date(bySettingHour: 9, minute: 0, second: 0, of: .now) ?? .now
    @State private var days: Set<UInt32> = []
    @State private var once = Date.now.addingTimeInterval(3600)
    @State private var webhook = false
    @State private var providers: [Inaba_V1_Provider] = []
    @State private var projects: [Inaba_V1_Project] = []
    @State private var busy = false
    @State private var problem: String?

    private var offered: [Inaba_V1_SessionOption] { providers.first { $0.id == provider }?.options ?? [] }

    var body: some View {
        Form {
            Section {
                TextField("Name", text: $name)
                TextField("Message", text: $prompt, axis: .vertical).lineLimit(3...10)
            } footer: {
                Text("{{payload}} stands for the body the webhook was called with, and {{time}} for when the run started.")
            }
            Section("Send To") {
                Picker("Send To", selection: $existing) {
                    Text("A New Thread Each Run").tag(false)
                    Text("An Existing Thread").tag(true)
                }
                .labelsHidden()
                .pickerStyle(.inline)
                if existing {
                    Picker("Thread", selection: $threadID) {
                        ForEach(threads.filter { $0.mode != .terminal }, id: \.id) { t in
                            Text(verbatim: t.title.isEmpty ? String(localized: "Untitled") : t.title).tag(t.id)
                        }
                    }
                } else {
                    Picker("Provider", selection: $provider) {
                        ForEach(providers, id: \.id) { p in Text(verbatim: p.shownName).tag(p.id) }
                    }
                    .onChange(of: provider) { old, _ in if !old.isEmpty { chosen = [:] } }
                    Picker("Project", selection: $projectID) {
                        ForEach(projects, id: \.id) { p in Text(verbatim: p.name).tag(p.id) }
                    }
                    ForEach(offered, id: \.id) { o in option(o) }
                    Toggle("Own Worktree Each Run", isOn: $worktree)
                }
            }
            Section {
                Picker("When", selection: $trigger) {
                    Text("By Hand").tag(Trigger.hand)
                    Text("Every Few Minutes").tag(Trigger.every)
                    Text("Daily").tag(Trigger.daily)
                    Text("Once").tag(Trigger.once)
                }
                switch trigger {
                case .every:
                    let step = every < 60 ? 5 : 15
                    // Kept on the steps' grid, so a value set elsewhere (7) still reaches 60.
                    Stepper(value: Binding(get: { every }, set: { every = max(1, $0 / step * step) }), in: 1...10080, step: step) {
                        Text("Every \(every) min")
                    }
                case .daily:
                    DatePicker("At", selection: $at, displayedComponents: .hourAndMinute)
                    HStack(spacing: 4) {
                        ForEach(0..<7, id: \.self) { i in
                            let on = days.contains(UInt32(i))
                            Button {
                                if on { days.remove(UInt32(i)) } else { days.insert(UInt32(i)) }
                            } label: {
                                Text(AutomationSchedule.weekdays[i]).font(.caption.weight(.semibold))
                                    .frame(maxWidth: .infinity, minHeight: 32)
                                    .background(on ? AnyShapeStyle(Color.accentColor) : AnyShapeStyle(.quaternary), in: .capsule)
                                    .foregroundStyle(on ? .white : .primary)
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(on ? .isSelected : [])
                        }
                    }
                case .once:
                    DatePicker("At", selection: $once, in: Date.now...)
                case .hand:
                    EmptyView()
                }
            } footer: {
                if trigger == .daily { Text("On the host's clock. No day picked means every day.") }
            }
            Section {
                Toggle("Webhook", isOn: $webhook)
            } footer: {
                Text("Calling its address runs it, with the body as {{payload}}. Its secret is shown once, when it is made.")
            }
        }
        .navigationTitle(automation.id.isEmpty ? "New Automation" : "Edit Automation")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    Button("Save") { Task { await submit() } }
                        .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || prompt.trimmingCharacters(in: .whitespaces).isEmpty || (existing ? threadID.isEmpty : provider.isEmpty))
                }
            }
        }
        .onAppear(perform: take)
        .task { await loadChoices() }
        .problemAlert($problem)
    }

    @ViewBuilder private func option(_ o: Inaba_V1_SessionOption) -> some View {
        let value = Binding(get: { chosen[o.id] ?? o.value }, set: { chosen[o.id] = $0 })
        if o.boolean {
            Toggle(isOn: Binding(get: { value.wrappedValue == "true" }, set: { value.wrappedValue = $0 ? "true" : "false" })) { Text(verbatim: o.name) }
        } else if !o.choices.isEmpty {
            Picker(selection: value) {
                ForEach(o.choices, id: \.value) { c in Text(verbatim: c.name.isEmpty ? c.value : c.name).tag(c.value) }
            } label: {
                Text(verbatim: o.name)
            }
        }
    }

    private func take() {
        let a = automation
        (name, prompt, webhook) = (a.name, a.prompt, a.webhook)
        (existing, threadID) = (!a.id.isEmpty && !a.threadID.isEmpty, a.threadID)
        (provider, projectID, worktree, chosen) = (a.newThread.provider, a.newThread.projectID, a.newThread.worktree, a.newThread.options)
        switch a.schedule.when {
        case .everyMinutes(let m): (trigger, every) = (.every, Int(m))
        case .daily(let d):
            trigger = .daily
            days = Set(d.weekdays)
            let parts = d.at.split(separator: ":").compactMap { Int($0) }
            if parts.count == 2, let date = Calendar.current.date(bySettingHour: parts[0], minute: parts[1], second: 0, of: .now) { at = date }
        case .onceAt(let t): (trigger, once) = (.once, t.date)
        case nil: trigger = .hand
        }
        if threadID.isEmpty { threadID = threads.first { $0.mode != .terminal }?.id ?? "" }
    }

    private func loadChoices() async {
        guard let inaba = session.inaba else { return }
        let h = inaba.host(host.id)
        if let r = try? await h.threads.listProviders(request: Inaba_V1_ListProvidersRequest()).value() {
            providers = r.providers.filter(\.structured)
            if provider.isEmpty { provider = providers.first?.id ?? "" }
        }
        if let r = try? await h.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value() {
            projects = r.projects
            if projectID.isEmpty { projectID = projects.first?.id ?? "" }
        }
    }

    private func submit() async {
        var a = automation
        (a.name, a.prompt, a.webhook) = (name.trimmingCharacters(in: .whitespaces), prompt, webhook)
        switch trigger {
        case .hand: a.clearSchedule()
        case .every: a.schedule.when = .everyMinutes(UInt32(every))
        case .daily:
            var d = Inaba_V1_Daily()
            let c = Calendar.current.dateComponents([.hour, .minute], from: at)
            d.at = String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
            d.weekdays = days.sorted()
            a.schedule.when = .daily(d)
        case .once: a.schedule.when = .onceAt(.init(date: once))
        }
        if existing {
            a.threadID = threadID
            a.clearNewThread()
        } else {
            a.threadID = ""
            var n = Inaba_V1_NewThread()
            (n.provider, n.projectID, n.worktree, n.options) = (provider, projectID, worktree, chosen)
            // An automation made here keeps the language it had; a new one runs in the account's agent language.
            n.language = automation.newThread.language.isEmpty ? AgentLanguageSetting.tag : automation.newThread.language
            a.newThread = n
        }
        busy = true
        defer { busy = false }
        do {
            try await save(a)
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
