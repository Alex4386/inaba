import { CheckIcon, ChevronDownIcon, ExternalLinkIcon, LaptopIcon, ShieldAlertIcon, SmartphoneIcon } from "lucide-react";
import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { auth, hosts as hostsApi } from "@/api";
import { Secret } from "@/components/dialogs";
import { Logo } from "@/components/logo";
import { Alert, AlertDescription, AlertTitle } from "@/components/reui/alert";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import type { Host, HostLogin } from "@/gen/inaba/v1/server_pb";
import { errorText } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { cn, repository } from "@/lib/utils";

/** Where a code waits while its user signs in, which may leave the page for an identity provider. */
export const DEVICE_CODE_KEY = "inaba.deviceCode";

/** The page `inaba login` links to, /ui/device?code=...: a signed-in user checks the machine's code and approves it as a host,
 * or, for an app signing in on another device (login.app), signs that app in as themselves. */
export function DeviceApproval({ code: initial, user, canShare, onDone }: { code: string; user: string; canShare: boolean; onDone: (host?: Host) => void }) {
  const { t } = useI18n();
  const [code, setCode] = useState(initial);
  const [login, setLogin] = useState<HostLogin>();
  const [name, setName] = useState("");
  const [shared, setShared] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ approved: boolean; host?: Host }>();

  const look = (c: string) => {
    setError("");
    setBusy(true);
    hostsApi
      .getHostLogin({ userCode: c })
      .then((l) => {
        setLogin(l);
        setName(l.name);
      }, (e) => setError(errorText(e)))
      .finally(() => setBusy(false));
  };
  useEffect(() => {
    if (initial) look(initial);
  }, [initial]);

  const act = (approve: boolean) => {
    if (!login) return;
    setBusy(true);
    setError("");
    (!approve
      ? hostsApi.denyHostLogin({ userCode: login.userCode }).then(() => setResult({ approved: false }))
      : login.app
        ? auth.approveAppLogin({ userCode: login.userCode }).then(() => setResult({ approved: true }))
        : hostsApi.approveHostLogin({ userCode: login.userCode, name, shared }).then((host) => setResult({ approved: true, host })))
      .catch((e) => setError(errorText(e)))
      .finally(() => setBusy(false));
  };

  return (
    <main className="bg-muted grid min-h-svh place-items-center p-4">
      <div className="grid w-full max-w-md gap-6">
        <div className="flex items-center justify-center gap-2 text-lg font-semibold">
          <div className="bg-primary text-primary-foreground flex size-8 items-center justify-center rounded-lg">
            <Logo className="size-5" />
          </div>
          inaba
        </div>
        <div className="bg-card grid gap-5 rounded-xl border p-6 shadow-xs">
          {result ? (
            <div className="grid justify-items-center gap-3 py-2 text-center">
              <div className={cn("flex size-12 items-center justify-center rounded-full", result.approved ? "bg-success/10 text-success" : "bg-muted text-muted-foreground")}>
                {result.approved ? <CheckIcon className="size-6" /> : <ShieldAlertIcon className="size-6" />}
              </div>
              <h1 className="font-medium">{result.host ? t("device.approved", { name: result.host.name }) : result.approved ? t("device.appApproved") : t("device.denied")}</h1>
              <p className="text-muted-foreground text-sm">
                {t(login?.app ? (result.approved ? "device.appApprovedHelp" : "device.appDeniedHelp") : result.approved ? "device.approvedHelp" : "device.deniedHelp")}
              </p>
              <Button className="mt-2" onClick={() => onDone(result.host)}>
                {t("device.open")}
              </Button>
            </div>
          ) : !login ? (
            <form
              className="grid gap-4"
              onSubmit={(e: FormEvent) => {
                e.preventDefault();
                look(code);
              }}
            >
              <div className="grid gap-1">
                <h1 className="font-medium">{t("device.title")}</h1>
                <p className="text-muted-foreground text-sm">{t("device.enterCode")}</p>
              </div>
              <Input
                aria-label={t("device.code")}
                className="h-14 text-center font-mono text-2xl tracking-[0.3em] uppercase"
                value={code}
                onChange={(e) => setCode(e.target.value.toUpperCase())}
                placeholder="BCDF-GHJK"
                autoFocus
                autoComplete="off"
                spellCheck={false}
                maxLength={9}
              />
              {error && (
                <Alert variant="destructive">
                  <AlertDescription>{error}</AlertDescription>
                </Alert>
              )}
              <Button type="submit" disabled={busy || code.replace(/[^A-Z]/g, "").length !== 8}>
                {busy && <Spinner data-icon="inline-start" />}
                {t("device.continue")}
              </Button>
              <Button type="button" variant="ghost" onClick={() => onDone()}>
                {t("device.cancel")}
              </Button>
            </form>
          ) : (
            <form
              className="grid gap-5"
              onSubmit={(e: FormEvent) => {
                e.preventDefault();
                act(true);
              }}
            >
              <div className="grid gap-1">
                <h1 className="font-medium">{t(login.app ? "device.appConfirmTitle" : "device.confirmTitle")}</h1>
                <p className="text-muted-foreground text-sm">{login.app ? t("device.appConfirmHelp", { name: user }) : t("device.confirmHelp")}</p>
              </div>
              <div className="bg-muted/50 flex items-center gap-3 rounded-lg border p-3">
                {login.app ? <SmartphoneIcon className="text-muted-foreground size-5 shrink-0" /> : <LaptopIcon className="text-muted-foreground size-5 shrink-0" />}
                <div className="grid min-w-0 flex-1 gap-0.5">
                  <span className="truncate text-sm font-medium">{login.name || t(login.app ? "device.appUnnamed" : "device.unnamed")}</span>
                  {login.address && <span className="text-muted-foreground truncate text-xs">{t("device.from", { address: login.address })}</span>}
                </div>
                <code className="bg-background rounded-md border px-2 py-1 font-mono text-sm tracking-widest">{login.userCode}</code>
              </div>
              {!login.app && (
                <Field>
                  <FieldLabel htmlFor="host-name">{t("device.name")}</FieldLabel>
                  <Input id="host-name" value={name} onChange={(e) => setName(e.target.value)} required />
                </Field>
              )}
              {!login.app && canShare && (
                <Field>
                  <FieldLabel>{t("device.who")}</FieldLabel>
                  <div className="grid grid-cols-2 gap-2">
                    {[false, true].map((s) => (
                      <button
                        key={String(s)}
                        type="button"
                        aria-pressed={shared === s}
                        onClick={() => setShared(s)}
                        className={cn("hover:bg-muted/50 grid gap-0.5 rounded-lg border p-3 text-left", shared === s && "border-primary ring-primary/20 ring-2")}
                      >
                        <span className="text-sm font-medium">{t(s ? "device.shared" : "device.personal")}</span>
                        <span className="text-muted-foreground text-xs">{t(s ? "device.sharedHelp" : "device.personalHelp")}</span>
                      </button>
                    ))}
                  </div>
                  <FieldDescription>{t("device.whoHelp")}</FieldDescription>
                </Field>
              )}
              {error && (
                <Alert variant="destructive">
                  <AlertDescription>{error}</AlertDescription>
                </Alert>
              )}
              <div className="grid grid-cols-2 gap-2">
                <Button type="button" variant="outline" disabled={busy} onClick={() => act(false)}>
                  {t("device.deny")}
                </Button>
                <Button type="submit" disabled={busy}>
                  {busy && <Spinner data-icon="inline-start" />}
                  {t("device.approve")}
                </Button>
              </div>
            </form>
          )}
        </div>
      </div>
    </main>
  );
}

