import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { DownloadIcon, ImageIcon, SearchIcon, RotateCwIcon, Trash2Icon } from "lucide-react";
import { type ChangeEvent, useEffect, useMemo, useRef, useState } from "react";
import { hosts as hostsApi, onHost } from "@/api";
import { ConfirmDialog } from "@/components/dialogs";
import { Picker } from "@/components/picker";
import { HostIcon, SystemIcon, hostIcons, platformName } from "@/components/host-icon";
import { bytes, share } from "@/components/metrics";
import { timeAgo } from "@/components/project-tree";
import { Badge } from "@/components/reui/badge";
import { Card, Row } from "@/components/section-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Spinner } from "@/components/ui/spinner";
import { type CheckUpgradeResponse, CheckUpgradeResponseSchema, type SystemInfo, SystemService } from "@/gen/inaba/v1/host_pb";
import type { Host } from "@/gen/inaba/v1/server_pb";
import { showError } from "@/lib/errors";
import { poll } from "@/lib/poll";
import { type Translate, useI18n } from "@/lib/i18n";
import { cn, formatDuration, maxName } from "@/lib/utils";
import { toast } from "sonner";

const maxImage = 256 << 10;

/** Reads a picked file as a data: URL, shrunk to a 128px square so it fits what the server keeps. */
export function pictureOf(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => {
      const side = 128;
      const canvas = document.createElement("canvas");
      canvas.width = canvas.height = side;
      const scale = Math.max(side / img.width, side / img.height);
      const w = img.width * scale;
      const h = img.height * scale;
      canvas.getContext("2d")!.drawImage(img, (side - w) / 2, (side - h) / 2, w, h);
      URL.revokeObjectURL(img.src);
      resolve(canvas.toDataURL("image/png"));
    };
    img.onerror = () => reject(new Error("not an image"));
    img.src = URL.createObjectURL(file);
  });
}

/** One figure about the machine: a label, its value, and when it is a share of something, a meter of how full. */
function Tile({ label, value, detail, share }: { label: string; value: string; detail?: string; share?: number }) {
  return (
    <div className="bg-card grid content-start gap-1.5 rounded-xl border p-3">
      <span className="text-muted-foreground text-xs">{label}</span>
      <span className="text-xl font-semibold tabular-nums">{value}</span>
      {share !== undefined && (
        <div className="bg-muted h-1 overflow-hidden rounded-full" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share)}>
          <div className="bg-primary h-full rounded-full transition-[width] duration-500" style={{ width: `${Math.min(100, Math.max(0, share))}%` }} />
        </div>
      )}
      {detail && <span className="text-muted-foreground truncate text-xs" title={detail}>{detail}</span>}
    </div>
  );
}

