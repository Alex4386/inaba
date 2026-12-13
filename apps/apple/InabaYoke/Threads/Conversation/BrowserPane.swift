import GameController
import InabaAPI
import InabaUI
import SwiftUI
import UIKit

/// The thread's browser on the host, as the web's BrowserPanel (web/src/modules/browser/BrowserPanel.tsx): its pages as
/// tabs, the page shown live, and touches, keys and text sent to it. The browser runs on the host, so an address on
/// localhost is the host's own, as an MCP sign-in that comes back to loopback needs.
struct BrowserPane: View {
    /// This app holds the thread's driver seat: the window takes its size, and its hands are on the page. Others watch.
    let driving: Bool
    @State private var session: BrowserSession
    /// The window of a desktop, for pages that will not fit the panel, as the web's View as Desktop.
    @AppStorage("browserDesktop") private var desktop = false
    @State private var area = CGSize.zero
    @FocusState private var editing: Bool
    /// The address all selected as it is tapped, as Safari's, to be typed over.
    @State private var selection: TextSelection?
    /// An address is being typed, in the bar over the keyboard.
    @State private var typing = false
    /// How far a finger has slid the address toward the next tab or the one before.
    @State private var slide: CGFloat = 0
    /// A prompt's answer, from the text the page gives it.
    @State private var prompt = ""
    @Environment(\.displayScale) private var displayScale

    /// A tab the thread's menu picked, or "new" for a new one; picked says it is taken up.
    let tab: String?
    let picked: () -> Void
    /// Bumped as the host tells of a change to the browser's pages (Conversation.followBrowser), to look again at once.
    let listed: Int

    init(browser: Inaba_V1_BrowserServiceClient, threadID: String, driving: Bool, report: @escaping (String) -> Void,
         tab: String? = nil, picked: @escaping () -> Void = {}, pages: @escaping ([Inaba_V1_BrowserPage]) -> Void = { _ in }, listed: Int = 0) {
        (self.driving, self.tab, self.picked, self.listed) = (driving, tab, picked, listed)
        let session = BrowserSession(browser: browser, threadID: threadID, report: report)
        session.onPages = pages
        _session = State(initialValue: session)
    }

    /// What the picture is asked for with: a new one of these starts the stream again.
    private struct Watch: Equatable {
        let page: String, area: CGSize, desktop: Bool, acts: Bool, sound: Bool
    }

    var body: some View {
        // As Safari on iPhone: the page edge to edge, its controls in the system's bottom toolbar over it.
        PageScreen(session: session)
            .overlay {
                if let error = session.error {
                    Text(verbatim: error).foregroundStyle(.secondary).multilineTextAlignment(.center).padding(40)
                } else if session.image == nil || session.dropped {
                    ProgressView()
                }
            }
            // The size it is drawn at, under the bars: measured outside, it was the space between them, and the page
            // was asked for a window that much shorter.
            .onGeometryChange(for: CGSize.self) { $0.size } action: { area = $0 }
            // Under the keyboard rather than shrunk above it: a smaller picture would ask the page for a smaller window.
            .ignoresSafeArea(.keyboard)
            // Top to bottom, under the close button and the bottom bar both, as Safari's page is under its bars.
            .ignoresSafeArea(edges: .vertical)
            .toolbar { toolbar }
            .toolbar(typing ? .hidden : .automatic, for: .bottomBar)
            .safeAreaInset(edge: .bottom) { if typing { addressBar } }
            .safeAreaInset(edge: .top) { if driving && session.agentHas { agentBanner } }
            .toolbarTitleDisplayMode(.inline)
        .onChange(of: driving) { _, now in session.driving = now }
        .onChange(of: tab, initial: true) { _, tab in
            guard let tab else { return }
            session.wanted = tab
            picked()
            Task { await session.refresh() }
        }
        .onChange(of: editing) { _, now in
            session.editing = now
            // The keyboard put away ends the typing, as Safari's. Selected once the field has the keyboard, or it is lost.
            if !now { typing = false } else if typing { selection = TextSelection(range: session.address.startIndex..<session.address.endIndex) }
        }
        .onChange(of: typing) { _, now in
            if now {
                editing = true
            } else {
                editing = false
                session.address = session.pages.first { $0.id == session.pageID }?.url ?? session.address
            }
        }
        .onChange(of: session.dialog) { _, now in prompt = now?.defaultPrompt ?? "" }
        .onChange(of: listed) { Task { await session.refresh() } }
        // A finger dragging down the page scrolls it, rather than closing the sheet it is in; Close closes it.
        .interactiveDismissDisabled()
        .onDisappear { session.hear(false) }
        .task {
            session.driving = driving
            await session.follow()
        }
        // Settled first: a resize mid-drag would restart the picture each step.
        .task(id: Watch(page: session.pageID, area: area, desktop: desktop, acts: session.acts, sound: session.sound)) {
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            await session.watch(area: area, scale: displayScale, desktop: desktop)
        }
        .alert(dialogTitle, isPresented: Binding(get: { session.dialog != nil && session.acts }, set: { _ in }), presenting: session.dialog) { dialog in
            // With the buttons the browser would give it. The one way out of a passkey request nothing can show
            // headless is to cancel it.
            if dialog.type == "prompt" { TextField(text: $prompt) { EmptyView() } }
            switch dialog.type {
            case "alert": Button("OK") { session.answer(accept: true, text: "") }
            case "passkey": Button("Cancel", role: .cancel) { session.answer(accept: false, text: "") }
            case "beforeunload":
                Button("Stay on Page", role: .cancel) { session.answer(accept: false, text: "") }
                Button("Leave Page") { session.answer(accept: true, text: "") }
            default:
                Button("Cancel", role: .cancel) { session.answer(accept: false, text: "") }
                Button("OK") { session.answer(accept: true, text: prompt) }
            }
        } message: { dialog in
            Text(verbatim: dialog.type == "passkey" ? String(localized: "The page asks for a passkey, which this browser can't show. Cancel it to let the page go on.") : dialog.message)
        }
    }

