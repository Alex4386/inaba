import { type ComponentProps, type FormEvent, type ReactNode, useState } from "react";
import { CheckIcon, CopyIcon } from "lucide-react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { writeClipboard } from "@/lib/clipboard";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** A secret shown once, with a button to copy it. */
export function Secret({ value }: { value: string }) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  const copy = () =>
    writeClipboard(value).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    }, showError);
  // The copy button sits in the box, beside what it copies.
  return (
    <div className="bg-muted flex items-start gap-2 rounded-md py-1.5 pr-1.5 pl-3">
      <pre className="min-w-0 flex-1 py-1.5 font-mono text-xs break-all whitespace-pre-wrap">{value}</pre>
      <Button size="icon-sm" variant="ghost" className="shrink-0" aria-label={t("common.copy")} title={t(copied ? "common.copied" : "common.copy")} onClick={copy}>
        {copied ? <CheckIcon /> : <CopyIcon />}
      </Button>
    </div>
  );
}

export function ConfirmDialog({
  open,
  onClose,
  title,
  description,
  cancel,
  confirm,
  destructive,
  finalFocus,
  onConfirm,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  description: ReactNode;
  cancel: string;
  confirm: string;
  destructive?: boolean;
  /** Where the focus goes once closed, when not back where it came from. */
  finalFocus?: ComponentProps<typeof AlertDialogContent>["finalFocus"];
  /** May return a promise; the dialog stays open, busy, until it settles. */
  onConfirm: () => unknown;
}) {
  const [busy, setBusy] = useState(false);
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && !busy && onClose()}>
      <AlertDialogContent finalFocus={finalFocus}>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>{cancel}</AlertDialogCancel>
          <AlertDialogAction
            variant={destructive ? "destructive" : "default"}
            disabled={busy}
            onClick={(e) => {
              e.preventDefault();
              setBusy(true);
              void Promise.resolve()
                .then(onConfirm)
                .catch(showError)
                .finally(() => {
                  setBusy(false);
                  onClose();
                });
            }}
          >
            {busy && <Spinner data-icon="inline-start" />}
            {confirm}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/** Asks for a new name for something that already has one. */
export function RenameDialog({ open, onClose, title, name, onRename }: { open: boolean; onClose: () => void; title: string; name: string; onRename: (name: string) => Promise<unknown> }) {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    try {
      await onRename(String(new FormData(event.currentTarget).get("name")));
      onClose();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <form onSubmit={submit} className="grid gap-4">
          <Input name="name" defaultValue={name} aria-label={t("common.name")} autoFocus required onFocus={(e) => e.currentTarget.select()} />
          <DialogFooter>
            <Button type="submit" disabled={busy}>
              {busy && <Spinner data-icon="inline-start" />}
              {t("common.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
