import { create } from "@bufbuild/protobuf";
import { type FormEvent, useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { ConfirmDialog } from "@/components/dialogs";
import { Picker } from "@/components/picker";
import { Card, Row } from "@/components/section-dialog";
import { Button } from "@/components/ui/button";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Spinner } from "@/components/ui/spinner";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { BrowserProfileSchema, BrowserService } from "@/gen/inaba/v1/browser_pb";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useModuleSettings } from "@/modules/module-settings";

// Switches as one per line, with or without their dashes; the host writes them back without.
const readFlags = (text: string) =>
  text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
const showFlags = (flags: string[]) => flags.map((f) => `--${f}`).join("\n");

/** The host's browser settings, read once, and a way to save a change to them. */
function useBrowserSettings(hostId: string) {
  const browser = useMemo(() => onHost(hostId, BrowserService), [hostId]);
  return { browser, ...useModuleSettings(browser, (b) => b.getBrowserSettings({})) };
}

/** How the host's browsers start: which Chrome, its switches, and the named profiles projects may pick. */
export function BrowserSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const { browser, settings, saving, save } = useBrowserSettings(hostId);
  const [flags, setFlags] = useState("");
  const [chrome, setChrome] = useState("");
  const [name, setName] = useState("");
  useEffect(() => {
    if (!settings) return;
    setChrome(settings.chromePath);
    setFlags(showFlags(settings.defaults?.flags ?? []));
  }, [settings]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void save(browser.saveBrowserSettings({ ...settings, chromePath: chrome.trim(), defaults: create(BrowserProfileSchema, { flags: readFlags(flags) }) }));
  };
  const make = (e: FormEvent) => {
    e.preventDefault();
    const profile = name.trim();
    if (profile) void save(browser.createBrowserProfile({ profile })).then(() => setName(""));
  };
  return (
    <div className="grid gap-4">
      <form onSubmit={submit} className="grid gap-4">
        <p className="text-muted-foreground text-sm">{t("browserSettings.description")}</p>
        <Field>
          <FieldLabel htmlFor="browser-chrome">{t("browserSettings.chrome")}</FieldLabel>
          <Input id="browser-chrome" className="font-mono text-xs" value={chrome} placeholder={settings.chromeInUse || "/usr/bin/google-chrome"} onChange={(e) => setChrome(e.target.value)} />
          <FieldDescription className={cn(!settings.chromeInUse && "text-destructive")}>
            {settings.chromeInUse ? t("browserSettings.chromeHelp", { path: settings.chromeInUse }) : t("browserSettings.chromeMissing")}
          </FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="browser-flags">{t("browserSettings.flags")}</FieldLabel>
          <Textarea id="browser-flags" className="font-mono text-xs" rows={4} value={flags} onChange={(e) => setFlags(e.target.value)} />
          <FieldDescription>{t("browserSettings.flagsHelp")}</FieldDescription>
        </Field>
        <div>
          <Button type="submit" disabled={saving}>
            {saving && <Spinner data-icon="inline-start" />}
            {t("common.save")}
          </Button>
        </div>
      </form>
      <div className="grid gap-0.5 px-1">
        <h3 className="text-sm font-semibold">{t("browserSettings.profiles")}</h3>
        <p className="text-muted-foreground text-xs">{t("browserSettings.profilesHelp")}</p>
      </div>
      <Card>
        {settings.profiles.map((profile) => (
          <Row key={profile} title={profile} description="">
            <ResetButton
              label={t("browserSettings.deleteProfile")}
              title={t("browserSettings.deleteTitle", { name: profile })}
              description={t("browserSettings.deleteDescription")}
              reset={() => save(browser.deleteBrowserProfile({ profile }))}
            />
          </Row>
        ))}
        <form onSubmit={make} className="flex items-end gap-2 px-4 py-3">
          <Field className="flex-1">
            <FieldLabel htmlFor="browser-new-profile">{t("browserSettings.newProfile")}</FieldLabel>
            <Input id="browser-new-profile" className="font-mono text-xs" value={name} placeholder="work" pattern="[a-z0-9][a-z0-9_\-]{0,39}" onChange={(e) => setName(e.target.value.toLowerCase())} />
          </Field>
          <Button type="submit" variant="outline" disabled={saving || !name.trim()}>
            {t("browserSettings.create")}
          </Button>
        </form>
      </Card>
    </div>
  );
}