    private var dialogTitle: Text { Text("The Page Asks") }

    /// Back and forward; the address, with the page's menu and reload in it; the tabs: Safari's bottom bar.
    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        ToolbarItemGroup(placement: .bottomBar) {
            Button("Back", systemImage: "chevron.backward") { session.go(action: "back") }
                .disabled(!session.acts || session.canGoBack == false)
            // Beside back once there is somewhere to go forward to, as Safari's; always, from a host that does not say.
            if session.canGoForward != false {
                Button("Forward", systemImage: "chevron.forward") { session.go(action: "forward") }
                    .disabled(!session.acts)
            }
        }
        toolbarGap(.bottomBar)
        ToolbarItem(placement: .bottomBar) { address }
        toolbarGap(.bottomBar)
        ToolbarItem(placement: .bottomBar) { tabsMenu }
    }

    /// The address: the page's, between the page's menu and reload; tapped, it is typed in the bar over the keyboard.
    private var address: some View {
        HStack {
            pageMenu
            Button {
                typing = true
            } label: {
                Text(verbatim: session.address.isEmpty ? String(localized: "Address") : session.address)
                    .foregroundStyle(session.address.isEmpty ? .secondary : .primary)
                    .lineLimit(1)
                    .frame(maxWidth: .infinity)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .disabled(!session.acts)
            if session.navigating {
                ProgressView()
            } else {
                Button("Reload", systemImage: "arrow.clockwise") { session.go(action: "reload") }
                    .labelStyle(.iconOnly)
                    .disabled(!session.acts)
            }
        }
        .offset(x: slide)
        // Safari insets its page menu from the capsule's end; and a toolbar item is as wide as it asks, so it asks for
        // the whole bar (finite: UIKit throws on an infinite width), else with no address it shrank to the empty field's width.
        .padding(.leading, 6)
        .frame(idealWidth: 2000, maxWidth: .infinity)
        // Slid sideways, as Safari's, it goes to the next tab or the one before.
        // Before the address's tap, which took a quick slide for one.
        .highPriorityGesture(DragGesture(minimumDistance: 20).onChanged { drag in
            guard session.pages.count > 1 else { return }
            slide = drag.translation.width
        }.onEnded { drag in
            defer { withAnimation(.snappy) { slide = 0 } }
            guard abs(drag.translation.width) > 60, let i = session.pages.firstIndex(where: { $0.id == session.pageID }) else { return }
            let next = i + (drag.translation.width < 0 ? 1 : -1)
            if session.pages.indices.contains(next) { session.select(session.pages[next].id) }
        })
    }

    /// The agent has the browser: said over the page, as the thread's own seat is, with the way to take it back.
    private var agentBanner: some View {
        HStack {
            HStack {
                Image(systemName: "sparkles")
                Text("The agent is using this browser")
            }
            .font(.footnote)
            .frame(maxWidth: .infinity, alignment: .leading)
            Button {
                session.hand(to: .user)
            } label: {
                HStack(spacing: 6) {
                    if session.handing { ProgressView().controlSize(.mini) }
                    Text("Take Control")
                }
            }
            .buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.small)
            .disabled(session.handing)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glass(in: .rect(cornerRadius: 12))
        .padding(.horizontal)
        .padding(.top, 4)
    }

    /// Typing an address, as Safari: the field alone over the keyboard, all of it selected to type over, and a button
    /// that puts the page's back.
    private var addressBar: some View {
        HStack(spacing: 12) {
            HStack {
                TextField("Address", text: $session.address, selection: $selection)
                    .keyboardType(.URL)
                    .textContentType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.go)
                    .focused($editing)
                    .onSubmit {
                        session.submit()
                        typing = false
                    }
                if !session.address.isEmpty {
                    Button("Clear", systemImage: "xmark.circle.fill") { session.address = "" }
                        .labelStyle(.iconOnly)
                        .buttonStyle(.plain)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal, 18)
            .frame(minHeight: 48)
            .glass(in: .capsule)
            Button("Cancel", systemImage: "xmark") { typing = false }
                .labelStyle(.iconOnly)
                .font(.title3)
                .frame(width: 48, height: 48)
                .contentShape(.circle)
                .buttonStyle(.plain)
                .glass(in: .circle)
        }
        .padding(.horizontal)
        .padding(.bottom, 8)
    }

    /// What is done to the page: its desktop view, the keyboard, its developer tools, and who has it.
    private var pageMenu: some View {
        Menu {
            Toggle(isOn: $desktop) { Label("View as Desktop", systemImage: "desktopcomputer") }
            // A watcher hears the page too.
            Button(session.sound ? "Mute Tab" : "Unmute Tab", systemImage: session.sound ? "speaker.wave.2.fill" : "speaker.slash.fill") {
                session.hear(!session.sound)
            }
            // For typing into a field the page focused by itself, or after the keyboard was put away. Raised by hand, it
            // stays up until put away: a tap outside a field does not take it down.
            Button("Show Keyboard", systemImage: "keyboard") { session.raiseKeyboard() }
                .disabled(!session.acts)
            // Chrome's own, for the page shown, in a tab of their own: opened while the agent has the browser too.
            Button("Open Developer Tools", systemImage: "hammer") { session.go(action: "devtools") }
                .disabled(!driving || session.pageID.isEmpty)
            if driving {
                // Who has the browser shows as the toolbar going quiet while the agent uses it; this takes it back.
                Button(session.agentHas ? "Take Control" : "Give Control Back", systemImage: session.agentHas ? "hand.raised" : "sparkles") {
                    session.hand(to: session.agentHas ? .user : .unspecified)
                }
                .disabled(session.handing)
            }
        } label: {
            Image(systemName: "line.3.horizontal")
        }
        .accessibilityLabel(Text("Page Menu"))
    }

    /// The browser's pages, those the agent opened too: picked, opened and closed from Safari's tabs button.
    private var tabsMenu: some View {
        Menu {
            Picker("Tabs", selection: Binding(get: { session.pageID }, set: { session.select($0) })) {
                ForEach(session.pages, id: \.id) { page in
                    Text(verbatim: !page.title.isEmpty ? page.title : page.url.isEmpty || page.url == "about:blank" ? String(localized: "Untitled") : page.url).tag(page.id)
                }
            }
            .pickerStyle(.inline)
            Button("New Tab", systemImage: "plus") { session.go(url: "about:blank", newPage: true) }
                .disabled(!session.acts)
            Button("Close Tab", systemImage: "xmark", role: .destructive) { session.go(action: "close") }
                .disabled(session.pageID.isEmpty || !session.acts)
        } label: {
            Image(systemName: "square.on.square")
        }
        .accessibilityLabel(Text("Tabs"))
    }

}

