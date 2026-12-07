import { create } from "@bufbuild/protobuf";
import { PencilIcon, PlusIcon, Trash2Icon } from "lucide-react";
import { type FormEvent, lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { onHost } from "@/api";
import { ConfirmDialog } from "@/components/dialogs";
import { Card } from "@/components/section-dialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { type Instruction, InstructionSchema, InstructionService, type Instructions } from "@/gen/inaba/v1/instructions_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { maxName } from "@/lib/utils";

// Instructions are Markdown, as agents read them; the editor is loaded only when one is opened.
const MarkdownEditor = lazy(() => import("@/components/markdown-editor"));

/** The host's instructions to its threads' agents, for every project. */
export function InstructionsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const client = useMemo(() => onHost(hostId, InstructionService), [hostId]);
  // Undefined until the host answers, so loading does not look like having none.
  const [set, setSet] = useState<Instructions>();
  const refresh = useCallback(() => client.getInstructions({}).then(setSet, showError), [client]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  if (!set) return <Spinner />;
  return <InstructionList items={set.host} help={t("instructions.description")} dialogHelp={t("instructions.dialogHelp")} save={(host) => client.saveHostInstructions({ host }).then(setSet)} onFail={refresh} />;
}

/** A list of instructions, the host's or a project's own, each added, edited, deleted and turned on or off; saved whole. */
export function InstructionList({ items, help, dialogHelp, save, onFail }: { items: Instruction[]; help: string; dialogHelp: string; save: (list: Instruction[]) => Promise<unknown>; onFail: () => unknown }) {
  const { t } = useI18n();
  const [editing, setEditing] = useState<Instruction>();
  const [removing, setRemoving] = useState<Instruction>();
  // In place of the one with its id, or added at the end.
  const put = (i: Instruction) => save(i.id ? items.map((x) => (x.id === i.id ? i : x)) : [...items, i]);

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <p className="text-muted-foreground min-w-48 flex-1 text-sm">{help}</p>
        <Button onClick={() => setEditing(create(InstructionSchema, { enabled: true }))}>
          <PlusIcon data-icon="inline-start" />
          {t("instructions.add")}
        </Button>
      </div>
      {items.length > 0 && (
        <Card>
          {items.map((i) => (
            <div key={i.id} className="flex items-center gap-3 px-4 py-3">
              <div className="grid min-w-0 flex-1 gap-0.5">
                <span className="text-sm font-medium">{i.name}</span>
                <span className="text-muted-foreground truncate text-xs">{i.text}</span>
              </div>
              <Switch checked={i.enabled} aria-label={t("instructions.enabled")} title={t("instructions.enabled")} onCheckedChange={(enabled) => put({ ...i, enabled }).catch((e) => (showError(e), onFail()))} />
              <Button size="icon-sm" variant="ghost" aria-label={t("instructions.edit")} title={t("instructions.edit")} onClick={() => setEditing(i)}>
                <PencilIcon />
              </Button>
              <Button size="icon-sm" variant="ghost" aria-label={t("instructions.delete")} title={t("instructions.delete")} onClick={() => setRemoving(i)}>
                <Trash2Icon />
              </Button>
            </div>
          ))}
        </Card>
      )}
      <InstructionDialog instruction={editing} help={dialogHelp} onClose={() => setEditing(undefined)} onSave={put} />
      <ConfirmDialog
        open={removing !== undefined}
        onClose={() => setRemoving(undefined)}
        title={t("instructions.deleteTitle", { name: removing?.name ?? "" })}
        description={t("instructions.deleteHelp")}
        cancel={t("project.keep")}
        confirm={t("instructions.delete")}
        destructive
        onConfirm={() => removing && save(items.filter((x) => x.id !== removing.id)).catch(showError)}
      />
    </div>
  );
}

function InstructionDialog({ instruction, help, onClose, onSave }: { instruction?: Instruction; help: string; onClose: () => void; onSave: (i: Instruction) => Promise<unknown> }) {
  const { t } = useI18n();
  const [name, setName] = useState("");
  const [text, setText] = useState("");
  const form = useRef<HTMLFormElement>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    setName(instruction?.name ?? "");
    setText(instruction?.text ?? "");
  }, [instruction]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    // The editor is no form field, so its required is checked here.
    if (!instruction || busy || !text.trim()) return;
    setBusy(true);
    try {
      await onSave(create(InstructionSchema, { ...instruction, name, text }));
      onClose();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={instruction !== undefined} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>{instruction?.id ? t("instructions.edit") : t("instructions.add")}</DialogTitle>
          <DialogDescription>{help}</DialogDescription>
        </DialogHeader>
        <form ref={form} onSubmit={submit} className="grid gap-4">
          <Field>
            <FieldLabel htmlFor="instruction-name">{t("common.name")}</FieldLabel>
            <Input id="instruction-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={maxName} autoFocus required />
          </Field>
          <Field>
            <FieldLabel>{t("instructions.text")}</FieldLabel>
            <div className="h-96">
              <Suspense fallback={<Spinner />}>
                <MarkdownEditor value={text} onChange={setText} onSubmit={() => form.current?.requestSubmit()} label={t("instructions.text")} />
              </Suspense>
            </div>
          </Field>
          <DialogFooter>
            <Button type="submit" disabled={busy || !text.trim()}>
              {busy && <Spinner data-icon="inline-start" />}
              {instruction?.id ? t("common.save") : t("common.create")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
