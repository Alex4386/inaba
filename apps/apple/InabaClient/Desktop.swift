import AppKit
import ApplicationServices
import Carbon.HIToolbox
import InabaBridge
import CoreGraphics
import CoreMedia
import CoreVideo
import Foundation
import ImageIO
import ScreenCaptureKit
import SwiftProtobuf
import UniformTypeIdentifiers

// The desktop the app offers the host: ScreenCaptureKit for the picture, CGEvent for input.
// The host calls in from its own threads; each call is answered with inaba_desktop_reply,
// at once or once ScreenCaptureKit answers.

func reply(_ call: UInt64, _ data: Data = Data(), error: String? = nil) {
    data.withUnsafeBytes { raw in
        let p = raw.bindMemory(to: UInt8.self).baseAddress
        if let error { error.withCString { inaba_desktop_reply(call, p, data.count, $0) } }
        else { inaba_desktop_reply(call, p, data.count, nil) }
    }
}

struct Display {
    let id: CGDirectDisplayID
    let pointBounds: CGRect
    let pixelWidth: Int, pixelHeight: Int
    var scale: Double { Double(pixelWidth) / pointBounds.width }
}

func displays() -> [Display] {
    var ids = [CGDirectDisplayID](repeating: 0, count: 16)
    var n: UInt32 = 0
    // Online, not only active: a display that is asleep is still one to wake and use.
    guard CGGetOnlineDisplayList(16, &ids, &n) == .success else { return [] }
    return ids.prefix(Int(n)).map { id in
        let mode = CGDisplayCopyDisplayMode(id)
        return Display(id: id, pointBounds: CGDisplayBounds(id), pixelWidth: mode?.pixelWidth ?? Int(CGDisplayPixelsWide(id)), pixelHeight: mode?.pixelHeight ?? Int(CGDisplayPixelsHigh(id)))
    }
}

func displaysMessage() -> Data {
    var out = Inaba_V1_DesktopDisplays()
    out.displays = displays().map { d in
        var m = Inaba_V1_DesktopDisplay()
        m.id = d.id
        m.name = CGDisplayIsBuiltin(d.id) != 0 ? "Built-in display" : "Display \(d.id)"
        m.width = UInt32(d.pixelWidth)
        m.height = UInt32(d.pixelHeight)
        m.scale = d.scale
        m.x = Int32(d.pointBounds.origin.x * d.scale)
        m.y = Int32(d.pointBounds.origin.y * d.scale)
        m.primary = CGDisplayIsMain(d.id) != 0
        return m
    }
    return (try? out.serializedData()) ?? Data()
}

func permissionsMessage() -> Data {
    let capture = CGPreflightScreenCaptureAccess(), input = AXIsProcessTrusted()
    var m = Inaba_V1_DesktopPermissions()
    m.capture = capture ? .granted : .denied
    m.input = input ? .granted : .denied
    if !capture || !input {
        m.hint = "Allow Inaba in System Settings › Privacy & Security › \(capture ? "" : "Screen & System Audio Recording")\(!capture && !input ? " and " : "")\(input ? "" : Access.inputPane)."
    }
    return (try? m.serializedData()) ?? Data()
}

// The size a capture is scaled to: the display's, or smaller with the longest side at most.
func scaled(_ d: Display, _ maxDimension: Int) -> (Int, Int) {
    let long = max(d.pixelWidth, d.pixelHeight)
    guard maxDimension > 0, long > maxDimension else { return (d.pixelWidth, d.pixelHeight) }
    let k = Double(maxDimension) / Double(long)
    return (Int(Double(d.pixelWidth) * k) & ~1, Int(Double(d.pixelHeight) * k) & ~1)
}

func filter(for id: CGDirectDisplayID) async throws -> SCContentFilter {
    let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
    guard let display = content.displays.first(where: { $0.displayID == id }) else { throw DesktopError("no display \(id)") }
    return SCContentFilter(display: display, excludingWindows: [])
}

struct DesktopError: Error, CustomStringConvertible {
    let description: String
    init(_ d: String) { description = d }
}