/** One numbered step of a guide. */
function Step({ n, title, optional, children }: { n: number; title: string; optional?: boolean; children?: ReactNode }) {
  const { t } = useI18n();
  return (
    <li className="flex gap-3">
      <span
        className={cn(
          "flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-medium tabular-nums",
          optional ? "border-border text-muted-foreground border border-dashed" : "bg-primary text-primary-foreground",
        )}
      >
        {n}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-2 pt-0.5">
        <p className="text-sm font-medium">
          {optional && <span className="text-muted-foreground mr-1.5 font-normal">{t("addHost.optional")}</span>}
          {title}
        </p>
        {children}
      </div>
    </li>
  );
}

/** How to add a host: the install script in one line, or by hand, step by step: get inaba onto the machine, sign it in from its terminal, approve it here, run it. */
export function AddHostDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n();
  const [manual, setManual] = useState(false);
  // The server's address is where the UI is served from, less its ui/, so one under a path prefix keeps it.
  const server = (location.origin + import.meta.env.BASE_URL).replace(/\/ui\/$/, "");
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      {/* Four steps outgrow a phone's screen; the dialog scrolls rather than run off it. */}
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("host.addTitle")}</DialogTitle>
          <DialogDescription>{t("addHost.help")}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-2">
          <p className="text-sm font-medium">{t("addHost.login")}</p>
          <p className="text-muted-foreground text-xs">{t("addHost.unix")}</p>
          <Secret value={`curl -fsSL ${server}/install.sh | sh`} />
          <p className="text-muted-foreground text-xs">Windows</p>
          <Secret value={`irm ${server}/install.ps1 | iex`} />
          <p className="text-muted-foreground text-sm">{t("addHost.installHelp")}</p>
        </div>
        <Collapsible open={manual} onOpenChange={setManual} className="flex flex-col gap-4">
          <CollapsibleTrigger className="text-muted-foreground hover:text-foreground flex w-fit items-center gap-1 text-sm">
            {t("addHost.manual")}
            <ChevronDownIcon className={cn("size-3.5 transition-transform", manual && "rotate-180")} />
          </CollapsibleTrigger>
          <CollapsibleContent className="flex flex-col gap-4">
            <Alert>
              <LaptopIcon />
              <AlertTitle className="line-clamp-none">{t("addHost.mac")}</AlertTitle>
              <AlertDescription>
                <p>{t("addHost.macHelp")}</p>
                {/* The releases page, not a file: the DMG's name carries the version. */}
                <a href={`${repository}/releases/latest`} target="_blank" rel="noreferrer" className="text-primary inline-flex w-fit items-center gap-1 text-sm underline-offset-4 hover:underline">
                  {t("addHost.releases")}
                  <ExternalLinkIcon className="size-3.5" />
                </a>
              </AlertDescription>
            </Alert>
            <ol className="flex flex-col gap-5">
              <Step n={1} title={t("addHost.download")}>
                <p className="text-muted-foreground text-sm">{t("addHost.downloadHelp")}</p>
                <a href={`${repository}/releases`} target="_blank" rel="noreferrer" className="text-primary inline-flex w-fit items-center gap-1 text-sm underline-offset-4 hover:underline">
                  {t("addHost.releases")}
                  <ExternalLinkIcon className="size-3.5" />
                </a>
              </Step>
              <Step n={2} title={t("addHost.login")}>
                <Secret value={`inaba login --server ${server}`} />
              </Step>
              <Step n={3} title={t("addHost.approve")}>
                <p className="text-muted-foreground text-sm">{t("addHost.approveHelp")}</p>
                <Secret value="inaba connect" />
              </Step>
              <Step n={4} optional title={t("addHost.ezmode")}>
                <p className="text-muted-foreground text-sm">{t("addHost.ezmodeHelp")}</p>
                <Secret value="inaba ezmode install" />
              </Step>
            </ol>
          </CollapsibleContent>
        </Collapsible>
        <DialogFooter>
          <Button onClick={onClose}>{t("common.done")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
