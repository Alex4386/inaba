import ApplicationServices
import CInaba
import Foundation

// InabaHarness: the smallest app shell around libinaba.
//
//   InabaHarness check [--request]     what this binary may do; --request asks the system
//   InabaHarness run --data DIR [--listen ADDR] [--server URL] [--mcp-bridge PATH] [--synthetic]
//   InabaHarness stress                calls the library from many threads at once
//
// TCC grants Screen Recording and Accessibility to the app the process is attributed to: run
// from a terminal, that is the terminal; run as an app bundle (make-app.sh), the bundle.

let desktop = Desktop()
setvbuf(stdout, nil, _IOLBF, 0)

func message(_ p: UnsafePointer<UInt8>?, _ n: Int) -> ProtoMessage {
    ProtoMessage(p.map { Data(bytes: $0, count: n) } ?? Data())
}

/// A library call's answer, or what went wrong.
func answer(_ call: (UnsafeMutablePointer<UnsafeMutablePointer<UInt8>?>, UnsafeMutablePointer<Int>) -> Int32) -> Result<ProtoMessage, HarnessError> {
    var out: UnsafeMutablePointer<UInt8>? = nil
    var n = 0
    let code = call(&out, &n)
    defer { inaba_free(out) }
    let m = message(out, n)
    return code == 0 ? .success(m) : .failure(HarnessError(m.string(1)))
}

let states = ["stopped", "starting", "running", "failed", "restart"]

func installCallbacks() {
    inaba_set_log({ _, p, n in
        let m = message(p, n)
        print("log \(m.string(1)) \(m.string(2))")
    }, nil)
    inaba_set_state({ _, p, n in
        let m = message(p, n)
        let state = Int(m.uint(1))
        print("state \(state < states.count ? states[state] : "\(state)") connected=\(m.uint(2) != 0)\(m.string(3).isEmpty ? "" : " error=\(m.string(3))")")
    }, nil)
    // The host calls this from its own threads.
    inaba_register_desktop({ _, call, op, p, n in
        desktop.handle(call: call, op: op, request: p.map { Data(bytes: $0, count: n) } ?? Data())
    }, nil)
}

func flag(_ name: String) -> String? {
    guard let i = CommandLine.arguments.firstIndex(of: name), i + 1 < CommandLine.arguments.count else { return nil }
    return CommandLine.arguments[i + 1]
}

func check() {
    let capture = CGPreflightScreenCaptureAccess(), input = AXIsProcessTrusted()
    print("executable \(Bundle.main.executablePath ?? "?")")
    print("bundle \(Bundle.main.bundleIdentifier ?? "(none: TCC attributes this process to the app that started it)")")
    print("screen-recording \(capture ? "granted" : "denied")")
    print("accessibility \(input ? "granted" : "denied")")
    for d in displays() { print("display \(d.id) \(d.pixelWidth)x\(d.pixelHeight) scale \(d.scale) main=\(CGDisplayIsMain(d.id) != 0)") }
    if CommandLine.arguments.contains("--request") {
        // Each shows the system's own prompt once; granting is the user's, in System Settings.
        print("requested screen-recording: \(CGRequestScreenCaptureAccess())")
        let opts = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary
        print("requested accessibility: \(AXIsProcessTrustedWithOptions(opts))")
    }
}

func run() {
    guard let data = flag("--data") else { print("run needs --data DIR"); exit(2) }
    desktop.synthetic = CommandLine.arguments.contains("--synthetic")
    installCallbacks()
    var w = ProtoWriter()
    w.string(1, flag("--server") ?? "")
    w.string(3, data)
    if let bridge = flag("--mcp-bridge") { w.string(5, bridge); w.string(5, "mcp-bridge") }
    w.string(6, flag("--listen") ?? "")
    let config = w.data
    let started = config.withUnsafeBytes { raw in answer { inaba_start(raw.bindMemory(to: UInt8.self).baseAddress, config.count, $0, $1) } }
    if case .failure(let e) = started { print("start failed: \(e)"); exit(1) }
    // Ctrl-C stops the host, then the process.
    signal(SIGINT, SIG_IGN)
    let sigint = DispatchSource.makeSignalSource(signal: SIGINT, queue: .global())
    sigint.setEventHandler { inaba_stop(); print("stopped"); exit(0) }
    sigint.resume()
    var last = (0, 0), lastAt = Date()
    let report = DispatchSource.makeTimerSource(queue: .global())
    report.schedule(deadline: .now() + 5, repeating: 5)
    report.setEventHandler {
        let now = Stats.shared.read(), at = Date(), dt = at.timeIntervalSince(lastAt)
        if now.0 != last.0 {
            print(String(format: "frames %.1f/s, %.1f MB/s into the library (%d in all)", Double(now.0 - last.0) / dt, Double(now.1 - last.1) / dt / 1e6, now.0))
        }
        (last, lastAt) = (now, at)
    }
    report.resume()
    dispatchMain()
}

