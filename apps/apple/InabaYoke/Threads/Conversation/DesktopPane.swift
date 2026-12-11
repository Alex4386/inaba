import AVFoundation
import InabaAPI
import InabaUI
import SwiftUI
import UIKit

/// The thread's desktop on the host, as the web's DesktopPanel (web/src/modules/desktop/DesktopPanel.tsx): the host's
/// own screen, or the headless one the thread shares, watched live, and used with touches and the keyboard once taken
/// from the agents. Built as the browser pane is: the picture in a UIKit view that takes the gestures, the keyboard in
/// the same catcher.
struct DesktopPane: View {
    /// This app holds the thread's driver seat: only the driver takes the desktop and uses it. Others watch.
    let driving: Bool
    @State private var session: DesktopSession
    /// Fingers drive the desktop's pointer as on a trackpad, rather than clicking where they touch: this device's choice.
    @AppStorage("desktopTrackpad") private var trackpad = false

    init(host: InabaHost, threadID: String, driving: Bool, report: @escaping (String) -> Void) {
        self.driving = driving
        _session = State(initialValue: DesktopSession(host: host, threadID: threadID, report: report))
    }

    var body: some View {
        content
            .navigationTitle(Text(verbatim: session.shown?.name ?? String(localized: "Desktop")))
            .toolbarTitleDisplayMode(.inline)
            .toolbar { toolbar }
            .onChange(of: driving, initial: true) { _, now in session.driving = now }
            // A finger dragging down the screen drags on the desktop, rather than closing the sheet it is in.
            .interactiveDismissDisabled()
            .task { await session.followState() }
            .task { await session.loadSettings() }
            .task(id: session.shown?.id) { await session.watch() }
    }

