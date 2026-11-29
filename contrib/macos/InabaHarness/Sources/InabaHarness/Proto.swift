import Foundation

// Just enough of the protobuf wire format for the harness's few messages.
// shortcut: hand-written, field numbers from embed.proto and desktop.proto; a real app
// generates these with swift-protobuf instead.

struct ProtoWriter {
    var data = Data()

    mutating func varint(_ v: UInt64) {
        var v = v
        while v >= 0x80 {
            data.append(UInt8(v & 0x7f) | 0x80)
            v >>= 7
        }
        data.append(UInt8(v))
    }
    mutating func tag(_ field: Int, _ wire: Int) { varint(UInt64(field << 3 | wire)) }
    mutating func uint(_ field: Int, _ v: UInt64) {
        if v != 0 { tag(field, 0); varint(v) }
    }
    mutating func int(_ field: Int, _ v: Int64) {
        if v != 0 { tag(field, 0); varint(UInt64(bitPattern: v)) }
    }
    mutating func bool(_ field: Int, _ v: Bool) { if v { uint(field, 1) } }
    mutating func double(_ field: Int, _ v: Double) {
        if v != 0 {
            tag(field, 1)
            withUnsafeBytes(of: v.bitPattern.littleEndian) { data.append(contentsOf: $0) }
        }
    }
    mutating func bytes(_ field: Int, _ v: Data) {
        if !v.isEmpty { tag(field, 2); varint(UInt64(v.count)); data.append(v) }
    }
    mutating func string(_ field: Int, _ v: String) { bytes(field, Data(v.utf8)) }
}

/// The fields of one message, by number; a repeated field keeps every value.
struct ProtoMessage {
    private(set) var fields: [Int: [Any]] = [:]

    init(_ data: Data) {
        var i = data.startIndex
        func varint() -> UInt64? {
            var v: UInt64 = 0, shift: UInt64 = 0
            while i < data.endIndex {
                let b = data[i]; i += 1
                v |= UInt64(b & 0x7f) << shift
                if b < 0x80 { return v }
                shift += 7
            }
            return nil
        }
        while i < data.endIndex, let key = varint() {
            let field = Int(key >> 3)
            switch key & 7 {
            case 0: if let v = varint() { fields[field, default: []].append(v) }
            case 1:
                guard i + 8 <= data.endIndex else { return }
                var bits: UInt64 = 0
                for k in 0..<8 { bits |= UInt64(data[i + k]) << (8 * UInt64(k)) }
                i += 8
                fields[field, default: []].append(Double(bitPattern: bits))
            case 2:
                guard let n = varint(), i + Int(n) <= data.endIndex else { return }
                fields[field, default: []].append(Data(data[i..<i + Int(n)]))
                i += Int(n)
            case 5: i += 4
            default: return
            }
        }
    }

    func uint(_ f: Int) -> UInt64 { fields[f]?.last as? UInt64 ?? 0 }
    func double(_ f: Int) -> Double { fields[f]?.last as? Double ?? 0 }
    func bytes(_ f: Int) -> Data? { fields[f]?.last as? Data }
    func string(_ f: Int) -> String { bytes(f).flatMap { String(data: $0, encoding: .utf8) } ?? "" }
    func strings(_ f: Int) -> [String] { (fields[f] ?? []).compactMap { ($0 as? Data).flatMap { String(data: $0, encoding: .utf8) } } }
    func message(_ f: Int) -> ProtoMessage? { bytes(f).map(ProtoMessage.init) }
}
