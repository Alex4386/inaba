import { type FormEvent, useEffect, useMemo, useState } from "react";
import { hosts, onHost } from "@/api";
import { Button } from "@/components/ui/button";
import { Field, FieldContent, FieldDescription, FieldLabel, FieldLegend, FieldSet } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { toast } from "sonner";
import { type DesktopHelper, DesktopHelperAction, DesktopHelperState, DesktopPermission, DesktopService, DesktopSharing, type DesktopState } from "@/gen/inaba/v1/desktop_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { useModuleSettings } from "@/modules/module-settings";

// The Windows desktop helper's states, and the keys that say them.
const helperStates = {
  [DesktopHelperState.UNSPECIFIED]: "unknown",
  [DesktopHelperState.NOT_INSTALLED]: "helperNotInstalled",
  [DesktopHelperState.STOPPED]: "helperStopped",
  [DesktopHelperState.RUNNING]: "helperRunning",
  [DesktopHelperState.OTHER_USER]: "helperOther",
} as const;

// Who shares a headless desktop, and the keys of its label and help.
const sharings = [
  [DesktopSharing.UNSPECIFIED, "sharingHost"],
  [DesktopSharing.PROJECT, "sharingProject"],
  [DesktopSharing.THREAD, "sharingThread"],
] as const;