    @ViewBuilder private var content: some View {
        if let state = session.state {
            if !state.available || session.shown == nil {
                ContentUnavailableView {
                    Label("No Desktop", systemImage: "display")
                } description: {
                    Text(verbatim: state.detail.isEmpty ? String(localized: "This host has no desktop to show. On a Mac, run the Inaba app and allow it Screen & System Audio Recording.") : state.detail)
                }
            } else {
                DesktopScreen(session: session, trackpad: trackpad && touchScreen)
                    .overlay {
                        if session.image == nil || session.dropped {
                            VStack(spacing: 8) {
                                ProgressView()
                                if session.dropped { Text("Reconnecting…").font(.footnote).foregroundStyle(.secondary) }
                            }
                        }
                    }
                    // Under the keyboard rather than shrunk above it, as the browser's page.
                    .ignoresSafeArea(.keyboard)
                    .safeAreaInset(edge: .top) { banners(state) }
            }
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    /// What the agent does while it has the desktop, and a permission the host lacks, over the picture.
    @ViewBuilder private func banners(_ state: Inaba_V1_DesktopState) -> some View {
        VStack(spacing: 6) {
            if !state.permissions.hint.isEmpty {
                Label { Text(verbatim: state.permissions.hint) } icon: { Image(systemName: "exclamationmark.triangle.fill") }
                    .font(.footnote)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 8)
                    .glass(in: .rect(cornerRadius: 12))
            }
            if session.agentHas { agentBanner(state) }
        }
        .padding(.horizontal)
        .padding(.top, 4)
    }

    private func agentBanner(_ state: Inaba_V1_DesktopState) -> some View {
        let acting = state.hasAgentPointer ? state.agentPointer : nil
        let words = acting.flatMap(Self.actWords)
        return HStack {
            VStack(alignment: .leading, spacing: 2) {
                Label("An agent is using it", systemImage: "sparkles")
                if let acting, let words {
                    // What it is doing now, read out as each act arrives.
                    Label {
                        Text(verbatim: acting.held && acting.action != "hold_key" && acting.action != "left_mouse_down"
                            ? "\(words) · \(String(localized: "Holding the button"))" : words)
                            .lineLimit(1)
                    } icon: {
                        Image(systemName: Self.actIcons[acting.action] ?? "cursorarrow.click")
                    }
                    .foregroundStyle(.tint)
                    .accessibilityAddTraits(.updatesFrequently)
                }
            }
            .font(.footnote)
            .frame(maxWidth: .infinity, alignment: .leading)
            if driving {
                Button {
                    session.setControl(.user)
                } label: {
                    HStack(spacing: 6) {
                        if session.handing { ProgressView().controlSize(.mini) }
                        Text("Take Control")
                    }
                }
                .buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.small)
                .disabled(session.handing)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glass(in: .rect(cornerRadius: 12))
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        if let state = session.state, state.displays.count > 1, let shown = session.shown {
            ToolbarItem(placement: .principal) {
                Menu {
                    Picker("Display", selection: Binding(get: { shown.id }, set: { session.display = $0 })) {
                        ForEach(state.displays, id: \.id) { d in
                            Text(verbatim: "\(d.name) (\(d.width)×\(d.height))").tag(d.id)
                        }
                    }
                    .pickerStyle(.inline)
                } label: {
                    HStack(spacing: 4) {
                        Text(verbatim: shown.name).font(.headline)
                        Image(systemName: "chevron.down").font(.caption.bold())
                    }
                }
                .accessibilityLabel(Text("Display"))
            }
        }
        ToolbarItemGroup(placement: .bottomBar) {
            if let settings = session.settings {
                Toggle(isOn: Binding(get: { settings.keepAwake }, set: { _ in session.toggleAwake() })) {
                    Label("Keep the Screen Awake", systemImage: "cup.and.saucer")
                }
                .toggleStyle(.button)
                .disabled(!driving)
            }
            if touchScreen {
                Toggle(isOn: $trackpad) {
                    Label("Trackpad", systemImage: "rectangle.and.hand.point.up.left")
                }
                .toggleStyle(.button)
            }
            Spacer()
            // For typing into what the desktop focused by itself, or after the keyboard was put away.
            Button("Show Keyboard", systemImage: "keyboard") { session.raiseKeyboard() }
                .disabled(!session.acts)
            Button(session.mine ? "Give Control Back" : "Take Control", systemImage: session.mine ? "sparkles" : "hand.raised") {
                session.setControl(session.mine ? .unspecified : .user)
            }
            .labelStyle(.titleAndIcon)
            .disabled(!driving || session.handing || session.state?.available != true)
        }
    }

    /// A Mac has no touch screen to use as a trackpad.
    private var touchScreen: Bool { !ProcessInfo.processInfo.isMacCatalystApp && !ProcessInfo.processInfo.isiOSAppOnMac }

    /// What the agent is doing, in words, from its pointer's action and detail; nil for an action this app does not know.
    static func actWords(_ p: Inaba_V1_DesktopPointer) -> String? {
        let a = DesktopInputs.Act(p)
        let direction = switch a.direction {
        case "up": String(localized: "up")
        case "down": String(localized: "down")
        case "left": String(localized: "left")
        case "right": String(localized: "right")
        default: a.direction
        }
        return switch p.action {
        case "screenshot": String(localized: "Taking a screenshot")
        case "zoom": String(localized: "Zooming in")
        case "left_click": String(localized: "Left click")
        case "right_click": String(localized: "Right click")
        case "middle_click": String(localized: "Middle click")
        case "double_click": String(localized: "Double click")
        case "triple_click": String(localized: "Triple click")
        case "left_click_drag": String(localized: "Dragging")
        case "mouse_move": String(localized: "Moving the pointer")
        case "left_mouse_down": String(localized: "Pressing the button")
        case "left_mouse_up": String(localized: "Releasing the button")
        case "cursor_position": String(localized: "Reading the pointer")
        case "scroll": String(localized: "Scrolling \(direction) \(a.amount)")
        case "type": String(localized: "Typing \(a.count) characters")
        case "key": String(localized: "Pressing \(a.keys)")
        case "hold_key": String(localized: "Holding \(a.keys) for \(a.seconds)s")
        case "wait": String(localized: "Waiting \(a.seconds)s")
        default: nil
        }
    }

    /// As the web's ACT_ICONS, in SF Symbols.
    static let actIcons: [String: String] = [
        "screenshot": "camera", "zoom": "plus.magnifyingglass", "left_click_drag": "arrow.up.and.down.and.arrow.left.and.right",
        "mouse_move": "cursorarrow.motionlines", "cursor_position": "scope", "scroll": "computermouse", "type": "keyboard",
        "key": "keyboard", "hold_key": "keyboard", "wait": "hourglass",
    ]
}

/// One look at a thread's desktop: its state, the display shown and its picture, the module's settings, and what goes to it.
@MainActor @Observable
final class DesktopSession {
    @ObservationIgnored private let host: InabaHost
    @ObservationIgnored private let threadID: String
    @ObservationIgnored private let report: (String) -> Void

    private(set) var state: Inaba_V1_DesktopState?
    /// The display picked; the primary one until then.
    var display: UInt32?
    private(set) var image: UIImage?
    /// The desktop's pointer, sent apart from the picture so it is drawn in its own shape, and its image, decoded once a
    /// serial; nil from a host or desktop that draws it into the picture.
    private(set) var pointer: Inaba_V1_DesktopCursor?
    private(set) var pointerImage: (serial: UInt64, image: UIImage)?
    /// The picture's stream broke, and is being made again.
    private(set) var dropped = false
    /// The module's settings, for keeping the screen awake from here; nil where they cannot be read.
    private(set) var settings: Inaba_V1_DesktopSettings?
    private(set) var handing = false
    var driving = false
    /// Brings up the keyboard for the desktop, as tapping it does, without a click.
    @ObservationIgnored var raiseKeyboard: () -> Void = {}

    var shown: Inaba_V1_DesktopDisplay? {
        guard let state else { return nil }
        return state.displays.first { $0.id == display } ?? state.displays.first(where: \.primary) ?? state.displays.first
    }
    var agentHas: Bool { state?.control == .agent }
    var mine: Bool { state?.control == .user }
    /// Input goes to the desktop: only while it is the person's, and only from the driver. Given back, it is the
    /// agents', and the host refuses the rest.
    var acts: Bool { driving && mine }

    init(host: InabaHost, threadID: String, report: @escaping (String) -> Void) {
        (self.host, self.threadID, self.report) = (host, threadID, report)
    }

    /// Follows the desktop's state, coming back after the stream breaks.
    func followState() async {
        while !Task.isCancelled {
            let stream = host.desktop.watchDesktopState()
            do {
                try stream.send(.with { $0.threadID = threadID })
                for await result in stream.results() {
                    if case .message(let s) = result { state = s }
                }
            } catch {}
            stream.cancel()
            try? await Task.sleep(for: .seconds(2))
        }
    }

    func loadSettings() async {
        settings = try? await host.desktop.getDesktopSettings(request: .init()).value()
    }

    func toggleAwake() {
        guard var next = settings else { return }
        next.keepAwake.toggle()
        Task {
            do { settings = try await host.desktop.saveDesktopSettings(request: next).value() } catch { report(Problem.describe(error)) }
        }
    }

    func setControl(_ control: Inaba_V1_DesktopControl) {
        handing = true
        Task {
            defer { handing = false }
            do {
                state = try await host.desktop.setDesktopControl(request: .with { ($0.control, $0.threadID) = (control, threadID) }).value()
            } catch {
                report(Problem.describe(error))
            }
        }
    }

    @ObservationIgnored private var heard = Date.now

    /// Follows the display shown, coming back after the stream breaks or goes quiet: the host sends a frame without a
    /// picture every few seconds when nothing changes, so a quarter of a minute without one is a dead connection.
    func watch() async {
        guard let id = shown?.id else { return }
        var wait = 1.0
        defer { (image, dropped, pointer, pointerImage) = (nil, false, nil, nil) }
        while !Task.isCancelled {
            let stream = host.desktop.watchDisplay()
            heard = .now
            let stall = Task { [weak self] in
                while !Task.isCancelled, let self, Date.now.timeIntervalSince(self.heard) < 15 { try? await Task.sleep(for: .seconds(1)) }
                stream.cancel()
            }
            do {
                try stream.send(.with { ($0.displayID, $0.threadID, $0.cursorApart) = (id, threadID, true) })
                for await result in stream.results() {
                    guard case .message(let frame) = result else { continue }
                    (heard, dropped, wait) = (.now, false, 1)
                    if frame.hasCursor {
                        pointer = frame.cursor
                        if !frame.cursor.image.isEmpty, let shape = UIImage(data: frame.cursor.image) { pointerImage = (frame.cursor.serial, shape) }
                    }
                    // One without a picture only says the stream is alive.
                    if !frame.data.isEmpty, let picture = UIImage(data: frame.data) { image = picture }
                }
            } catch {}
            stall.cancel()
            stream.cancel()
            if Task.isCancelled { return }
            dropped = true
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 15)
        }
    }

    // MARK: Input

    /// What waits to go: inputs are separate calls, sent one at a time so they reach the desktop in order. A move
    /// takes the place of one still waiting.
    @ObservationIgnored private var queued: [Inaba_V1_DesktopInput] = []
    @ObservationIgnored private var sending = false

    func send(_ event: Inaba_V1_DesktopInput.OneOf_Event) {
        guard acts, let id = shown?.id else { return }
        let input = Inaba_V1_DesktopInput.with { ($0.displayID, $0.event) = (id, event) }
        if case .move = event, case .move? = queued.last?.event {
            queued[queued.count - 1] = input
            return
        }
        queued.append(input)
        guard !sending else { return }
        sending = true
        Task {
            while !queued.isEmpty {
                let req = Inaba_V1_SendDesktopInputRequest.with { ($0.input, $0.threadID) = (queued.removeFirst(), threadID) }
                if let error = await host.desktop.sendDesktopInput(request: req).error { report(Problem.describe(error)) }
            }
            sending = false
        }
    }
}

/// The display's picture, where touches click, drag and scroll, and the keyboard types into it.
private struct DesktopScreen: UIViewRepresentable {
    let session: DesktopSession
    let trackpad: Bool

