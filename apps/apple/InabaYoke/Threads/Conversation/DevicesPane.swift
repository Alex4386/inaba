import AVFoundation
import CoreMedia
import InabaAPI
import InabaUI
import SwiftUI
import UIKit

/// The host's simulators and emulators for the thread, as the web's DevicesPanel
/// (web/src/modules/devices/DevicesPanel.tsx): the list to open one from, and an open device's screen, watched live
/// and used with touches, its buttons and the keyboard, taken from the agent and given back as the web does. One
/// device at a time: the one picked here, else one the thread has open, as the one the agent just opened.
struct DevicesPane: View {
    /// This app holds the thread's driver seat: only the driver opens, closes and uses devices. Others watch.
    let driving: Bool
    @State private var model: DevicesModel

    init(host: InabaHost, threadID: String, driving: Bool, report: @escaping (String) -> Void) {
        self.driving = driving
        _model = State(initialValue: DevicesModel(host: host, threadID: threadID, report: report))
    }

    var body: some View {
        content
            .safeAreaInset(edge: .top) { if let state = model.state { hubStatus(state) } }
            .navigationTitle(Text(verbatim: model.shown?.name ?? String(localized: "Devices")))
            .toolbarTitleDisplayMode(.inline)
            // A finger dragging down a device's screen swipes on it, rather than closing the sheet it is in.
            .interactiveDismissDisabled(model.shown != nil)
            // Watching starts the hub, installing it if need be; the pane is only open when someone wants devices.
            .task { await model.follow() }
    }

    @ViewBuilder private var content: some View {
        if let state = model.state {
            if let device = model.shown {
                DeviceScreenPane(model: model, device: device, driving: driving).id(device.id)
            } else if state.status == .ready {
                list(state)
            } else if state.status != .failed {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                Color.clear
            }
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func list(_ state: Inaba_V1_DeviceState) -> some View {
        List(state.devices, id: \.id) { d in
            HStack(spacing: 12) {
                Image(systemName: d.platform == "ios" ? "iphone" : "smartphone").foregroundStyle(.secondary)
                VStack(alignment: .leading) {
                    Text(verbatim: d.name).lineLimit(1)
                    Text(verbatim: [d.version, d.physical ? String(localized: "Connected device") : d.booted ? String(localized: "Running") : String(localized: "Off")]
                        .filter { !$0.isEmpty }.joined(separator: " · "))
                        .font(.footnote).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
                Button("Open") { model.open(d) }
                    .buttonStyle(.bordered).buttonBorderShape(.capsule)
                    .disabled(!driving || model.busy)
            }
        }
        .overlay {
            if state.devices.isEmpty {
                ContentUnavailableView {
                    Label("No Devices", systemImage: "iphone")
                } description: {
                    Text("No devices on this host. iOS Simulators need a Mac with Xcode; Android emulators need the Android SDK.")
                }
            }
        }
        .refreshable { await model.refresh() }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Refresh Devices", systemImage: "arrow.clockwise") { Task { await model.refresh() } }
                    .disabled(model.busy)
            }
        }
    }

    /// What the host's device hub is doing while it is not ready, and a way to try again when it failed.
    @ViewBuilder private func hubStatus(_ state: Inaba_V1_DeviceState) -> some View {
        let text: String? = switch state.status {
        case .installing: String(localized: "Installing device tools… The first time can take a few minutes.")
        case .starting: String(localized: "Starting device tools…")
        case .failed: String(localized: "Device tools couldn't start.")
        default: nil
        }
        if let text {
            HStack(alignment: .top, spacing: 10) {
                if state.status != .failed { ProgressView().controlSize(.small) } else { Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red) }
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: text).fontWeight(.medium)
                    if !state.detail.isEmpty { Text(verbatim: state.detail).foregroundStyle(.secondary) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if state.status == .failed {
                    Button("Try Again") { Task { await model.refresh(retry: true) } }
                        .buttonStyle(.bordered).buttonBorderShape(.capsule).controlSize(.small)
                        .disabled(model.busy)
                }
            }
            .font(.footnote)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glass(in: .rect(cornerRadius: 12))
            .padding(.horizontal)
            .padding(.top, 4)
            .accessibilityElement(children: .combine)
        }
    }
}

/// The host's devices as the pane follows them, and what is done to them from it.
@MainActor @Observable
final class DevicesModel {
    @ObservationIgnored let host: InabaHost
    @ObservationIgnored let threadID: String
    @ObservationIgnored private let report: (String) -> Void
    private(set) var state: Inaba_V1_DeviceState?
    /// The device opened from here, shown while the thread has it open.
    private var picked: String?
    private(set) var busy = false

    init(host: InabaHost, threadID: String, report: @escaping (String) -> Void) {
        (self.host, self.threadID, self.report) = (host, threadID, report)
    }

