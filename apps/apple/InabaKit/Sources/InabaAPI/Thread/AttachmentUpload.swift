import Foundation
import InabaProto

#if canImport(LibinabaYoke)
/// A message's files as the host takes them: an image the agent is shown stays in the message, and every other file
/// goes up ahead of it into the thread's folder, a piece at a time (UploadAttachment), named then by its path.
public enum AttachmentUpload {
    /// One UploadAttachment call: the host's answer, or the error it ended with.
    public typealias Piece = (Inaba_V1_UploadAttachmentRequest) async throws -> Inaba_V1_UploadAttachmentResponse

    /// The attachments to send, those uploaded named by path; inlineHeld is what the message already carries in itself
    /// (a queued message's kept images). progress gets an uploaded attachment's index and the share of it the host has.
    /// A host from before uploads answers unimplemented: its files then go in the message, as they did, for it to refuse
    /// one too large itself.
    public static func prepare(
        _ attachments: [Inaba_V1_Attachment], threadID: String, inlineHeld: Int = 0,
        piece: Piece, progress: @MainActor (Int, Double) -> Void = { _, _ in }
    ) async throws -> [Inaba_V1_Attachment] {
        var (out, held, old) = ([Inaba_V1_Attachment](), inlineHeld, false)
        for (i, a) in attachments.enumerated() {
            // A file pointed at by path (@mention) is the host's already.
            if a.data.isEmpty || old || ComposerInput.inline(size: a.data.count, mimeType: a.mimeType, inlineHeld: held) {
                held += a.data.count
                out.append(a)
                continue
            }
            do {
                out.append(try await upload(a, threadID: threadID, piece: piece) { await progress(i, $0) })
            } catch let e as ConnectError where e.code == .unimplemented {
                old = true
                held += a.data.count
                out.append(a)
            }
        }
        return out
    }

    /// Sends one file up in order, each piece after the last is answered.
    /// A file the composer took from disk is mapped, not read in (Data(contentsOf:options: .alwaysMapped)): each piece
    /// is read from disk as it goes up, and the memory it took is the system's to drop again.
    /// shortcut: the mapping is of the picked file itself, so one evicted or cut short by its provider mid-upload
    /// crashes the app; copy it to a file of our own first if that is ever seen.
    static func upload(_ a: Inaba_V1_Attachment, threadID: String, piece: Piece, progress: (Double) async -> Void) async throws -> Inaba_V1_Attachment {
        let step = max(1, ComposerInput.maxUploadPieceBytes)
        var req = Inaba_V1_UploadAttachmentRequest()
        (req.threadID, req.name) = (threadID, a.name)
        var got = Inaba_V1_UploadAttachmentResponse()
        var offset = 0
        await progress(0)
        repeat {
            let end = min(offset + step, a.data.count)
            (req.offset, req.data) = (UInt64(offset), a.data.subdata(in: a.data.startIndex + offset..<a.data.startIndex + end))
            got = try await piece(req)
            req.uploadID = got.uploadID
            offset = end
            await progress(Double(offset) / Double(a.data.count))
        } while offset < a.data.count
        var sent = Inaba_V1_Attachment()
        (sent.name, sent.mimeType, sent.path, sent.size) = (a.name, a.mimeType, got.path, got.size)
        return sent
    }
}

extension Inaba_V1_ThreadServiceClientInterface {
    /// A message's attachments, those not sent in it uploaded first to the thread (AttachmentUpload.prepare).
    public func upload(
        _ attachments: [Inaba_V1_Attachment], threadID: String, inlineHeld: Int = 0, progress: @MainActor (Int, Double) -> Void = { _, _ in }
    ) async throws -> [Inaba_V1_Attachment] {
        try await AttachmentUpload.prepare(attachments, threadID: threadID, inlineHeld: inlineHeld,
                                           piece: { try await uploadAttachment(request: $0, headers: [:]).value() }, progress: progress)
    }
}
#endif
