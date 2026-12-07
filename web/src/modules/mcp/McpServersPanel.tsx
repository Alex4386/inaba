import { create } from "@bufbuild/protobuf";
import { DownloadIcon, GlobeIcon, LogInIcon, LogOutIcon, PencilIcon, PlusIcon, SquareTerminalIcon, Trash2Icon } from "lucide-react";
import { type FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { ConfirmDialog } from "@/components/dialogs";
import { Picker } from "@/components/picker";
import { Card, Row } from "@/components/section-dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { type Project, ProjectSchema, ProjectService } from "@/gen/inaba/v1/host_pb";
import { type ImportableMcpServer, type McpServer, McpServerSchema, McpService, McpSignIn } from "@/gen/inaba/v1/mcp_pb";
import { errorText, showError } from "@/lib/errors";
import { cached, keep } from "@/lib/host-cache";
import { useI18n } from "@/lib/i18n";
import { useModuleSettings } from "@/modules/module-settings";

/** "KEY=value" lines, the way env files read, to a map; and back. */
export const parsePairs = (text: string, sep: string) =>
  Object.fromEntries(
    text
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean)
      .map((line) => {
        const at = line.indexOf(sep);
        return at < 0 ? [line, ""] : [line.slice(0, at).trim(), line.slice(at + sep.length).trim()];
      }),
  );
export const showPairs = (pairs: Record<string, string>, sep: string) =>
  Object.entries(pairs)
    .map(([k, v]) => `${k}${sep}${v}`)
    .join("\n");

// A sign-in that comes back to the host's loopback finishes by itself only in a browser on the host.
const onTheHost = ["localhost", "127.0.0.1", "[::1]"].includes(window.location.hostname);