/** What the machine is and how busy it is, read again every few seconds while shown. */
function SystemTiles({ hostId }: { hostId: string }) {
  const { t, locale } = useI18n();
  const client = useMemo(() => onHost(hostId, SystemService), [hostId]);
  const [info, setInfo] = useState<SystemInfo>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    const stop = poll(
      () =>
        client.getSystemInfo({}).then(
          (r) => live && (setInfo(r), setFailed(false)),
          () => live && setFailed(true),
        ),
      3000,
    );
    return () => {
      live = false;
      stop();
    };
  }, [client]);
  if (!info) return failed ? <p className="text-muted-foreground text-sm">{t("hostAbout.noSystem")}</p> : null;
  const percent = (used: bigint, total: bigint) => {
    const of = share(used, total);
    return of === undefined ? undefined : of * 100;
  };
  const shown = (p: number | undefined) => (p === undefined ? "—" : `${p.toFixed(0)}%`);
  return (
    <div className="grid gap-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-sm font-medium">{t("hostAbout.systemTitle")}</span>
        <span className="text-muted-foreground truncate text-xs">{[info.hostname, info.platform, info.kernel].filter(Boolean).join(" · ")}</span>
      </div>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
        <Tile label={t("hostAbout.cpu")} value={`${info.cpuPercent.toFixed(0)}%`} share={info.cpuPercent} detail={`${info.cpuCores} ${t("hostAbout.cores")}${info.cpuModel ? ` · ${info.cpuModel}` : ""}`} />
        <Tile label={t("hostAbout.memory")} value={shown(percent(info.memoryUsed, info.memoryTotal))} share={percent(info.memoryUsed, info.memoryTotal)} detail={`${bytes(info.memoryUsed)} / ${bytes(info.memoryTotal)}`} />
        <Tile label={t("hostAbout.disk")} value={shown(percent(info.diskUsed, info.diskTotal))} share={percent(info.diskUsed, info.diskTotal)} detail={`${bytes(info.diskUsed)} / ${bytes(info.diskTotal)}`} />
        <Tile label={t("hostAbout.load")} value={info.load1.toFixed(2)} detail={`${info.load5.toFixed(2)} · ${info.load15.toFixed(2)} ${t("hostAbout.loadHelp")}`} />
        <Tile label={t("hostAbout.uptime")} value={formatDuration(Number(info.uptimeSeconds), locale, "minutes")} />
        <Tile label={t("hostAbout.threads")} value={`${info.threadsRunning} / ${info.threads}`} detail={t("hostAbout.threadsHelp")} />
      </div>
    </div>
  );
}

/** When a host was last here, said plainly; "never" for one that has not connected. */
export function lastSeen(host: Pick<Host, "lastSeen">, t: Translate, locale: string) {
  if (!host.lastSeen) return t("hostAbout.neverConnected");
  return t("hostAbout.lastSeen", { when: timeAgo(timestampDate(host.lastSeen), locale, t("common.justNow")) });
}

/** What an offline host said of itself when it was last connected: its machine, not how busy it was. */
function LastKnownSystem({ host }: { host: Host }) {
  const { t, locale } = useI18n();
  const info = host.system;
  return (
    <div className="grid gap-2">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-sm font-medium">{t("hostAbout.lastKnown")}</span>
        <span className="text-muted-foreground truncate text-xs">{lastSeen(host, t, locale)}</span>
      </div>
      {info && (
        <>
          <span className="text-muted-foreground truncate text-xs">{[info.hostname, info.platform, info.kernel].filter(Boolean).join(" · ")}</span>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
            <Tile label={t("hostAbout.cpu")} value={`${info.cpuCores} ${t("hostAbout.cores")}`} detail={info.cpuModel} />
            <Tile label={t("hostAbout.memory")} value={bytes(info.memoryTotal)} />
            <Tile label={t("hostAbout.disk")} value={bytes(info.diskTotal)} detail={`${bytes(info.diskUsed)} ${t("hostAbout.usedThen")}`} />
          </div>
        </>
      )}
    </div>
  );
}

/** The update channels a host takes (selfupdate.Channels), each with a hostAbout.channel.<name> label. */
const channels = ["release", "pre-release", "nightly"] as const;
type Channel = (typeof channels)[number];

/** The hours a host's automatic update check may be set to (host's updateEvery), each with a hostAbout.every.<hours> label; 0 is never. */
const checkEvery = ["0", "1", "6", "24", "168"] as const;