final class Desktop: NSObject, SCStreamOutput, SCStreamDelegate {
    /// Frames made up here instead of captured, to measure the host's side alone.
    var synthetic = false
    private let lock = NSLock()
    private var streams: [CGDirectDisplayID: SCStream] = [:]
    /// What the host asked of each display it captures, to start it again when macOS ends it.
    private var wanted: [CGDirectDisplayID: Inaba_V1_DesktopCaptureStart] = [:]
    /// Made here, on the main thread, as the keyboard layout is read there.
    private let layout = KeyLayout()
    /// The pointer of displays captured with it apart.
    private let pointers = PointerFollower()

    override init() {
        super.init()
        DistributedNotificationCenter.default().addObserver(forName: .init("com.apple.screenIsUnlocked"), object: nil, queue: nil) { [weak self] _ in
            self?.restartAll()
        }
    }
    private let queue = DispatchQueue(label: "inaba.capture", qos: .userInteractive)

    func handle(call: UInt64, op: Int32, request: Data) {
        do {
            // The numbers are libinaba.h's INABA_OP_ values.
            switch op {
            case Int32(INABA_OP_DISPLAYS): reply(call, displaysMessage())
            case Int32(INABA_OP_PERMISSIONS): reply(call, permissionsMessage())
            case Int32(INABA_OP_SCREENSHOT): screenshot(call, try Inaba_V1_DesktopScreenshot(serializedBytes: request))
            case Int32(INABA_OP_CAPTURE_START): start(call, try Inaba_V1_DesktopCaptureStart(serializedBytes: request))
            case Int32(INABA_OP_CAPTURE_STOP): stop(try Inaba_V1_DesktopCaptureStop(serializedBytes: request).displayID); reply(call)
            case Int32(INABA_OP_INPUT): try input(try Inaba_V1_DesktopInput(serializedBytes: request)); reply(call)
            case Int32(INABA_OP_POINTER): reply(call, try pointer(try Inaba_V1_DesktopPointer(serializedBytes: request).displayID))
            default: reply(call, error: "no operation \(op)")
            }
        } catch {
            reply(call, error: "\(error)")
        }
    }

    private func screenshot(_ call: UInt64, _ req: Inaba_V1_DesktopScreenshot) {
        let id = req.displayID
        guard let d = displays().first(where: { $0.id == id }) else { return reply(call, error: "no display \(id)") }
        Task {
            do {
                let config = SCStreamConfiguration()
                (config.width, config.height) = scaled(d, Int(req.maxDimension))
                config.showsCursor = true
                let image = try await SCScreenshotManager.captureImage(contentFilter: try await filter(for: id), configuration: config)
                let jpeg = NSMutableData()
                guard let dest = CGImageDestinationCreateWithData(jpeg, UTType.jpeg.identifier as CFString, 1, nil) else { throw DesktopError("could not encode") }
                CGImageDestinationAddImage(dest, image, [kCGImageDestinationLossyCompressionQuality: 0.8] as CFDictionary)
                CGImageDestinationFinalize(dest)
                var f = Inaba_V1_DesktopFrame()
                f.displayID = id
                f.width = UInt32(image.width)
                f.height = UInt32(image.height)
                f.format = .jpeg
                f.data = jpeg as Data
                f.timestampNs = clock_gettime_nsec_np(CLOCK_UPTIME_RAW)
                reply(call, try f.serializedData())
            } catch {
                reply(call, error: "\(error.localizedDescription)")
            }
        }
    }

    private func start(_ call: UInt64, _ req: Inaba_V1_DesktopCaptureStart) {
        let id = req.displayID
        guard let d = displays().first(where: { $0.id == id }) else { return reply(call, error: "no display \(id)") }
        if synthetic {
            let (width, height) = scaled(d, Int(req.maxDimension))
            startSynthetic(id, width, height, max(1, min(Int(req.maxFps == 0 ? 30 : req.maxFps), 120)))
            return reply(call)
        }
        lock.withLock { wanted[id] = req }
        if req.cursorApart { pointers.follow(id) }
        Task {
            do {
                try await open(req)
                reply(call)
            } catch {
                lock.withLock { wanted[id] = nil }
                pointers.stop(id)
                reply(call, error: "\(error.localizedDescription)")
            }
        }
    }

