import { Code, ConnectError } from "@connectrpc/connect";
import type { MessageInitShape } from "@bufbuild/protobuf";
import type {
  Attachment,
  UploadAttachmentRequestSchema,
  UploadAttachmentResponse,
} from "@/gen/inaba/v1/host_pb";
import { inline, maxUploadPiece } from "@/lib/composer-input";
import { unreachable } from "@/lib/errors";

type Uploader = {
  uploadAttachment(
    req: MessageInitShape<typeof UploadAttachmentRequestSchema>,
  ): Promise<UploadAttachmentResponse>;
};

// A piece the connection lost is sent again this many times, a second apart, before the message fails.
const tries = 3;

/**
 * A message's attachments made ready for StartTurn: each one the message does not carry itself (any file but an
 * image the agent is shown) uploaded to the thread ahead of it, a piece at a time, and named by its path there.
 * sent is told the bytes of each that the host has, by its place among the attachments.
 */
export async function uploadAttachments(
  threads: Uploader,
  threadId: string,
  attachments: Attachment[],
  sent: (index: number, bytes: number) => void,
): Promise<Attachment[]> {
  let held = 0;
  const out: Attachment[] = [];
  for (const [i, a] of attachments.entries()) {
    if (
      a.data.length === 0 ||
      inline({ size: a.data.length, type: a.mimeType }, held)
    ) {
      held += a.data.length;
      out.push(a);
      continue;
    }
    let uploadId = "";
    let path = "";
    let offset = 0;
    try {
      while (offset < a.data.length) {
        const data = a.data.subarray(offset, offset + maxUploadPiece);
        for (let attempt = 1; ; attempt++) {
          try {
            ({ uploadId, path } = await threads.uploadAttachment({
              threadId,
              name: a.name,
              uploadId,
              offset: BigInt(offset),
              data,
            }));
            break;
          } catch (e) {
            if (attempt >= tries || !unreachable(e)) throw e;
            await new Promise((resolve) => setTimeout(resolve, 1_000));
          }
        }
        offset += data.length;
        sent(i, offset);
      }
    } catch (e) {
      // A host from before uploads takes the file in the message, as it always did, and says if it is too large.
      if (
        uploadId === "" &&
        e instanceof ConnectError &&
        e.code === Code.Unimplemented
      ) {
        out.push(a);
        continue;
      }
      throw e;
    }
    out.push({ ...a, data: new Uint8Array(), path, size: BigInt(offset) });
  }
  return out;
}