/** A host's name, how it is shown, what it runs on, and how it connects. */
export function HostAbout({
  host,
  connection,
  canRename,
  canRestart,
  toUpdate,
  onChanged,
  onUpdateCheck,
}: {
  host: Host;
  connection?: "direct" | "relayed";
  canRename: boolean;
  /** Whether the caller may restart it: its owner or an administrator (the server's grantsOn). */
  canRestart: boolean;
  /** Opened to update it, as from the update banner: its software update rows are brought into view and focused. */
  toUpdate?: boolean;
  onChanged: () => void;
  /** The automatic update check was set, and may have just found a build. */
  onUpdateCheck?: () => void;
}) {
  const { t } = useI18n();
  const [name, setName] = useState(host.name);
  const [restarting, setRestarting] = useState(false);
  const [channel, setChannel] = useState<Channel>(
    // The host says which channel it runs; one too old to say is offered releases.
    () => channels.find((c) => c === host.system?.updateChannel) ?? "release",
  );
  // Checking first, then updating: the newest build found for the channel shown, until it changes.
  const [checked, setChecked] = useState<CheckUpgradeResponse>();
  const [askGh, setAskGh] = useState(false);
  const [upgrading, setUpgrading] = useState(false);
  const [busy, setBusy] = useState<"check" | "upgrade">();
  // How often the host checks by itself; unset until it says, and left so by a host too old to.
  const [autoCheck, setAutoCheck] = useState<string>();
  useEffect(() => {
    if (!canRestart || !host.online) return;
    onHost(host.id, SystemService)
      .getUpdateCheck({})
      .then((c) => setAutoCheck(String(c.everyHours)), () => {});
  }, [host.id, host.online, canRestart]);
  const pickAutoCheck = (every: string) =>
    onHost(host.id, SystemService)
      .setUpdateCheck({ everyHours: Number(every) })
      .then((c) => {
        setAutoCheck(String(c.everyHours));
        onUpdateCheck?.();
      }, showError);
  const pickChannel = (c: Channel) => {
    setChannel(c);
    setChecked(undefined);
  };
  const check = () => {
    setBusy("check");
    onHost(host.id, SystemService)
      .checkUpgrade({ channel, useGh: channel === "nightly" })
      .then(setChecked, (e) =>
        // A host older than the check can still be updated, without knowing to what first.
        ConnectError.from(e).code === Code.Unimplemented ? setChecked(create(CheckUpgradeResponseSchema, { available: true })) : showError(e),
      )
      .finally(() => setBusy(undefined));
  };
  const upgrade = () => {
    setBusy("upgrade");
    onHost(host.id, SystemService)
      .upgradeHost({ channel, useGh: channel === "nightly" })
      .then(
        (r) =>
          void (r.updated
            ? toast.success(t("hostAbout.upgraded", { name: host.name, version: r.to }))
            : toast(t("hostAbout.upToDate", { name: host.name, channel: t(`hostAbout.channel.${channel}`) }))),
        showError,
      )
      .finally(() => {
        setBusy(undefined);
        setChecked(undefined);
      });
  };
  const restart = () =>
    onHost(host.id, SystemService)
      .restartHost({})
      .then(() => void toast.success(t("hostAbout.restarted", { name: host.name })), showError);
  const file = useRef<HTMLInputElement>(null);
  const updateRows = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!toUpdate) return;
    // A frame on, after the dialog has put focus on its first control as it opens. Focus scrolls them into view.
    const f = requestAnimationFrame(() => updateRows.current?.focus());
    return () => cancelAnimationFrame(f);
  }, [toUpdate]);
  const [saving, setSaving] = useState<"name" | "look">();
  const update = (change: { name?: string; icon?: string; image?: string; ownerTakesSeats?: boolean }) => {
    setSaving(change.name ? "name" : "look");
    return hostsApi
      .updateHost({ id: host.id, ...change })
      .then(onChanged, showError)
      .finally(() => setSaving(undefined));
  };
  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    e.target.value = "";
    if (!f) return;
    try {
      const image = await pictureOf(f);
      if (image.length > maxImage) throw new Error(t("hostAbout.tooBig"));
      await update({ image });
    } catch (err) {
      showError(err);
    }
  };
  const choices: [string, string][] = [["", t("hostAbout.system")], ...Object.keys(hostIcons).map((k) => [k, t(`hostAbout.icon.${k}` as never)] as [string, string])];

  return (
    <div className="grid gap-4">
      <div className="flex items-center gap-4">
        <div className="bg-muted flex size-16 shrink-0 items-center justify-center rounded-xl">
          <HostIcon host={host} className="size-8" />
        </div>
        <div className="grid min-w-0 gap-1">
          <h3 className="truncate text-lg font-semibold">{host.name}</h3>
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge size="sm" variant={host.online ? "success-light" : "outline"}>
              {t(host.online ? "host.online" : "host.offline")}
            </Badge>
            <Badge size="sm" variant="outline">
              {t(host.shared ? "hostAbout.shared" : "host.personal")}
            </Badge>
            {host.os && <span className="text-muted-foreground text-xs">{platformName(host)}</span>}
          </div>
        </div>
      </div>
      {host.online ? <SystemTiles hostId={host.id} /> : <LastKnownSystem host={host} />}
      <Card>
        <Row title={t("hostAbout.name")} description={t("hostAbout.nameHelp")}>
          <form
            className="flex gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (name.trim() && name !== host.name) void update({ name: name.trim() });
            }}
          >
            <Input className="w-48" value={name} onChange={(e) => setName(e.target.value)} maxLength={maxName} required disabled={!canRename} />
            <Button type="submit" variant="outline" disabled={!canRename || !name.trim() || name === host.name || saving === "name"}>
              {saving === "name" && <Spinner data-icon="inline-start" />}
              {t("common.save")}
            </Button>
          </form>
        </Row>
        <div className="grid gap-3 px-4 py-3">
          <div className="grid gap-0.5">
            <span className="text-sm font-medium">{t("hostAbout.look")}</span>
            <span className="text-muted-foreground text-xs">{t("hostAbout.lookHelp")}</span>
          </div>
          <div className="flex flex-wrap gap-2">
            {choices.map(([icon, label]) => {
              const Icon = hostIcons[icon];
              const on = !host.image && host.icon === icon;
              return (
                <button
                  key={icon || "system"}
                  type="button"
                  title={label}
                  aria-label={label}
                  aria-pressed={on}
                  disabled={!!saving}
                  onClick={() => void update({ icon, image: "" })}
                  className={cn("hover:bg-muted flex size-10 items-center justify-center rounded-lg border", on && "border-primary bg-primary/5 ring-primary/20 ring-2")}
                >
                  {Icon ? <Icon className="size-5" /> : <SystemIcon host={host} className="size-5" />}
                </button>
              );
            })}
            <input ref={file} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" onChange={(e) => void pick(e)} />
            <Button type="button" variant="outline" className="h-10" disabled={!!saving} onClick={() => file.current?.click()}>
              {saving === "look" ? <Spinner data-icon="inline-start" /> : <ImageIcon data-icon="inline-start" />}
              {t(host.image ? "hostAbout.changePicture" : "hostAbout.picture")}
            </Button>
            {host.image && (
              <Button type="button" variant="ghost" className="h-10" disabled={!!saving} onClick={() => void update({ image: "" })}>
                <Trash2Icon data-icon="inline-start" />
                {t("hostAbout.removePicture")}
              </Button>
            )}
          </div>
        </div>
        {/* Only a personal host has an owner; the server lets its owner and administrators change this (canRename). */}
        {!host.shared && (
          <Row title={t("hostAbout.ownerTakesSeats")} description={t("hostAbout.ownerTakesSeatsHelp")}>
            <Switch checked={host.ownerTakesSeats} aria-label={t("hostAbout.ownerTakesSeats")} disabled={!canRename || !!saving} onCheckedChange={(ownerTakesSeats) => void update({ ownerTakesSeats })} />
          </Row>
        )}
      </Card>
      <Card>
        <Row title={t("hostAbout.connection")} description={t(connection === "direct" ? "thread.directHelp" : connection === "relayed" ? "thread.relayedHelp" : host.online ? "hostAbout.onlineHelp" : "empty.offlineHelp")}>
          <span className="text-sm">{connection ? t(connection === "direct" ? "thread.direct" : "thread.relayed") : t(host.online ? "host.online" : "host.offline")}</span>
        </Row>
        <Row title={t("hostAbout.version")} description={t("hostAbout.versionHelp")}>
          <code className="text-muted-foreground text-xs break-all">{host.system?.inabaVersion || "—"}</code>
        </Row>
        <Row title={t("hostAbout.id")} description={t("hostAbout.idHelp")}>
          <code className="text-muted-foreground text-xs">{host.id}</code>
        </Row>
        {canRestart && (
          <div ref={updateRows} tabIndex={-1} role="group" aria-label={t("hostAbout.upgrade")} className="divide-y outline-none">
            <Row title={t("hostAbout.upgrade")} description={t("hostAbout.upgradeHelp")}>
              <div className="flex flex-col items-end gap-2">
                <div className="flex gap-2">
                  <Picker
                    value={channel}
                    onChange={pickChannel}
                    label={t("hostAbout.channel")}
                    className="w-36"
                    options={channels.map((c) => ({ value: c, label: t(`hostAbout.channel.${c}`) }))}
                  />
                  {checked?.available ? (
                    <Button type="button" disabled={!host.online || !!busy} onClick={() => setUpgrading(true)}>
                      {busy === "upgrade" ? <Spinner data-icon="inline-start" /> : <DownloadIcon data-icon="inline-start" />}
                      {t(busy === "upgrade" ? "hostAbout.upgrading" : "hostAbout.upgrade")}
                    </Button>
                  ) : (
                    <Button type="button" variant="outline" disabled={!host.online || !!busy} onClick={() => (channel === "nightly" ? setAskGh(true) : check())}>
                      {busy === "check" ? <Spinner data-icon="inline-start" /> : <SearchIcon data-icon="inline-start" />}
                      {t(busy === "check" ? "hostAbout.checking" : "hostAbout.check")}
                    </Button>
                  )}
                </div>
                {checked && (
                  <span className="text-muted-foreground text-xs" role="status">
                    {checked.available
                      ? checked.latest
                        ? t("hostAbout.available", { version: checked.latest })
                        : t("hostAbout.cannotCheck")
                      : t("hostAbout.upToDate", { name: host.name, channel: t(`hostAbout.channel.${channel}`) })}
                  </span>
                )}
              </div>
            </Row>
            {autoCheck !== undefined && (
              <Row title={t("hostAbout.autoCheck")} description={t("hostAbout.autoCheckHelp")}>
                <Picker
                  value={autoCheck}
                  onChange={(every) => void pickAutoCheck(every)}
                  label={t("hostAbout.autoCheck")}
                  className="w-36"
                  disabled={!host.online}
                  options={checkEvery.map((h) => ({ value: h, label: t(`hostAbout.every.${h}`) }))}
                />
              </Row>
            )}
          </div>
        )}
        {canRestart && (
          <Row title={t("hostAbout.restart")} description={t("hostAbout.restartHelp")}>
            <Button type="button" variant="outline" disabled={!host.online} onClick={() => setRestarting(true)}>
              <RotateCwIcon data-icon="inline-start" />
              {t("hostAbout.restart")}
            </Button>
          </Row>
        )}
      </Card>
      <ConfirmDialog
        open={upgrading}
        onClose={() => setUpgrading(false)}
        title={t("hostAbout.upgradeTitle", { name: host.name })}
        description={t("hostAbout.upgradeConfirm", { channel: t(`hostAbout.channel.${channel}`) })}
        cancel={t("hostAbout.restartCancel")}
        confirm={t("hostAbout.upgrade")}
        onConfirm={upgrade}
      />
      <ConfirmDialog
        open={askGh}
        onClose={() => setAskGh(false)}
        title={t("hostAbout.ghTitle")}
        description={t("hostAbout.upgradeNightly")}
        cancel={t("hostAbout.restartCancel")}
        confirm={t("hostAbout.useGh")}
        onConfirm={check}
      />
      <ConfirmDialog
        open={restarting}
        onClose={() => setRestarting(false)}
        title={t("hostAbout.restartTitle", { name: host.name })}
        description={t("hostAbout.restartConfirm")}
        cancel={t("hostAbout.restartCancel")}
        confirm={t("hostAbout.restart")}
        destructive
        onConfirm={restart}
      />
    </div>
  );
}
