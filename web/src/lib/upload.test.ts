import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";
import {
  AttachmentSchema,
  UploadAttachmentResponseSchema,
} from "@/gen/inaba/v1/host_pb";
import { maxImageBytes, maxUploadPiece } from "./composer-input";
import { uploadAttachments } from "./upload";

const file = (name: string, mimeType: string, size: number) =>
  create(AttachmentSchema, { name, mimeType, data: new Uint8Array(size) });

describe("uploadAttachments", () => {
  it("uploads each file the message does not carry itself, in pieces, and names it by its path", async () => {
    const calls: string[] = [];
    const threads = {
      uploadAttachment: async (req: {
        name?: string;
        uploadId?: string;
        offset?: bigint;
        data?: Uint8Array;
      }) => {
        calls.push(
          `${req.name} ${req.uploadId || "-"} ${req.offset} ${req.data?.length}`,
        );
        return create(UploadAttachmentResponseSchema, {
          uploadId: "u-" + req.name,
          path: ".inaba/uploads/t/x/" + req.name,
        });
      },
    };
    const sent: string[] = [];
    const big = maxUploadPiece * 2 + 3;
    const got = await uploadAttachments(
      threads,
      "t",
      [
        file("a.png", "image/png", 10),
        file("b.zip", "application/zip", big),
        file("c.png", "image/png", maxImageBytes + 1),
      ],
      (i, n) => sent.push(`${i}:${n}`),
    );
    expect(calls).toEqual([
      `b.zip - 0 ${maxUploadPiece}`,
      `b.zip u-b.zip ${maxUploadPiece} ${maxUploadPiece}`,
      `b.zip u-b.zip ${maxUploadPiece * 2} 3`,
      `c.png - 0 ${maxUploadPiece}`,
      `c.png u-c.png ${maxUploadPiece} ${maxImageBytes + 1 - maxUploadPiece}`,
    ]);
    expect(sent).toEqual([
      `1:${maxUploadPiece}`,
      `1:${maxUploadPiece * 2}`,
      `1:${big}`,
      `2:${maxUploadPiece}`,
      `2:${maxImageBytes + 1}`,
    ]);
    expect(got[0].data.length).toBe(10);
    expect(got.slice(1).map((a) => [a.path, a.size, a.data.length])).toEqual([
      [".inaba/uploads/t/x/b.zip", BigInt(big), 0],
      [".inaba/uploads/t/x/c.png", BigInt(maxImageBytes + 1), 0],
    ]);
  });

  it("sends a piece the connection lost again, and gives up on what the host refused", async () => {
    let tries = 0;
    const flaky = {
      uploadAttachment: async () => {
        if (++tries === 1)
          throw new ConnectError("Failed to fetch", Code.Unknown);
        return create(UploadAttachmentResponseSchema, {
          uploadId: "u",
          path: "p",
        });
      },
    };
    expect(
      (
        await uploadAttachments(
          flaky,
          "t",
          [file("a.txt", "text/plain", 1)],
          () => {},
        )
      )[0].path,
    ).toBe("p");
    expect(tries).toBe(2);
    const refusing = {
      uploadAttachment: async () => {
        throw new ConnectError("no", Code.PermissionDenied);
      },
    };
    await expect(
      uploadAttachments(
        refusing,
        "t",
        [file("a.txt", "text/plain", 1)],
        () => {},
      ),
    ).rejects.toThrow("no");
  });

  it("sends the file in the message to a host from before uploads", async () => {
    const old = {
      uploadAttachment: async () => {
        throw new ConnectError("unimplemented", Code.Unimplemented);
      },
    };
    const got = await uploadAttachments(
      old,
      "t",
      [file("a.txt", "text/plain", 5)],
      () => {},
    );
    expect([got[0].path, got[0].data.length]).toEqual(["", 5]);
  });

  it("reads a file left on disk a piece at a time, and whole for a host from before uploads", async () => {
    const big = maxUploadPiece + 3;
    const blob = new Blob([new Uint8Array(big).fill(7)]);
    const lazy = {
      ...create(AttachmentSchema, {
        name: "d.bin",
        mimeType: "application/octet-stream",
        size: BigInt(big),
      }),
      file: blob,
    };
    const pieces: number[] = [];
    const threads = {
      uploadAttachment: async (req: { data?: Uint8Array }) => {
        pieces.push(req.data?.length ?? 0);
        expect(req.data?.[0]).toBe(7);
        return create(UploadAttachmentResponseSchema, {
          uploadId: "u",
          path: "p",
        });
      },
    };
    const got = await uploadAttachments(threads, "t", [lazy], () => {});
    expect(pieces).toEqual([maxUploadPiece, 3]);
    expect([got[0].path, got[0].size, got[0].data.length]).toEqual([
      "p",
      BigInt(big),
      0,
    ]);
    const old = {
      uploadAttachment: async () => {
        throw new ConnectError("unimplemented", Code.Unimplemented);
      },
    };
    expect(
      (await uploadAttachments(old, "t", [lazy], () => {}))[0].data.length,
    ).toBe(big);
  });
});