    /// Starts the display's stream as the host asked, in place of any it had.
    private func open(_ req: Inaba_V1_DesktopCaptureStart) async throws {
        let id = req.displayID
        guard let d = displays().first(where: { $0.id == id }) else { throw DesktopError("no display \(id)") }
        let config = SCStreamConfiguration()
        (config.width, config.height) = scaled(d, Int(req.maxDimension))
        config.pixelFormat = kCVPixelFormatType_32BGRA
        config.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(max(1, min(Int(req.maxFps == 0 ? 30 : req.maxFps), 120))))
        // Apart, the host is handed the pointer by PointerFollower, and viewers draw it in its own shape.
        config.showsCursor = req.showCursor && !req.cursorApart
        config.queueDepth = 4
        let stream = SCStream(filter: try await filter(for: id), configuration: config, delegate: self)
        try stream.addStreamOutput(self, type: .screen, sampleHandlerQueue: queue)
        try await stream.startCapture()
        let (keep, old) = lock.withLock { () -> (Bool, SCStream?) in
            guard wanted[id] != nil else { return (false, nil) }
            defer { streams[id] = stream }
            return (true, streams[id])
        }
        if let old { try? await old.stopCapture() }
        if !keep { try? await stream.stopCapture() } // stopped while it started
    }

    func stop(_ id: CGDirectDisplayID) {
        lock.lock()
        wanted[id] = nil
        let stream = streams.removeValue(forKey: id), synthetic = synthetics.removeValue(forKey: id)
        lock.unlock()
        pointers.stop(id)
        synthetic?.cancel()
        if let stream { Task { try? await stream.stopCapture() } }
    }

    /// macOS ends a stream on its own, when the screen locks or the display sleeps or changes,
    /// and says so only here: the host still wants its frames, so it starts again.
    func stream(_ stream: SCStream, didStopWithError error: Error) {
        let id = lock.withLock { () -> CGDirectDisplayID? in
            guard let id = streams.first(where: { $0.value === stream })?.key else { return nil }
            streams[id] = nil
            return id
        }
        if let id { revive(id) }
    }

    /// Tries to start the display's stream every few seconds while the host wants it and it has none:
    /// while the screen is locked, it cannot.
    private func revive(_ id: CGDirectDisplayID) {
        Task {
            while let req = lock.withLock({ wanted[id] }), lock.withLock({ streams[id] }) == nil {
                if (try? await open(req)) != nil { return }
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    /// Unlocked, every stream starts afresh: one macOS kept may give no frames after the lock.
    private func restartAll() {
        let old = lock.withLock { () -> [CGDirectDisplayID: SCStream] in
            defer { streams = [:] }
            return streams
        }
        for (id, stream) in old {
            Task {
                try? await stream.stopCapture()
                revive(id)
            }
        }
    }

    // Called on the capture queue, a thread of GCD's, for each frame.
    func stream(_ stream: SCStream, didOutputSampleBuffer sample: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .screen, sample.isValid, let pixels = sample.imageBuffer else { return }
        // Frames that did not change say so in their attachments; only complete ones carry a picture.
        if let attachments = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
           let raw = attachments.first?[.status] as? Int, SCFrameStatus(rawValue: raw) != .complete { return }
        lock.lock()
        let id = streams.first(where: { $0.value === stream })?.key
        lock.unlock()
        guard let id else { return }
        CVPixelBufferLockBaseAddress(pixels, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(pixels, .readOnly) }
        let stride = CVPixelBufferGetBytesPerRow(pixels), height = CVPixelBufferGetHeight(pixels)
        guard let base = CVPixelBufferGetBaseAddress(pixels) else { return }
        Stats.shared.frame(bytes: stride * height)
        inaba_desktop_frame(id, base.assumingMemoryBound(to: UInt8.self), stride * height, UInt32(CVPixelBufferGetWidth(pixels)), UInt32(height), UInt32(stride), UInt64(sample.presentationTimeStamp.seconds * 1e9))
    }

    private var synthetics: [CGDirectDisplayID: Thread] = [:]

    // A thread of its own at a steady rate: a dispatch timer in a process with no window is
    // coalesced to a fraction of the rate asked for.
    private func startSynthetic(_ id: CGDirectDisplayID, _ width: Int, _ height: Int, _ fps: Int) {
        let stride = width * 4
        let thread = Thread {
            let buffer = UnsafeMutablePointer<UInt8>.allocate(capacity: stride * height)
            defer { buffer.deallocate() }
            buffer.initialize(repeating: 0x80, count: stride * height)
            let period = 1_000_000_000 / UInt64(fps)
            var next = clock_gettime_nsec_np(CLOCK_UPTIME_RAW)
            var n: UInt8 = 0
            while !Thread.current.isCancelled {
                n &+= 1
                buffer.update(repeating: n, count: stride) // one row changes, so frames differ
                Stats.shared.frame(bytes: stride * height)
                inaba_desktop_frame(id, buffer, stride * height, UInt32(width), UInt32(height), UInt32(stride), clock_gettime_nsec_np(CLOCK_UPTIME_RAW))
                next += period
                let now = clock_gettime_nsec_np(CLOCK_UPTIME_RAW)
                if next > now { usleep(UInt32((next - now) / 1000)) } else { next = now }
            }
        }
        thread.qualityOfService = .userInteractive
        lock.withLock { synthetics[id] = thread }
        thread.start()
    }

    // MARK: input

    private func point(_ display: CGDirectDisplayID, _ x: Double, _ y: Double) throws -> CGPoint {
        guard let d = displays().first(where: { $0.id == display }) ?? displays().first(where: { CGDisplayIsMain($0.id) != 0 }) else { throw DesktopError("no display \(display)") }
        return CGPoint(x: d.pointBounds.origin.x + x / d.scale, y: d.pointBounds.origin.y + y / d.scale)
    }

    /// Where the pointer is, in the display's pixels from its top left: the inverse of point.
    private func pointer(_ display: CGDirectDisplayID) throws -> Data {
        guard let d = displays().first(where: { $0.id == display }) ?? displays().first(where: { CGDisplayIsMain($0.id) != 0 }) else { throw DesktopError("no display \(display)") }
        let at = CGEvent(source: nil)?.location ?? .zero
        var p = Inaba_V1_DesktopPointer()
        p.displayID = d.id
        p.x = (at.x - d.pointBounds.origin.x) * d.scale
        p.y = (at.y - d.pointBounds.origin.y) * d.scale
        return try p.serializedData()
    }

    /// Modifiers pressed as keys and not let go yet, as desktop_hold_key does: apps read a key's
    /// modifiers from its event's flags, not from the keys down, so each key event carries them.
    private var heldFlags: CGEventFlags = []

    private func input(_ req: Inaba_V1_DesktopInput) throws {
        guard AXIsProcessTrusted() else { throw DesktopError("Inaba is not allowed to control the computer: allow it under \(Access.inputPane)") }
        let display = req.displayID
        let src = CGEventSource(stateID: .hidSystemState)
        func post(_ e: CGEvent?) { e?.post(tap: .cghidEventTap) }
        func mouse(_ type: CGEventType, _ at: CGPoint, _ button: CGMouseButton, clicks: Int64 = 1, flags: CGEventFlags = []) {
            let e = CGEvent(mouseEventSource: src, mouseType: type, mouseCursorPosition: at, mouseButton: button)
            e?.setIntegerValueField(.mouseEventClickState, value: clicks)
            // With the modifiers held as keys too, as a drag or scroll with shift held.
            let all = flags.union(lock.withLock { heldFlags })
            if !all.isEmpty { e?.flags = all }
            post(e)
        }
        func button(_ b: Inaba_V1_DesktopButton) -> (CGMouseButton, CGEventType, CGEventType, CGEventType) {
            switch b {
            case .right: return (.right, .rightMouseDown, .rightMouseUp, .rightMouseDragged)
            case .middle: return (.center, .otherMouseDown, .otherMouseUp, .otherMouseDragged)
            default: return (.left, .leftMouseDown, .leftMouseUp, .leftMouseDragged)
            }
        }
        switch req.event {
        case .move(let m):
            // A move while the left button is held (pressed alone, below) is a drag, which apps see only as one.
            let held = CGEventSource.buttonState(.combinedSessionState, button: .left)
            mouse(held ? .leftMouseDragged : .mouseMoved, try point(display, m.x, m.y), .left)
        case .click(let c) where c.action != .press:
            // Down or up alone, where the pointer is.
            let at = CGEvent(source: nil)?.location ?? .zero
            let (b, down, up, _) = button(c.button)
            mouse(c.action == .down ? down : up, at, b)
        case .click(let c):
            let at = try point(display, c.x, c.y)
            let (b, down, up, _) = button(c.button)
            let flags = modifiers(c.modifiers)
            mouse(.mouseMoved, at, b)
            for n in 1...max(1, Int64(c.count)) {
                mouse(down, at, b, clicks: n, flags: flags)
                mouse(up, at, b, clicks: n, flags: flags)
            }
        case .drag(let d):
            let from = try point(display, d.fromX, d.fromY), to = try point(display, d.toX, d.toY)
            let (b, down, up, drag) = button(d.button)
            mouse(.mouseMoved, from, b)
            mouse(down, from, b)
            for k in 1...10 {
                let t = Double(k) / 10
                mouse(drag, CGPoint(x: from.x + (to.x - from.x) * t, y: from.y + (to.y - from.y) * t), b)
                usleep(8_000)
            }
            mouse(up, to, b)
        case .key(let k):
            try key(k.key, modifiers(k.modifiers), action: k.action, src)
        case .type(let t):
            type(t.text, src)
        case .scroll(let s):
            mouse(.mouseMoved, try point(display, s.x, s.y), .left)
            let e = CGEvent(scrollWheelEvent2Source: src, units: .line, wheelCount: 2, wheel1: Int32(-s.dy), wheel2: Int32(-s.dx), wheel3: 0)
            let held = lock.withLock { heldFlags }
            if !held.isEmpty { e?.flags = held }
            post(e)
        case nil:
            throw DesktopError("no input given")
        }
    }

    private func modifiers(_ names: [String]) -> CGEventFlags {
        var f: CGEventFlags = []
        for n in names {
            switch n.lowercased() {
            case "shift": f.insert(.maskShift)
            case "control", "ctrl": f.insert(.maskControl)
            case "alt", "option": f.insert(.maskAlternate)
            case "meta", "command", "cmd": f.insert(.maskCommand)
            default: break
            }
        }
        return f
    }

    private static let named: [String: CGKeyCode] = [
        "Enter": 0x24, "Return": 0x24, "Tab": 0x30, "Space": 0x31, "Backspace": 0x33, "Escape": 0x35, "Delete": 0x75,
        "ArrowLeft": 0x7B, "ArrowRight": 0x7C, "ArrowDown": 0x7D, "ArrowUp": 0x7E, "Home": 0x73, "End": 0x77, "PageUp": 0x74, "PageDown": 0x79,
        "F1": 0x7A, "F2": 0x78, "F3": 0x63, "F4": 0x76, "F5": 0x60, "F6": 0x61, "F7": 0x62, "F8": 0x64, "F9": 0x65, "F10": 0x6D, "F11": 0x67, "F12": 0x6F,
        "Shift": 0x38, "Control": 0x3B, "Alt": 0x3A, "Meta": 0x37,
    ]
    private func key(_ name: String, _ given: CGEventFlags, action: Inaba_V1_DesktopKey.Action, _ src: CGEventSource?) throws {
        let flags = given.union(lock.withLock { heldFlags })
        let code: CGKeyCode
        if let c = Self.named[name] { code = c }
        else if name.count == 1, let c = layout.code(Character(name.lowercased()), flags) { code = c }
        else if name.count == 1 && flags.isEmpty { return type(name, src) }
        else { throw DesktopError("no key \(name)") }
        for down in action == .down ? [true] : action == .up ? [false] : [true, false] {
            let e = CGEvent(keyboardEventSource: src, virtualKey: code, keyDown: down)
            // A modifier pressed as a key carries its own flag while it is down, and on the keys after it.
            let own = modifiers([name])
            if !own.isEmpty { lock.withLock { if down { heldFlags.formUnion(own) } else { heldFlags.subtract(own) } } }
            e?.flags = given.union(lock.withLock { heldFlags })
            e?.post(tap: .cghidEventTap)
        }
    }

    // Text as it is, whatever the keyboard layout, a few characters an event.
    private func type(_ text: String, _ src: CGEventSource?) {
        let units = Array(text.utf16)
        var i = 0
        while i < units.count {
            let chunk = Array(units[i..<min(i + 16, units.count)])
            for down in [true, false] {
                let e = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: down)
                e?.keyboardSetUnicodeString(stringLength: chunk.count, unicodeString: chunk)
                e?.post(tap: .cghidEventTap)
            }
            i += chunk.count
            usleep(4_000)
        }
    }
}

/// The pointer of the displays captured with it apart (cursor_apart), handed to the host with inaba_desktop_cursor as it
/// changes: ScreenCaptureKit sends a frame only when the picture changes, and with the pointer left out of the picture,
/// its moves alone would show nothing. Its image is NSCursor.currentSystem's, drawn at the display's scale, and its CSS
/// keyword the one of the standard cursor it looks like. Read on the main thread, as AppKit's cursors are.
final class PointerFollower {
    private struct Followed {
        let timer: DispatchSourceTimer
        /// The display, looked up again each second, as its mode may change; ticks counts to that.
        var display: Display?
        var ticks = 0
        /// A hash of the image's pixels and hot spot, to tell when it changes; its serial, PNG and hot spot; the serial
        /// whose image was sent.
        var look: Int?
        var serial: UInt64 = 0, sentSerial: UInt64 = 0
        var png = Data(), hotX: UInt32 = 0, hotY: UInt32 = 0, css = ""
        /// What was sent last, without its image, so an unchanged pointer is not sent again.
        var last: Inaba_V1_DesktopCursor?
    }
    private var followed: [CGDirectDisplayID: Followed] = [:]
    private var serials: UInt64 = 0

    func follow(_ id: CGDirectDisplayID) {
        DispatchQueue.main.async { [self] in
            guard followed[id] == nil else { return }
            let timer = DispatchSource.makeTimerSource(queue: .main)
            timer.schedule(deadline: .now(), repeating: .milliseconds(33), leeway: .milliseconds(5))
            timer.setEventHandler { [weak self] in self?.tick(id) }
            followed[id] = Followed(timer: timer)
            timer.resume()
        }
    }

    func stop(_ id: CGDirectDisplayID) {
        DispatchQueue.main.async { [self] in followed.removeValue(forKey: id)?.timer.cancel() }
    }

    private func tick(_ id: CGDirectDisplayID) {
        guard var f = followed[id] else { return }
        defer { followed[id] = f }
        if f.display == nil || f.ticks % 30 == 0 { f.display = displays().first(where: { $0.id == id }) }
        f.ticks &+= 1
        guard let d = f.display else { return }
        let cursor = NSCursor.currentSystem ?? NSCursor.arrow
        // Hashing the pixels is cheap each tick; the PNG and the keyword are made only when they change.
        let look = Self.look(cursor)
        if look != f.look, let drawn = Self.png(cursor, scale: d.scale) {
            serials += 1
            (f.look, f.serial, f.png, f.hotX, f.hotY, f.css) = (look, serials, drawn.png, drawn.hotX, drawn.hotY, Self.keyword(cursor))
        }
        let at = CGEvent(source: nil)?.location ?? .zero
        var m = Inaba_V1_DesktopCursor()
        (m.serial, m.hotX, m.hotY, m.css) = (f.serial, f.hotX, f.hotY, f.css)
        m.x = (at.x - d.pointBounds.origin.x) * d.scale
        m.y = (at.y - d.pointBounds.origin.y) * d.scale
        m.visible = d.pointBounds.contains(at)
        guard f.serial > 0, m != f.last else { return }
        f.last = m
        if f.sentSerial != f.serial { m.image = f.png }
        if let data = try? m.serializedData() {
            data.withUnsafeBytes { raw in inaba_desktop_cursor(id, raw.bindMemory(to: UInt8.self).baseAddress, data.count) }
            f.sentSerial = f.serial
        }
    }

    /// A hash of the pointer's hot spot, size and pixels. Data's own hash reads only its first bytes, so the bytes are
    /// hashed as they are.
    private static func look(_ cursor: NSCursor) -> Int {
        var hasher = Hasher()
        hasher.combine(cursor.hotSpot.x)
        hasher.combine(cursor.hotSpot.y)
        hasher.combine(cursor.image.size.width)
        hasher.combine(cursor.image.size.height)
        if let pixels = cursor.image.cgImage(forProposedRect: nil, context: nil, hints: nil)?.dataProvider?.data {
            (pixels as Data).withUnsafeBytes { hasher.combine(bytes: $0) }
        }
        return hasher.finalize()
    }

    /// The pointer's image at the display's scale, PNG, and its hot spot in its pixels.
    private static func png(_ cursor: NSCursor, scale: Double) -> (png: Data, hotX: UInt32, hotY: UInt32)? {
        let size = cursor.image.size
        let w = Int((size.width * scale).rounded()), h = Int((size.height * scale).rounded())
        guard w > 0, h > 0, w <= 512, h <= 512,
              let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: w, pixelsHigh: h, bitsPerSample: 8, samplesPerPixel: 4,
                                         hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)
        else { return nil }
        rep.size = size
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        cursor.image.draw(in: NSRect(origin: .zero, size: size))
        NSGraphicsContext.restoreGraphicsState()
        guard let data = rep.representation(using: .png, properties: [:]) else { return nil }
        // NSCursor's hot spot is in points from the image's top left.
        return (data, UInt32(max(0, cursor.hotSpot.x * scale)), UInt32(max(0, cursor.hotSpot.y * scale)))
    }

    /// The CSS keyword of the standard cursor the pointer looks like, or "" for an app's own. currentSystem is a new
    /// image from the window server's pixels, never the standard cursor's own object or bytes, so the two are compared as
    /// they look: the hot spot where it is in the image, and the image drawn small, the nearest close enough.
    private static func keyword(_ cursor: NSCursor) -> String {
        let size = cursor.image.size
        guard size.width > 0, size.height > 0 else { return "" }
        let hot = CGPoint(x: cursor.hotSpot.x / size.width, y: cursor.hotSpot.y / size.height), shape = fingerprint(cursor.image)
        var best = "", least = Int.max
        for k in known where abs(k.hot.x - hot.x) < 0.08 && abs(k.hot.y - hot.y) < 0.08 && k.shape.count == shape.count {
            let diff = zip(k.shape, shape).reduce(0) { $0 + abs(Int($1.0) - Int($1.1)) }
            if diff < least { (best, least) = (k.css, diff) }
        }
        // On average within 12 of 255 a channel: the same shape, drawn at another size or smoothed otherwise.
        return !shape.isEmpty && least < shape.count * 12 ? best : ""
    }

    /// The image drawn into 16 by 16 pixels, RGBA.
    private static func fingerprint(_ image: NSImage) -> [UInt8] {
        let n = 16
        guard let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: n, pixelsHigh: n, bitsPerSample: 8, samplesPerPixel: 4,
                                         hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: n * 4, bitsPerPixel: 32),
              let context = NSGraphicsContext(bitmapImageRep: rep)
        else { return [] }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        image.draw(in: NSRect(x: 0, y: 0, width: n, height: n))
        NSGraphicsContext.restoreGraphicsState()
        guard let pixels = rep.bitmapData else { return [] }
        return Array(UnsafeBufferPointer(start: pixels, count: n * n * 4))
    }

    /// The standard cursors, as the CSS keyword each is, with their hot spot as a share of their size and how they look.
    private static let known: [(css: String, hot: CGPoint, shape: [UInt8])] = {
        let pairs: [(NSCursor, String)] = [
            (.arrow, "default"), (.iBeam, "text"), (.pointingHand, "pointer"), (.crosshair, "crosshair"), (.openHand, "grab"),
            (.closedHand, "grabbing"), (.resizeLeftRight, "ew-resize"), (.resizeUpDown, "ns-resize"), (.operationNotAllowed, "not-allowed"),
            (.contextualMenu, "context-menu"), (.dragCopy, "copy"), (.dragLink, "alias"), (.iBeamCursorForVerticalLayout, "vertical-text"),
        ]
        return pairs.compactMap { pair -> (css: String, hot: CGPoint, shape: [UInt8])? in
            let (cursor, css) = pair
            let size = cursor.image.size
            guard size.width > 0, size.height > 0 else { return nil }
            return (css: css, hot: CGPoint(x: cursor.hotSpot.x / size.width, y: cursor.hotSpot.y / size.height), shape: fingerprint(cursor.image))
        }
    }()
}