/** Resets or deletes a profile, once asked to make sure. */
function ResetButton({ label, title, description, reset }: { label: string; title: string; description: string; reset: () => Promise<unknown> }) {
  const { t } = useI18n();
  const [asking, setAsking] = useState(false);
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setAsking(true)}>
        {label}
      </Button>
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        title={title}
        description={description}
        cancel={t("project.keep")}
        confirm={label}
        destructive
        onConfirm={reset}
      />
    </>
  );
}

/** The project's own profile, in the picker: not a name a profile can have, which starts with a letter or digit. */
const own = "-own";

/** One project's browser, in its own settings: whose profile its threads use, its switches, and resetting its own. */
export function ProjectBrowser({ hostId, projectId }: { hostId: string; projectId: string }) {
  const { t } = useI18n();
  const { browser, settings, saving, save } = useBrowserSettings(hostId);
  const mine = settings?.projects[projectId];
  const [flags, setFlags] = useState("");
  useEffect(() => setFlags(showFlags(mine?.flags ?? [])), [mine]);
  // No browser module on this host: nothing to set.
  if (!settings) return null;
  const profile = mine?.profile || own;
  const store = (picked: string, flagText = flags) => {
    const next = picked === own ? "" : picked;
    const projects = { ...settings.projects };
    const switches = readFlags(flagText);
    if (!next && switches.length === 0) delete projects[projectId];
    else projects[projectId] = create(BrowserProfileSchema, { profile: next, flags: switches });
    return save(browser.saveBrowserSettings({ ...settings, projects }));
  };
  return (
    <>
      <h3 className="px-1 text-sm font-semibold">{t("browserSettings.title")}</h3>
      <Card>
        <Row title={t("projectBrowser.profile")} description={t("projectBrowser.profileHelp")}>
          <Picker
            label={t("projectBrowser.profile")}
            value={profile}
            disabled={saving}
            onChange={(v) => void store(v)}
            options={[{ value: own, label: t("projectBrowser.own") }, ...settings.profiles.map((p) => ({ value: p, label: p }))]}
          />
        </Row>
        <form
          className="grid gap-2 px-4 py-3"
          onSubmit={(e) => {
            e.preventDefault();
            void store(profile);
          }}
        >
          <Field>
            <FieldLabel htmlFor={`project-browser-flags-${projectId}`}>{t("browserSettings.flags")}</FieldLabel>
            <Textarea id={`project-browser-flags-${projectId}`} className="font-mono text-xs" rows={3} value={flags} onChange={(e) => setFlags(e.target.value)} />
            <FieldDescription>{t("projectBrowser.flagsHelp")}</FieldDescription>
          </Field>
          <div>
            <Button type="submit" variant="outline" disabled={saving}>
              {saving && <Spinner data-icon="inline-start" />}
              {t("common.save")}
            </Button>
          </div>
        </form>
        {/* A named profile is shared, so it is reset or deleted in the host's settings, where its other projects show. */}
        {profile === own && (
          <Row title={t("projectBrowser.reset")} description={t("projectBrowser.resetHelp")}>
            <ResetButton
              label={t("browserSettings.reset")}
              title={t("browserSettings.resetTitle", { name: t("projectBrowser.thisProject") })}
              description={t("browserSettings.resetDescription")}
              reset={() => save(browser.deleteBrowserProfile({ projectId }))}
            />
          </Row>
        )}
      </Card>
    </>
  );
}