    /// The thread's open devices.
    private var mine: [String] {
        var seen = Set<String>()
        return (state?.sessions ?? []).filter { $0.threadID == threadID }.map(\.deviceID).filter { seen.insert($0).inserted }
    }
    var shown: Inaba_V1_Device? {
        let open = mine
        guard let id = picked.flatMap({ open.contains($0) ? $0 : nil }) ?? open.first else { return nil }
        return state?.devices.first { $0.id == id }
    }
    /// The thread's agent's use of the device shown, with where it last touched.
    var agentSession: Inaba_V1_DeviceSession? {
        state?.sessions.first { $0.threadID == threadID && $0.deviceID == shown?.id && $0.agent }
    }
    /// Who has the device shown, as the desktop's control: an agent using it, or a person who took it from one.
    var control: Inaba_V1_DeviceControl { state?.holders.first { $0.deviceID == shown?.id }?.control ?? .unspecified }

    func follow() async {
        while !Task.isCancelled {
            let stream = host.devices.watchDeviceState()
            do {
                try stream.send(Inaba_V1_WatchDeviceStateRequest())
                for await result in stream.results() {
                    if case .message(let s) = result { state = s }
                }
            } catch {}
            stream.cancel()
            try? await Task.sleep(for: .seconds(2))
        }
    }

    private func act(_ call: @escaping () async throws -> Void) async {
        busy = true
        defer { busy = false }
        do { try await call() } catch { report(Problem.describe(error)) }
    }

    func refresh(retry: Bool = false) async {
        await act { [self] in state = try await host.devices.listDevices(request: .with { $0.retry = retry }).value() }
    }

    func open(_ d: Inaba_V1_Device) {
        Task {
            await act { [self] in
                _ = try await host.devices.openDevice(request: .with { ($0.deviceID, $0.threadID) = (d.id, threadID) }).value()
                picked = d.id
            }
        }
    }

    /// Closed or shut down, the pane goes back to the list.
    func close(_ d: Inaba_V1_Device) {
        Task {
            await act { [self] in
                _ = try await host.devices.closeDevice(request: .with { ($0.deviceID, $0.threadID) = (d.id, threadID) }).value()
                picked = nil
            }
        }
    }

    func shutdown(_ d: Inaba_V1_Device) {
        Task {
            await act { [self] in
                _ = try await host.devices.shutdownDevice(request: .with { $0.deviceID = d.id }).value()
                picked = nil
            }
        }
    }

    func setControl(_ c: Inaba_V1_DeviceControl) {
        guard let id = shown?.id else { return }
        Task {
            await act { [self] in
                state = try await host.devices.setDeviceControl(request: .with { ($0.deviceID, $0.threadID, $0.control) = (id, threadID, c) }).value()
            }
        }
    }
}

/// One open device's screen, streamed while it is on screen and yoke is in front, with its buttons in the bottom bar.
private struct DeviceScreenPane: View {
    let model: DevicesModel
    let device: Inaba_V1_Device
    let driving: Bool
    @State private var stream: DeviceStream?
    /// Counts Reconnects: a stream that gave up is made anew.
    @State private var run = 0
    @Environment(\.scenePhase) private var scenePhase

    private var platform: DeviceHub.Platform { device.platform == "ios" ? .ios : .android }
    private var agentHas: Bool { model.control == .agent }
    private var mine: Bool { model.control == .user }
    /// While an agent has the device, people watch until they take it.
    private var using: Bool { driving && stream?.input == true && !agentHas }

    private struct Run: Equatable {
        let n: Int, active: Bool
    }

    var body: some View {
        DeviceScreen(stream: stream, platform: platform, touch: touchAt, touchSeq: model.agentSession?.touch.seq, using: using)
            .overlay { statusOverlay }
            .ignoresSafeArea(.keyboard)
            .safeAreaInset(edge: .top) { if agentHas { agentBanner } }
            .toolbar { toolbar }
            // Behind yoke's other apps the stream, the costly part, stops, as the web's does with its tab hidden.
            .task(id: Run(n: run, active: scenePhase == .active)) {
                guard scenePhase == .active else { return }
                let s = DeviceStream(host: model.host, deviceID: device.id, platform: platform)
                stream = s
                s.start()
                do { while true { try await Task.sleep(for: .seconds(86_400)) } } catch {}
                s.stop()
            }
    }

    /// Where the agent last touched, as parts of the picture as shown.
    private var touchAt: CGPoint? {
        guard let s = model.agentSession, s.hasTouch else { return nil }
        return DeviceHub.touchPoint(s.touch, platform: platform, screen: stream?.screen)
    }

    @ViewBuilder private var statusOverlay: some View {
        switch stream?.status ?? .connecting(nil) {
        case .streaming:
            if stream?.input == false {
                VStack {
                    Spacer()
                    Text("Input disconnected, reconnecting…")
                        .font(.footnote).foregroundStyle(.secondary)
                        .padding(.horizontal, 12).padding(.vertical, 6)
                        .glass(in: .capsule)
                        .padding(.bottom, 8)
                }
                .allowsHitTesting(false)
            }
        case .connecting(let detail):
            VStack(spacing: 8) {
                ProgressView()
                Text(verbatim: detail ?? String(localized: "Connecting video…")).font(.footnote).foregroundStyle(.secondary)
            }
            .padding()
            .glass(in: .rect(cornerRadius: 16))
        case .error(let message):
            VStack(spacing: 10) {
                Text(verbatim: message).font(.footnote).foregroundStyle(.red).multilineTextAlignment(.center)
                Button("Reconnect") { run += 1 }.buttonStyle(.bordered).buttonBorderShape(.capsule)
            }
            .padding()
            .glass(in: .rect(cornerRadius: 16))
            .padding()
        }
    }

