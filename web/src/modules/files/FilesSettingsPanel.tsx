import { type FormEvent, useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { Button } from "@/components/ui/button";
import { Field, FieldContent, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { FileService } from "@/gen/inaba/v1/files_pb";
import { useI18n } from "@/lib/i18n";
import { useModuleSettings } from "@/modules/module-settings";

/** The host's files settings: whether files outside a thread's folder may be viewed. */
export function FilesSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const files = useMemo(() => onHost(hostId, FileService), [hostId]);
  const { settings, saving, save } = useModuleSettings(files, (f) => f.getFilesSettings({}));
  const [outside, setOutside] = useState(false);
  useEffect(() => {
    if (settings) setOutside(settings.outside);
  }, [settings]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void save(files.saveFilesSettings({ ...settings, outside }));
  };
  return (
    <form onSubmit={submit} className="grid gap-4">
      <Field orientation="horizontal">
        <FieldContent>
          <FieldLabel htmlFor="files-outside">{t("filesSettings.outside")}</FieldLabel>
          <FieldDescription>{t("filesSettings.outsideHelp")}</FieldDescription>
        </FieldContent>
        <Switch id="files-outside" checked={outside} onCheckedChange={setOutside} />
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
