import { type FormEvent, useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { Button } from "@/components/ui/button";
import { Field, FieldContent, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { DevicesService } from "@/gen/inaba/v1/devices_pb";
import { useI18n } from "@/lib/i18n";
import { useModuleSettings } from "@/modules/module-settings";

/** The host's device settings: whether agents may use its devices, and where its Android SDK is. */
export function DevicesSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const devices = useMemo(() => onHost(hostId, DevicesService), [hostId]);
  const { settings, saving, save } = useModuleSettings(devices, (d) => d.getDevicesSettings({}));
  const [agentAccess, setAgentAccess] = useState(false);
  const [sdk, setSdk] = useState("");
  useEffect(() => {
    if (!settings) return;
    setAgentAccess(settings.agentAccess);
    setSdk(settings.androidSdkPath);
  }, [settings]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void save(devices.saveDevicesSettings({ ...settings, agentAccess, androidSdkPath: sdk.trim() }));
  };
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field orientation="horizontal">
        <FieldContent>
          <FieldLabel htmlFor="devices-agent-access">{t("devicesSettings.agentAccess")}</FieldLabel>
          <FieldDescription>{t("devicesSettings.agentAccessHelp")}</FieldDescription>
        </FieldContent>
        <Switch id="devices-agent-access" checked={agentAccess} onCheckedChange={setAgentAccess} />
      </Field>
      <Field>
        <FieldLabel htmlFor="devices-sdk">{t("devicesSettings.sdk")}</FieldLabel>
        <Input id="devices-sdk" className="font-mono text-xs" value={sdk} placeholder="/opt/android-sdk" onChange={(e) => setSdk(e.target.value)} />
        <FieldDescription>{t("devicesSettings.sdkHelp")}</FieldDescription>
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