    private var agentBanner: some View {
        HStack {
            Label("The agent is using it", systemImage: "sparkles")
                .font(.footnote)
                .frame(maxWidth: .infinity, alignment: .leading)
            if driving {
                Button("Take Control") { model.setControl(.user) }
                    .buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.small)
                    .disabled(model.busy)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glass(in: .rect(cornerRadius: 12))
        .padding(.horizontal)
        .padding(.top, 4)
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .primaryAction) {
            Menu {
                Button("Close Device", systemImage: "xmark") { model.close(device) }
                Button("Turn Off", systemImage: "power", role: .destructive) { model.shutdown(device) }
            } label: {
                Label("Device", systemImage: "ellipsis")
            }
            .disabled(!driving || model.busy)
        }
        ToolbarItemGroup(placement: .bottomBar) {
            Button("Home", systemImage: "house") { stream?.pressButton("home") }.disabled(!using)
            if platform == .android {
                Button("Back", systemImage: "chevron.backward") { stream?.pressButton("back") }.disabled(!using)
                Button("Recent Apps", systemImage: "square.on.square") { stream?.pressButton("recents") }.disabled(!using)
            } else {
                Button("Rotate", systemImage: "rotate.left") { stream?.rotate() }.disabled(!using)
            }
            Button("Show Keyboard", systemImage: "keyboard") { stream?.raiseKeyboard() }.disabled(!using)
            Spacer()
            if agentHas || mine {
                Button(mine ? "Give Control Back" : "Take Control", systemImage: mine ? "sparkles" : "hand.raised") {
                    model.setControl(mine ? .unspecified : .user)
                }
                .labelStyle(.titleAndIcon)
                .disabled(!driving || model.busy)
            }
        }
    }
}

/// A device's screen from the host's device hub, decoded by the system's display layer, and the person's input sent
/// back: web/src/modules/devices/stream.ts's createStream, the wire's own parts shared through DeviceHub.
@MainActor @Observable
final class DeviceStream {
    enum Status: Equatable {
        case connecting(String?)
        case streaming
        case error(String)
    }

    private(set) var status = Status.connecting(nil)
    private(set) var screen: DeviceHub.ScreenSize?
    /// Input reaches the device: its socket is open, and, on iOS, it was let in.
    private(set) var input = false
    /// serve-sim's still picture, shown until the video's first frame.
    private(set) var seed: UIImage?
    @ObservationIgnored let layer = AVSampleBufferDisplayLayer()
    /// Brings up the keyboard for the device.
    @ObservationIgnored var raiseKeyboard: () -> Void = {}

    @ObservationIgnored private let host: InabaHost
    @ObservationIgnored let platform: DeviceHub.Platform
    private let videoPath, iosInputPath, emuPath: String
    @ObservationIgnored private var stopped = false
    @ObservationIgnored private var tasks: [Task<Void, Never>] = []
    /// The video connection now open; cancelling it ends that attempt.
    @ObservationIgnored private var conn: Task<Void, Error>?
    @ObservationIgnored private var format: CMVideoFormatDescription?
    /// The avcC or SPS the format was made from.
    @ObservationIgnored private var formatKey: [UInt8]?
    @ObservationIgnored private var needKey = true
    @ObservationIgnored private var pictured = false
    @ObservationIgnored private var everStreamed = false
    @ObservationIgnored private var failedSinceFrame = false
    @ObservationIgnored private var firstFrame: Task<Void, Never>?
    @ObservationIgnored private var emuSocket: URLSessionWebSocketTask?
    @ObservationIgnored private var simSocket: URLSessionWebSocketTask?
    @ObservationIgnored private var heard = Date.now
    @ObservationIgnored private var kicked = false
    @ObservationIgnored private var pasteID = 0

    /// No cookies kept: the token is the only credential.
    private static let session = URLSession(configuration: .ephemeral)

    init(host: InabaHost, deviceID: String, platform: DeviceHub.Platform) {
        (self.host, self.platform) = (host, platform)
        // As encodeURIComponent: all but the unreserved characters.
        let id = deviceID.addingPercentEncoding(withAllowedCharacters: .alphanumerics.union(CharacterSet(charactersIn: "-._~"))) ?? deviceID
        videoPath = "\(DeviceHub.path)/vendor/serve-sim/helper/\(id)/stream.avcc"
        iosInputPath = "\(DeviceHub.path)/vendor/serve-sim/helper/ws?device=\(id)"
        emuPath = "\(DeviceHub.path)/vendor/serve-emu/ws?device=\(id)&frame-meta=1"
        layer.videoGravity = .resize
    }

