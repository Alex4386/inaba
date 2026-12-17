import InabaAPI
import SwiftUI

/// Whether a turn the agent's usage limit stopped goes on by itself once the limit resets, at one level of a host: the
/// web UI's auto-resume.tsx. The host's, a project's and a thread's are the same section; a project or thread may
/// follow the level below, which the host resolves. Saved as it is picked. A host that cannot say (an older one) has none.
struct AutoResumeSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    var projectID = ""
    var threadID = ""
    var disabled = false

    @State private var all: Inaba_V1_AutoResumes?
    @State private var failed = false
    @State private var problem: String?

    private var inherits: Bool { !projectID.isEmpty || !threadID.isEmpty }

    var body: some View {
        if !failed {
            Section {
                if let all {
                    // nil follows the level below.
                    Picker("Continue After Usage Limit", selection: Binding(get: { own(all) }, set: { on in Task { await set(on) } })) {
                        if inherits { Text(threadID.isEmpty ? "Follow the Host's" : "Follow the Host's or Project's").tag(Bool?.none) }
                        Text("On").tag(Bool?.some(true))
                        Text("Off").tag(Bool?.some(false))
                    }
                    .disabled(disabled)
                } else {
                    ProgressView()
                }
            } footer: {
                // The one view always shown while the section is: what it reads hangs on it, once.
                Text("When the agent's usage limit stops a turn, the thread sends “continue” by itself once the limit resets.")
                    .task(id: host.id + "/" + projectID + "/" + threadID) { await load() }
                    .problemAlert($problem)
            }
        }
    }

    private func own(_ all: Inaba_V1_AutoResumes) -> Bool? {
        !threadID.isEmpty ? all.threads[threadID] : !projectID.isEmpty ? all.projects[projectID] : all.host
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).threads.getAutoResume(request: Inaba_V1_GetAutoResumeRequest()).result {
        case .success(let r): all = r
        case .failure: failed = true
        }
    }

    private func set(_ on: Bool?) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetAutoResumeRequest()
        (req.projectID, req.threadID) = (projectID, threadID)
        if let on { req.on = on }
        switch await inaba.host(host.id).threads.setAutoResume(request: req).result {
        case .success(let r): all = r
        case .failure(let e): problem = Problem.describe(e)
        }
    }
}