    func makeUIView(context: Context) -> DesktopScreenView { DesktopScreenView(session: session) }

    func updateUIView(_ view: DesktopScreenView, context: Context) {
        let shown = session.shown
        var pointer: Inaba_V1_DesktopPointer?
        if session.agentHas, let state = session.state, state.hasAgentPointer, state.agentPointer.displayID == shown?.id { pointer = state.agentPointer }
        let remote = session.pointer
        let shape = session.pointerImage.flatMap { $0.serial == remote?.serial ? $0.image : nil }
        view.show(image: session.image, display: CGSize(width: Double(shown?.width ?? 0), height: Double(shown?.height ?? 0)),
                  name: shown?.name ?? "", pointer: pointer, remote: remote, shape: shape, acts: session.acts)
        view.trackpad = trackpad
    }
}

/// UIKit, as SwiftUI has no gesture for a trackpad's or mouse wheel's scroll, a secondary click, nor a text field that
/// leaves an input method's composition to be read as it goes.
private final class DesktopScreenView: UIView {
    private let session: DesktopSession
    private let picture = UIImageView()
    /// Where the agent last acted, its zoom's region, its drag's line, and a ring while it holds a button or keys.
    private let cursor = UIImageView(image: UIImage(systemName: "cursorarrow"))
    private let ring = UIView()
    /// The desktop's own pointer in its shape: where it is, or, while a trackpad's or mouse's pointer over the picture
    /// drives it, where that is, in place of the system's, hidden there.
    private let remotePointer = UIImageView()
    private var remote: Inaba_V1_DesktopCursor?
    private var shape: UIImage?
    private var hoverAt: CGPoint?
    private var pointerInteraction: UIPointerInteraction?
    /// Whether the system's pointer is hidden over the picture: only while the desktop's is drawn in its place.
    private var hiding = false
    private let region = CAShapeLayer()
    private let dragLine = CAShapeLayer()
    private let catcher = KeyCatcher()
    private var keys: KeyRow!
    private var display = CGSize.zero
    private var pointer: Inaba_V1_DesktopPointer?
    private var pinged: UInt64?
    private var lastHover = Date.distantPast
    private var lastTap: (at: CGPoint, when: Date, count: UInt32)?
    private var dragFrom: CGPoint?
    /// Reads fingers as a trackpad's.
    private let pad = Trackpad()
    /// Reads a scroll as wheel lines: a new one for each scroll, so a part of a line left from the last is not carried on.
    private var wheel = Trackpad()
    /// The fingers on the picture while it is a trackpad.
    private var fingers: Set<UITouch> = []
    /// The gestures of a finger used as a touch: a trackpad's fingers are read from the touches themselves.
    private var touchGestures: [UIGestureRecognizer] = []
    var trackpad = false {
        didSet {
            guard trackpad != oldValue else { return }
            let types: [UITouch.TouchType] = trackpad ? [.indirectPointer, .pencil] : [.direct, .indirect, .pencil, .indirectPointer]
            for g in touchGestures { g.allowedTouchTypes = types.map { NSNumber(value: $0.rawValue) } }
            fingers = []
        }
    }