/// One look at a thread's browser: its pages, the page shown and its picture, who has it, and what goes to it.
@MainActor @Observable
final class BrowserSession {
    @ObservationIgnored private let browser: Inaba_V1_BrowserServiceClient
    @ObservationIgnored private let threadID: String
    @ObservationIgnored private let report: (String) -> Void

    private(set) var pages: [Inaba_V1_BrowserPage] = [] { didSet { if pages != oldValue { onPages(pages) } } }
    @ObservationIgnored var onPages: ([Inaba_V1_BrowserPage]) -> Void = { _ in }
    /// A tab asked for from the thread's menu, or "new": taken up at the next look at the browser.
    @ObservationIgnored var wanted: String?
    private(set) var pageID = ""
    private(set) var image: UIImage?
    /// The page's viewport in CSS pixels, which input is aimed in.
    private(set) var viewport = CGSize.zero
    var address = ""
    /// The address is being typed: frames leave it alone.
    @ObservationIgnored var editing = false
    /// Brings up the keyboard for the page, as tapping it does, without a click.
    @ObservationIgnored var raiseKeyboard: () -> Void = {}
    private(set) var control = Inaba_V1_BrowserControl.unspecified
    private(set) var agentCursor: Inaba_V1_AgentCursor?
    /// The pointer's shape where the mouse last went on the page, as a CSS keyword; empty from a host before it.
    private(set) var shape = ""
    private(set) var dialog: Inaba_V1_PageDialog?
    private(set) var error: String?
    /// The picture's stream broke, and is being made again.
    private(set) var dropped = false
    private(set) var navigating = false
    /// Where the page can go in its history; nil from a host that does not say.
    private(set) var canGoBack: Bool?
    private(set) var canGoForward: Bool?
    private(set) var handing = false
    var driving = false
    /// The page's sound is played, off until turned on.
    private(set) var sound = false
    @ObservationIgnored private var player: PagePlayer?

