// What the composer checks before anything leaves the browser: inaba's own slash commands,
// and the attachment caps the host enforces, so a refused upload is caught before it is sent.

import { toast } from "sonner";
import type { Attachment } from "@/gen/inaba/v1/host_pb";
import { showError } from "@/lib/errors";
import type { Translate } from "@/lib/i18n";

// shortcut: the host sets no limit on message text, so this is a guess at what agents take in one prompt; use the host's limit once it has one.
export const maxPromptChars = 200_000;

/** inaba's own slash commands, handled by the thread view instead of the agent. */
export const builtinCommands = ["side", "btw", "clear", "model", "compact"] as const;
export type BuiltinCommand = (typeof builtinCommands)[number];
/** Commands that need text after them, so picking one from the menu waits for it instead of running. */
export const commandTakesText: Record<BuiltinCommand, boolean> = { side: true, btw: true, clear: false, model: false, compact: false };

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
export const maxImageBytes = 5 << 20;
export const maxFileBytes = 10 << 20;
export const maxTotalBytes = 20 << 20;

/** Why a file cannot join the attachments already held (their count and data size), or undefined when it can. */
export function attachmentProblem(file: { size: number; type: string }, held: { count: number; bytes: number }): "empty" | "tooMany" | "imageTooLarge" | "fileTooLarge" | "totalTooLarge" | undefined {
  const image = file.type.startsWith("image/");
  // The host takes data attachments only with bytes in them.
  if (file.size === 0) return "empty";
  if (held.count >= maxAttachments) return "tooMany";
  if (image && file.size > maxImageBytes) return "imageTooLarge";
  if (!image && file.size > maxFileBytes) return "fileTooLarge";
  if (held.bytes + file.size > maxTotalBytes) return "totalTooLarge";
}

const mib = (bytes: number) => `${bytes / (1 << 20)} MiB`;
// The cap each refusal names, so the messages carry the numbers above and not their own copies.
const problemMax = { empty: "", tooMany: String(maxAttachments), imageTooLarge: mib(maxImageBytes), fileTooLarge: mib(maxFileBytes), totalTooLarge: mib(maxTotalBytes) };

/** The files that fit beside the attachments held, in order; each one refused is said in a toast. */
export function acceptAttachments(list: FileList | File[], held: readonly Attachment[], t: Translate): File[] {
  // An uploaded file the host wrote out keeps its size, not its data.
  const count = { count: held.length, bytes: held.reduce((n, a) => n + a.data.length + Number(a.size ?? 0n), 0) };
  return Array.from(list).filter((file) => {
    const problem = attachmentProblem(file, count);
    if (problem) {
      toast.error(t(`composer.${problem}`, { name: file.name, max: problemMax[problem] }));
      return false;
    }
    count.count++;
    count.bytes += file.size;
    return true;
  });
}

/** A file read in as an attachment to send, or undefined, with the error shown, when it cannot be read. */
export async function readAttachment(file: File): Promise<Attachment | undefined> {
  try {
    const data = new Uint8Array(await file.arrayBuffer());
    // The host tells images from other files by the type, so an unknown type must not be left empty.
    const mimeType = file.type || "application/octet-stream";
    return { $typeName: "inaba.v1.Attachment", name: file.name, mimeType, data, path: "" };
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