    init(session: DesktopSession) {
        self.session = session
        super.init(frame: .zero)
        clipsToBounds = true
        isMultipleTouchEnabled = true
        picture.isAccessibilityElement = true
        addSubview(picture)
        for shape in [region, dragLine] {
            shape.strokeColor = tintColor.cgColor
            shape.lineWidth = 2
            layer.addSublayer(shape)
        }
        region.fillColor = tintColor.withAlphaComponent(0.1).cgColor
        dragLine.fillColor = nil
        dragLine.lineDashPattern = [6, 4]
        ring.layer.borderColor = tintColor.cgColor
        ring.layer.borderWidth = 2
        ring.layer.cornerRadius = 12
        ring.frame.size = CGSize(width: 24, height: 24)
        ring.isUserInteractionEnabled = false
        addSubview(ring)
        cursor.tintColor = .tintColor
        cursor.layer.shadowOpacity = 0.3
        cursor.layer.shadowRadius = 1
        cursor.layer.shadowOffset = .zero
        addSubview(cursor)
        remotePointer.isUserInteractionEnabled = false
        addSubview(remotePointer)
        let pointing = UIPointerInteraction(delegate: self)
        addInteraction(pointing)
        pointerInteraction = pointing

        catcher.accessibilityLabel = String(localized: "Typing into the desktop")
        catcher.send = { [weak self] typed in
            guard let self else { return }
            switch typed {
            case .text(let s): session.send(DesktopInputs.typed(s, modifiers: keys.release()))
            case .key(let name): session.send(DesktopInputs.key(name, modifiers: keys.release()))
            // The desktop takes the input method's result, not its composing.
            case .composition: break
            }
        }
        catcher.press = { [weak self] key, down in self?.hardwareKey(key, down: down) ?? false }
        keys = KeyRow(catcher: catcher, modifiers: true, keys: KeyRow.desktopKeys) { [weak self] name in
            guard let self else { return }
            session.send(DesktopInputs.key(name, modifiers: keys.release()))
        }
        catcher.inputAccessoryView = keys
        session.raiseKeyboard = { [weak self] in self?.raiseKeyboard(at: nil) }
        addSubview(catcher)

        let tap = UITapGestureRecognizer(target: self, action: #selector(tapped))
        addGestureRecognizer(tap)
        // A trackpad's or mouse's secondary click, and a finger held, are a right click.
        let secondary = UITapGestureRecognizer(target: self, action: #selector(secondaryClicked))
        secondary.buttonMaskRequired = .secondary
        addGestureRecognizer(secondary)
        let hold = UILongPressGestureRecognizer(target: self, action: #selector(held))
        hold.minimumPressDuration = 0.5
        addGestureRecognizer(hold)
        let drag = UIPanGestureRecognizer(target: self, action: #selector(dragged))
        drag.maximumNumberOfTouches = 1
        addGestureRecognizer(drag)
        // Two fingers scroll; so do a trackpad's two fingers and a mouse's wheel, which come as scrolls without touches.
        let twoFingers = UIPanGestureRecognizer(target: self, action: #selector(scrolled))
        twoFingers.minimumNumberOfTouches = 2
        addGestureRecognizer(twoFingers)
        let wheel = UIPanGestureRecognizer(target: self, action: #selector(scrolled))
        wheel.allowedScrollTypesMask = .all
        wheel.allowedTouchTypes = []
        addGestureRecognizer(wheel)
        addGestureRecognizer(UIHoverGestureRecognizer(target: self, action: #selector(hovered)))
        touchGestures = [tap, hold, drag, twoFingers]
    }

    required init?(coder: NSCoder) { fatalError() }

    func show(image: UIImage?, display: CGSize, name: String, pointer: Inaba_V1_DesktopPointer?, remote: Inaba_V1_DesktopCursor?, shape: UIImage?,
              acts: Bool) {
        if picture.image !== image { picture.image = image }
        picture.accessibilityLabel = String(localized: "Screen of \(name)")
        self.display = display
        self.pointer = pointer
        self.remote = remote
        self.shape = shape
        if hiding != (shape != nil && acts) {
            hiding.toggle()
            pointerInteraction?.invalidate()
        }
        if !acts, catcher.isFirstResponder { catcher.resignFirstResponder() }
        setNeedsLayout()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        // Fitted and in the middle, as the web's.
        if let size = picture.image?.size, size.width > 0, size.height > 0 {
            picture.frame = AVMakeRect(aspectRatio: size, insideRect: bounds)
        }
        drawRemote()
        drawPointer()
    }

    override func tintColorDidChange() {
        super.tintColorDidChange()
        (region.strokeColor, dragLine.strokeColor, ring.layer.borderColor) = (tintColor.cgColor, tintColor.cgColor, tintColor.cgColor)
        region.fillColor = tintColor.withAlphaComponent(0.1).cgColor
    }

    /// The desktop's pointer in its shape, over the picture as it is scaled.
    private func drawRemote() {
        let local = session.acts ? hoverAt : nil
        guard let r = remote, let shape, picture.image != nil, display.width > 0, r.visible || local != nil else {
            remotePointer.isHidden = true
            return
        }
        let drawn = PointerShape.drawn(image: shape.size, hot: CGPoint(x: CGFloat(r.hotX), y: CGFloat(r.hotY)), scale: picture.frame.width / display.width)
        let at = local ?? DesktopInputs.viewPoint(CGPoint(x: r.x, y: r.y), picture: picture.frame, display: display)
        if remotePointer.image !== shape { remotePointer.image = shape }
        remotePointer.frame = CGRect(origin: CGPoint(x: at.x - drawn.hot.x, y: at.y - drawn.hot.y), size: drawn.size)
        remotePointer.isHidden = false
    }

    /// Where the agent last acted on this display, over the picture as it is scaled.
    private func drawPointer() {
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        defer { CATransaction.commit() }
        guard let p = pointer, picture.image != nil, display.width > 0 else {
            (cursor.isHidden, ring.isHidden, region.path, dragLine.path) = (true, true, nil, nil)
            return
        }
        let f = picture.frame
        let on = { (x: Double, y: Double) in DesktopInputs.viewPoint(CGPoint(x: x, y: y), picture: f, display: self.display) }
        let at = on(p.x, p.y)
        // The desktop's own pointer, drawn in its shape, is the agent's; without it, an arrow stands for it.
        cursor.isHidden = !remotePointer.isHidden
        ring.isHidden = !p.held
        UIView.animate(withDuration: UIAccessibility.isReduceMotionEnabled ? 0 : 0.15) {
            self.cursor.frame.origin = CGPoint(x: at.x - 3, y: at.y - 2)
            self.ring.center = at
        }
        if p.hasRegion {
            let a = on(p.region.x, p.region.y), b = on(p.region.x + p.region.width, p.region.y + p.region.height)
            region.path = UIBezierPath(rect: CGRect(x: a.x, y: a.y, width: b.x - a.x, height: b.y - a.y)).cgPath
        } else {
            region.path = nil
        }
        if p.action == "left_click_drag" {
            let line = UIBezierPath()
            line.move(to: on(p.fromX, p.fromY))
            line.addLine(to: at)
            dragLine.path = line.cgPath
        } else {
            dragLine.path = nil
        }
        // A ring each time it presses something, so a second act at the same place shows too.
        if pinged != p.seq {
            pinged = p.seq
            if !DesktopInputs.still.contains(p.action), !UIAccessibility.isReduceMotionEnabled { ping(at) }
        }
    }

    private func ping(_ at: CGPoint) {
        let dot = CAShapeLayer()
        dot.path = UIBezierPath(ovalIn: CGRect(x: -12, y: -12, width: 24, height: 24)).cgPath
        dot.fillColor = tintColor.withAlphaComponent(0.3).cgColor
        dot.position = at
        layer.insertSublayer(dot, below: cursor.layer)
        CATransaction.begin()
        CATransaction.setCompletionBlock { dot.removeFromSuperlayer() }
        let grow = CABasicAnimation(keyPath: "transform.scale")
        (grow.fromValue, grow.toValue) = (1, 2)
        let fade = CABasicAnimation(keyPath: "opacity")
        (fade.fromValue, fade.toValue) = (1, 0)
        let both = CAAnimationGroup()
        (both.animations, both.duration, both.repeatCount) = ([grow, fade], 0.6, 2)
        both.isRemovedOnCompletion = true
        dot.opacity = 0
        dot.add(both, forKey: "ping")
        CATransaction.commit()
    }

    /// Where on the display a point of the view is, in its pixels.
    private func onDisplay(_ p: CGPoint) -> CGPoint { DesktopInputs.displayPoint(p, picture: picture.frame, display: display) }

    /// Whether a touch goes to the desktop: felt, when it does not, with the bar saying who has it.
    private func acts() -> Bool {
        guard session.acts else {
            UINotificationFeedbackGenerator().notificationOccurred(.warning)
            return false
        }
        return picture.image != nil
    }

    @objc private func tapped(_ g: UITapGestureRecognizer) {
        guard acts() else { return }
        let at = g.location(in: self)
        // Taps close together in time and place count up, as a mouse's clicks do.
        var count: UInt32 = 1
        if let last = lastTap, Date.now.timeIntervalSince(last.when) < 0.4, hypot(at.x - last.at.x, at.y - last.at.y) < 12 { count = min(last.count + 1, 3) }
        lastTap = (at, Date.now, count)
        raiseKeyboard(at: at)
        let p = onDisplay(at)
        // The row's modifiers, and a hardware keyboard's held while clicking with a trackpad or mouse.
        var held = keys.release()
        for m in Self.modifiers(g.modifierFlags) where !held.contains(m) { held.append(m) }
        session.send(.click(.with { ($0.x, $0.y, $0.button, $0.count, $0.modifiers) = (Double(p.x), Double(p.y), .left, count, held) }))
    }

    @objc private func secondaryClicked(_ g: UITapGestureRecognizer) {
        guard acts() else { return }
        rightClick(at: g.location(in: self), modifiers: Self.modifiers(g.modifierFlags))
    }

    @objc private func held(_ g: UILongPressGestureRecognizer) {
        guard g.state == .began, acts() else { return }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        rightClick(at: g.location(in: self))
    }

    private func rightClick(at: CGPoint, modifiers: [String] = []) {
        let p = onDisplay(at)
        session.send(.click(.with { ($0.x, $0.y, $0.button, $0.count, $0.modifiers) = (Double(p.x), Double(p.y), .right, 1, modifiers) }))
    }

    /// A finger that moves drags, from where it went down to where it is lifted, as the web's pointer does.
    @objc private func dragged(_ g: UIPanGestureRecognizer) {
        switch g.state {
        case .began:
            guard acts() else { return }
            let now = g.location(in: self), moved = g.translation(in: self)
            dragFrom = onDisplay(CGPoint(x: now.x - moved.x, y: now.y - moved.y))
        case .ended:
            guard let from = dragFrom else { return }
            dragFrom = nil
            let to = onDisplay(g.location(in: self))
            session.send(.drag(.with { ($0.fromX, $0.fromY, $0.toX, $0.toY, $0.button) = (Double(from.x), Double(from.y), Double(to.x), Double(to.y), .left) }))
        case .cancelled, .failed: dragFrom = nil
        default: break
        }
    }

    @objc private func scrolled(_ g: UIPanGestureRecognizer) {
        guard g.state == .began || g.state == .changed, session.acts, picture.image != nil else { return }
        let moved = g.translation(in: self)
        g.setTranslation(.zero, in: self)
        if g.state == .began { wheel = Trackpad() }
        guard let lines = wheel.feed(.init(.wheel, at: moved)).first else { return }
        let p = onDisplay(g.location(in: self))
        session.send(.scroll(.with { ($0.x, $0.y, $0.dx, $0.dy) = (Double(p.x), Double(p.y), Double(lines.dx ?? 0), Double(lines.dy ?? 0)) }))
    }

    // MARK: Trackpad

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        super.touchesBegan(touches, with: event)
        let direct = touches.filter { $0.type == .direct }
        guard trackpad, !direct.isEmpty, !fingers.isEmpty || acts() else { return }
        fingers.formUnion(direct)
        feed(.down, direct)
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
        super.touchesMoved(touches, with: event)
        guard trackpad, !fingers.isDisjoint(with: touches) else { return }
        feed(.move, touches)
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        super.touchesEnded(touches, with: event)
        lift(.up, touches)
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
        super.touchesCancelled(touches, with: event)
        lift(.cancel, touches)
    }

    private func lift(_ kind: Trackpad.Kind, _ touches: Set<UITouch>) {
        guard trackpad, !fingers.isDisjoint(with: touches) else { return }
        fingers.subtract(touches)
        feed(fingers.isEmpty ? kind : .up, touches)
    }

    /// Tells libinaba where the fingers are now, between them, and sends what it makes of it.
    private func feed(_ kind: Trackpad.Kind, _ touches: Set<UITouch>) {
        let points = (fingers.isEmpty ? touches : fingers).map { $0.location(in: self) }
        let at = CGPoint(x: points.map(\.x).reduce(0, +) / CGFloat(points.count), y: points.map(\.y).reduce(0, +) / CGFloat(points.count))
        let scale = picture.frame.width > 0 ? display.width / picture.frame.width : 1
        let cursor = remote.map { CGPoint(x: $0.x, y: $0.y) }
        let made = pad.feed(.init(kind, fingers: fingers.count, at: at, time: touches.first?.timestamp ?? 0, scale: scale, display: display, cursor: cursor))
        for act in made {
            guard var input = act.event else { continue }
            // The row's modifiers go with a click, as with a tap.
            if case .click(var c) = input, c.action == .press {
                c.modifiers = keys.release()
                input = .click(c)
            }
            session.send(input)
        }
    }

    /// A pointer over the picture moves the desktop's, a few times a second, which is enough for menus that open on hover.
    @objc private func hovered(_ g: UIHoverGestureRecognizer) {
        hoverAt = g.state == .began || g.state == .changed ? g.location(in: self) : nil
        if session.acts { drawRemote() }
        guard g.state == .changed, session.acts, picture.image != nil, Date.now.timeIntervalSince(lastHover) > 0.05 else { return }
        lastHover = .now
        let p = onDisplay(g.location(in: self))
        session.send(.move(.with { ($0.x, $0.y) = (Double(p.x), Double(p.y)) }))
    }

    /// The keys go to the catcher, put where the screen was touched, so an input method shows its candidates there;
    /// with no touch, at the middle.
    private func raiseKeyboard(at: CGPoint?) {
        guard session.acts else { return }
        let at = at ?? CGPoint(x: bounds.midX, y: bounds.midY)
        catcher.frame = CGRect(x: at.x, y: at.y, width: 1, height: 20)
        catcher.reset()
        catcher.becomeFirstResponder()
    }

    /// A hardware keyboard's named keys, and any key with Control, Option or Command held, go as one press with the
    /// modifiers held, as the web's do; plain characters type through the field, so an input method still composes.
    private static let editing: [UIKeyboardHIDUsage: String] = [.keyboardDeleteOrBackspace: "Backspace", .keyboardReturnOrEnter: "Enter"]

    /// Keys sent as presses, whose release is the catcher's to swallow. A press, not a down and an up: the host lets go
    /// of a down's modifiers only on an up that names them, and an up can be lost or carry other modifiers.
    private var keysDown: Set<UIKeyboardHIDUsage> = []

    private static func modifiers(_ flags: UIKeyModifierFlags) -> [String] {
        [flags.contains(.shift) ? "Shift" : nil, flags.contains(.control) ? "Control" : nil,
         flags.contains(.alternate) ? "Alt" : nil, flags.contains(.command) ? "Meta" : nil].compactMap { $0 }
    }

    private func hardwareKey(_ k: UIKey, down: Bool) -> Bool {
        let mods = Self.modifiers(k.modifierFlags)
        if !down { return keysDown.remove(k.keyCode) != nil }
        let name: String
        if let named = KeyRow.hidNames[k.keyCode] {
            name = named
        } else if mods.contains(where: { $0 != "Shift" }), let named = Self.editing[k.keyCode] {
            // Backspace and Enter alone go through the field, which keeps what it holds in step.
            name = named
        } else if mods.contains(where: { $0 != "Shift" }), let c = k.charactersIgnoringModifiers.first, k.charactersIgnoringModifiers.count == 1 {
            name = c == " " ? "Space" : String(c).lowercased()
        } else {
            return false
        }
        // Tab with nothing held leaves the field for the next control, as the web leaves it to move focus.
        if name == "Tab", mods.isEmpty { return false }
        keysDown.insert(k.keyCode)
        session.send(.key(.with { ($0.key, $0.modifiers, $0.action) = (name, mods, .press) }))
        return true
    }
}

extension DesktopScreenView: UIPointerInteractionDelegate {
    /// Over the picture, while the person drives it, the system's pointer gives way to the desktop's, drawn in its shape.
    func pointerInteraction(_ interaction: UIPointerInteraction, styleFor region: UIPointerRegion) -> UIPointerStyle? {
        hiding ? .hidden() : nil
    }
}