    func start() {
        status = .connecting(nil)
        if platform == .ios {
            tasks = [Task { await videoLoop { try await self.simVideo() } }, Task { await simInputLoop() }]
        } else {
            tasks = [Task { await videoLoop { try await self.emuVideo() } }]
        }
    }

    func stop() {
        guard !stopped else { return }
        stopped = true
        for t in tasks { t.cancel() }
        conn?.cancel()
        firstFrame?.cancel()
        emuSocket?.cancel(with: .goingAway, reason: nil)
        simSocket?.cancel(with: .goingAway, reason: nil)
        layer.sampleBufferRenderer.flush(removingDisplayedImage: false, completionHandler: nil)
    }

    /// Gives up for good: Reconnect makes a new stream.
    private func halt(_ message: String) {
        setInput(false)
        if !stopped { status = .error(message) }
        stop()
    }

    private func setInput(_ ready: Bool) {
        if !stopped, ready != input { input = ready }
    }

    private func reportScreen(_ next: DeviceHub.ScreenSize) {
        if !stopped, next != screen { screen = next }
    }

    // MARK: Video

    /// Opens the video again and again until stopped, each attempt with a fresh format.
    private func videoLoop(_ attempt: @escaping @MainActor () async throws -> Void) async {
        var misses = 0
        while !stopped {
            (format, formatKey, needKey, pictured) = (nil, nil, true, false)
            let c = Task { try await attempt() }
            conn = c
            // A dropped or refused connection is tried again below.
            _ = await c.result
            firstFrame?.cancel()
            if stopped { return }
            misses = pictured ? 0 : misses + 1
            // shortcut (stream.ts's): an ended session is told only by attempts that keep bringing nothing.
            if everStreamed, misses >= 5 { return halt(String(localized: "The device's stream ended.")) }
            if status == .streaming { status = .connecting(String(localized: "Reconnecting…")) }
            try? await Task.sleep(for: .seconds(1))
        }
    }

    /// A connection is open: a picture has to come soon after, as the hub's own client gives up on H.264 when none
    /// comes in four seconds.
    private func opened() {
        firstFrame?.cancel()
        firstFrame = Task {
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled, !pictured { halt(String(localized: "No video came from the device. Reconnect to try again.")) }
        }
    }

    private func simVideo() async throws {
        let (bytes, res) = try await Self.session.bytes(for: host.request(videoPath))
        guard (res as? HTTPURLResponse)?.statusCode == 200 else { return }
        opened()
        try await Self.readRecords(bytes) { [weak self] in self?.simRecord($0) }
    }

    /// The whole records of serve-sim's streamed body as they come, read off the main thread.
    private nonisolated static func readRecords(_ bytes: URLSession.AsyncBytes, _ take: @escaping @MainActor (DeviceHub.Record) -> Void) async throws {
        var buf: [UInt8] = []
        for try await b in bytes {
            buf.append(b)
            guard buf.count >= 4 else { continue }
            let length = Int(UInt32(buf[0]) << 24 | UInt32(buf[1]) << 16 | UInt32(buf[2]) << 8 | UInt32(buf[3]))
            guard buf.count >= 4 + length else { continue }
            let (records, rest) = DeviceHub.takeRecords(buf)
            buf = rest
            for r in records { await take(r) }
        }
    }

    private func simRecord(_ r: DeviceHub.Record) {
        guard !stopped else { return }
        switch r.tag {
        case DeviceHub.avccDescription:
            // AVCC frames decode only with the avcC they were cut by.
            guard let sets = DeviceHub.parameterSets(avcC: r.payload), let f = Self.format(sets) else {
                return halt(String(localized: "This device's video can't be decoded."))
            }
            configure(f, key: r.payload)
        case DeviceHub.avccKey, DeviceHub.avccDelta:
            decode(key: r.tag == DeviceHub.avccKey, sample: r.payload)
        case DeviceHub.avccSeed where !pictured:
            seed = UIImage(data: Data(r.payload))
        default: break
        }
    }

