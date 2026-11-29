import { type FormEvent, useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { Button } from "@/components/ui/button";
import { Field, FieldContent, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { DevicesService, type DevicesSettings } from "@/gen/inaba/v1/devices_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** The host's device settings: whether agents may use its devices, and where its Android SDK is. */
export function DevicesSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const devices = useMemo(() => onHost(hostId, DevicesService), [hostId]);
  // Undefined while loading; null where the host has no devices module on.
  const [settings, setSettings] = useState<DevicesSettings | null>();
  const [agentAccess, setAgentAccess] = useState(false);
  const [sdk, setSdk] = useState("");
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    devices.getDevicesSettings({}).then(setSettings, () => setSettings(null));
  }, [devices]);
  useEffect(() => {
    if (!settings) return;
    setAgentAccess(settings.agentAccess);
    setSdk(settings.androidSdkPath);
  }, [settings]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    devices
      .saveDevicesSettings({ ...settings, agentAccess, androidSdkPath: sdk.trim() })
      .then(setSettings, showError)
      .finally(() => setSaving(false));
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
          {t("devicesSettings.save")}
        </Button>
      </div>
    </form>
  );
}
