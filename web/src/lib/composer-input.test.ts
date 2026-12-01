import { describe, expect, it } from "vitest";
import type { Attachment } from "@/gen/inaba/v1/host_pb";
import type { Translate } from "@/lib/i18n";
import { acceptAttachments, attachmentProblem, builtinCommands, formatBytes, maxFileBytes, maxAttachments, maxImageBytes, maxTotalBytes, parseBuiltin } from "./composer-input";

describe("parseBuiltin", () => {
  it("reads a built-in command and its text", () => {
    expect(parseBuiltin("/side hello there", builtinCommands)).toEqual({ command: "side", arg: "hello there" });
    expect(parseBuiltin("  /side  multi\nline  ", builtinCommands)).toEqual({ command: "side", arg: "multi\nline" });
    expect(parseBuiltin("/clear", builtinCommands)).toEqual({ command: "clear", arg: "" });
  });
  it("leaves other messages alone", () => {
    expect(parseBuiltin("/sidebar x", builtinCommands)).toBeUndefined();
    expect(parseBuiltin("please /side", builtinCommands)).toBeUndefined();
    expect(parseBuiltin("/review", builtinCommands)).toBeUndefined();
    expect(parseBuiltin("/compact", ["side"])).toBeUndefined();
  });
});

describe("attachmentProblem", () => {
  const none = { count: 0, bytes: 0 };
  it("applies the host's caps", () => {
    expect(attachmentProblem({ size: maxImageBytes, type: "image/png" }, none)).toBeUndefined();
    expect(attachmentProblem({ size: maxImageBytes + 1, type: "image/png" }, none)).toBe("imageTooLarge");
    expect(attachmentProblem({ size: maxImageBytes + 1, type: "application/zip" }, none)).toBeUndefined();
    expect(attachmentProblem({ size: maxFileBytes + 1, type: "" }, none)).toBe("fileTooLarge");
    expect(attachmentProblem({ size: 1, type: "text/plain" }, { count: 1, bytes: maxTotalBytes })).toBe("totalTooLarge");
    expect(attachmentProblem({ size: 1, type: "text/plain" }, { count: maxAttachments, bytes: 0 })).toBe("tooMany");
    expect(attachmentProblem({ size: 0, type: "text/plain" }, none)).toBe("empty");
  });
});

describe("formatBytes", () => {
  it("picks a readable unit", () => {
    expect(formatBytes(820, "en")).toBe("820 B");
    expect(formatBytes(3_400_000, "en")).toBe("3.4 MB");
  });
});

describe("acceptAttachments", () => {
  it("counts what is held and what it accepts, and names the cap it refuses for", () => {
    const said: string[] = [];
    const t = ((key: string, values?: Record<string, string>) => (said.push(`${key} ${values?.max}`), key)) as Translate;
    // A kept upload the host wrote out has no data, only its size.
    const kept = { $typeName: "inaba.v1.Attachment", name: "kept", mimeType: "text/plain", data: new Uint8Array(), path: "", size: BigInt(maxTotalBytes - 2) } as Attachment;
    const file = (name: string, size: number) => new File([new Uint8Array(size)], name, { type: "text/plain" });
    expect(acceptAttachments([file("a", 1), file("b", 1), file("c", 1)], [kept], t).map((f) => f.name)).toEqual(["a", "b"]);
    expect(said).toEqual(["composer.totalTooLarge 20 MiB"]);
  });
});
