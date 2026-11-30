import { toast } from "sonner";
import { showError } from "@/lib/errors";
import { translateNow } from "@/lib/i18n";

/** Writes text to the clipboard. Inside a promise so a missing navigator.clipboard (plain-http hosts) is reported, not thrown. */
export const writeClipboard = (text: string) => Promise.resolve().then(() => navigator.clipboard.writeText(text));

/** Copies text and says so in a toast, or shows why it could not. */
export const copyText = (text: string, done = translateNow("common.copied")) => writeClipboard(text).then(() => toast.success(done), showError);