/// The key that types each character in the keyboard layout chosen now, so a shortcut such as ⌘Z is
/// the one its letter names on AZERTY or Dvorak too. macOS reads layouts on the main thread only:
/// the tables are made there, when the layout changes, and read from the host's threads.
final class KeyLayout {
    private let lock = NSLock()
    private var plain: [Character: CGKeyCode] = [:]
    /// With ⌘ held, where a layout such as Dvorak – QWERTY ⌘ types other letters.
    private var command: [Character: CGKeyCode] = [:]
    /// With Shift or Option held, where AZERTY has its digits and German its brackets.
    private var shifted: [Character: CGKeyCode] = [:]
    private var observer: NSObjectProtocol?

    init() {
        rebuild()
        observer = DistributedNotificationCenter.default().addObserver(
            forName: Notification.Name(kTISNotifySelectedKeyboardInputSourceChanged as String), object: nil, queue: .main
        ) { [weak self] _ in self?.rebuild() }
    }

    func code(_ c: Character, _ flags: CGEventFlags) -> CGKeyCode? {
        lock.lock()
        defer { lock.unlock() }
        let found = flags.contains(.maskCommand) ? command[c] ?? plain[c] : plain[c]
        // In a shortcut such as ⌘1 on AZERTY only the key matters, so a character typed with Shift or Option
        // still names its key; without a modifier it is typed as text instead, as pressing the key bare types another.
        return found ?? (flags.isEmpty ? nil : shifted[c])
    }