/** The MCP servers this host gives its threads' agents. */
export function McpServersPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const link = useMemo(() => ({ mcp: onHost(hostId, McpService), projects: onHost(hostId, ProjectService) }), [hostId]);
  // Undefined until the host answers, so loading does not look like having none.
  const [servers, setServers] = useState<McpServer[]>();
  // The projects last read from this host, at once, for the scopes' names.
  const [projects, setProjects] = useState<Project[] | undefined>(() => cached(hostId, "projects", ProjectSchema));
  const [editing, setEditing] = useState<McpServer>();
  const [removing, setRemoving] = useState<McpServer>();
  const [importing, setImporting] = useState(false);
  // Servers whose sign-in, begun here, comes back to the host's loopback.
  const [loopback, setLoopback] = useState<string[]>([]);
  // null on a host from before the setting, which then shows none.
  const { settings, saving, save: saveSettings } = useModuleSettings(link.mcp, (c) => c.getMcpSettings({}));

  const refresh = useCallback(() => {
    link.mcp.listMcpServers({}).then((r) => setServers(r.servers), (e) => (showError(e), setServers((s) => s ?? [])));
    link.projects.listProjects({}).then((r) => (keep(hostId, "projects", ProjectSchema, r.projects), setProjects(r.projects)), showError);
  }, [link, hostId]);
  useEffect(() => {
    refresh();
    // Coming back from signing in, in another tab, shows how it went.
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, [refresh]);

  // The host asks an address server whether it needs signing in after it is saved: look again once it has had time.
  const save = (m: McpServer) => (m.id ? link.mcp.updateMcpServer(m) : link.mcp.createMcpServer(m)).then(() => (refresh(), m.url && setTimeout(refresh, 2000)));
  const signIn = (m: McpServer) => {
    // Opened at the click, before the host answers, as browsers block windows opened later.
    const tab = window.open("", "_blank");
    link.mcp.beginMcpServerSignIn({ id: m.id, redirectUri: `${window.location.origin}/oauth/mcp/${hostId}/callback` }).then(
      (r) => {
        if (r.redirectUri.startsWith("http://127.0.0.1")) setLoopback((now) => [...now, m.id]);
        if (!tab) return void window.open(r.authorizationUrl, "_blank", "noopener");
        tab.opener = null;
        tab.location.href = r.authorizationUrl;
      },
      (e) => (tab?.close(), showError(e), refresh()),
    );
  };
  const signOut = (m: McpServer) => link.mcp.signOutMcpServer({ id: m.id }).then(refresh, showError);
  const signInState: Partial<Record<McpSignIn, string>> = {
    [McpSignIn.SIGNED_OUT]: t("mcp.signedOut"),
    [McpSignIn.SIGNED_IN]: t("mcp.signedIn"),
    [McpSignIn.EXPIRED]: t("mcp.expired"),
  };
  // Blank until the projects are known, rather than ids that turn into names.
  const scope = (m: McpServer) =>
    m.projectIds.length === 0 ? t("mcp.everyThread") : projects && m.projectIds.map((id) => projects.find((p) => p.id === id)?.name ?? id).join(", ");

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <p className="text-muted-foreground min-w-48 flex-1 text-sm">{t("mcp.description")}</p>
        <Button variant="outline" onClick={() => setImporting(true)}>
          <DownloadIcon data-icon="inline-start" />
          {t("mcp.import")}
        </Button>
        <Button onClick={() => setEditing(create(McpServerSchema, { enabled: true }))}>
          <PlusIcon data-icon="inline-start" />
          {t("mcp.add")}
        </Button>
      </div>
      {!servers ? (
        <Spinner />
      ) : servers.length > 0 && (
        <Card>
          {servers.map((m) => (
            <div key={m.id} className="grid gap-3 px-4 py-3">
              {/* As a settings row: the name and address keep their width, the buttons go below them on a phone. */}
              <div className="flex flex-wrap items-center gap-3">
                {m.url ? <GlobeIcon className="text-muted-foreground size-4 shrink-0" /> : <SquareTerminalIcon className="text-muted-foreground size-4 shrink-0" />}
                <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
                  <span className="text-sm font-medium">{m.name}</span>
                  <code className="text-muted-foreground truncate text-xs" title={m.url || [m.command, ...m.args].join(" ")}>
                    {m.url || [m.command, ...m.args].join(" ")}
                  </code>
                  <span className="text-muted-foreground text-xs">{[scope(m), signInState[m.signIn]].filter(Boolean).join(" · ")}</span>
                </div>
                <div className="ml-auto flex items-center gap-3">
                  {m.signIn === McpSignIn.SIGNED_IN ? (
                    <Button size="sm" variant="ghost" onClick={() => signOut(m)}>
                      <LogOutIcon data-icon="inline-start" />
                      {t("mcp.signOut")}
                    </Button>
                  ) : (m.signIn === McpSignIn.SIGNED_OUT || m.signIn === McpSignIn.EXPIRED) && (
                    <Button size="sm" variant="outline" onClick={() => signIn(m)}>
                      <LogInIcon data-icon="inline-start" />
                      {m.signIn === McpSignIn.EXPIRED ? t("mcp.signInAgain") : t("mcp.signIn")}
                    </Button>
                  )}
                  <Switch
                    checked={m.enabled}
                    aria-label={t("mcp.enabled")}
                    title={t("mcp.enabled")}
                    onCheckedChange={(enabled) => {
                      setServers((now) => now?.map((x) => (x.id === m.id ? { ...x, enabled } : x)));
                      save({ ...m, enabled }).catch((e) => {
                        showError(e);
                        refresh();
                      });
                    }}
                  />
                  <Button size="icon-sm" variant="ghost" aria-label={t("mcp.edit")} title={t("mcp.edit")} onClick={() => setEditing(m)}>
                    <PencilIcon />
                  </Button>
                  <Button size="icon-sm" variant="ghost" aria-label={t("mcp.delete")} title={t("mcp.delete")} onClick={() => setRemoving(m)}>
                    <Trash2Icon />
                  </Button>
                </div>
              </div>
              {/* Also for a sign-in an agent began, whose page was opened elsewhere. */}
              {!onTheHost && (m.signIn === McpSignIn.SIGNED_OUT || m.signIn === McpSignIn.EXPIRED) && (loopback.includes(m.id) || (m.localSignIn && !m.oauthClientId)) && (
                <PasteCallback id={`mcp-callback-${m.id}`} finish={(callbackUrl) => link.mcp.completeMcpServerSignIn({ id: m.id, callbackUrl }).then(refresh)} />
              )}
            </div>
          ))}
        </Card>
      )}
      {settings && (
        <Card>
          <Row title={t("mcp.agentsSetUp")} description={t("mcp.agentsSetUpHelp")}>
            <Switch
              checked={settings.agentsSetUp}
              aria-label={t("mcp.agentsSetUp")}
              disabled={saving}
              onCheckedChange={(agentsSetUp) => void saveSettings(link.mcp.saveMcpSettings({ ...settings, agentsSetUp }))}
            />
          </Row>
        </Card>
      )}
      <ImportDialog open={importing} onClose={() => setImporting(false)} client={link.mcp} have={servers ?? []} projects={projects ?? []} onDone={refresh} />
      <McpServerDialog server={editing} projects={projects ?? []} onClose={() => setEditing(undefined)} onSave={save} />
      <ConfirmDialog
        open={removing !== undefined}
        onClose={() => setRemoving(undefined)}
        title={t("mcp.deleteTitle", { name: removing?.name ?? "" })}
        description={t("mcp.deleteHelp")}
        cancel={t("project.keep")}
        confirm={t("mcp.delete")}
        destructive
        onConfirm={() => removing && link.mcp.deleteMcpServer({ id: removing.id }).then(refresh, showError)}
      />
    </div>
  );
}