    private func emuVideo() async throws {
        let allowed = await probe(emuPath)
        if allowed == false { return halt(String(localized: "Your account can't use this device. An administrator has to allow it.")) }
        guard allowed == true, !Task.isCancelled else { return }
        let ws = Self.session.webSocketTask(with: host.request(emuPath, socket: true))
        emuSocket = ws
        ws.resume()
        setInput(true)
        opened()
        (heard, kicked) = (.now, false)
        // A still Android screen sends little, so a quiet socket is first asked for a keyframe, and only called
        // stalled when that brings nothing either.
        let watch = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                guard let self, self.status == .streaming else { continue }
                let quiet = Date.now.timeIntervalSince(self.heard)
                if quiet < 5 { continue }
                if !self.kicked {
                    self.kicked = true
                    self.sendEmu(["type": "reset-video", "ack": false])
                } else if quiet >= 10 {
                    self.status = .connecting(String(localized: "The device stopped sending video. Reconnecting…"))
                    ws.cancel(with: .goingAway, reason: nil)
                }
            }
        }
        defer {
            watch.cancel()
            ws.cancel(with: .goingAway, reason: nil)
            emuSocket = nil
            setInput(false)
        }
        try await withTaskCancellationHandler {
            while !Task.isCancelled {
                switch try await ws.receive() {
                case .string(let text): emuText(text)
                case .data(let data):
                    (heard, kicked) = (.now, false)
                    emuFrame([UInt8](data))
                @unknown default: break
                }
            }
        } onCancel: {
            ws.cancel(with: .goingAway, reason: nil)
        }
    }

    private func emuFrame(_ data: [UInt8]) {
        guard !stopped else { return }
        let frame = DeviceHub.parseFrame(data)
        let nals = DeviceHub.nalUnits(frame.payload)
        // The header says which frames are keys; without it, a frame with an IDR unit is one.
        let key = frame.key ?? nals.contains { DeviceHub.nalType($0) == DeviceHub.nalIDR }
        // A new SPS is a new size: the format is made again for it.
        if key, let sps = nals.first(where: { DeviceHub.nalType($0) == DeviceHub.nalSPS }), sps != formatKey,
           let pps = nals.first(where: { DeviceHub.nalType($0) == DeviceHub.nalPPS }) {
            guard let f = Self.format(.init(sps: [sps], pps: [pps], nalLength: 4)) else {
                return halt(String(localized: "This device's video can't be decoded."))
            }
            configure(f, key: sps)
            let size = CMVideoFormatDescriptionGetPresentationDimensions(f, usePixelAspectRatio: true, useCleanAperture: true)
            if size.width > 0, size.height > 0 {
                reportScreen(.init(width: size.width, height: size.height, orientation: size.width > size.height ? .landscapeLeft : .portrait))
            }
        }
        decode(key: key, sample: DeviceHub.avccSample(nals))
    }

    private func emuText(_ text: String) {
        guard let message = (try? JSONSerialization.jsonObject(with: Data(text.utf8))) as? [String: Any] else { return }
        if message["type"] as? String == "video-session" {
            // The encoder started again, at a new size: everything until its next keyframe is of no use.
            needKey = true
            if let size = message["size"] as? [String: Any], let w = size["width"] as? Double, let h = size["height"] as? Double, w > 0, h > 0 {
                reportScreen(.init(width: w, height: h, orientation: w > h ? .landscapeLeft : .portrait))
            }
        }
    }

    private func configure(_ f: CMVideoFormatDescription, key: [UInt8]) {
        layer.sampleBufferRenderer.flush()
        (format, formatKey, needKey) = (f, key, true)
    }

    private func decode(key: Bool, sample bytes: [UInt8]) {
        guard let format, !(needKey && !key), !bytes.isEmpty else { return }
        needKey = false
        guard let sample = Self.sample(bytes, format: format) else { return }
        let renderer = layer.sampleBufferRenderer
        if renderer.status == .failed || renderer.requiresFlushToResumeDecoding { return decoderFailed() }
        renderer.enqueue(sample)
        if renderer.status == .failed { return decoderFailed() }
        if !pictured {
            (pictured, seed) = (true, nil)
            firstFrame?.cancel()
        }
        failedSinceFrame = false
        everStreamed = true
        if status != .streaming { status = .streaming }
    }

    private func decoderFailed() {
        layer.sampleBufferRenderer.flush()
        (format, formatKey, needKey) = (nil, nil, true)
        if failedSinceFrame { return halt(String(localized: "This device's video can't be decoded.")) }
        failedSinceFrame = true
        status = .connecting(String(localized: "Video decoder restarted."))
        // serve-emu inlines the SPS in every keyframe, so the format is made again from the next one; serve-sim sends
        // its description only at the start of a stream or on a new size, so its stream is opened again.
        if platform == .android { sendEmu(["type": "reset-video", "ack": false]) } else { conn?.cancel() }
    }

    /// Asks whether a socket path may be opened: the hub says 426 to a plain GET of it, 403 when the account may not.
    private func probe(_ path: String) async -> Bool? {
        guard let (_, res) = try? await Self.session.data(for: host.request(path)), let code = (res as? HTTPURLResponse)?.statusCode else { return nil }
        return code == 426 ? true : code == 403 ? false : nil
    }

    private func simInputLoop() async {
        while !stopped {
            let allowed = await probe(iosInputPath)
            if allowed == false { return halt(String(localized: "Your account can't use this device. An administrator has to allow it.")) }
            if allowed == true, !stopped {
                let ws = Self.session.webSocketTask(with: host.request(iosInputPath, socket: true))
                simSocket = ws
                ws.resume()
                var (admitted, unavailable) = (false, false)
                do {
                    while !stopped {
                        guard case .data(let data) = try await ws.receive(), let tag = data.first else { continue }
                        let body = (try? JSONSerialization.jsonObject(with: data.dropFirst())) as? [String: Any] ?? [:]
                        switch tag {
                        case DeviceHub.wsAdmitted: admitted = true
                        case DeviceHub.wsConfig:
                            unavailable = body["inputUnavailable"] as? Bool == true
                            if let w = body["width"] as? Double, let h = body["height"] as? Double, w > 0, h > 0 {
                                let o = (body["orientation"] as? String).flatMap(DeviceHub.Orientation.init(rawValue:)) ?? .portrait
                                reportScreen(.init(width: w, height: h, orientation: o))
                            }
                        default: break
                        }
                        setInput(admitted && !unavailable)
                    }
                } catch {}
                ws.cancel(with: .goingAway, reason: nil)
                simSocket = nil
                setInput(false)
            }
            try? await Task.sleep(for: .seconds(1))
        }
    }

    // MARK: Input

    private func sendSim(_ tag: UInt8, _ body: [String: AnyHashable]? = nil) {
        guard input, let ws = simSocket else { return }
        ws.send(.data(DeviceHub.tagged(tag, body))) { _ in }
    }

    private func sendEmu(_ message: [String: AnyHashable]) {
        guard let ws = emuSocket, let json = try? JSONSerialization.data(withJSONObject: message) else { return }
        ws.send(.string(String(decoding: json, as: UTF8.self))) { _ in }
    }

    private func sendEmuInput(_ message: [String: AnyHashable]) {
        if input { sendEmu(message) }
    }

    /// A finger on the upright picture as shown, in parts of it: begin, move or end.
    func sendTouch(_ phase: String, _ p: CGPoint) {
        if platform == .ios {
            let at = DeviceHub.turned(screen) ? DeviceHub.rawPoint(screen!.orientation, p) : p
            sendSim(DeviceHub.wsTouch, ["type": phase, "x": Double(at.x), "y": Double(at.y)])
        } else {
            let action = ["begin": "down", "move": "move", "end": "up"][phase] ?? phase
            sendEmuInput(["type": "touch", "action": action, "x": Double(p.x), "y": Double(p.y), "pointerId": 0, "ack": false])
        }
    }

    /// A key by its name (Enter, Backspace, ArrowLeft…), pressed and let go.
    func sendKey(_ name: String) {
        if platform == .ios {
            guard let usage = DeviceHub.hidUsage(name) else { return }
            for type in ["down", "up"] { sendSim(DeviceHub.wsKey, ["type": type, "usage": usage]) }
        } else if let message = DeviceHub.androidKey(.init(key: name, code: name)) {
            sendEmuInput(message)
        }
    }

    /// A hardware keyboard's key, as the web's sendKey: on iOS every key by its HID usage, which UIKit says itself; on
    /// Android those serve-emu takes, its other keys typing through the field. Returns whether it was taken.
    func hardwareKey(_ k: UIKey, down: Bool) -> Bool {
        if platform == .ios {
            let chars = k.characters
            var body: [String: AnyHashable] = ["type": down ? "down" : "up", "usage": k.keyCode.rawValue]
            if chars.unicodeScalars.count == 1 { body["key"] = chars }
            sendSim(DeviceHub.wsKey, body)
            return true
        }
        let name = KeyRow.hidNames[k.keyCode]
            ?? [UIKeyboardHIDUsage.keyboardDeleteOrBackspace: "Backspace", .keyboardReturnOrEnter: "Enter"][k.keyCode]
            ?? k.characters
        let letter = k.charactersIgnoringModifiers.uppercased()
        let f = k.modifierFlags
        guard f.contains(.control) || f.contains(.command) || KeyRow.hidNames[k.keyCode] != nil else { return false }
        guard down else { return true }
        let e = DeviceHub.Key(key: name, code: letter.count == 1 ? "Key\(letter)" : name, shift: f.contains(.shift),
                              alt: f.contains(.alternate), ctrl: f.contains(.control), meta: f.contains(.command))
        if let message = DeviceHub.androidKey(e) { sendEmuInput(message) }
        return true
    }

    /// Text typed or pasted: on iOS as a paste, which any language goes through; on Android in pieces serve-emu keeps.
    func sendText(_ text: String) {
        if platform == .ios {
            pasteID += 1
            let frame = DeviceHub.tagged(DeviceHub.wsPaste, ["requestId": pasteID, "text": text])
            guard frame.count <= DeviceHub.maxPasteBytes, input, let ws = simSocket else { return }
            ws.send(.data(frame)) { _ in }
        } else {
            for chunk in DeviceHub.textChunks(text, max: DeviceHub.maxTextBytes) { sendEmuInput(["type": "text", "text": chunk, "ack": false]) }
        }
    }

    /// home, back or recents.
    func pressButton(_ button: String) {
        if platform == .ios { sendSim(DeviceHub.wsButton, ["button": button]) } else { sendEmuInput(["type": button, "ack": false]) }
    }

    func rotate() {
        if platform == .ios { sendSim(DeviceHub.wsOrientation, ["orientation": (screen?.orientation ?? .portrait).next.rawValue]) }
    }

    // MARK: VideoToolbox

    private static func format(_ sets: DeviceHub.ParameterSets) -> CMVideoFormatDescription? {
        let all = sets.sps + sets.pps
        let buffers = all.map { set -> UnsafeMutablePointer<UInt8> in
            let p = UnsafeMutablePointer<UInt8>.allocate(capacity: max(set.count, 1))
            p.initialize(from: set, count: set.count)
            return p
        }
        defer { for p in buffers { p.deallocate() } }
        let pointers = buffers.map { UnsafePointer($0) }
        let sizes = all.map(\.count)
        var out: CMVideoFormatDescription?
        let status = pointers.withUnsafeBufferPointer { p in
            sizes.withUnsafeBufferPointer { s in
                CMVideoFormatDescriptionCreateFromH264ParameterSets(allocator: kCFAllocatorDefault, parameterSetCount: all.count,
                                                                     parameterSetPointers: p.baseAddress!, parameterSetSizes: s.baseAddress!,
                                                                     nalUnitHeaderLength: Int32(sets.nalLength), formatDescriptionOut: &out)
            }
        }
        return status == noErr ? out : nil
    }

    /// One AVCC sample, shown as soon as it is decoded: serve-sim has no timestamps on the wire.
    private static func sample(_ bytes: [UInt8], format: CMVideoFormatDescription) -> CMSampleBuffer? {
        var block: CMBlockBuffer?
        guard CMBlockBufferCreateWithMemoryBlock(allocator: kCFAllocatorDefault, memoryBlock: nil, blockLength: bytes.count,
                                                 blockAllocator: kCFAllocatorDefault, customBlockSource: nil, offsetToData: 0,
                                                 dataLength: bytes.count, flags: 0, blockBufferOut: &block) == kCMBlockBufferNoErr,
              let block,
              bytes.withUnsafeBytes({ CMBlockBufferReplaceDataBytes(with: $0.baseAddress!, blockBuffer: block, offsetIntoDestination: 0, dataLength: bytes.count) }) == kCMBlockBufferNoErr
        else { return nil }
        var sample: CMSampleBuffer?
        var size = bytes.count
        guard CMSampleBufferCreateReady(allocator: kCFAllocatorDefault, dataBuffer: block, formatDescription: format, sampleCount: 1,
                                        sampleTimingEntryCount: 0, sampleTimingArray: nil, sampleSizeEntryCount: 1, sampleSizeArray: &size,
                                        sampleBufferOut: &sample) == noErr, let sample
        else { return nil }
        if let attachments = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: true), CFArrayGetCount(attachments) > 0 {
            let dict = unsafeBitCast(CFArrayGetValueAtIndex(attachments, 0), to: CFMutableDictionary.self)
            CFDictionarySetValue(dict, Unmanaged.passUnretained(kCMSampleAttachmentKey_DisplayImmediately).toOpaque(),
                                 Unmanaged.passUnretained(kCFBooleanTrue).toOpaque())
        }
        return sample
    }
}