/** The host's desktop settings: whether agents may use its screen, a desktop of its own on a Linux host with none, GNOME shared without its prompt, the desktop helper on a Windows host, and what it can see and do now. */
export function DesktopSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const desktop = useMemo(() => onHost(hostId, DesktopService), [hostId]);
  const { settings, saving, save } = useModuleSettings(desktop, (d) => d.getDesktopSettings({}));
  const [state, setState] = useState<DesktopState>();
  const [agentAccess, setAgentAccess] = useState(false);
  const [autoAllow, setAutoAllow] = useState(false);
  const [keepAwake, setKeepAwake] = useState(false);
  const [headless, setHeadless] = useState(false);
  const [headlessSize, setHeadlessSize] = useState("");
  const [headlessSession, setHeadlessSession] = useState("");
  const [headlessSharing, setHeadlessSharing] = useState(DesktopSharing.UNSPECIFIED);
  const [helper, setHelper] = useState<DesktopHelper>();
  const [asking, setAsking] = useState(false);
  const [gnomeDirect, setGnomeDirect] = useState(false);
  // A desktop of the host's own is Linux's alone, the desktop helper Windows'.
  const [os, setOs] = useState<string>();
  useEffect(() => {
    desktop.getDesktopState({}).then(setState, () => {});
    hosts.listHosts({}).then((r) => setOs(r.hosts.find((h) => h.id === hostId)?.os), () => {});
  }, [desktop, hostId]);
  useEffect(() => {
    if (!settings) return;
    setAgentAccess(settings.agentAccess);
    setAutoAllow(settings.agentAutoAllow);
    setKeepAwake(settings.keepAwake);
    setHeadless(settings.headless);
    setHeadlessSize(settings.headlessSize);
    setHeadlessSession(settings.headlessSession);
    setHeadlessSharing(settings.headlessSharing);
    setHelper(settings.helper);
    setGnomeDirect(settings.gnomeDirect);
  }, [settings]);
  // The person at the machine answers when they do: read the helper again until the question is gone.
  useEffect(() => {
    if (!helper?.asking) return;
    const timer = setInterval(() => desktop.getDesktopSettings({}).then((s) => setHelper(s.helper), () => {}), 3000);
    return () => clearInterval(timer);
  }, [desktop, helper?.asking]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    // What it shows changes with the desktop it is: read again once saved. The helper is the host's to say, and
    // desktopHelper sent true would ask to install it.
    void save(desktop.saveDesktopSettings({ ...settings, agentAccess, agentAutoAllow: autoAllow, keepAwake, headless, headlessSize: headlessSize.trim(), headlessSession: headlessSession.trim(), headlessSharing, desktopHelper: false, helper: undefined, gnomeDirect })).then(() =>
      desktop.getDesktopState({}).then(setState, () => {}),
    );
  };
  // The helper is installed, updated and removed only at the machine: this asks the person there.
  const request = (action: DesktopHelperAction) => {
    setAsking(true);
    desktop
      .requestDesktopHelper({ action })
      .then((h) => {
        setHelper(h);
        toast(t("desktopSettings.helperAsked"));
      }, showError)
      .finally(() => setAsking(false));
  };
  const ours = helper?.state === DesktopHelperState.STOPPED || helper?.state === DesktopHelperState.RUNNING;
  const waiting = asking || (helper?.asking ?? DesktopHelperAction.UNSPECIFIED) !== DesktopHelperAction.UNSPECIFIED;
  const granted = (p?: DesktopPermission) => t(p === DesktopPermission.GRANTED ? "desktopSettings.granted" : p === DesktopPermission.DENIED ? "desktopSettings.denied" : "desktopSettings.unknown");
  return (
    <form onSubmit={submit} className="grid gap-4">
      {/* Shared per project or per thread, the host's own screen is not the desktop threads get: its state would mislead. */}
      {state && !(settings.headless && settings.headlessSharing !== DesktopSharing.UNSPECIFIED) && (
        <p className="text-muted-foreground text-sm">
          {state.available
            ? t("desktopSettings.status", { displays: String(state.displays.length), capture: granted(state.permissions?.capture), input: granted(state.permissions?.input) })
            : state.detail}
          {state.permissions?.hint && <span className="block">{state.permissions.hint}</span>}
        </p>
      )}
      <Field orientation="horizontal">
        <FieldContent>
          <FieldLabel htmlFor="desktop-agent-access">{t("desktopSettings.agentAccess")}</FieldLabel>
          <FieldDescription>{t("desktopSettings.agentAccessHelp")}</FieldDescription>
        </FieldContent>
        <Switch id="desktop-agent-access" checked={agentAccess} onCheckedChange={setAgentAccess} />
      </Field>
      <Field orientation="horizontal" data-disabled={!agentAccess || undefined}>
        <FieldContent>
          <FieldLabel htmlFor="desktop-auto-allow">{t("desktopSettings.autoAllow")}</FieldLabel>
          <FieldDescription>{t("desktopSettings.autoAllowHelp")}</FieldDescription>
        </FieldContent>
        <Switch id="desktop-auto-allow" checked={autoAllow} disabled={!agentAccess} onCheckedChange={setAutoAllow} />
      </Field>
      <Field orientation="horizontal">
        <FieldContent>
          <FieldLabel htmlFor="desktop-keep-awake">{t("desktopSettings.keepAwake")}</FieldLabel>
          <FieldDescription>{t("desktopSettings.keepAwakeHelp")}</FieldDescription>
        </FieldContent>
        <Switch id="desktop-keep-awake" checked={keepAwake} onCheckedChange={setKeepAwake} />
      </Field>
      {(os === "windows" || (helper && helper.state !== DesktopHelperState.UNSPECIFIED)) && (
        <Field>
          <FieldContent>
            <FieldLabel>{t("desktopSettings.helper")}</FieldLabel>
            <p className="text-sm">
              {helper?.update
                ? t("desktopSettings.helperUpdate", { from: helper.version, to: helper.update })
                : t(`desktopSettings.${helperStates[helper?.state ?? DesktopHelperState.UNSPECIFIED]}`) + (helper?.version ? ` (${helper.version})` : "")}
              {waiting && <span className="text-muted-foreground block">{t("desktopSettings.helperAsking")}</span>}
            </p>
            <FieldDescription>{t("desktopSettings.helperHelp")}</FieldDescription>
          </FieldContent>
          <div className="flex flex-wrap gap-2">
            {helper?.state === DesktopHelperState.NOT_INSTALLED && (
              <Button type="button" variant="outline" disabled={waiting} onClick={() => request(DesktopHelperAction.INSTALL)}>
                {t("desktopSettings.helperInstall")}
              </Button>
            )}
            {ours && helper?.update && (
              <Button type="button" variant="outline" disabled={waiting} onClick={() => request(DesktopHelperAction.UPDATE)}>
                {t("desktopSettings.helperUpdateAction")}
              </Button>
            )}
            {ours && (
              <Button type="button" variant="outline" disabled={waiting} onClick={() => request(DesktopHelperAction.REMOVE)}>
                {t("desktopSettings.helperRemove")}
              </Button>
            )}
          </div>
        </Field>
      )}
      {(os === "linux" || settings.gnomeDirect) && (
        <Field orientation="horizontal">
          <FieldContent>
            <FieldLabel htmlFor="desktop-gnome-direct">{t("desktopSettings.gnomeDirect")}</FieldLabel>
            <FieldDescription>{t("desktopSettings.gnomeDirectHelp")}</FieldDescription>
          </FieldContent>
          <Switch id="desktop-gnome-direct" checked={gnomeDirect} onCheckedChange={setGnomeDirect} />
        </Field>
      )}
      {(os === "linux" || settings.headless) && (
        <>
          <Field orientation="horizontal">
            <FieldContent>
              <FieldLabel htmlFor="desktop-headless">{t("desktopSettings.headless")}</FieldLabel>
              <FieldDescription>{t("desktopSettings.headlessHelp")}</FieldDescription>
            </FieldContent>
            <Switch id="desktop-headless" checked={headless} onCheckedChange={setHeadless} />
          </Field>
          {/* The headless display's size, which a GNOME session with no monitor gets one of too. */}
          {(headless || gnomeDirect) && (
            <Field>
              <FieldLabel htmlFor="desktop-headless-size">{t("desktopSettings.headlessSize")}</FieldLabel>
              <Input id="desktop-headless-size" value={headlessSize} onChange={(e) => setHeadlessSize(e.target.value)} placeholder="1920x1080" pattern="\d{3,4}x\d{3,4}" className="font-mono" />
            </Field>
          )}
          {headless && (
            <>
              <Field>
                <FieldLabel htmlFor="desktop-headless-session">{t("desktopSettings.headlessSession")}</FieldLabel>
                <Input id="desktop-headless-session" value={headlessSession} onChange={(e) => setHeadlessSession(e.target.value)} placeholder="startxfce4" maxLength={1024} className="font-mono" />
                <FieldDescription>{t("desktopSettings.headlessSessionHelp")}</FieldDescription>
              </Field>
              <FieldSet>
                <FieldLegend variant="label">{t("desktopSettings.sharing")}</FieldLegend>
                <FieldDescription>{t("desktopSettings.sharingHelp")}</FieldDescription>
                <RadioGroup value={String(headlessSharing)} onValueChange={(v) => setHeadlessSharing(Number(v) as DesktopSharing)}>
                  {sharings.map(([value, label]) => (
                    <Field key={value} orientation="horizontal">
                      <RadioGroupItem id={`desktop-sharing-${value}`} value={String(value)} />
                      <FieldLabel htmlFor={`desktop-sharing-${value}`} className="flex-col items-start gap-0 font-normal">
                        {t(`desktopSettings.${label}`)}
                        <span className="text-muted-foreground text-xs">{t(`desktopSettings.${label}Help`)}</span>
                      </FieldLabel>
                    </Field>
                  ))}
                </RadioGroup>
              </FieldSet>
            </>
          )}
        </>
      )}
      <div>
        <Button type="submit" disabled={saving}>
          {saving && <Spinner data-icon="inline-start" />}
          {t("common.save")}
        </Button>
      </div>
    </form>
  );
}
