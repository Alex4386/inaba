import Charts
import InabaAPI
import SwiftUI

/// What a host's agents used over 7, 30 or 90 days: totals, each day by provider, limits, and where it went.
struct HostUsageView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    var onOpenThread: (String) -> Void = { _ in }
    @State private var days = 30
    @State private var summary: Inaba_V1_UsageSummary?
    @State private var projects: [String: String] = [:]
    @State private var agents: [String: String] = [:]
    @State private var error = ""
    @State private var picked: Date?

    private var byCost: Bool { !(summary?.currency.isEmpty ?? true) }

    var body: some View {
        List {
            Section {
                Picker("Range", selection: $days) {
                    Text("7 Days").tag(7)
                    Text("30 Days").tag(30)
                    Text("90 Days").tag(90)
                }
                .pickerStyle(.segmented)
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }
            if let s = summary {
                Section {
                    LabeledContent(byCost ? "Cost" : "Tokens") { Text(verbatim: amount(s.totals)).monospacedDigit() }
                    LabeledContent("Turns") { Text(s.totals.turns, format: .number) }
                    LabeledContent("Threads") { Text(s.totals.threads, format: .number) }
                    if let top = s.providers.first { LabeledContent("Top Provider") { Text(verbatim: agent(top.id)) } }
                }
                Section(byCost ? "Cost by Day" : "Tokens by Day") { chart(s) }
                if !s.limits.isEmpty {
                    Section("Limits") {
                        ForEach(s.limits, id: \.provider) { p in
                            ForEach(p.limits, id: \.name) { l in
                                MeterRow(title: "\(agent(p.provider)) · \(l.name)", value: (l.usedFraction * 100).formatted(.number.precision(.fractionLength(0))) + "%",
                                         detail: l.hasResetsAt ? String(localized: "Resets \(l.resetsAt.date.formatted(.relative(presentation: .named)))") : "",
                                         share: l.usedFraction)
                            }
                        }
                    }
                }
                groups("By Provider", s.providers, s.totals) { agent($0) }
                groups("By Project", s.projects, s.totals) { $0.isEmpty ? String(localized: "No project") : projects[$0] ?? $0 }
                if !s.topThreads.isEmpty {
                    Section("Top Threads") {
                        ForEach(s.topThreads, id: \.threadID) { t in
                            Button { onOpenThread(t.threadID) } label: {
                                LabeledContent {
                                    Text(verbatim: amount(t.totals)).monospacedDigit()
                                } label: {
                                    Text(verbatim: t.title.isEmpty ? String(localized: "Untitled") : t.title).foregroundStyle(.primary)
                                    Text(verbatim: [agent(t.provider), projects[t.projectID] ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
                                }
                            }
                        }
                    }
                }
            }
        }
        .loading(summary, error: error) { await load() }
        .navigationTitle("Usage")
        .refreshable { await load() }
        .task(id: days) { await load() }
    }

    private func chart(_ s: Inaba_V1_UsageSummary) -> some View {
        let bars = s.days.flatMap { d in d.providers.map { (day: Self.day(d.date), provider: agent($0.id), value: value($0.totals)) } }
        let selected = picked.flatMap { p in s.days.first { Calendar.current.isDate(Self.day($0.date), inSameDayAs: p) } }
        return VStack(alignment: .leading, spacing: 8) {
            if let selected {
                Text(verbatim: "\(Self.day(selected.date).formatted(date: .abbreviated, time: .omitted)): \(amount(selected.totals))")
                    .font(.footnote.weight(.semibold))
            }
            Chart(bars.indices, id: \.self) { i in
                BarMark(x: .value("Day", bars[i].day, unit: .day), y: .value(byCost ? "Cost" : "Tokens", bars[i].value))
                    .foregroundStyle(by: .value("Provider", bars[i].provider))
            }
            .chartXSelection(value: $picked)
            .frame(minHeight: 180)
            .accessibilityLabel(byCost ? Text("Cost by day") : Text("Tokens by day"))
        }
        .padding(.vertical, 6)
    }

    @ViewBuilder
    private func groups(_ title: LocalizedStringKey, _ groups: [Inaba_V1_UsageSummary.Group], _ total: Inaba_V1_UsageTotals, name: @escaping (String) -> String) -> some View {
        if !groups.isEmpty {
            Section(title) {
                ForEach(groups, id: \.id) { g in
                    MeterRow(title: "\(name(g.id))", value: amount(g.totals), share: value(total) > 0 ? value(g.totals) / value(total) : nil)
                }
            }
        }
    }

    private func value(_ t: Inaba_V1_UsageTotals) -> Double { byCost ? t.cost : Double(t.totalTokens) }

    private func amount(_ t: Inaba_V1_UsageTotals) -> String {
        byCost ? t.cost.formatted(.currency(code: summary?.currency ?? "USD")) : String(localized: "\(t.totalTokens.formatted(.number.notation(.compactName))) tokens")
    }

    private func agent(_ id: String) -> String { agents[id] ?? id }

    private static let dayFormat: DateFormatter = {
        let f = DateFormatter()
        (f.dateFormat, f.locale) = ("yyyy-MM-dd", Locale(identifier: "en_US_POSIX"))
        return f
    }()

    static func day(_ s: String) -> Date { dayFormat.date(from: s) ?? .distantPast }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let h = inaba.host(host.id)
        var req = Inaba_V1_GetUsageSummaryRequest()
        req.from = .init(date: Calendar.current.date(byAdding: .day, value: -days, to: .now) ?? .now)
        switch await h.usage.getUsageSummary(request: req).result {
        case .success(let s): (summary, error) = (s, "")
        case .failure(let e): error = Problem.describe(e)
        }
        if projects.isEmpty, let r = try? await h.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value() {
            projects = Dictionary(r.projects.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
        }
        if agents.isEmpty, let r = try? await h.threads.listProviders(request: Inaba_V1_ListProvidersRequest()).value() {
            agents = Dictionary(r.providers.map { ($0.id, $0.displayName.isEmpty ? $0.id : $0.displayName) }, uniquingKeysWith: { a, _ in a })
        }
    }
}