/// The device's picture, fitted to the screen's shape and turned upright, where a finger touches the device, and the
/// keyboard types into it.
private struct DeviceScreen: UIViewRepresentable {
    let stream: DeviceStream?
    let platform: DeviceHub.Platform
    let touch: CGPoint?
    let touchSeq: UInt64?
    let using: Bool

    func makeUIView(context: Context) -> DeviceScreenView { DeviceScreenView() }

    func updateUIView(_ view: DeviceScreenView, context: Context) {
        view.show(stream: stream, platform: platform, screen: stream?.screen, seed: stream?.seed, touch: touch, touchSeq: touchSeq, using: using)
    }
}

private final class DeviceScreenView: UIView {
    /// The fitted frame of the screen's shape, which touches are measured in.
    private let surface = UIView()
    /// The picture, turned upright inside the surface: the decoded video, and the seed before it.
    private let media = UIView()
    private let seedView = UIImageView()
    private let dot = UIView()
    private let catcher = KeyCatcher()
    private var stream: DeviceStream?
    private var platform = DeviceHub.Platform.ios
    private var screen: DeviceHub.ScreenSize?
    private var touch: CGPoint?
    private var touchSeq: UInt64?
    private var using = false
    private var finger: UITouch?

    init() {
        super.init(frame: .zero)
        clipsToBounds = true
        isMultipleTouchEnabled = false
        surface.isAccessibilityElement = true
        surface.accessibilityTraits = .allowsDirectInteraction
        addSubview(surface)
        surface.addSubview(media)
        seedView.contentMode = .scaleToFill
        media.addSubview(seedView)
        dot.backgroundColor = .tintColor
        dot.layer.borderColor = UIColor.systemBackground.cgColor
        dot.layer.borderWidth = 2
        dot.frame.size = CGSize(width: 12, height: 12)
        dot.layer.cornerRadius = 6
        dot.isUserInteractionEnabled = false
        // Shown only a moment each time the agent touches, as a finger lifts.
        dot.alpha = 0
        surface.addSubview(dot)
        catcher.accessibilityLabel = String(localized: "Typing into the device")
        catcher.send = { [weak self] typed in
            guard let stream = self?.stream else { return }
            switch typed {
            case .text(let s): stream.sendText(s)
            case .key(let name): stream.sendKey(name)
            case .composition: break
            }
        }
        catcher.press = { [weak self] key, down in self?.stream?.hardwareKey(key, down: down) ?? false }
        catcher.inputAccessoryView = KeyRow(catcher: catcher, modifiers: false, keys: KeyRow.deviceKeys) { [weak self] name in self?.stream?.sendKey(name) }
        addSubview(catcher)
    }

