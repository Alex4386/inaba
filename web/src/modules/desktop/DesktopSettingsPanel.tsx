import { type FormEvent, useEffect, useMemo, useState } from "react";
import { hosts, onHost } from "@/api";
import { Button } from "@/components/ui/button";
import { Field, FieldContent, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { DesktopPermission, DesktopService, type DesktopState } from "@/gen/inaba/v1/desktop_pb";
import { useI18n } from "@/lib/i18n";
import { useModuleSettings } from "@/modules/module-settings";

/** The host's desktop settings: whether agents may use its screen, a desktop of its own on a Linux host with none, and what it can see and do now. */
export function DesktopSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const desktop = useMemo(() => onHost(hostId, DesktopService), [hostId]);
  const { settings, saving, save } = useModuleSettings(desktop, (d) => d.getDesktopSettings({}));
  const [state, setState] = useState<DesktopState>();
  const [agentAccess, setAgentAccess] = useState(false);
  const [keepAwake, setKeepAwake] = useState(false);
  const [headless, setHeadless] = useState(false);
  const [headlessSize, setHeadlessSize] = useState("");
  const [headlessSession, setHeadlessSession] = useState("");
  // A desktop of the host's own is Linux's alone.
  const [linux, setLinux] = useState(false);
  useEffect(() => {
    desktop.getDesktopState({}).then(setState, () => {});
    hosts.listHosts({}).then((r) => setLinux(r.hosts.find((h) => h.id === hostId)?.os === "linux"), () => {});
  }, [desktop, hostId]);
  useEffect(() => {
    if (!settings) return;
    setAgentAccess(settings.agentAccess);
    setKeepAwake(settings.keepAwake);
    setHeadless(settings.headless);
    setHeadlessSize(settings.headlessSize);
    setHeadlessSession(settings.headlessSession);
  }, [settings]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    // What it shows changes with the desktop it is: read again once saved.
    void save(desktop.saveDesktopSettings({ ...settings, agentAccess, keepAwake, headless, headlessSize: headlessSize.trim(), headlessSession: headlessSession.trim() })).then(() =>
      desktop.getDesktopState({}).then(setState, () => {}),
    );
  };
  const granted = (p?: DesktopPermission) => t(p === DesktopPermission.GRANTED ? "desktopSettings.granted" : p === DesktopPermission.DENIED ? "desktopSettings.denied" : "desktopSettings.unknown");
  return (
    <form onSubmit={submit} className="grid gap-4">
      {state && (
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
      <Field orientation="horizontal">
        <FieldContent>
          <FieldLabel htmlFor="desktop-keep-awake">{t("desktopSettings.keepAwake")}</FieldLabel>
          <FieldDescription>{t("desktopSettings.keepAwakeHelp")}</FieldDescription>
        </FieldContent>
        <Switch id="desktop-keep-awake" checked={keepAwake} onCheckedChange={setKeepAwake} />
      </Field>
      {(linux || settings.headless) && (
        <>
          <Field orientation="horizontal">
            <FieldContent>
              <FieldLabel htmlFor="desktop-headless">{t("desktopSettings.headless")}</FieldLabel>
              <FieldDescription>{t("desktopSettings.headlessHelp")}</FieldDescription>
            </FieldContent>
            <Switch id="desktop-headless" checked={headless} onCheckedChange={setHeadless} />
          </Field>
          {headless && (
            <>
              <Field>
                <FieldLabel htmlFor="desktop-headless-size">{t("desktopSettings.headlessSize")}</FieldLabel>
                <Input id="desktop-headless-size" value={headlessSize} onChange={(e) => setHeadlessSize(e.target.value)} placeholder="1920x1080" pattern="\d{3,4}x\d{3,4}" className="font-mono" />
              </Field>
              <Field>
                <FieldLabel htmlFor="desktop-headless-session">{t("desktopSettings.headlessSession")}</FieldLabel>
                <Input id="desktop-headless-session" value={headlessSession} onChange={(e) => setHeadlessSession(e.target.value)} placeholder="startxfce4" maxLength={1024} className="font-mono" />
                <FieldDescription>{t("desktopSettings.headlessSessionHelp")}</FieldDescription>
              </Field>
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
