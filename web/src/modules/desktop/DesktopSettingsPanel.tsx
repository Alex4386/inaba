import { type FormEvent, useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { Button } from "@/components/ui/button";
import { Field, FieldContent, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { DesktopPermission, DesktopService, type DesktopState } from "@/gen/inaba/v1/desktop_pb";
import { useI18n } from "@/lib/i18n";
import { useModuleSettings } from "@/modules/module-settings";

/** The host's desktop settings: whether agents may use its screen, and what it can see and do now. */
export function DesktopSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const desktop = useMemo(() => onHost(hostId, DesktopService), [hostId]);
  const { settings, saving, save } = useModuleSettings(desktop, (d) => d.getDesktopSettings({}));
  const [state, setState] = useState<DesktopState>();
  const [agentAccess, setAgentAccess] = useState(false);
  const [keepAwake, setKeepAwake] = useState(false);
  useEffect(() => {
    desktop.getDesktopState({}).then(setState, () => {});
  }, [desktop]);
  useEffect(() => {
    if (!settings) return;
    setAgentAccess(settings.agentAccess);
    setKeepAwake(settings.keepAwake);
  }, [settings]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void save(desktop.saveDesktopSettings({ ...settings, agentAccess, keepAwake }));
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
      <div>
        <Button type="submit" disabled={saving}>
          {saving && <Spinner data-icon="inline-start" />}
          {t("common.save")}
        </Button>
      </div>
    </form>
  );
}