    required init?(coder: NSCoder) { fatalError() }

    func show(stream: DeviceStream?, platform: DeviceHub.Platform, screen: DeviceHub.ScreenSize?, seed: UIImage?, touch: CGPoint?, touchSeq: UInt64?, using: Bool) {
        if stream !== self.stream {
            self.stream?.layer.removeFromSuperlayer()
            if let stream {
                media.layer.insertSublayer(stream.layer, above: seedView.layer)
                stream.raiseKeyboard = { [weak self] in self?.raiseKeyboard() }
            }
            self.stream = stream
        }
        surface.accessibilityLabel = String(localized: "Device screen")
        if seedView.image !== seed { seedView.image = seed }
        (self.platform, self.screen, self.using) = (platform, screen, using)
        if !using {
            if catcher.isFirstResponder { catcher.resignFirstResponder() }
            if let f = finger { finger = nil; stream?.sendTouch("end", at(f)) }
        }
        // A ring each time the agent touches, so a second touch of the same spot shows too.
        if let touchSeq, touchSeq != self.touchSeq, self.touchSeq != nil, touch != nil { pingSoon = true }
        (self.touch, self.touchSeq) = (touch, touchSeq)
        setNeedsLayout()
    }

    private var pingSoon = false

    override func layoutSubviews() {
        super.layoutSubviews()
        // The largest frame of the screen's shape that fits.
        let aspect = DeviceHub.aspect(platform, screen)
        let frame = AVMakeRect(aspectRatio: CGSize(width: aspect, height: 1), insideRect: bounds)
        surface.frame = frame
        let rotation = DeviceHub.rotation(platform, screen)
        let sideways = abs(rotation) == 90
        media.transform = .identity
        media.bounds = CGRect(origin: .zero, size: sideways ? CGSize(width: frame.height, height: frame.width) : frame.size)
        media.center = CGPoint(x: frame.width / 2, y: frame.height / 2)
        media.transform = CGAffineTransform(rotationAngle: rotation * .pi / 180)
        seedView.frame = media.bounds
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        stream?.layer.frame = media.bounds
        CATransaction.commit()
        dot.isHidden = touch == nil
        if let touch {
            let at = CGPoint(x: touch.x * frame.width, y: touch.y * frame.height)
            if pingSoon {
                pingSoon = false
                dot.layer.removeAllAnimations()
                dot.center = at
                dot.alpha = 1
                UIView.animate(withDuration: 0.3, delay: 0.7) { self.dot.alpha = 0 }
                if !UIAccessibility.isReduceMotionEnabled { ping(at) }
            }
        }
    }

