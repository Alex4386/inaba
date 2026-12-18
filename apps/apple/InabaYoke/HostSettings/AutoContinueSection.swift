import InabaAPI
import SwiftUI

/// Whether a turn that ends offering suggestions sends the first one by itself after a wait, and how long that wait
/// is, at one level of a host, as AutoResumeSection is: a project or thread may follow the level below, which the host
/// resolves, and a wait of 0 follows the level below's (10 minutes at the host). Saved as it is picked. A host that
/// cannot say (an older one) has none.
struct AutoContinueSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    var projectID = ""
    var threadID = ""
    var disabled = false

    @State private var all: Inaba_V1_AutoContinues?
    @State private var failed = false
    @State private var problem: String?

    private var inherits: Bool { !projectID.isEmpty || !threadID.isEmpty }

    var body: some View {
        if !failed {
            Section {
                if let all {
                    let mine = own(all)
                    // nil follows the level below.
                    Picker("Continue with Suggestion", selection: Binding(get: { mine.map(\.on) }, set: { on in
                        Task { await set(on.map { on in Inaba_V1_AutoContinue.with { ($0.on, $0.waitMinutes) = (on, mine?.waitMinutes ?? 0) } }) }
                    })) {
                        if inherits { Text(threadID.isEmpty ? "Follow the Host's" : "Follow the Host's or Project's").tag(Bool?.none) }
                        Text("On").tag(Bool?.some(true))
                        Text("Off").tag(Bool?.some(false))
                    }
                    .disabled(disabled)
                    // The wait is a level's own once it is set; following the level below, it is that level's.
                    if let mine {
                        Stepper(value: Binding(get: { Int(mine.waitMinutes) }, set: { m in
                            Task { await set(.with { ($0.on, $0.waitMinutes) = (mine.on, UInt32(m)) }) }
                        }), in: 0...240) {
                            if mine.waitMinutes == 0 {
                                LabeledContent("Wait", value: !inherits ? String(localized: "\(10) min")
                                    : threadID.isEmpty ? String(localized: "Follow the Host's") : String(localized: "Follow the Host's or Project's"))
                            } else {
                                LabeledContent("Wait", value: String(localized: "\(Int(mine.waitMinutes)) min"))
                            }
                        }
                        .disabled(disabled)
                    }
                } else {
                    ProgressView()
                }
            } footer: {
                // The one view always shown while the section is: what it reads hangs on it, once.
                Text("When a turn ends offering suggestions, the thread sends the first one by itself after the wait, unless someone sends or calls it off first.")
                    .task(id: host.id + "/" + projectID + "/" + threadID) { await load() }
                    .problemAlert($problem)
            }
        }
    }

    private func own(_ all: Inaba_V1_AutoContinues) -> Inaba_V1_AutoContinue? {
        !threadID.isEmpty ? all.threads[threadID] : !projectID.isEmpty ? all.projects[projectID] : all.host
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).threads.getAutoContinue(request: Inaba_V1_GetAutoContinueRequest()).result {
        case .success(let r): all = r
        case .failure: failed = true
        }
    }

    private func set(_ setting: Inaba_V1_AutoContinue?) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetAutoContinueRequest()
        (req.projectID, req.threadID) = (projectID, threadID)
        if let setting { req.setting = setting }
        switch await inaba.host(host.id).threads.setAutoContinue(request: req).result {
        case .success(let r): all = r
        case .failure(let e): problem = Problem.describe(e)
        }
    }
}