/// Calls the library from 16 GCD threads at once while the host starts and stops.
func stress() {
    installCallbacks()
    inaba_set_log({ _, _, _ in }, nil)
    let dir = NSTemporaryDirectory() + "inaba-stress-\(getpid())"
    var w = ProtoWriter()
    w.string(3, dir)
    w.string(6, "127.0.0.1:18498")
    let config = w.data
    let pixels = [UInt8](repeating: 1, count: 1920 * 1080 * 4)
    let began = Date()
    let calls = UnsafeMutablePointer<Int>.allocate(capacity: 1)
    calls.initialize(to: 0)
    let lock = NSLock()
    for round in 0..<5 {
        _ = config.withUnsafeBytes { raw in answer { inaba_start(raw.bindMemory(to: UInt8.self).baseAddress, config.count, $0, $1) } }
        // Calls land while the host is up, not only as it starts.
        for _ in 0..<100 {
            if case .success(let st) = answer({ inaba_status($0, $1) }), st.uint(1) == 2 { break }
            usleep(20_000)
        }
        DispatchQueue.concurrentPerform(iterations: 16) { i in
            for _ in 0..<200 {
                if i % 2 == 0 {
                    _ = answer { inaba_status($0, $1) }
                } else {
                    pixels.withUnsafeBufferPointer { inaba_desktop_frame(1, $0.baseAddress, $0.count, 1920, 1080, 1920 * 4, 0) }
                }
                lock.lock(); calls.pointee += 1; lock.unlock()
            }
        }
        inaba_stop()
        if case .success(let st) = answer({ inaba_status($0, $1) }), st.uint(1) != 0 { print("round \(round): state \(st.uint(1)) after stop"); exit(1) }
    }
    try? FileManager.default.removeItem(atPath: dir)
    print(String(format: "ok: %d calls from 16 threads over 5 start/stop rounds in %.2fs", calls.pointee, Date().timeIntervalSince(began)))
}

/// How long a frame takes to cross into the library, with no one capturing: the call alone.
func benchCall() {
    installCallbacks()
    inaba_set_log({ _, _, _ in }, nil)
    for (w, h) in [(64, 64), (2560, 1440)] {
        let pixels = [UInt8](repeating: 1, count: w * h * 4)
        let n = 200_000
        let began = clock_gettime_nsec_np(CLOCK_UPTIME_RAW)
        pixels.withUnsafeBufferPointer { p in
            for _ in 0..<n { inaba_desktop_frame(9, p.baseAddress, p.count, UInt32(w), UInt32(h), UInt32(w * 4), 0) }
        }
        let ns = Double(clock_gettime_nsec_np(CLOCK_UPTIME_RAW) - began) / Double(n)
        print(String(format: "%dx%d: %.0f ns a call (%.0f calls/s) from one thread", w, h, ns, 1e9 / ns))
    }
    var total = 0
    let lock = NSLock()
    let began = clock_gettime_nsec_np(CLOCK_UPTIME_RAW)
    DispatchQueue.concurrentPerform(iterations: 8) { _ in
        var b = [UInt8](repeating: 0, count: 64)
        for _ in 0..<100_000 { b.withUnsafeMutableBufferPointer { inaba_desktop_frame(9, $0.baseAddress, 64, 4, 4, 16, 0) } }
        lock.withLock { total += 100_000 }
    }
    let s = Double(clock_gettime_nsec_np(CLOCK_UPTIME_RAW) - began) / 1e9
    print(String(format: "8 threads: %.0f calls/s in all", Double(total) / s))
}

switch CommandLine.arguments.dropFirst().first {
case "bench-call": benchCall()
case "check": check()
case "run": run()
case "stress": stress()
default:
    print("usage: InabaHarness check [--request] | run --data DIR [--listen ADDR] [--server URL] [--mcp-bridge PATH] [--synthetic] | stress")
    exit(2)
}
