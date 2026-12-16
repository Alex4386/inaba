import { describe, expect, it } from "vitest";
import type { Attachment } from "@/gen/inaba/v1/host_pb";
import type { Translate } from "@/lib/i18n";
import { acceptAttachments, attachmentProblem, builtinCommands, formatBytes, inline, maxAttachments, maxFileBytes, maxImageBytes, maxTotalBytes, parseBuiltin } from "./composer-input";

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
  it("applies the host's caps", () => {
    // Too large to go in the message, an image or a file is uploaded, up to the upload's cap.
    expect(attachmentProblem({ size: maxImageBytes + 1 }, { count: 0 })).toBeUndefined();
    expect(attachmentProblem({ size: maxFileBytes }, { count: 0 })).toBeUndefined();
    expect(attachmentProblem({ size: maxFileBytes + 1 }, { count: 0 })).toBe("fileTooLarge");
    expect(attachmentProblem({ size: 1 }, { count: maxAttachments })).toBe("tooMany");
    expect(attachmentProblem({ size: 0 }, { count: 0 })).toBe("empty");
  });
});

describe("inline", () => {
  it("keeps in the message only images the agent is shown, within the caps", () => {
    expect(inline({ size: maxImageBytes, type: "image/png" }, 0)).toBe(true);
    expect(inline({ size: maxImageBytes + 1, type: "image/png" }, 0)).toBe(false);
    expect(inline({ size: 1, type: "text/plain" }, 0)).toBe(false);
    expect(inline({ size: maxImageBytes, type: "image/png" }, maxTotalBytes - maxImageBytes)).toBe(true);
    expect(inline({ size: maxImageBytes, type: "image/png" }, maxTotalBytes - maxImageBytes + 1)).toBe(false);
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
    const kept = { $typeName: "inaba.v1.Attachment", name: "kept", mimeType: "text/plain", data: new Uint8Array(), path: "" } as Attachment;
    const file = (name: string, size: number) => ({ name, size, type: "text/plain" }) as File;
    const held = Array.from({ length: maxAttachments - 3 }, () => kept);
    expect(acceptAttachments([file("a", 1), file("big", maxFileBytes + 1), file("b", 1), file("c", 1), file("d", 1)], held, t).map((f) => f.name)).toEqual(["a", "b", "c"]);
    expect(said).toEqual(["composer.fileTooLarge 1024 MiB", "composer.tooMany 20"]);
  });
});
