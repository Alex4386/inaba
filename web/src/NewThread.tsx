import {
  ArrowUpIcon,
  FolderIcon,
  HistoryIcon,
  GitForkIcon,
  InfoIcon,
  SquareTerminalIcon,
  XIcon,
} from "lucide-react";
import { Head, pageTitle } from "@/lib/head";
import { type FormEvent, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import type { HostLink } from "./api";
import {
  type Attachment,
  type GitStatus,
  type Project,
  type Provider,
  ProviderSchema,
  ThreadMode,
} from "./gen/inaba/v1/host_pb";
import type { Host } from "./gen/inaba/v1/server_pb";
import { AttachmentImage } from "@/components/composer";
import { RecentThreads } from "@/components/recent-threads";
import { WhereCard } from "@/components/where-card";
import { ImportSessionDialog } from "@/components/import-session-dialog";
import { PeopleStack, usePeople } from "@/components/presence";
import { ProjectIcon } from "@/components/project-tree";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Picker } from "@/components/picker";
import { OptionsBar } from "@/components/options-bar";
import { PageHeader, PageTitle } from "@/components/page-header";
import { Progress } from "@/components/ui/progress";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { acceptAttachments, attachedBytes, maxPromptChars, readAttachment } from "@/lib/composer-input";
import { showError } from "@/lib/errors";
import { uploadAttachments } from "@/lib/upload";
import { cached, keep } from "@/lib/host-cache";
import { useI18n } from "@/lib/i18n";
import { agentLanguageChoice, agentLanguageTag } from "@/lib/settings";
import { useInTab, useTabMenu } from "@/lib/in-tab";
import { cn, shortPath } from "@/lib/utils";

/**
 * Whether a branch name looks valid to git, so a typo shows before the thread is started.
 * A mirror of git's own rule, `git check-ref-format --branch`, which the host enforces
 * (checkBranchName in internal/host/git.go) and answers with git's reason; this copy is
 * only quick feedback, so where the two differ the host's refusal is the one that holds.
 */