    var agentHas: Bool { control == .agent }
    /// Clicks, keys, navigation and the window's size go to the page: while the agent has it, it would refuse them,
    /// but for a page's developer tools, which stay the person's.
    var acts: Bool { driving && (!agentHas || pages.first { $0.id == pageID }?.devtools == true) }

    init(browser: Inaba_V1_BrowserServiceClient, threadID: String, report: @escaping (String) -> Void) {
        (self.browser, self.threadID, self.report) = (browser, threadID, report)
    }

    /// Looks at the browser's pages every few seconds, as the agent opens and closes them on its own.
    func follow() async {
        while !Task.isCancelled {
            await refresh()
            try? await Task.sleep(for: .seconds(3))
        }
    }

    @ObservationIgnored private var claiming = false

    /// Starts the browser if it is not running, and keeps the page shown one that is there: the newest when none is,
    /// or, for the driver, a blank one opened for it.
    func refresh() async {
        var req = Inaba_V1_OpenBrowserRequest()
        req.threadID = threadID
        do {
            let state = try await browser.openBrowser(request: req).value()
            (error, pages, control) = (nil, state.pages, state.control)
            if let w = wanted {
                wanted = nil
                if w == "new" {
                    claiming = true
                    return go(url: "about:blank", newPage: true)
                }
                if pages.contains(where: { $0.id == w }) { select(w) }
            }
            if !pages.contains(where: { $0.id == pageID }) { select(pages.last?.id ?? "") }
            // Only the driver opens one, so watchers do not each open one.
            if pageID.isEmpty, driving, !claiming {
                claiming = true
                go(url: "about:blank", newPage: true)
            }
        } catch {
            self.error = Problem.describe(error)
        }
    }

    func select(_ id: String) {
        guard id != pageID else { return }
        (pageID, image, dialog, agentCursor) = (id, nil, nil, nil)
    }

    @ObservationIgnored private var heard = Date.now

    /// Follows the page shown, coming back after the stream breaks or goes quiet: the host sends a frame without a
    /// picture every few seconds when nothing changes, so a quarter of a minute without one is a dead connection.
    func watch(area: CGSize, scale: CGFloat, desktop: Bool) async {
        guard !pageID.isEmpty, area.width >= 1, area.height >= 1 else { return }
        let page = pageID
        let window = desktop ? CGSize(width: 1280, height: 800) : area
        var wait = 1.0
        defer { dropped = false }
        while !Task.isCancelled {
            var req = Inaba_V1_WatchPageRequest()
            (req.threadID, req.pageID, req.maxWidth, req.audio) = (threadID, page, UInt32(area.width * scale), sound)
            // A watcher leaves the window at the driver's size, and everyone leaves it at the agent's while it works.
            if acts { (req.windowWidth, req.windowHeight) = (UInt32(window.width), UInt32(window.height)) }
            let stream = browser.watchPage()
            heard = .now
            let stall = Task { [weak self] in
                while !Task.isCancelled, let self, Date.now.timeIntervalSince(self.heard) < 15 { try? await Task.sleep(for: .seconds(1)) }
                stream.cancel()
            }
            do {
                try stream.send(req)
                for await result in stream.results() {
                    guard case .message(let frame) = result else { continue }
                    heard = .now
                    // Sound comes many times a second, and says nothing new of the rest.
                    if frame.hasAudio {
                        player?.play(frame.audio)
                        continue
                    }
                    (dropped, wait) = (false, 1)
                    take(frame)
                }
            } catch {}
            stall.cancel()
            stream.cancel()
            if Task.isCancelled { return }
            dropped = true
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
            await refresh()
            if pageID != page { return }
        }
    }

    /// Plays the page's sound, or stops it; the picture's stream is made again to ask for it, or not.
    func hear(_ on: Bool) {
        guard on != sound else { return }
        player?.stop()
        player = on ? PagePlayer() : nil
        sound = on
    }

    private func take(_ frame: Inaba_V1_PageFrame) {
        control = frame.control
        agentCursor = frame.hasAgentCursor ? frame.agentCursor : nil
        if shape != frame.cursor { shape = frame.cursor }
        dialog = frame.hasDialog ? frame.dialog : nil
        // One without a picture only says who has the browser now.
        guard !frame.jpeg.isEmpty, let picture = UIImage(data: frame.jpeg) else { return }
        (image, viewport) = (picture, CGSize(width: frame.viewportWidth, height: frame.viewportHeight))
        if !editing { address = frame.url }
        (canGoBack, canGoForward) = (frame.hasCanGoBack ? frame.canGoBack : nil, frame.hasCanGoForward ? frame.canGoForward : nil)
        // The tab's name follows the page between looks.
        if let i = pages.firstIndex(where: { $0.id == frame.pageID }) { (pages[i].url, pages[i].title) = (frame.url, frame.title) }
    }

