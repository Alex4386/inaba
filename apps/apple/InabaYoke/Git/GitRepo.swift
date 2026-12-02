import Foundation
import InabaAPI
import InabaUI
import SwiftUI

/// A thread's folder as git sees it: its status and branches, and what can be done to it. Each action
/// takes the status it answers with, says how it went in `notice`, and reads the status again when it fails
/// halfway (a push after a commit, a pull request after a push).
@MainActor @Observable
final class GitRepo {
    let host: Inaba_V1_Host
    let threadID: String
    private let inaba: Inaba?
    private(set) var status: Inaba_V1_GitStatus?
    private(set) var branches: [String] = []
    /// The thread, for whether its folder is its own and it is at rest.
    private(set) var thread: Inaba_V1_Thread?
    var error = ""
    /// The action running, so its control spins and the rest wait.
    private(set) var busy: Action?
    var notice: Notice?
    private var onStatus: ((Inaba_V1_GitStatus) -> Void)?
    /// Counts statuses an action answered with, so a read started before one does not put the older status back.
    private var taken = 0

    enum Action { case fetch, pull, push, commit, commitPush, checkout, pullRequest, restore }

    /// What just happened, with something to do about it: undo, or open the pull request.
    struct Notice: Identifiable {
        let id = UUID()
        let text: String
        var action: (label: LocalizedStringKey, run: () -> Void)?
    }

    /// With the open thread's conversation, its header follows the statuses read and answered here.
    init(host: Inaba_V1_Host, threadID: String, inaba: Inaba?, conversation: Conversation? = nil) {
        (self.host, self.threadID, self.inaba) = (host, threadID, inaba)
        if let conversation, conversation.id == threadID, conversation.host.id == host.id {
            onStatus = { [weak conversation] in conversation?.gitRead($0) }
        }
    }

    private var git: Inaba_V1_GitServiceClient? { inaba?.host(host.id).git }
    var running: Bool { thread.map { $0.status == .running || $0.status == .waiting } ?? false }
    /// A turn's files may be put back: the folder is the thread's own and no turn is running.
    var restorable: Bool { thread.map { $0.worktree && $0.status == .idle } ?? false }
    var onBranch: Bool { status.map { branches.contains($0.branch) } ?? false }

    func load() async {
        guard let git else { return }
        var req = Inaba_V1_GetGitStatusRequest()
        req.threadID = threadID
        let before = taken
        // Read again with nothing shown yet (Try Again): loading, not the last failure.
        if status == nil { error = "" }
        switch await git.getStatus(request: req).result {
        case .success(let s):
            if taken == before {
                status = s
                onStatus?(s)
            }
            error = ""
        case .failure(let e):
            // A read cut short, as the view reads again when the thread moves on, is no failure: the next is on its way.
            guard !Task.isCancelled else { return }
            error = Problem.describe(e)
        }
        var b = Inaba_V1_ListBranchesRequest()
        b.threadID = threadID
        branches = (try? await git.listBranches(request: b).value().branches) ?? []
        var t = Inaba_V1_GetThreadRequest()
        t.threadID = threadID
        if let th = try? await inaba?.host(host.id).threads.getThread(request: t).value() { thread = th }
    }

    private func take(_ s: Inaba_V1_GitStatus) async {
        let branchChanged = s.branch != status?.branch
        taken += 1
        status = s
        onStatus?(s)
        if branchChanged {
            var b = Inaba_V1_ListBranchesRequest()
            b.threadID = threadID
            branches = (try? await git?.listBranches(request: b).value().branches) ?? branches
        }
    }

    /// Runs one action at a time; a failure is said, and the status read again for where things stand.
    private func run(_ action: Action, _ body: (Inaba_V1_GitServiceClient) async throws -> Void) async -> Bool {
        guard busy == nil, let git else { return false }
        busy = action
        defer { busy = nil }
        do {
            try await body(git)
            return true
        } catch {
            notice = Notice(text: Problem.describe(error))
            await load()
            return false
        }
    }

    func fetch() async {
        _ = await run(.fetch) { git in
            var r = Inaba_V1_GitFetchRequest()
            r.threadID = threadID
            let s = try await git.fetch(request: r).value().status
            await take(s)
            notice = Notice(text: String(localized: "Fetched: \(s.ahead) ahead, \(s.behind) behind"))
        }
    }

    func pull() async {
        _ = await run(.pull) { git in
            var r = Inaba_V1_GitPullBranchRequest()
            r.threadID = threadID
            await take(try await git.pull(request: r).value().status)
            notice = Notice(text: String(localized: "Pulled"))
        }
    }

