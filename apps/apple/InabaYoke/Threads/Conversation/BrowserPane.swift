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

    init(browser: Inaba_V1_BrowserServiceClient, threadID: String, driving: Bool, report: @escaping (String) -> Void,
         tab: String? = nil, picked: @escaping () -> Void = {}, pages: @escaping ([Inaba_V1_BrowserPage]) -> Void = { _ in }) {
        (self.driving, self.tab, self.picked) = (driving, tab, picked)
        let session = BrowserSession(browser: browser, threadID: threadID, report: report)
        session.onPages = pages
        _session = State(initialValue: session)
    }

    /// What the picture is asked for with: a new one of these starts the stream again.
    private struct Watch: Equatable {
        let page: String, area: CGSize, desktop: Bool, acts: Bool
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
        // A finger dragging down the page scrolls it, rather than closing the sheet it is in; Close closes it.
        .interactiveDismissDisabled()
        .task {
            session.driving = driving
            await session.follow()
        }
        // Settled first: a resize mid-drag would restart the picture each step.
        .task(id: Watch(page: session.pageID, area: area, desktop: desktop, acts: session.acts)) {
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
            // For typing into a field the page focused by itself, or after the keyboard was put away.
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
            (req.threadID, req.pageID, req.maxWidth) = (threadID, page, UInt32(area.width * scale))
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
                    (heard, dropped, wait) = (.now, false, 1)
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

    private func take(_ frame: Inaba_V1_PageFrame) {
        control = frame.control
        agentCursor = frame.hasAgentCursor ? frame.agentCursor : nil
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
    @ObservationIgnored private var queued: [Inaba_V1_BrowserInputRequest.OneOf_Event] = []
    @ObservationIgnored private var sending = false

    func send(_ event: Inaba_V1_BrowserInputRequest.OneOf_Event) {
        guard acts, !pageID.isEmpty else { return }
        if case .mouse(let next) = event, case .mouse(let waiting)? = queued.last, next.type == waiting.type {
            if next.type == "moved" { queued[queued.count - 1] = event; return }
            if next.type == "wheel" {
                var sum = next
                (sum.deltaX, sum.deltaY) = (waiting.deltaX + next.deltaX, waiting.deltaY + next.deltaY)
                queued[queued.count - 1] = .mouse(sum)
                return
            }
        }
        queued.append(event)
        guard !sending else { return }
        sending = true
        Task {
            while !queued.isEmpty {
                var req = Inaba_V1_BrowserInputRequest()
                (req.threadID, req.pageID, req.event) = (threadID, pageID, queued.removeFirst())
                _ = await browser.input(request: req)
            }
            sending = false
        }
    }

    /// A mouse event at a point of the page, in its CSS pixels. buttons are those held, as MouseEvent.buttons has them.
    func mouse(_ type: String, at point: CGPoint, buttons: UInt32 = 0, delta: CGSize = .zero) {
        var m = Inaba_V1_MouseInput()
        (m.type, m.x, m.y, m.buttons, m.deltaX, m.deltaY) = (type, point.x, point.y, buttons, delta.width, delta.height)
        switch type {
        case "pressed", "released": (m.button, m.clicks) = ("left", 1)
        case "moved": m.button = buttons & 1 != 0 ? "left" : ""
        default: break
        }
        send(.mouse(m))
    }
}

/// The page's picture, where touches click, drag and scroll, and the keyboard types into it.
private struct PageScreen: UIViewRepresentable {
    let session: BrowserSession

    func makeUIView(context: Context) -> PageScreenView { PageScreenView(session: session) }

    func updateUIView(_ view: PageScreenView, context: Context) {
        view.show(image: session.image, viewport: session.viewport, cursor: session.agentHas ? session.agentCursor : nil, acts: session.acts)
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
    private var lastHover = Date.distantPast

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
        catcher.send = { [weak session] in session?.send($0) }
        session.raiseKeyboard = { [weak self] in self?.raiseKeyboard(at: nil) }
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
    }

    required init?(coder: NSCoder) { fatalError() }

    func show(image: UIImage?, viewport: CGSize, cursor: Inaba_V1_AgentCursor?, acts: Bool) {
        if picture.image !== image { picture.image = image }
        self.viewport = viewport
        agentCursor = cursor
        if !acts, catcher.isFirstResponder { catcher.resignFirstResponder() }
        setNeedsLayout()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        // Fitted and at the top, as the web's.
        if let size = picture.image?.size, size.width > 0, size.height > 0 {
            let s = min(bounds.width / size.width, bounds.height / size.height)
            picture.frame = CGRect(x: (bounds.width - size.width * s) / 2, y: 0, width: size.width * s, height: size.height * s)
        }
        cursor.isHidden = agentCursor == nil || viewport.width == 0
        if let c = agentCursor, viewport.width > 0 {
            UIView.animate(withDuration: 0.15) { self.cursor.center = self.onScreen(CGPoint(x: c.x, y: c.y)) }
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
        raiseKeyboard(at: at)
        session.mouse("pressed", at: onPage(at), buttons: 1)
        session.mouse("released", at: onPage(at))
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
}

/// Where the keyboard types, as the web's catcher (web/src/modules/browser/ime.ts): typing reaches the page as text,
/// not keys, so an input method composes here, on this device, and the page shows the composition and takes the
/// result. What the field holds is compared with what the page was given, so a keyboard that edits what it typed (the
/// Korean one, joining jamo into a syllable, or a correction) reaches the page as Backspaces and the new text.
private final class KeyCatcher: UITextField, UITextFieldDelegate {
    var send: (Inaba_V1_BrowserInputRequest.OneOf_Event) -> Void = { _ in }
    /// The text the page was given from the field, and the composition it shows.
    private var given = ""
    private var composing = ""
    /// Keys sent down, so a key's release goes only where its press did.
    private var down = Set<String>()

    override init(frame: CGRect) {
        super.init(frame: frame)
        (autocorrectionType, autocapitalizationType, spellCheckingType) = (.no, .none, .no)
        (smartQuotesType, smartDashesType, smartInsertDeleteType) = (.no, .no, .no)
        (textColor, tintColor, backgroundColor) = (.clear, .clear, .clear)
        accessibilityLabel = String(localized: "Typing into the page")
        // iPhone's keyboard has no key of its own to put it away.
        let bar = UIToolbar()
        bar.items = [.flexibleSpace(),
                     UIBarButtonItem(title: String(localized: "Paste"), image: UIImage(systemName: "doc.on.clipboard"),
                                     primaryAction: UIAction { [weak self] _ in self?.paste(nil) }),
                     UIBarButtonItem(title: String(localized: "Hide Keyboard"), image: UIImage(systemName: "keyboard.chevron.compact.down"),
                                                        primaryAction: UIAction { [weak self] _ in self?.resignFirstResponder() })]
        bar.sizeToFit()
        inputAccessoryView = bar
        delegate = self
        addTarget(self, action: #selector(changed), for: .editingChanged)
    }

    required init?(coder: NSCoder) { fatalError() }

    /// A tap is a new focus on the page, maybe another field: what this one was composing ends, and the field starts
    /// over, so text typed for one never carries into the next, as the web's field empties after every input.
    func reset() {
        if !composing.isEmpty { send(.composition("")) }
        // Set, not unmarkText(), which would commit the marked text and send it.
        (text, given, composing) = ("", "", "")
    }

    @objc private func changed() {
        let all = (text ?? "") as NSString
        var committed = all as String
        var marked = ""
        if let range = markedTextRange {
            let start = offset(from: beginningOfDocument, to: range.start)
            let end = offset(from: beginningOfDocument, to: range.end)
            marked = all.substring(with: NSRange(location: start, length: end - start))
            committed = all.substring(to: start) + all.substring(from: end)
        }
        let same = zip(given, committed).prefix { $0 == $1 }.count
        let removed = given.count - same
        let added = String(committed.dropFirst(same))
        if removed > 0 {
            if !composing.isEmpty { send(.composition("")); composing = "" }
            for _ in 0..<removed { key("Backspace", code: "Backspace", keyCode: 8) }
        }
        // Text also ends the composition the page shows.
        if !added.isEmpty { send(.text(added)); composing = "" }
        if marked != composing { send(.composition(marked)); composing = marked }
        given = committed
    }

    /// Enter is the one acting key that also types, which is what submits a form. The field starts over after it.
    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        key("Enter", code: "Enter", keyCode: 13, text: "\r")
        (text, given, composing) = ("", "", "")
        return false
    }

    /// With nothing left in the field, Backspace goes on to the page's own text.
    override func deleteBackward() {
        if (text ?? "").isEmpty { key("Backspace", code: "Backspace", keyCode: 8) } else { super.deleteBackward() }
    }

    /// This device's clipboard, as text, as the web's paste.
    override func paste(_ sender: Any?) {
        if let s = UIPasteboard.general.string, !s.isEmpty { send(.text(s)) }
    }

    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        action == #selector(paste(_:)) ? UIPasteboard.general.hasStrings : super.canPerformAction(action, withSender: sender)
    }

    /// Keys that act without typing, by the Windows key code CDP needs to act on them, as ime.ts's keyCodes.
    private static let acting: [UIKeyboardHIDUsage: (key: String, keyCode: Int32)] = [
        .keyboardTab: ("Tab", 9), .keyboardEscape: ("Escape", 27), .keyboardPageUp: ("PageUp", 33), .keyboardPageDown: ("PageDown", 34),
        .keyboardEnd: ("End", 35), .keyboardHome: ("Home", 36), .keyboardLeftArrow: ("ArrowLeft", 37), .keyboardUpArrow: ("ArrowUp", 38),
        .keyboardRightArrow: ("ArrowRight", 39), .keyboardDownArrow: ("ArrowDown", 40), .keyboardDeleteForward: ("Delete", 46),
    ]
    /// Shortcuts headless Chrome only follows as editing commands, as ime.ts's. Paste is not here: it brings this
    /// device's clipboard, through paste(_:).
    private static let shortcuts: [String: String] = ["a": "selectAll", "c": "copy", "x": "cut", "z": "undo", "y": "redo"]

    /// A hardware keyboard's acting keys and shortcuts, for the page rather than the field; not while an input method
    /// composes, whose keys are its own.
    private func pageKey(_ press: UIPress, down: Bool) -> Inaba_V1_KeyInput? {
        guard markedTextRange == nil, let k = press.key else { return nil }
        var input = Inaba_V1_KeyInput()
        let flags = k.modifierFlags
        input.modifiers = (flags.contains(.alternate) ? 1 : 0) | (flags.contains(.control) ? 2 : 0) | (flags.contains(.command) ? 4 : 0) | (flags.contains(.shift) ? 8 : 0)
        input.type = down ? "down" : "up"
        if let acting = Self.acting[k.keyCode] {
            (input.key, input.code, input.keyCode) = (acting.key, acting.key, acting.keyCode)
            return input
        }
        let letter = k.charactersIgnoringModifiers.lowercased()
        guard flags.contains(.command) || flags.contains(.control), let command = Self.shortcuts[letter], let ascii = letter.uppercased().unicodeScalars.first else { return nil }
        (input.key, input.code, input.keyCode) = (letter, "Key\(letter.uppercased())", Int32(ascii.value))
        if down { input.commands = [command == "undo" && flags.contains(.shift) ? "redo" : command] }
        return input
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var rest = Set<UIPress>()
        for press in presses {
            if let input = pageKey(press, down: true) { down.insert(input.code); send(.key(input)) } else { rest.insert(press) }
        }
        if !rest.isEmpty { super.pressesBegan(rest, with: event) }
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        var rest = Set<UIPress>()
        for press in presses {
            if let input = pageKey(press, down: false), down.remove(input.code) != nil { send(.key(input)) } else { rest.insert(press) }
        }
        if !rest.isEmpty { super.pressesEnded(rest, with: event) }
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        pressesEnded(presses, with: event)
    }

    private func key(_ key: String, code: String, keyCode: Int32, text: String = "") {
        for type in ["down", "up"] {
            var input = Inaba_V1_KeyInput()
            (input.type, input.key, input.code, input.keyCode, input.text) = (type, key, code, keyCode, type == "down" ? text : "")
            send(.key(input))
        }
    }
}