    // MARK: What the person does

    /// Goes to an address, or back, forward, reload or close; or opens a new page, or the page's developer tools,
    /// which is then shown.
    func go(url: String = "", action: String = "", newPage: Bool = false, page: String? = nil) {
        navigating = true
        var req = Inaba_V1_NavigateRequest()
        (req.threadID, req.pageID, req.url, req.action, req.newPage) = (threadID, newPage ? "" : page ?? pageID, url, action, newPage)
        Task {
            defer { (navigating, claiming) = (false, false) }
            do {
                let state = try await browser.navigate(request: req).value()
                pages = state.pages
                if newPage || action == "devtools" { select(state.opened.isEmpty ? state.pages.last?.id ?? "" : state.opened) }
                if !pages.contains(where: { $0.id == pageID }) { select(pages.last?.id ?? "") }
            } catch {
                report(Problem.describe(error))
            }
        }
    }

    /// The address as typed: a bare one is https, except on this machine or a local network, where dev servers speak
    /// plain http, as the web's.
    func submit() {
        let typed = address.trimmingCharacters(in: .whitespaces)
        guard !typed.isEmpty else { return }
        let local = typed.range(of: #"^(localhost|\[[0-9a-f:]+\]|\d{1,3}(\.\d{1,3}){3})(:\d+)?(/|$)"#, options: [.regularExpression, .caseInsensitive]) != nil
        let full = typed.range(of: #"^[a-z][a-z0-9+.-]*://"#, options: [.regularExpression, .caseInsensitive]) != nil || typed.hasPrefix("about:")
        go(url: full ? typed : "\(local ? "http" : "https")://\(typed)")
    }

    func hand(to control: Inaba_V1_BrowserControl) {
        handing = true
        var req = Inaba_V1_SetBrowserControlRequest()
        (req.threadID, req.control) = (threadID, control)
        Task {
            defer { handing = false }
            do { self.control = try await browser.setBrowserControl(request: req).value().control } catch { report(Problem.describe(error)) }
        }
    }

    func answer(accept: Bool, text: String) {
        var req = Inaba_V1_AnswerDialogRequest()
        (req.threadID, req.pageID, req.accept, req.promptText) = (threadID, pageID, accept, text)
        dialog = nil
        Task {
            if let error = await browser.answerDialog(request: req).error { report(Problem.describe(error)) }
        }
    }

    // MARK: Input

    /// What waits to go: inputs are separate calls, sent one at a time so they reach the page in order. A move or a
    /// scroll joins the one still waiting, rather than queue behind it, as the web's inputLine does.
    /// Each with what to do with the host's answer: whether a text field has focus after it (nil when the host does not
    /// say), which the keyboard follows.
    @ObservationIgnored private var queued: [(event: Inaba_V1_BrowserInputRequest.OneOf_Event, then: ((Bool?) -> Void)?)] = []
    @ObservationIgnored private var sending = false

    func send(_ event: Inaba_V1_BrowserInputRequest.OneOf_Event, then: ((Bool?) -> Void)? = nil) {
        guard acts, !pageID.isEmpty else { return }
        if then == nil, let last = queued.last, last.then == nil, case .mouse(let next) = event, case .mouse(let waiting) = last.event, next.type == waiting.type {
            if next.type == "moved" { queued[queued.count - 1].event = event; return }
            if next.type == "wheel" {
                var sum = next
                (sum.deltaX, sum.deltaY) = (waiting.deltaX + next.deltaX, waiting.deltaY + next.deltaY)
                queued[queued.count - 1].event = .mouse(sum)
                return
            }
        }
        queued.append((event, then))
        guard !sending else { return }
        sending = true
        Task {
            while !queued.isEmpty {
                let next = queued.removeFirst()
                var req = Inaba_V1_BrowserInputRequest()
                (req.threadID, req.pageID, req.event) = (threadID, pageID, next.event)
                let res = try? await browser.input(request: req).value()
                next.then?(res?.hasEditing == true ? res?.editing : nil)
            }
            sending = false
        }
    }

    /// A mouse event at a point of the page, in its CSS pixels. buttons are those held, as MouseEvent.buttons has them.
    /// then hears, after a release, whether a text field has focus.
    func mouse(_ type: String, at point: CGPoint, buttons: UInt32 = 0, delta: CGSize = .zero, then: ((Bool?) -> Void)? = nil) {
        var m = Inaba_V1_MouseInput()
        (m.type, m.x, m.y, m.buttons, m.deltaX, m.deltaY) = (type, point.x, point.y, buttons, delta.width, delta.height)
        switch type {
        case "pressed", "released": (m.button, m.clicks) = ("left", 1)
        case "moved": m.button = buttons & 1 != 0 ? "left" : ""
        default: break
        }
        send(.mouse(m), then: then)
    }
}

/// The page's picture, where touches click, drag and scroll, and the keyboard types into it.
private struct PageScreen: UIViewRepresentable {
    let session: BrowserSession

    func makeUIView(context: Context) -> PageScreenView { PageScreenView(session: session) }

    func updateUIView(_ view: PageScreenView, context: Context) {
        view.show(image: session.image, viewport: session.viewport, cursor: session.agentHas ? session.agentCursor : nil, shape: session.shape, acts: session.acts)
    }
}

/// UIKit, as SwiftUI has no gesture for a trackpad's or mouse wheel's scroll, nor a text field that leaves an input
/// method's composition to be read as it goes.
private final class PageScreenView: UIView {
    private let session: BrowserSession
    private let picture = UIImageView()
    /// The agent's mouse, where it last put it on the page, for the watcher to see it act.
    private let cursor = UIImageView(image: UIImage(systemName: "cursorarrow"))
    private let catcher = KeyCatcher()
    private var viewport = CGSize.zero
    private var agentCursor: Inaba_V1_AgentCursor?
    /// The pointer's shape on the page, the agent's mouse drawn in it and a trackpad's pointer given it where iPadOS has one.
    private var shape = ""
    private var pointerInteraction: UIPointerInteraction?
    private var lastHover = Date.distantPast
    /// Keys sent down, so a key's release goes only where its press did.
    private var keysDown = Set<String>()
    /// The keyboard came up by itself, for a text field tapped, so it goes down by itself once focus leaves one; raised
    /// from the page's menu, it stays.
    private var autoKeyboard = false
    /// Where the page was last tapped, from the top of the page unlifted, and the keyboard's top in this view, for the
    /// page to be lifted that far so the field tapped shows over the keyboard (the view stays its size: see BrowserPane).
    private var tappedY: CGFloat?
    private var keyboardTop: CGFloat?
    private var lift: CGFloat = 0

    init(session: BrowserSession) {
        self.session = session
        super.init(frame: .zero)
        clipsToBounds = true
        picture.isAccessibilityElement = true
        picture.accessibilityLabel = String(localized: "The page, to click and type into")
        addSubview(picture)
        cursor.tintColor = .tintColor
        cursor.isHidden = true
        addSubview(cursor)
        catcher.send = { [weak session] typed in
            switch typed {
            case .text(let s): session?.send(.text(s))
            case .composition(let s): session?.send(.composition(s))
            case .key(let name):
                // By the Windows key code CDP needs to act on them; Enter also types, which is what submits a form.
                for type in ["down", "up"] {
                    var input = Inaba_V1_KeyInput()
                    (input.type, input.key, input.code, input.keyCode) = (type, name, name, name == "Enter" ? 13 : 8)
                    if name == "Enter", type == "down" { input.text = "\r" }
                    // Enter sending a form leaves no field focused, and the keyboard goes.
                    session?.send(.key(input), then: type == "up" ? { [weak self] in self?.keyboardFollows($0, tap: nil) } : nil)
                }
            }
        }
        catcher.press = { [weak self] key, down in
            guard let self, let input = Self.pageKey(key, down: down) else { return false }
            // A key's release goes only where its press did.
            if down { self.keysDown.insert(input.code) } else if self.keysDown.remove(input.code) == nil { return false }
            self.session.send(.key(input), then: down ? nil : { [weak self] in self?.keyboardFollows($0, tap: nil) })
            return true
        }
        session.raiseKeyboard = { [weak self] in
            self?.autoKeyboard = false
            self?.tappedY = nil
            self?.raiseKeyboard(at: nil)
        }
        NotificationCenter.default.addObserver(self, selector: #selector(keyboardMoved), name: UIResponder.keyboardWillChangeFrameNotification, object: nil)
        NotificationCenter.default.addObserver(self, selector: #selector(keyboardMoved), name: UIResponder.keyboardWillHideNotification, object: nil)
        addSubview(catcher)

        addGestureRecognizer(UITapGestureRecognizer(target: self, action: #selector(tapped)))
        let pan = UIPanGestureRecognizer(target: self, action: #selector(panned))
        // A trackpad's two fingers and a mouse's wheel scroll as a finger does.
        pan.allowedScrollTypesMask = .all
        addGestureRecognizer(pan)
        let hold = UILongPressGestureRecognizer(target: self, action: #selector(held))
        hold.minimumPressDuration = 0.4
        addGestureRecognizer(hold)
        addGestureRecognizer(UIHoverGestureRecognizer(target: self, action: #selector(hovered)))
        let pointing = UIPointerInteraction(delegate: self)
        addInteraction(pointing)
        pointerInteraction = pointing
    }

    required init?(coder: NSCoder) { fatalError() }

    func show(image: UIImage?, viewport: CGSize, cursor: Inaba_V1_AgentCursor?, shape: String, acts: Bool) {
        if picture.image !== image { picture.image = image }
        self.viewport = viewport
        agentCursor = cursor
        if self.shape != shape {
            self.shape = shape
            let symbol = PointerShape.symbol(shape)
            self.cursor.image = UIImage(systemName: symbol.name)
            pointerInteraction?.invalidate()
        }
        if !acts, catcher.isFirstResponder { catcher.resignFirstResponder() }
        setNeedsLayout()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        // Fitted and at the top, as the web's.
        if let size = picture.image?.size, size.width > 0, size.height > 0 {
            let s = min(bounds.width / size.width, bounds.height / size.height)
            picture.frame = CGRect(x: (bounds.width - size.width * s) / 2, y: -lift, width: size.width * s, height: size.height * s)
        }
        cursor.isHidden = agentCursor == nil || viewport.width == 0 || shape == "none"
        if let c = agentCursor, viewport.width > 0 {
            // The arrow and the hand point with their top left; the rest with their middle.
            let middle = PointerShape.symbol(shape).middle
            let size = cursor.intrinsicContentSize
            cursor.bounds.size = size
            UIView.animate(withDuration: 0.15) {
                let at = self.onScreen(CGPoint(x: c.x, y: c.y))
                self.cursor.center = middle ? at : CGPoint(x: at.x + size.width / 2 - 2, y: at.y + size.height / 2 - 2)
            }
        }
    }

    /// Where on the page a point of the view is, in the page's CSS pixels.
    private func onPage(_ p: CGPoint) -> CGPoint {
        let f = picture.frame
        guard f.width > 0, f.height > 0 else { return .zero }
        return CGPoint(x: (p.x - f.minX) / f.width * viewport.width, y: (p.y - f.minY) / f.height * viewport.height)
    }

    private func onScreen(_ p: CGPoint) -> CGPoint {
        let f = picture.frame
        return CGPoint(x: f.minX + p.x / viewport.width * f.width, y: f.minY + p.y / viewport.height * f.height)
    }

    @objc private func tapped(_ g: UITapGestureRecognizer) {
        guard session.acts else {
            // Felt, with the banner over the page saying who has it: the tap went nowhere.
            UINotificationFeedbackGenerator().notificationOccurred(.warning)
            return
        }
        guard picture.image != nil else { return }
        let at = g.location(in: self)
        // The keyboard comes up only for a tap that leaves a text field focused, as the host says after the release.
        session.mouse("pressed", at: onPage(at), buttons: 1)
        session.mouse("released", at: onPage(at)) { [weak self] in self?.keyboardFollows($0, tap: at) }
    }

    /// After a tap, or a key's release, the keyboard follows whether a text field on the page has focus: up for a tap
    /// that focused one, down once none is if it came up by itself. A host that does not say leaves it to the tap, as
    /// before it could.
    private func keyboardFollows(_ editing: Bool?, tap: CGPoint?) {
        switch (editing, tap) {
        case (true?, let at?), (nil, let at?):
            tappedY = at.y + lift
            if !catcher.isFirstResponder { autoKeyboard = editing != nil }
            raiseKeyboard(at: at)
            relift()
        // Not with a hardware keyboard attached: the catcher is what takes its keys, Tab to a button and Return on it
        // included (BrowserRules.keyboard on Android).
        case (false?, _) where autoKeyboard && catcher.isFirstResponder && GCKeyboard.coalesced == nil:
            autoKeyboard = false
            catcher.resignFirstResponder()
        default: break
        }
    }

    /// The keyboard moved or went: the page is lifted so the place tapped shows over it.
    @objc private func keyboardMoved(_ n: Notification) {
        guard let end = (n.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? NSValue)?.cgRectValue,
              let screen = window?.windowScene?.screen else { return }
        let top = convert(end, from: screen.coordinateSpace).minY
        keyboardTop = n.name == UIResponder.keyboardWillHideNotification || top >= bounds.maxY ? nil : top
        relift()
    }

    private func relift() {
        let wanted = catcher.isFirstResponder ? BrowserKeyboard.lift(tapped: tappedY, keyboardTop: keyboardTop) : 0
        guard wanted != lift else { return }
        lift = wanted
        UIView.animate(withDuration: 0.25) {
            self.setNeedsLayout()
            self.layoutIfNeeded()
        }
    }

    /// The keys go to the catcher, put where the page was touched, so an input method shows its candidates there;
    /// with no touch, at the middle.
    private func raiseKeyboard(at: CGPoint?) {
        let at = at ?? CGPoint(x: bounds.midX, y: bounds.midY)
        catcher.frame = CGRect(x: at.x, y: at.y, width: 1, height: 20)
        catcher.reset()
        catcher.becomeFirstResponder()
    }

    /// A finger that moves scrolls the page, which moves with it, in the page's own pixels.
    @objc private func panned(_ g: UIPanGestureRecognizer) {
        guard g.state == .began || g.state == .changed, picture.frame.width > 0 else { return }
        let moved = g.translation(in: self)
        g.setTranslation(.zero, in: self)
        let scale = viewport.width / picture.frame.width
        session.mouse("wheel", at: onPage(g.location(in: self)), delta: CGSize(width: -moved.x * scale, height: -moved.y * scale))
    }

    /// A finger held still a moment drags, as a held mouse button does: to select text, or move what a page lets move.
    // shortcut: a mouse's click-and-drag on the Mac scrolls, as a finger does, rather than selecting; hold to select.
    @objc private func held(_ g: UILongPressGestureRecognizer) {
        guard session.acts else { return }
        let at = onPage(g.location(in: self))
        switch g.state {
        case .began:
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            session.mouse("pressed", at: at, buttons: 1)
        case .changed: session.mouse("moved", at: at, buttons: 1)
        case .ended, .cancelled, .failed: session.mouse("released", at: at)
        default: break
        }
    }

    /// A pointer over the page hovers, a few times a second, which is enough for menus that open on hover.
    @objc private func hovered(_ g: UIHoverGestureRecognizer) {
        guard g.state == .changed, Date.now.timeIntervalSince(lastHover) > 0.1 else { return }
        lastHover = .now
        session.mouse("moved", at: onPage(g.location(in: self)))
    }

    /// Keys that act without typing, by the Windows key code CDP needs to act on them, as ime.ts's keyCodes.
    private static let acting: [UIKeyboardHIDUsage: (key: String, keyCode: Int32)] = [
        .keyboardTab: ("Tab", 9), .keyboardEscape: ("Escape", 27), .keyboardPageUp: ("PageUp", 33), .keyboardPageDown: ("PageDown", 34),
        .keyboardEnd: ("End", 35), .keyboardHome: ("Home", 36), .keyboardLeftArrow: ("ArrowLeft", 37), .keyboardUpArrow: ("ArrowUp", 38),
        .keyboardRightArrow: ("ArrowRight", 39), .keyboardDownArrow: ("ArrowDown", 40), .keyboardDeleteForward: ("Delete", 46),
    ]
    /// Shortcuts headless Chrome only follows as editing commands, as ime.ts's. Paste is not here: it brings this
    /// device's clipboard, through the catcher's paste.
    private static let shortcuts: [String: String] = ["a": "selectAll", "c": "copy", "x": "cut", "z": "undo", "y": "redo"]

    /// A hardware keyboard's acting keys and shortcuts, for the page rather than the field.
    private static func pageKey(_ k: UIKey, down: Bool) -> Inaba_V1_KeyInput? {
        var input = Inaba_V1_KeyInput()
        let flags = k.modifierFlags
        input.modifiers = (flags.contains(.alternate) ? 1 : 0) | (flags.contains(.control) ? 2 : 0) | (flags.contains(.command) ? 4 : 0) | (flags.contains(.shift) ? 8 : 0)
        input.type = down ? "down" : "up"
        if let acting = acting[k.keyCode] {
            (input.key, input.code, input.keyCode) = (acting.key, acting.key, acting.keyCode)
            return input
        }
        let letter = k.charactersIgnoringModifiers.lowercased()
        guard flags.contains(.command) || flags.contains(.control), let command = shortcuts[letter], let ascii = letter.uppercased().unicodeScalars.first else { return nil }
        (input.key, input.code, input.keyCode) = (letter, "Key\(letter.uppercased())", Int32(ascii.value))
        if down { input.commands = [command == "undo" && flags.contains(.shift) ? "redo" : command] }
        return input
    }
}

extension PageScreenView: UIPointerInteractionDelegate {
    /// A trackpad's or mouse's pointer over the page takes the page's shape where iPadOS has one: a beam over text,
    /// none where the page hides it, the system's own elsewhere.
    func pointerInteraction(_ interaction: UIPointerInteraction, styleFor region: UIPointerRegion) -> UIPointerStyle? {
        guard session.acts else { return nil }
        switch shape {
        case "text": return UIPointerStyle(shape: .verticalBeam(length: 20))
        case "vertical-text": return UIPointerStyle(shape: .horizontalBeam(length: 20))
        case "none": return .hidden()
        default: return nil
        }
    }
}

/// How far the page is lifted for the keyboard: enough for the place tapped, and a line under it, to show over the
/// keyboard's top; none without a keyboard or a tap. As Android's BrowserRules.lift.
enum BrowserKeyboard {
    static func lift(tapped: CGFloat?, keyboardTop: CGFloat?, margin: CGFloat = 24) -> CGFloat {
        guard let tapped, let keyboardTop else { return 0 }
        return max(0, tapped + margin - keyboardTop)
    }
}
