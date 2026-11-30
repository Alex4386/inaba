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
import { type BrowserProfile, BrowserProfileSchema, BrowserService, type BrowserSettings, BrowserSharing } from "@/gen/inaba/v1/browser_pb";
import { type MessageKey, useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useModuleSettings } from "@/modules/module-settings";

const sharingLabel: Record<BrowserSharing, MessageKey> = {
  [BrowserSharing.UNSPECIFIED]: "browserSettings.perThread",
  [BrowserSharing.THREAD]: "browserSettings.perThread",
  [BrowserSharing.PROJECT]: "browserSettings.perProject",
};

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

/** How the host's browsers start by default: whether a project's threads share one, a profile for all, and Chrome's switches. */
export function BrowserSettingsPanel({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const { browser, settings, saving, save } = useBrowserSettings(hostId);
  const [sharing, setSharing] = useState(BrowserSharing.UNSPECIFIED);
  const [profile, setProfile] = useState("");
  const [flags, setFlags] = useState("");
  const [chrome, setChrome] = useState("");
  useEffect(() => {
    if (!settings) return;
    setChrome(settings.chromePath);
    setSharing(settings.defaults?.sharing ?? BrowserSharing.UNSPECIFIED);
    setProfile(settings.defaults?.profile ?? "");
    setFlags(showFlags(settings.defaults?.flags ?? []));
  }, [settings]);
  if (settings === undefined) return <Spinner />;
  if (settings === null) return null;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void save(
      browser.saveBrowserSettings({ ...settings, chromePath: chrome.trim(), defaults: create(BrowserProfileSchema, { sharing, profile: profile.trim(), flags: readFlags(flags) }) }),
    );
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
          <FieldLabel>{t("browserSettings.sharing")}</FieldLabel>
          <Picker
            label={t("browserSettings.sharing")}
            // Unset, a project's threads share: logins are kept.
            value={String(sharing === BrowserSharing.UNSPECIFIED ? BrowserSharing.PROJECT : sharing)}
            onChange={(v) => setSharing(Number(v) as BrowserSharing)}
            options={[BrowserSharing.PROJECT, BrowserSharing.THREAD].map((s) => ({ value: String(s), label: t(sharingLabel[s]) }))}
          />
          <FieldDescription>{t("browserSettings.sharingHelp")}</FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="browser-profile">{t("browserSettings.profile")}</FieldLabel>
          <ProfileInput id="browser-profile" value={profile} onChange={setProfile} profiles={settings.profiles} />
          <FieldDescription>{t("browserSettings.profileHelp")}</FieldDescription>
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
      {settings.profiles.length > 0 && (
        <>
          <div className="grid gap-0.5 px-1">
            <h3 className="text-sm font-semibold">{t("browserSettings.profiles")}</h3>
            <p className="text-muted-foreground text-xs">{t("browserSettings.profilesHelp")}</p>
          </div>
          <Card>
            {settings.profiles.map((name) => (
              <Row key={name} title={name} description={t("projectBrowser.resetShared", { name })}>
                <ResetButton label={t("browserSettings.reset")} name={name} reset={() => save(browser.deleteBrowserProfile({ profile: name }))} />
              </Row>
            ))}
          </Card>
        </>
      )}
    </div>
  );
}

/** A profile's name, offering the ones the host has. */
function ProfileInput({ id, value, onChange, profiles }: { id: string; value: string; onChange: (v: string) => void; profiles: string[] }) {
  return (
    <>
      <Input id={id} className="font-mono text-xs" list={`${id}-names`} value={value} placeholder="main" onChange={(e) => onChange(e.target.value)} />
      <datalist id={`${id}-names`}>
        {profiles.map((p) => (
          <option key={p} value={p} />
        ))}
      </datalist>
    </>
  );
}

/** Resets a profile, once asked to make sure. */
function ResetButton({ label, name, reset }: { label: string; name: string; reset: () => Promise<unknown> }) {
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
        title={t("browserSettings.resetTitle", { name })}
        description={t("browserSettings.resetDescription")}
        cancel={t("project.keep")}
        confirm={label}
        destructive
        onConfirm={reset}
      />
    </>
  );
}

type Mode = "host" | "own" | "thread" | "named";

