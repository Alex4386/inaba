import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { type HostLink, hosts as hostsApi, onHost } from "@/api";
import { Picker } from "@/components/picker";
import { threadName } from "@/components/project-tree";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldLabel } from "@/components/ui/field";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { AttachmentSchema, type Project, ProjectService, type Provider, type Thread, ThreadMode, ThreadService } from "@/gen/inaba/v1/host_pb";
import type { Host } from "@/gen/inaba/v1/server_pb";
import { agentLanguageChoice, agentLanguageTag } from "@/lib/settings";
import { errorText, showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { uploadAttachments } from "@/lib/upload";

/** What a host has to send a conversation to. */
type There = { projects: Project[]; threads: Thread[]; providers: Provider[] };

// The picker's values: a new thread in a project, or a thread there is.
const NEW = "new:";
const INTO = "thread:";

/** How many of a host's threads are offered to send to, the latest first. */
const MAX_THREADS = 50;

/** The file a sent conversation's record is attached as (the host's SentFile). */
const SENT_FILE = "conversation.md";

/**
 * Sends a thread's conversation to another thread, on this host or another the account has: a new thread in a
 * project there, or one that is there, which gets it as a message with the conversation's record attached. The
 * thread it is sent from stays, and says where it went.
 */
export function SendThreadDialog({ link, thread, onClose, onOpen }: { link: HostLink; thread: Thread; onClose: () => void; /** Goes to the thread it was sent to. */ onOpen: (hostId: string, threadId: string) => void }) {
  const { t, locale } = useI18n();
  const [hosts, setHosts] = useState<Host[]>();
  const [hostId, setHostId] = useState(link.hostId);
  const [there, setThere] = useState<There>();
  const [error, setError] = useState("");
  const [where, setWhere] = useState("");
  const [providerId, setProviderId] = useState("");
  const [words, setWords] = useState("");
  const [busy, setBusy] = useState(false);
  // The thread made for it here, by where it was made: sending again after a failure goes to it, not to another.
  const made = useRef<{ where: string; thread: Thread }>(undefined);
  useEffect(() => {
    hostsApi.listHosts({}).then((r) => setHosts(r.hosts.filter((h) => h.online || h.id === link.hostId)), showError);
  }, [link.hostId]);
  const threads = useMemo(() => onHost(hostId, ThreadService), [hostId]);
  useEffect(() => {
    let stale = false;
    setThere(undefined);
    setError("");
    setWhere("");
    Promise.all([onHost(hostId, ProjectService).listProjects({}), threads.listThreads({}), threads.listProviders({})]).then(
      ([p, th, pr]) => {
        if (stale) return;
        const projects = p.projects.filter((x) => !x.archived);
        // Agents that hold a conversation, as one sent is a message; and never the thread it is sent from.
        const providers = pr.providers.filter((x) => x.structured);
        // shortcut: the latest threads only, in a plain list; a searchable one when a host's many threads are sent to.
        const latest = th.threads
          .filter((x) => !x.labels.archived && x.mode === ThreadMode.STRUCTURED && !(hostId === link.hostId && x.id === thread.id))
          .sort((a, b) => Number((b.updatedAt?.seconds ?? 0n) - (a.updatedAt?.seconds ?? 0n)))
          .slice(0, MAX_THREADS);
        setThere({ projects, providers, threads: latest });
        setWhere(projects.find((x) => hostId === link.hostId && x.id === thread.projectId) ? NEW + thread.projectId : projects[0] ? NEW + projects[0].id : "");
      },
      (e) => !stale && setError(errorText(e)),
    );
    return () => void (stale = true);
  }, [hostId, threads, link.hostId, thread.id, thread.projectId]);
  // A new thread's agent: the one this thread has where the host offers it, else the project's own, else the first.
  const project = where.startsWith(NEW) ? there?.projects.find((p) => p.id === where.slice(NEW.length)) : undefined;
  useEffect(() => {
    if (!there || !project) return;
    const offered = (id: string) => there.providers.some((p) => p.id === id);
    setProviderId((had) => (offered(had) ? had : offered(thread.provider) ? thread.provider : offered(project.newThread?.provider ?? "") ? project.newThread!.provider : (there.providers[0]?.id ?? "")));
  }, [there, project, thread.provider]);
  const projectName = (id: string) => there?.projects.find((p) => p.id === id)?.name;
  const options = [
    ...(there?.projects ?? []).map((p) => ({ value: NEW + p.id, label: t("send.newIn", { project: p.name }) })),
    ...(there?.threads ?? []).map((x) => ({ value: INTO + x.id, label: [threadName(x), projectName(x.projectId)].filter(Boolean).join(" · ") })),
  ];
  const send = async () => {
    if (busy || !there || !where) return;
    setBusy(true);
    try {
      const record = await link.threads.getTranscript({ threadId: thread.id });
      let target = there.threads.find((x) => INTO + x.id === where) ?? (made.current?.where === hostId + where + providerId ? made.current.thread : undefined);
      if (!target) {
        const provider = there.providers.find((p) => p.id === providerId);
        if (!project || !provider) return;
        target = await threads.createThread({
          provider: provider.id,
          projectId: project.id,
          title: threadName(thread),
          // The agent's own defaults there, and the project's over them, as a new thread's picker starts with.
          options: { ...Object.fromEntries(provider.options.map((o) => [o.id, o.value])), ...(project.newThread?.provider === provider.id ? project.newThread.options : {}) },
          language: agentLanguageTag(agentLanguageChoice(), locale),
        });
        made.current = { where: hostId + where + providerId, thread: target };
      }
      await threads.startTurn({
        threadId: target.id,
        text: [record.note, words.trim()].filter(Boolean).join("\n\n"),
        // A long conversation can come to more than a message carries itself.
        attachments: await uploadAttachments(threads, target.id, [create(AttachmentSchema, { name: SENT_FILE, mimeType: "text/markdown", data: new TextEncoder().encode(record.transcript) })], () => {}),
      });
      const host = hosts?.find((h) => h.id === hostId);
      const sent = { hostId, threadId: target.id };
      // Sent already: a note that could not be written is said, and does not undo it. One watching a thread
      // someone else drives may send it on, and leaves no note in it, which is the driver's.
      await link.threads
        .noteSent({ threadId: thread.id, to: { ...sent, hostName: hostId === link.hostId ? "" : (host?.name ?? ""), threadTitle: threadName(target) } })
        .catch((e) => ConnectError.from(e).code !== Code.PermissionDenied && showError(e));
      toast.success(record.truncated ? t("send.sentCut") : t("send.sent"), { action: { label: t("send.open"), onClick: () => onOpen(sent.hostId, sent.threadId) } });
      onClose();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("send.title", { name: threadName(thread) })}</DialogTitle>
          <DialogDescription>{t("send.help")}</DialogDescription>
        </DialogHeader>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void send();
          }}
        >
          <Field>
            <FieldLabel>{t("send.host")}</FieldLabel>
            <Picker value={hostId} onChange={setHostId} options={(hosts ?? []).map((h) => ({ value: h.id, label: h.name }))} label={t("send.host")} disabled={busy || !hosts} className="w-full" />
          </Field>
          {error ? (
            <p className="text-destructive text-sm">{error}</p>
          ) : !there ? (
            <Spinner className="mx-auto my-2" />
          ) : options.length === 0 ? (
            <p className="text-muted-foreground text-sm">{t("send.nowhere")}</p>
          ) : (
            <>
              <Field>
                <FieldLabel>{t("send.where")}</FieldLabel>
                <Picker value={where} onChange={setWhere} options={options} label={t("send.where")} disabled={busy} className="w-full" placeholder={t("send.where")} />
              </Field>
              {project && (
                <Field>
                  <FieldLabel>{t("send.agent")}</FieldLabel>
                  <Picker value={providerId} onChange={setProviderId} options={there.providers.map((p) => ({ value: p.id, label: p.displayName || p.id }))} label={t("send.agent")} disabled={busy} className="w-full" />
                </Field>
              )}
              <Field>
                <FieldLabel htmlFor="send-words">{t("send.words")}</FieldLabel>
                <Textarea id="send-words" value={words} onChange={(e) => setWords(e.target.value)} placeholder={t("send.wordsHint")} rows={3} disabled={busy} />
              </Field>
            </>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={busy} onClick={onClose}>
              {t("send.cancel")}
            </Button>
            <Button type="submit" disabled={busy || !there || !where || (project !== undefined && !providerId)}>
              {busy && <Spinner data-icon="inline-start" />}
              {t("send.send")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
