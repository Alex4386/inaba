import { useEffect, useState } from "react";
import { showError } from "@/lib/errors";

/**
 * A module's settings on a host, read once from its client, and a way to save a change.
 * settings is undefined while loading and null where the host has no such module on; any load error reads as
 * that, so the panel hides rather than shows a form it could not fill.
 */
export function useModuleSettings<C, T>(client: C, load: (client: C) => Promise<T>) {
  const [settings, setSettings] = useState<T | null>();
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    load(client).then(setSettings, () => setSettings(null));
  }, [client]); // eslint-disable-line react-hooks/exhaustive-deps
  /** Waits on a save, showing its error; the host answers with the settings as saved. */
  const save = (saved: Promise<T>) => {
    setSaving(true);
    return saved.then(setSettings, showError).finally(() => setSaving(false));
  };
  return { settings, saving, save };
}