const modeOf = (own: BrowserProfile | undefined): Mode =>
  own?.profile ? "named" : own?.sharing === BrowserSharing.PROJECT ? "own" : own?.sharing === BrowserSharing.THREAD ? "thread" : "host";

/** The profile a project's threads end up with, as the host works it out: a named one, the project's own, or none kept. */
function resetTarget(settings: BrowserSettings, projectId: string): { profile: string } | { projectId: string } | undefined {
  const own = settings.projects[projectId];
  const def = settings.defaults;
  if (own?.profile) return { profile: own.profile };
  if (own?.sharing === BrowserSharing.THREAD) return undefined;
  if (own?.sharing !== BrowserSharing.PROJECT) {
    if (def?.profile) return { profile: def.profile };
    if (def?.sharing === BrowserSharing.THREAD) return undefined;
  }
  return { projectId };
}

/** One project's browser, in its own settings: whose profile its threads use, its switches, and a reset. */
export function ProjectBrowser({ hostId, projectId }: { hostId: string; projectId: string }) {
  const { t } = useI18n();
  const { browser, settings, saving, save } = useBrowserSettings(hostId);
  const own = settings?.projects[projectId];
  const [mode, setMode] = useState<Mode>("host");
  const [name, setName] = useState("");
  const [flags, setFlags] = useState("");
  useEffect(() => {
    setMode(modeOf(own));
    setName(own?.profile ?? "");
    setFlags(showFlags(own?.flags ?? []));
  }, [own]);
  // No browser module on this host: nothing to set.
  if (!settings) return null;
  const store = (next: Mode, profileName = name, flagText = flags) => {
    const projects = { ...settings.projects };
    const sharing = next === "own" ? BrowserSharing.PROJECT : next === "thread" ? BrowserSharing.THREAD : BrowserSharing.UNSPECIFIED;
    const profile = next === "named" ? profileName.trim() : "";
    const switches = readFlags(flagText);
    if (sharing === BrowserSharing.UNSPECIFIED && !profile && switches.length === 0) delete projects[projectId];
    else projects[projectId] = create(BrowserProfileSchema, { sharing, profile, flags: switches });
    return save(browser.saveBrowserSettings({ ...settings, projects }));
  };
  const target = resetTarget(settings, projectId);
  const modes: Mode[] = ["host", "own", "named", "thread"];
  const modeLabel: Record<Mode, MessageKey> = {
    host: "projectBrowser.followHost",
    own: "projectBrowser.own",
    named: "projectBrowser.named",
    thread: "projectBrowser.perThread",
  };
  return (
    <>
      <h3 className="px-1 text-sm font-semibold">{t("browserSettings.title")}</h3>
      <Card>
        <Row title={t("projectBrowser.profile")} description={t("projectBrowser.profileHelp")}>
          <Picker
            label={t("projectBrowser.profile")}
            value={mode}
            disabled={saving}
            onChange={(v) => {
              setMode(v as Mode);
              // A named profile waits for its name; the others apply at once.
              if (v !== "named") void store(v as Mode);
            }}
            options={modes.map((m) => ({ value: m, label: t(modeLabel[m]) }))}
          />
        </Row>
        {mode === "named" && (
          <form
            className="flex items-end gap-2 px-4 py-3"
            onSubmit={(e) => {
              e.preventDefault();
              if (name.trim()) void store("named");
            }}
          >
            <Field className="flex-1">
              <FieldLabel htmlFor={`project-browser-profile-${projectId}`}>{t("projectBrowser.profileName")}</FieldLabel>
              <ProfileInput id={`project-browser-profile-${projectId}`} value={name} onChange={setName} profiles={settings.profiles} />
            </Field>
            <Button type="submit" variant="outline" disabled={saving || !name.trim()}>
              {t("common.save")}
            </Button>
          </form>
        )}
        <form
          className="grid gap-2 px-4 py-3"
          onSubmit={(e) => {
            e.preventDefault();
            void store(mode);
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
        {target && (
          <Row
            title={t("projectBrowser.reset")}
            description={"profile" in target ? t("projectBrowser.resetShared", { name: target.profile }) : t("projectBrowser.resetHelp")}
          >
            <ResetButton
              label={t("browserSettings.reset")}
              name={"profile" in target ? target.profile : t("projectBrowser.thisProject")}
              reset={() => save(browser.deleteBrowserProfile(target))}
            />
          </Row>
        )}
      </Card>
    </>
  );
}
