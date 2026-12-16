// What the composer checks before anything leaves the browser: inaba's own slash commands,
// and the attachment caps the host enforces, so a refused upload is caught before it is sent.

import { toast } from "sonner";
import type { Attachment } from "@/gen/inaba/v1/host_pb";
import { showError } from "@/lib/errors";
import type { Translate } from "@/lib/i18n";

// shortcut: the host sets no limit on message text, so this is a guess at what agents take in one prompt; use the host's limit once it has one.
export const maxPromptChars = 200_000;

/** inaba's own slash commands, handled by the thread view instead of the agent. */
export const builtinCommands = ["side", "clear", "model", "compact"] as const;
export type BuiltinCommand = (typeof builtinCommands)[number];
/** Commands that need text after them, so picking one from the menu waits for it instead of running. */
export const commandTakesText: Record<BuiltinCommand, boolean> = { side: true, clear: false, model: false, compact: false };

/** The built-in command a message is, with the text after it; undefined for an ordinary prompt. */
export function parseBuiltin(message: string, available: readonly BuiltinCommand[]): { command: BuiltinCommand; arg: string } | undefined {
  const text = message.trim();
  if (!text.startsWith("/")) return;
  // The name runs to the first space or line break, and its text is whatever follows.
  const gap = text.search(/\s/);
  const end = gap < 0 ? text.length : gap;
  const command = available.find((name) => name === text.slice(1, end));
  return command && { command, arg: text.slice(end).trim() };
}

// The host's caps (internal/rules/attachments.go); kept equal so the error is shown here and not after the upload.
export const maxAttachments = 20;
/** An image the message carries itself, for the agent to see, and all of them together. */
export const maxImageBytes = 5 << 20;
export const maxTotalBytes = 20 << 20;
/** A file uploaded ahead of its message (UploadAttachment), and each piece it goes up in. */
export const maxFileBytes = 1 << 30;
export const maxUploadPiece = 4 << 20;

/** Whether a file goes in its message itself, as an image the agent is shown, beside the bytes the message carries already; any other is uploaded first. */
export function inline(file: { size: number; type: string }, inlineHeld: number): boolean {
  return file.type.startsWith("image/") && file.size <= maxImageBytes && inlineHeld + file.size <= maxTotalBytes;
}

/** Why a file cannot join the attachments already held, or undefined when it can. */
export function attachmentProblem(file: { size: number }, held: { count: number }): "empty" | "tooMany" | "fileTooLarge" | undefined {
  // The host takes data attachments only with bytes in them.
  if (file.size === 0) return "empty";
  if (held.count >= maxAttachments) return "tooMany";
  if (file.size > maxFileBytes) return "fileTooLarge";
}

const mib = (bytes: number) => `${bytes / (1 << 20)} MiB`;
// The cap each refusal names, so the messages carry the numbers above and not their own copies.
const problemMax = { empty: "", tooMany: String(maxAttachments), fileTooLarge: mib(maxFileBytes) };

/** The files that fit beside the attachments held, in order; each one refused is said in a toast. */
export function acceptAttachments(list: FileList | File[], held: readonly Attachment[], t: Translate): File[] {
  const count = { count: held.length };
  return Array.from(list).filter((file) => {
    const problem = attachmentProblem(file, count);
    if (problem) {
      toast.error(t(`composer.${problem}`, { name: file.name, max: problemMax[problem] }));
      return false;
    }
    count.count++;
    return true;
  });
}

/** An attachment as the composer holds it: a file other than an image stays on disk, read a piece at a time as it uploads. */
export type Held = Attachment & { file?: Blob };

/** The bytes of a file attached, whether read in, left on disk to upload, or the host's already; 0 for one named by path. */
export const attachedBytes = (a: Attachment) => a.data.length || Number(a.size ?? 0);

/** A file taken in as an attachment to send, or undefined, with the error shown, when it cannot be read. */
export async function readAttachment(file: File): Promise<Held | undefined> {
  // The host tells images from other files by the type, so an unknown type must not be left empty.
  const mimeType = file.type || "application/octet-stream";
  const attachment: Held = { $typeName: "inaba.v1.Attachment", name: file.name, mimeType, data: new Uint8Array(), path: "" };
  // Only an image is read in, to be shown and perhaps carried in the message itself.
  if (!mimeType.startsWith("image/")) return { ...attachment, size: BigInt(file.size), file };
  try {
    return { ...attachment, data: new Uint8Array(await file.arrayBuffer()) };
  } catch (e) {
    showError(e);
  }
}

/** A file size as people read it: "820 B", "12 kB", "3.4 MB". */
// Unlike metrics.bytes this is SI and localized on purpose: an attachment chip should read the same size the picker and Finder show for that file.
export function formatBytes(bytes: number, locale: string): string {
  // Intl's short "byte" reads "820 byte", so plain bytes get the symbol by hand.
  if (bytes < 1000) return `${bytes.toLocaleString(locale)} B`;
  const [value, unit] = bytes < 1e6 ? [bytes / 1e3, "kilobyte"] : [bytes / 1e6, "megabyte"];
  return new Intl.NumberFormat(locale, { style: "unit", unit, unitDisplay: "short", maximumFractionDigits: value < 10 ? 1 : 0 }).format(value);
}