/** Where a sign-in that came back to the host's loopback ended, pasted from a browser that could not load it. */
function PasteCallback({ id, finish }: { id: string; finish: (callbackUrl: string) => Promise<unknown> }) {
  const { t } = useI18n();
  const [url, setUrl] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError("");
    finish(url.trim())
      .then(() => setUrl(""), (e) => setError(errorText(e)))
      .finally(() => setBusy(false));
  };
  return (
    <form onSubmit={submit}>
      <Field>
        <FieldLabel htmlFor={id}>{t("mcp.pasteCallback")}</FieldLabel>
        <div className="flex gap-2">
          <Input id={id} value={url} onChange={(e) => setUrl(e.target.value)} placeholder="http://127.0.0.1:…" className="font-mono" autoComplete="off" disabled={busy} required />
          <Button type="submit" variant="outline" disabled={busy || !url.trim()}>
            {busy && <Spinner data-icon="inline-start" />}
            {t("mcp.finishSignIn")}
          </Button>
        </div>
        {error && <FieldError>{error}</FieldError>}
      </Field>
    </form>
  );
}

/** Other agents' MCP servers on the host, or those in pasted text, each picked to add as it is. */
function ImportDialog({ open, onClose, client, have, projects, onDone }: { open: boolean; onClose: () => void; client: ReturnType<typeof onHost<typeof McpService>>; have: McpServer[]; projects: Project[]; onDone: () => void }) {
  const { t } = useI18n();
  const [agents, setAgents] = useState<string[]>();
  const [agent, setAgent] = useState("");
  const [text, setText] = useState("");
  // Whether the list is what the text held, not an agent's; and why the host could not read the text.
  const [pasted, setPasted] = useState(false);
  const [reading, setReading] = useState(false);
  const [error, setError] = useState("");
  const [found, setFound] = useState<ImportableMcpServer[]>();
  const [picked, setPicked] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  // Nothing is read until an agent is chosen: first only which agents there are.
  useEffect(() => {
    if (!open) return;
    setAgents(undefined);
    setAgent("");
    setText("");
    setPasted(false);
    client.listImportableMcpServers({}).then((r) => setAgents(r.agents), (e) => (showError(e), setAgents([])));
  }, [open, client]);
  useEffect(() => {
    setFound(undefined);
    setPicked([]);
    if (!open || !agent) return;
    client.listImportableMcpServers({ agent }).then((r) => setFound(r.servers), (e) => (showError(e), setFound([])));
  }, [open, client, agent]);
  const read = () => {
    setAgent("");
    setPasted(true);
    setError("");
    setFound(undefined);
    setPicked([]);
    // The agent picker waits meanwhile, so an agent's list cannot come back under the pasted one, or the other way.
    setReading(true);
    client
      .listImportableMcpServers({ text })
      .then(
        (r) => setFound(r.servers),
        (e) => (setError(errorText(e)), setFound([])),
      )
      .finally(() => setReading(false));
  };
  // A name the host has, or one of the same name picked already, cannot be added again.
  const taken = (i: number) => {
    const name = found?.[i].server?.name;
    return have.some((m) => m.name === name) || picked.some((j) => j !== i && found?.[j].server?.name === name);
  };
  const add = async () => {
    setBusy(true);
    try {
      for (const i of picked) {
        const m = found?.[i].server;
        if (m) await client.createMcpServer(m);
      }
      onClose();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
      onDone();
    }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t("mcp.importTitle")}</DialogTitle>
          <DialogDescription>{t("mcp.importHelp")}</DialogDescription>
        </DialogHeader>
        {!agents ? (
          <Spinner />
        ) : (
          <>
            <Field>
              <FieldLabel>{t("mcp.importFrom")}</FieldLabel>
              <Picker label={t("mcp.importFrom")} placeholder={t("mcp.importPick")} value={agent} onChange={(a) => (setPasted(false), setError(""), setAgent(a))} disabled={busy || reading} options={agents.map((a) => ({ value: a, label: a }))} />
            </Field>
            <Field>
              <FieldLabel htmlFor="import-text">{t("mcp.importPaste")}</FieldLabel>
              <Textarea id="import-text" value={text} onChange={(e) => setText(e.target.value)} disabled={busy || reading} rows={4} className="font-mono" />
              <FieldDescription>{t("mcp.importPasteHelp")}</FieldDescription>
              <Button variant="outline" className="justify-self-start" disabled={busy || reading || (!!agent && !found) || !text.trim()} onClick={read}>
                {t("mcp.importRead")}
              </Button>
            </Field>
            {!agent && !pasted ? null : !found ? (
              <Spinner />
            ) : error ? (
              <FieldError>{error}</FieldError>
            ) : found.length === 0 ? (
              <p className="text-muted-foreground text-sm">{pasted ? t("mcp.importPastedNone") : t("mcp.importNone", { agent })}</p>
            ) : (
              <Card>
                {found.map((f, i) => {
                  const m = f.server;
                  if (!m) return null;
                  const had = have.some((x) => x.name === m.name);
                  const id = `import-${i}`;
                  return (
                    <div key={id} className="flex items-start gap-3 px-4 py-3">
                      <Checkbox id={id} className="mt-0.5" checked={picked.includes(i)} disabled={busy || taken(i)} onCheckedChange={(on) => setPicked((p) => (on ? [...p, i] : p.filter((j) => j !== i)))} />
                      <Label htmlFor={id} className="grid min-w-0 flex-1 gap-0.5 font-normal">
                        <span className="text-sm font-medium">{m.name}</span>
                        <code className="text-muted-foreground truncate text-xs" title={f.paths.join("\n")}>
                          {m.url || [m.command, ...m.args].join(" ")}
                        </code>
                        <span className="text-muted-foreground text-xs">
                          {[m.projectIds.length ? m.projectIds.map((id) => projects.find((p) => p.id === id)?.name ?? id).join(", ") : t("mcp.everyThread"), had && t("mcp.importHad")].filter(Boolean).join(" · ")}
                        </span>
                      </Label>
                    </div>
                  );
                })}
              </Card>
            )}
          </>
        )}
        <DialogFooter>
          <Button disabled={busy || picked.length === 0} onClick={() => void add()}>
            {busy && <Spinner data-icon="inline-start" />}
            {t("mcp.importAdd", { count: String(picked.length) })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function McpServerDialog({ server, projects, onClose, onSave }: { server?: McpServer; projects: Project[]; onClose: () => void; onSave: (m: McpServer) => Promise<unknown> }) {
  const { t } = useI18n();
  const [name, setName] = useState("");
  const [kind, setKind] = useState<"command" | "url">("command");
  const [command, setCommand] = useState("");
  const [args, setArgs] = useState("");
  const [env, setEnv] = useState("");
  const [url, setUrl] = useState("");
  const [headers, setHeaders] = useState("");
  const [clientId, setClientId] = useState("");
  // Write-only: the host never sends a stored secret back, so empty keeps it.
  const [clientSecret, setClientSecret] = useState("");
  const [localSignIn, setLocalSignIn] = useState(false);
  const [projectIds, setProjectIds] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!server) return;
    setName(server.name);
    setKind(server.url ? "url" : "command");
    setCommand(server.command);
    setArgs(server.args.join("\n"));
    setEnv(showPairs(server.env, "="));
    setUrl(server.url);
    setHeaders(showPairs(server.headers, ": "));
    setClientId(server.oauthClientId);
    setClientSecret("");
    setLocalSignIn(server.localSignIn);
    setProjectIds(server.projectIds);
  }, [server]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!server || busy) return;
    const lines = (text: string) =>
      text
        .split("\n")
        .map((l) => l.trim())
        .filter(Boolean);
    const next = create(McpServerSchema, {
      id: server.id,
      name,
      enabled: server.enabled,
      projectIds,
      ...(kind === "command" ? { command, args: lines(args), env: parsePairs(env, "=") } : { url, headers: parsePairs(headers, ":"), oauthClientId: clientId.trim(), oauthClientSecret: clientSecret, localSignIn }),
    });
    setBusy(true);
    try {
      await onSave(next);
      onClose();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={server !== undefined} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{server?.id ? t("mcp.edit") : t("mcp.add")}</DialogTitle>
          <DialogDescription>{t("mcp.dialogHelp")}</DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="grid gap-4">
          <Field>
            <FieldLabel htmlFor="mcp-name">{t("common.name")}</FieldLabel>
            <Input id="mcp-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="playwright" autoFocus required />
          </Field>
          <Field>
            <FieldLabel>{t("mcp.kind")}</FieldLabel>
            <Picker
              label={t("mcp.kind")}
              value={kind}
              onChange={setKind}
              options={[
                { value: "command", label: t("mcp.command") },
                { value: "url", label: t("mcp.url") },
              ]}
            />
          </Field>
          {kind === "command" ? (
            <>
              <Field>
                <FieldLabel htmlFor="mcp-command">{t("mcp.command")}</FieldLabel>
                <Input id="mcp-command" value={command} onChange={(e) => setCommand(e.target.value)} placeholder="npx" className="font-mono" required />
              </Field>
              <Field>
                <FieldLabel htmlFor="mcp-args">{t("mcp.args")}</FieldLabel>
                <Textarea id="mcp-args" value={args} onChange={(e) => setArgs(e.target.value)} placeholder={"@playwright/mcp@latest\n--headless"} rows={3} className="font-mono" />
                <FieldDescription>{t("mcp.argsHelp")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="mcp-env">{t("mcp.env")}</FieldLabel>
                <Textarea id="mcp-env" value={env} onChange={(e) => setEnv(e.target.value)} placeholder="API_KEY=…" rows={2} className="font-mono" />
              </Field>
            </>
          ) : (
            <>
              <Field>
                <FieldLabel htmlFor="mcp-url">{t("mcp.url")}</FieldLabel>
                <Input id="mcp-url" type="url" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://" className="font-mono" required />
                <FieldDescription>{t("mcp.urlHelp")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="mcp-headers">{t("mcp.headers")}</FieldLabel>
                <Textarea id="mcp-headers" value={headers} onChange={(e) => setHeaders(e.target.value)} placeholder="Authorization: Bearer …" rows={2} className="font-mono" />
              </Field>
              <Field>
                <FieldLabel htmlFor="mcp-client-id">{t("mcp.clientId")}</FieldLabel>
                <Input id="mcp-client-id" value={clientId} onChange={(e) => setClientId(e.target.value)} className="font-mono" autoComplete="off" />
                <FieldDescription>{t("mcp.clientIdHelp")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="mcp-client-secret">{t("mcp.clientSecret")}</FieldLabel>
                <Input
                  id="mcp-client-secret"
                  type="password"
                  value={clientSecret}
                  onChange={(e) => setClientSecret(e.target.value)}
                  placeholder={server?.oauthClientSecretSet && clientId === server.oauthClientId ? "••••••••" : undefined}
                  className="font-mono"
                  autoComplete="new-password"
                />
                {server?.oauthClientSecretSet && clientId === server.oauthClientId && <FieldDescription>{t("mcp.clientSecretSet")}</FieldDescription>}
              </Field>
              <Field orientation="horizontal">
                <FieldContent>
                  <FieldLabel htmlFor="mcp-local-sign-in">{t("mcp.localSignIn")}</FieldLabel>
                  <FieldDescription>{t("mcp.localSignInHelp")}</FieldDescription>
                </FieldContent>
                <Switch id="mcp-local-sign-in" checked={localSignIn} onCheckedChange={setLocalSignIn} />
              </Field>
            </>
          )}
          {projects.length > 0 && (
            <Field>
              <FieldLabel>{t("mcp.projects")}</FieldLabel>
              <div className="grid gap-1.5">
                {projects.map((p) => (
                  <Label key={p.id} className="font-normal">
                    <Checkbox checked={projectIds.includes(p.id)} onCheckedChange={(on) => setProjectIds((now) => (on ? [...now, p.id] : now.filter((x) => x !== p.id)))} />
                    {p.name}
                  </Label>
                ))}
              </div>
              <FieldDescription>{t("mcp.projectsHelp")}</FieldDescription>
            </Field>
          )}
          <DialogFooter>
            <Button type="submit" disabled={busy}>
              {busy && <Spinner data-icon="inline-start" />}
              {server?.id ? t("common.save") : t("common.create")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