    func push() async {
        _ = await run(.push) { git in
            var r = Inaba_V1_GitPushRequest()
            r.threadID = threadID
            await take(try await git.push(request: r).value().status)
            notice = Notice(text: String(localized: "Pushed"))
        }
    }

    func commit(message: String, push: Bool) async -> Bool {
        await run(push ? .commitPush : .commit) { git in
            var r = Inaba_V1_GitCommitRequest()
            (r.threadID, r.message, r.push) = (threadID, message, push)
            await take(try await git.commit(request: r).value().status)
            notice = Notice(text: push ? String(localized: "Committed and pushed") : String(localized: "Committed"))
        }
    }

    func checkout(_ branch: String, create: Bool = false) async {
        guard branch != status?.branch || create else { return }
        _ = await run(.checkout) { git in
            var r = Inaba_V1_GitCheckoutRequest()
            (r.threadID, r.branch, r.create) = (threadID, branch, create)
            await take(try await git.checkout(request: r).value())
        }
    }

    func pullRequest(title: String, body: String, base: String, draft: Bool, open: @escaping (URL) -> Void) async -> Bool {
        await run(.pullRequest) { git in
            var r = Inaba_V1_GitPullRequestRequest()
            (r.threadID, r.title, r.body, r.base, r.draft) = (threadID, title, body, base, draft)
            let res = try await git.createPullRequest(request: r).value()
            await take(res.status)
            let text = res.existing ? String(localized: "This branch already has an open pull request") : String(localized: "Pull request opened")
            notice = Notice(text: text, action: URL(string: res.url).map { url in ("View", { open(url) }) })
        }
    }

    /// Puts the files back as they were at `commit`, offering the way back while it is fresh.
    func restore(to commit: String, undoing: Bool = false) async -> Bool {
        await run(.restore) { git in
            var r = Inaba_V1_GitRestoreRequest()
            (r.threadID, r.commit) = (threadID, commit)
            let res = try await git.restore(request: r).value()
            await take(res.status)
            if undoing {
                notice = Notice(text: String(localized: "Restore undone"))
            } else {
                let undo = res.undo
                notice = Notice(text: String(localized: "Files restored"), action: ("Undo", { [weak self] in
                    Task { _ = await self?.restore(to: undo, undoing: true) }
                }))
            }
        }
    }
}

/// What a git action did, at the bottom of the screen for a few seconds; one with an action (Undo) stays longer.
struct GitNoticeBanner: View {
    @Binding var notice: GitRepo.Notice?

    var body: some View {
        if let n = notice {
            HStack {
                Text(verbatim: n.text).font(.footnote)
                Spacer(minLength: 8)
                if let action = n.action {
                    Button(action.label) {
                        notice = nil
                        action.run()
                    }
                    .font(.footnote.bold())
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .material(in: .rect(cornerRadius: 12))
            .padding(.horizontal)
            .padding(.bottom, 8)
            .transition(.move(edge: .bottom).combined(with: .opacity))
            .task(id: n.id) {
                // Here rather than on appear, so a notice replacing one still shown is said too.
                AccessibilityNotification.Announcement(n.text).post()
                try? await Task.sleep(for: .seconds(n.action == nil ? 4 : 15))
                if notice?.id == n.id { withAnimation { notice = nil } }
            }
        }
    }
}

/// Lines added and removed, in the colours diffs use, read out in words.
struct GitLineCounts: View {
    let additions: Int
    let deletions: Int

    var body: some View {
        HStack(spacing: 4) {
            Text(verbatim: "+\(additions)").foregroundStyle(.green)
            Text(verbatim: "−\(deletions)").foregroundStyle(.red)
        }
        .font(.caption.monospacedDigit())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("\(additions) added, \(deletions) removed"))
    }
}

/// Commits ahead of and behind the upstream, as arrows.
struct GitAheadBehind: View {
    let status: Inaba_V1_GitStatus

    var body: some View {
        if !status.upstream.isEmpty, status.ahead > 0 || status.behind > 0 {
            HStack(spacing: 6) {
                if status.ahead > 0 { Label { Text(verbatim: "\(status.ahead)") } icon: { Image(systemName: "arrow.up") } }
                if status.behind > 0 { Label { Text(verbatim: "\(status.behind)") } icon: { Image(systemName: "arrow.down") } }
            }
            .labelStyle(.titleAndIcon)
            .font(.caption.monospacedDigit())
            .foregroundStyle(.secondary)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("\(status.ahead) ahead, \(status.behind) behind \(status.upstream)"))
        }
    }
}
