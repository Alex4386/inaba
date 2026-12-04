// libinaba is not on watchOS, which Go does not build for: the watch app goes without what calls it.
#if canImport(LibinabaYoke)
import Foundation
import InabaProto
import LibinabaYoke

/// What libinaba refused, in its words.
public struct LibinabaError: LocalizedError {
    public let message: String
    public var errorDescription: String? { message }
}

/// Calls a routine of libinaba's yoke subset (cmd/libinaba/libinaba.yoke.h) with input, the way they all take
/// it: the answer's bytes, or its EmbedError thrown.
func libinaba(_ input: some DataProtocol, _ routine: (UnsafePointer<UInt8>?, Int, UnsafeMutablePointer<UnsafeMutablePointer<UInt8>?>?, UnsafeMutablePointer<Int>?) -> Int32) throws -> Data {
    var out: UnsafeMutablePointer<UInt8>?
    var n = 0
    let code = Array(input).withUnsafeBufferPointer { routine($0.baseAddress, $0.count, &out, &n) }
    defer { inaba_free(out) }
    let answer = out.map { Data(bytes: $0, count: n) } ?? Data()
    guard code == 0 else { throw LibinabaError(message: (try? Inaba_V1_EmbedError(serializedBytes: answer))?.message ?? "") }
    return answer
}
#endif
