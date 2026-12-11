import InabaAPI
import SwiftUI

/// MCP connections, for administrators: whether other AI agents may use inaba at /mcp, off until turned on
/// (AdminService.SetMcpEndpoint, built as GeoIpView is).
struct McpEndpointView: View {
    @Environment(Session.self) private var session
    @State private var state: Inaba_V1_McpEndpoint?
    @State private var error = ""
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            Section {
                Toggle("Allow MCP Connections", isOn: Binding(get: { state?.settings.enabled ?? false }, set: { on in Task { await save(on) } }))
                    .disabled(busy)
                if state?.settings.enabled == true, let url = state?.url, !url.isEmpty {
                    LabeledContent("Address") { Text(verbatim: url).textSelection(.enabled) }
                }
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Lets other AI agents, such as Claude, use inaba as the people who allow them.")
                    if state?.settings.enabled == true, state?.oauth == false {
                        Text("Unless the public URL is https with no path, MCP clients sign in only with a token made for them.")
                    }
                }
            }
        }
        .loading(state, error: error, retry: load)
        .navigationTitle("MCP Connections")
        .refreshable { await load() }
        .task { await load() }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            state = try await inaba.admin.getMcpEndpoint(request: Inaba_V1_GetMcpEndpointRequest()).value()
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func save(_ on: Bool) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_McpEndpointSettings()
        req.enabled = on
        busy = true
        defer { busy = false }
        do {
            state = try await inaba.admin.setMcpEndpoint(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