    private func ping(_ at: CGPoint) {
        let ring = CAShapeLayer()
        ring.path = UIBezierPath(ovalIn: CGRect(x: -16, y: -16, width: 32, height: 32)).cgPath
        ring.fillColor = tintColor.withAlphaComponent(0.4).cgColor
        ring.position = at
        surface.layer.insertSublayer(ring, below: dot.layer)
        CATransaction.begin()
        CATransaction.setCompletionBlock { ring.removeFromSuperlayer() }
        let grow = CABasicAnimation(keyPath: "transform.scale")
        (grow.fromValue, grow.toValue) = (1, 2)
        let fade = CABasicAnimation(keyPath: "opacity")
        (fade.fromValue, fade.toValue) = (1, 0)
        let both = CAAnimationGroup()
        (both.animations, both.duration, both.repeatCount) = ([grow, fade], 0.6, 1)
        ring.opacity = 0
        ring.add(both, forKey: "ping")
        CATransaction.commit()
    }

    /// Where a touch is on the picture as shown, in parts of it.
    private func at(_ t: UITouch) -> CGPoint {
        let p = t.location(in: surface)
        let size = surface.bounds.size
        guard size.width > 0, size.height > 0 else { return .zero }
        return CGPoint(x: min(1, max(0, p.x / size.width)), y: min(1, max(0, p.y / size.height)))
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard finger == nil, let t = touches.first, surface.frame.contains(t.location(in: self)) else { return super.touchesBegan(touches, with: event) }
        guard using else {
            // Felt, with the bar saying who has it: the touch went nowhere.
            UINotificationFeedbackGenerator().notificationOccurred(.warning)
            return
        }
        finger = t
        stream?.sendTouch("begin", at(t))
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard let f = finger, touches.contains(f) else { return super.touchesMoved(touches, with: event) }
        stream?.sendTouch("move", at(f))
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard let f = finger, touches.contains(f) else { return super.touchesEnded(touches, with: event) }
        finger = nil
        stream?.sendTouch("end", at(f))
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
        touchesEnded(touches, with: event)
    }

    private func raiseKeyboard() {
        guard using else { return }
        catcher.frame = CGRect(x: bounds.midX, y: bounds.midY, width: 1, height: 20)
        catcher.reset()
        catcher.becomeFirstResponder()
    }
}