export function validBranchName(name: string): boolean {
  return (
    name !== "" &&
    name !== "@" &&
    !/[\s~^:?*[\\\x00-\x1f\x7f]/.test(name) &&
    !/\.\.|@\{|\/\/|\/\.|^[-./]|[./]$|\.lock$|\.lock\//.test(name)
  );
}

/** Starts a thread in a project straight from its first message. */
export function NewThreadView({
  link,
  host,
  project,
  onCreated,
}: {
  link: HostLink;
  host?: Host;
  project: Project;
  onCreated: (threadId: string) => void;
}) {
  const { t, locale } = useI18n();
  const inTab = useInTab();
  const people = usePeople();
  // The list last read from the host first, so the composer is there at once on a slow link.
  const [providers, setProviders] = useState<Provider[]>(() => cached(link.hostId, "providers", ProviderSchema) ?? []);
  // The project's defaults come first; each can still be changed here.
  const defaults = project.newThread;
  const [providerId, setProviderId] = useState(defaults?.provider ?? "");
  const [starting, setStarting] = useState(false);
  // Files still being read: a message sent now would go without them.
  const [reading, setReading] = useState(0);
  // The thread made by a send whose first message failed, so sending again uses it rather than making another.
  const made = useRef<string>(undefined);
  // Pasted or dropped files, sent with the first message as the thread's composer would.
  const [images, setImages] = useState<Attachment[]>([]);
  // The bytes of each attachment the host has, by place, while the first message's files go up.
  const [sent, setSent] = useState<number[]>();
  // Option choices made here, by option id, for the provider currently picked.
  const [chosen, setChosen] = useState<Record<string, string>>(
    defaults?.options ?? {},
  );
  // A worktree can be offered only where the project is a git repository.
  const [git, setGit] = useState<GitStatus>();
  const repository = Boolean(git?.repository);
  const [worktree, setWorktree] = useState(defaults?.worktree ?? false);
  // The new worktree's branch, empty for one the host names, and what it starts from.
  const [branch, setBranch] = useState("");
  const [base, setBase] = useState("");
  const [branches, setBranches] = useState<string[]>([]);
  const branchInvalid = branch.trim() !== "" && !validBranchName(branch.trim());
  // Open beside the composer on a wide screen; on a phone it would cover it, so it waits to be asked for.
  const [info, setInfo] = useState(() => window.innerWidth >= 768);
  useEffect(() => {
    link.git
      .getStatus({ projectId: project.id })
      .then(setGit, () => setGit(undefined));
  }, [link, project.id]);
  // Read once a worktree is wanted; the current branch is the base unless another is picked.
  useEffect(() => {
    if (!worktree || !repository) return;
    link.git.listBranches({ projectId: project.id }).then(
      (r) => {
        setBranches(r.branches);
        // A detached HEAD has no current branch; "HEAD" names that commit to git and to the picker.
        setBase((b) => b || r.current || "HEAD");
      },
      () => setBranches([]),
    );
  }, [link, project.id, worktree, repository]);
  useEffect(() => {
    link.threads
      .listProviders({})
      .then((r) => {
        keep(link.hostId, "providers", ProviderSchema, r.providers);
        setProviders(r.providers);
      }, showError);
  }, [link]);
  // Agents first: a message box is for talking to one.
  const provider =
    providers.find((p) => p.id === providerId) ??
    providers.find((p) => p.structured) ??
    providers[0];
  // Taking up a session the agent keeps, started outside inaba.
  const [importing, setImporting] = useState(false);
  // In a tab, Import a Session is in its …, not a button over the page.
  useTabMenu([{ label: t("import.title"), icon: <HistoryIcon />, disabled: !provider?.structured, onSelect: () => setImporting(true) }]);
  // An agent that also has a terminal can be started there instead of the chat.
  const [terminalMode, setTerminalMode] = useState(false);
  // Until the providers are in, the message box is offered as for an agent: typing need not wait, only sending does.
  const structured = (provider?.structured ?? true) && !(terminalMode && provider?.terminal);

  // As the thread's composer adds them, checked against the same limits; one placeholder per file being read.
  const addFiles = async (list: FileList) => {
    const files = acceptAttachments(list, images, t);
    setReading((n) => n + files.length);
    for (const file of files) {
      const attachment = await readAttachment(file);
      if (attachment) setImages((now) => [...now, attachment]);
      setReading((n) => n - 1);
    }
  };

  const start = async (text: string) => {
    if (!provider || starting || reading > 0 || (worktree && branchInvalid)) return;
    if (text.trim().length > maxPromptChars) {
      toast.error(t("composer.tooLong", { max: maxPromptChars.toLocaleString(locale) }));
      return;
    }
    setStarting(true);
    let thread;
    try {
      thread = made.current ? { id: made.current } : await link.threads.createThread({
        provider: provider.id,
        projectId: project.id,
        mode: structured ? ThreadMode.STRUCTURED : ThreadMode.TERMINAL,
        // What the picker shows is what the thread starts with: the values offered, as changed here.
        options: { ...Object.fromEntries(provider.options.map((o) => [o.id, o.value])), ...chosen },
        // The toggle is hidden outside a git repository, so a default of "worktree" cannot be turned off there; drop it.
        worktree: worktree && repository ? { branch: branch.trim(), base } : undefined,
        language: agentLanguageTag(agentLanguageChoice(), locale),
      });
    } catch (e) {
      showError(e);
      setStarting(false);
      return;
    }
    // The thread exists now. A failed first message stays here with its files, and sending again
    // goes to the same thread instead of starting a second one.
    made.current = thread.id;
    if (structured && (text || images.length > 0)) {
      try {
        const ready = await uploadAttachments(link.threads, thread.id, images, (index, bytes) => setSent((now) => (now ?? images.map(() => 0)).with(index, bytes)));
        await link.threads.startTurn({ threadId: thread.id, text, attachments: ready });
      } catch (e) {
        showError(e);
        setStarting(false);
        setSent(undefined);
        return;
      }
    }
    onCreated(thread.id);
  };
  const switchProvider = (id: string) => {
    setProviderId(id);
    // Another agent has other options.
    setChosen({});
  };
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const text = String(
      new FormData(event.currentTarget).get("text") ?? "",
    ).trim();
    if (text || images.length > 0 || !structured) void start(text);
  };

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <Head title={pageTitle(t("thread.new"), project.name)} project={project} />
      <PageHeader>
        <PageTitle>
          <ProjectIcon project={project} />
          <span className="text-muted-foreground truncate text-sm">
            {project.name}
          </span>
          <span className="text-muted-foreground">/</span>
          <h1 className="truncate text-sm font-medium">{t("thread.new")}</h1>
        </PageTitle>
        {/* The same toggle a thread has, for the card saying where a thread here would run. */}
        <PeopleStack
          className="ml-auto"
          people={people.filter(
            (p) => p.projectId === project.id && !p.threadId,
          )}
        />
        {/* In a tab, it is in the tab's … (useTabMenu). */}
        {!inTab && (
        <Button
          className={
            people.some((p) => p.projectId === project.id && !p.threadId)
              ? undefined
              : "ml-auto"
          }
          size="sm"
          variant="ghost"
          disabled={!provider?.structured}
          title={t("import.title")}
          onClick={() => setImporting(true)}
        >
          <HistoryIcon data-icon="inline-start" />
          <span className="hidden sm:inline">{t("import.title")}</span>
        </Button>
        )}
        <Button
          size="icon-sm"
          variant={info ? "secondary" : "ghost"}
          aria-pressed={info}
          aria-label={t("thread.info")}
          title={t("thread.info")}
          onClick={() => setInfo((v) => !v)}
        >
          <InfoIcon />
        </Button>
      </PageHeader>
      {importing && provider && (
        <ImportSessionDialog
          link={link}
          provider={provider}
          projectId={project.id}
          language={agentLanguageTag(agentLanguageChoice(), locale)}
          onClose={() => setImporting(false)}
          onThread={onCreated}
        />
      )}
      {info && (
        <WhereCard
          host={host}
          cwd={project.cwd}
          git={git}
          // Under the header; in a tab, right under the tab bar, which has its buttons.
          className={cn("animate-in fade-in-0 zoom-in-95 slide-in-from-top-2 duration-100 absolute right-3 z-10", inTab ? "top-2" : "top-14")}
        />
      )}
      <form
        onSubmit={submit}
        className="mx-auto flex w-full max-w-3xl flex-1 flex-col justify-center gap-6 px-4 pb-24"
      >
        <div className="grid gap-1 text-center">
          <h2 className="text-xl font-medium tracking-tight text-balance sm:text-2xl">
            {t("new.heading", { name: project.name })}
          </h2>
          <p className="text-muted-foreground text-sm">
            {shortPath(project.cwd)}
          </p>
        </div>
        <div
          className="bg-card focus-within:ring-ring/50 grid gap-2 rounded-xl border p-2 shadow-xs focus-within:ring-3"
          onDragOver={(e) => e.preventDefault()}
          onDrop={(e) => {
            if (e.dataTransfer.files.length === 0) return;
            e.preventDefault();
            if (structured && !starting) void addFiles(e.dataTransfer.files);
          }}
        >
          {structured && (images.length > 0 || reading > 0) && (
            <ul className="flex flex-wrap gap-1.5 px-1 pt-1" aria-label={t("composer.attachments")}>
              {images.map((image, i) => (
                <li key={i} className="relative">
                  <AttachmentImage attachment={image} className={image.mimeType.startsWith("image/") ? "size-14" : undefined} />
                  {sent && (sent[i] > 0 || !image.mimeType.startsWith("image/")) && (
                    <Progress value={(100 * sent[i]) / attachedBytes(image)} aria-label={image.name} className="mt-1" />
                  )}
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="secondary"
                    className="absolute -top-1.5 -right-1.5 rounded-full border"
                    aria-label={t("composer.remove", { name: image.name })}
                    title={t("composer.remove", { name: image.name })}
                    disabled={starting}
                    onClick={() => setImages((now) => now.filter((_, j) => j !== i))}
                  >
                    <XIcon />
                  </Button>
                </li>
              ))}
              {Array.from({ length: reading }, (_, i) => (
                <li key={`reading-${i}`} className="bg-muted flex size-14 items-center justify-center rounded-lg border">
                  <Spinner />
                </li>
              ))}
            </ul>
          )}
          {structured ? (
            <Textarea
              name="text"
              autoFocus
              disabled={starting}
              onPaste={(e) => {
                if (e.clipboardData.files.length === 0) return;
                e.preventDefault();
                void addFiles(e.clipboardData.files);
              }}
              placeholder={t("chat.placeholder")}
              aria-label={t("chat.message")}
              rows={3}
              className="max-h-64 resize-none border-0 bg-transparent shadow-none focus-visible:ring-0 dark:bg-transparent"
              onKeyDown={(e) => {
                if (
                  e.key === "Enter" &&
                  !e.shiftKey &&
                  !e.nativeEvent.isComposing
                ) {
                  e.preventDefault();
                  e.currentTarget.form?.requestSubmit();
                }
              }}
            />
          ) : (
            <p className="text-muted-foreground px-2.5 py-3 text-sm">
              {t("new.terminalHelp")}
            </p>
          )}
          <div className="flex flex-wrap items-center gap-1.5">
            {repository && (
              <Button
                type="button"
                size="sm"
                variant={worktree ? "secondary" : "ghost"}
                aria-pressed={worktree}
                title={t("git.worktreeHelp")}
                onClick={() => setWorktree((v) => !v)}
              >
                {/* Says where the thread will work, not what clicking does. */}
                {worktree ? <GitForkIcon data-icon="inline-start" /> : <FolderIcon data-icon="inline-start" />}
                {t(worktree ? "git.worktree" : "git.projectFolder")}
              </Button>
            )}
            {/* By the send button: the model picker, whose side switches providers, whether they have models or not. */}
            <div className="ml-auto flex min-w-0 items-center gap-1.5">
              {/* What this agent offered the last time it ran here; applied once the new thread is up. */}
              {provider && (
                <OptionsBar
                  // In its terminal the agent's CLI has its own settings; the host applies none of these there.
                  options={!structured ? [] : provider.options.map((o) => ({
                    ...o,
                    value: chosen[o.id] ?? o.value,
                  }))}
                  onSet={(id, value) =>
                    setChosen((c) => ({ ...c, [id]: value }))
                  }
                  providers={providers.map((p) => ({
                    id: p.id,
                    name: p.displayName || p.id,
                    icon: p.icon,
                    terminal: !p.structured,
                    switchable: p.structured && p.terminal,
                  }))}
                  provider={provider.id}
                  onProvider={switchProvider}
                  terminalMode={terminalMode}
                  onTerminalMode={setTerminalMode}
                />
              )}
              {structured ? (
                <Button
                  type="submit"
                  size="icon"
                  disabled={starting || !provider || reading > 0 || (worktree && branchInvalid)}
                  aria-label={t("chat.send")}
                  title={t("chat.send")}
                >
                  {starting ? <Spinner /> : <ArrowUpIcon />}
                </Button>
              ) : (
                <Button type="submit" disabled={starting || !provider || (worktree && branchInvalid)}>
                  {starting ? <Spinner data-icon="inline-start" /> : <SquareTerminalIcon data-icon="inline-start" />}
                  {t("new.openTerminal")}
                </Button>
              )}
            </div>
          </div>
          {repository && worktree && (
            <div className="grid gap-1 border-t px-1 pt-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <Input
                  value={branch}
                  onChange={(e) => setBranch(e.target.value)}
                  // Enter that commits an IME composition must not submit the form, as in the message box.
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && e.nativeEvent.isComposing) e.preventDefault();
                  }}
                  placeholder={t("new.branchPlaceholder")}
                  aria-label={t("new.branchName")}
                  aria-invalid={branchInvalid || undefined}
                  aria-describedby={branchInvalid ? "new-thread-branch-error" : undefined}
                  spellCheck={false}
                  autoCapitalize="off"
                  className="h-7 w-auto min-w-40 flex-1 md:text-xs"
                />
                <span className="text-muted-foreground text-xs">{t("new.branchFrom")}</span>
                {/* Until the list arrives the base stays empty, which the host reads as the current commit. */}
                {branches.length > 0 && (
                  <Picker
                    size="sm"
                    value={base}
                    onChange={setBase}
                    options={(branches.includes(base) ? branches : [base, ...branches]).map((b) => ({ value: b, label: b }))}
                    label={t("new.baseBranch")}
                    className="max-w-48"
                  />
                )}
              </div>
              {branchInvalid && (
                <p id="new-thread-branch-error" role="alert" className="text-destructive px-1 text-xs">
                  {t("new.branchInvalid")}
                </p>
              )}
            </div>
          )}
        </div>
        {/* The project's threads to go back to, where the window is tall enough to show them below the box. */}
        <RecentThreads link={link} projectId={project.id} onOpen={onCreated} className="hidden max-w-none [@media(min-height:720px)]:block" />
      </form>
    </div>
  );
}
