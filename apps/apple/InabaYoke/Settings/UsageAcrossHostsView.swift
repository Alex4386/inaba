import Charts
import InabaAPI
import SwiftUI

/// What every host the account uses spent over 7, 30 or 90 days, as the server adds it up: totals, each day by host,
/// by provider, and each host, whose row opens that host's own Usage. Only shows the answer; the server does the sums.
struct UsageAcrossHostsView: View {
    @Environment(Session.self) private var session
    @State private var days = 30
    @State private var usage: Inaba_V1_UsageAcrossHosts?
    @State private var hosts: [Inaba_V1_Host] = []
    @State private var error = ""
    @State private var picked: Date?

    private var byCost: Bool { !(usage?.currency.isEmpty ?? true) }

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
            } footer: {
                Text("Every host you use, added up. A host counts everyone's turns on it, not only yours.")
            }
            if let u = usage {
                Section {
                    LabeledContent(byCost ? "Cost" : "Tokens") { Text(verbatim: amount(u.totals)).monospacedDigit() }
                    LabeledContent("Turns") { Text(u.totals.turns, format: .number) }
                    LabeledContent("Threads") { Text(u.totals.threads, format: .number) }
                    LabeledContent("Hosts") { Text(u.hosts.count, format: .number) }
                }
                Section(byCost ? "Cost by Day" : "Tokens by Day") { chart(u) }
                if !u.providers.isEmpty {
                    Section("By Provider") {
                        ForEach(u.providers, id: \.id) { g in
                            MeterRow(title: "\(g.id.isEmpty ? String(localized: "Unknown") : g.id)", value: amount(g.totals),
                                     share: value(u.totals) > 0 ? value(g.totals) / value(u.totals) : nil)
                        }
                    }
                }
                Section {
                    ForEach(u.hosts, id: \.id) { g in
                        let row = LabeledContent {
                            Text(verbatim: amount(g.totals)).monospacedDigit()
                        } label: {
                            Text(verbatim: name(g.id))
                            Text("\(g.totals.turns) turns")
                        }
                        if let h = hosts.first(where: { $0.id == g.id }) {
                            NavigationLink { HostUsageView(host: h) } label: { row }
                        } else {
                            row
                        }
                    }
                } header: {
                    Text("Hosts")
                } footer: {
                    if !u.leftOut.isEmpty {
                        Text("Not counted, as they are offline or could not say: \(u.leftOut.map(name).formatted(.list(type: .and)))")
                    }
                }
            }
        }
        .loading(usage, error: error) { await load() }
        .navigationTitle("Usage")
        .refreshable { await load() }
        .task(id: days) { await load() }
    }

    private func chart(_ u: Inaba_V1_UsageAcrossHosts) -> some View {
        let bars = u.days.flatMap { d in d.providers.map { (day: HostUsageView.day(d.date), host: name($0.id), value: value($0.totals)) } }
        let selected = picked.flatMap { p in u.days.first { Calendar.current.isDate(HostUsageView.day($0.date), inSameDayAs: p) } }
        return VStack(alignment: .leading, spacing: 8) {
            if let selected {
                Text(verbatim: "\(HostUsageView.day(selected.date).formatted(date: .abbreviated, time: .omitted)): \(amount(selected.totals))")
                    .font(.footnote.weight(.semibold))
            }
            Chart(bars.indices, id: \.self) { i in
                BarMark(x: .value("Day", bars[i].day, unit: .day), y: .value(byCost ? "Cost" : "Tokens", bars[i].value))
                    .foregroundStyle(by: .value("Host", bars[i].host))
            }
            .chartXSelection(value: $picked)
            .frame(minHeight: 180)
            .accessibilityLabel(byCost ? Text("Cost by day") : Text("Tokens by day"))
        }
        .padding(.vertical, 6)
    }

    private func value(_ t: Inaba_V1_UsageTotals) -> Double { byCost ? t.cost : Double(t.totalTokens) }

    private func amount(_ t: Inaba_V1_UsageTotals) -> String {
        byCost ? t.cost.formatted(.currency(code: usage?.currency ?? "USD")) : String(localized: "\(t.totalTokens.formatted(.number.notation(.compactName))) tokens")
    }

    private func name(_ id: String) -> String { hosts.first { $0.id == id }?.name ?? id }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_GetUsageAcrossHostsRequest()
        req.from = .init(date: Calendar.current.date(byAdding: .day, value: -days, to: .now) ?? .now)
        switch await inaba.hosts.getUsageAcrossHosts(request: req).result {
        case .success(let u): (usage, error) = (u, "")
        case .failure(let e): error = Problem.describe(e)
        }
        if hosts.isEmpty, let r = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value() { hosts = r.hosts }
    }
}