    private func rebuild() {
        let p = Self.table(modifiers: 0), c = Self.table(modifiers: UInt32(cmdKey >> 8) & 0xFF)
        let s = Self.table(modifiers: UInt32(shiftKey >> 8) & 0xFF)
            .merging(Self.table(modifiers: UInt32(optionKey >> 8) & 0xFF)) { shift, _ in shift }
        lock.lock()
        (plain, command, shifted) = (p, c, s)
        lock.unlock()
    }

    private static func table(modifiers: UInt32) -> [Character: CGKeyCode] {
        // An input method (Japanese, Korean) may carry no layout of its own: the one it types with is the ASCII-capable one.
        let data = [TISCopyCurrentKeyboardLayoutInputSource, TISCopyCurrentASCIICapableKeyboardLayoutInputSource].lazy
            .compactMap { $0()?.takeRetainedValue() }
            .compactMap { TISGetInputSourceProperty($0, kTISPropertyUnicodeKeyLayoutData) }
            .map { Unmanaged<CFData>.fromOpaque($0).takeUnretainedValue() as Data }
            .first
        guard let data else { return [:] }
        var out: [Character: CGKeyCode] = [:]
        data.withUnsafeBytes { raw in
            guard let layout = raw.bindMemory(to: UCKeyboardLayout.self).baseAddress else { return }
            // Highest first, so where two keys type the same character the main block's wins over the keypad's.
            for code in (0..<128 as Range<UInt16>).reversed() {
                var dead: UInt32 = 0, length = 0
                var chars = [UniChar](repeating: 0, count: 4)
                let status = UCKeyTranslate(layout, code, UInt16(kUCKeyActionDown), modifiers, UInt32(LMGetKbdType()),
                                            OptionBits(kUCKeyTranslateNoDeadKeysMask), &dead, chars.count, &length, &chars)
                if status == noErr, length == 1, let ch = String(utf16CodeUnits: chars, count: 1).first { out[ch] = CGKeyCode(code) }
            }
        }
        return out
    }
}

/// Frames handed to the host, for the harness's report.
final class Stats {
    static let shared = Stats()
    private let lock = NSLock()
    private(set) var frames = 0, bytes = 0
    func frame(bytes n: Int) { lock.lock(); frames += 1; bytes += n; lock.unlock() }
    func read() -> (Int, Int) { lock.lock(); defer { lock.unlock() }; return (frames, bytes) }
}
