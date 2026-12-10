import { timestampDate } from "@bufbuild/protobuf/wkt";
import { RefreshCwIcon, UploadIcon } from "lucide-react";
import { type FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { admin } from "@/api";
import { bytes } from "@/components/metrics";
import { LocationCreditLine } from "@/components/profile-panel";
import { Picker } from "@/components/picker";
import { Card, Row } from "@/components/section-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { type GeoIp, GeoIpSource } from "@/gen/inaba/v1/server_pb";
import { errorText, showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** Sends an MMDB file to the server as its own GeoIP database (PUT /v1/geoip/database), as the request's whole body. */
async function uploadDatabase(file: File) {
  const res = await fetch("/v1/geoip/database", { method: "PUT", body: file, headers: { "Content-Type": "application/octet-stream" } });
  if (!res.ok) throw new Error(((await res.json().catch(() => undefined)) as { message?: string } | undefined)?.message ?? `HTTP ${res.status}`);
}

/** For administrators: naming where sign-ins were used from, by a database on the server, off until turned on. */
export function GeoIpPanel() {
  const { t } = useI18n();
  const [state, setState] = useState<GeoIp>();
  const [busy, setBusy] = useState(false);
  const [path, setPath] = useState("");
  const [ip, setIp] = useState("");
  const [found, setFound] = useState<string>();
  const upload = useRef<HTMLInputElement>(null);

  const load = useCallback(() => admin.getGeoIp({}).then(setState, showError), []);
  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => setPath(state?.settings?.path ?? ""), [state?.settings?.path]);
  // A download runs on the server after the switch: its status is asked again until it is over.
  const waiting = !!state?.settings?.enabled && (state.status?.updating || (!state.status?.loaded && !state.status?.lastError));
  useEffect(() => {
    if (!waiting) return;
    const timer = setInterval(() => void load(), 3000);
    return () => clearInterval(timer);
  }, [waiting, load]);

  const settings = state?.settings;
  const status = state?.status;
  const source = settings?.source || GeoIpSource.DB_IP_LITE;
  // MaxMind is offered only when the server's configuration file sets up an account.
  const maxmind = status?.maxmindEdition;
  const save = (next: { enabled?: boolean; source?: GeoIpSource; path?: string }) => {
    setBusy(true);
    admin
      .setGeoIp({ enabled: settings?.enabled ?? false, source, path: settings?.path ?? "", ...next })
      .then(setState, showError)
      .finally(() => setBusy(false));
  };
  const lookup = (e: FormEvent) => {
    e.preventDefault();
    admin.lookupGeoIp({ ip: ip.trim() }).then(
      (r) => setFound(r.localNetwork ? t("profile.localNetwork") : r.location || t("geoip.nowhere")),
      (err) => setFound(errorText(err)),
    );
  };
  const sendFile = (file?: File) => {
    if (!file) return;
    setBusy(true);
    uploadDatabase(file)
      .then(() => (toast.success(t("geoip.uploadedDone")), load()), showError)
      .finally(() => {
        setBusy(false);
        if (upload.current) upload.current.value = "";
      });
  };

  if (!state) return <Spinner />;
  return (
    <div className="grid gap-6">
      <p className="text-muted-foreground text-sm">{t("geoip.description")}</p>
      <Card>
        <Row title={t("geoip.enabled")} description={t("geoip.enabledHelp")}>
          <Switch checked={!!settings?.enabled} disabled={busy} onCheckedChange={(enabled) => save({ enabled })} />
        </Row>
        <Row title={t("geoip.source")} description={t("geoip.sourceHelp")}>
          <Picker
            label={t("geoip.source")}
            value={String(source)}
            disabled={busy}
            onChange={(v) => save({ source: Number(v) as GeoIpSource })}
            options={[
              { value: String(GeoIpSource.DB_IP_LITE), label: t("geoip.dbip") },
              { value: String(GeoIpSource.UPLOADED), label: t("geoip.uploaded") },
              { value: String(GeoIpSource.FILE), label: t("geoip.file") },
              ...(maxmind || source === GeoIpSource.MAXMIND ? [{ value: String(GeoIpSource.MAXMIND), label: t("geoip.maxmind", { edition: maxmind ?? "" }) }] : []),
            ]}
          />
        </Row>
        {source === GeoIpSource.UPLOADED && (
          <Row title={t("geoip.upload")} description={t("geoip.uploadHelp")}>
            <input ref={upload} type="file" accept=".mmdb,application/octet-stream" className="hidden" onChange={(e) => sendFile(e.target.files?.[0])} />
            <Button size="sm" variant="outline" disabled={busy} onClick={() => upload.current?.click()}>
              {busy ? <Spinner data-icon="inline-start" /> : <UploadIcon data-icon="inline-start" />}
              {t("geoip.upload")}
            </Button>
          </Row>
        )}
        {source === GeoIpSource.MAXMIND && <p className="text-muted-foreground px-4 py-3 text-sm">{t("geoip.maxmindHelp")}</p>}
        {source === GeoIpSource.FILE && (
          <Row title={t("geoip.path")} description={t("geoip.pathHelp")} stretch>
            <form className="flex w-full gap-2" onSubmit={(e) => (e.preventDefault(), save({ path: path.trim() }))}>
              <Input value={path} onChange={(e) => setPath(e.target.value)} placeholder="/var/lib/GeoIP/GeoLite2-City.mmdb" className="sm:w-80" />
              <Button type="submit" size="sm" variant="outline" disabled={busy || !path.trim()}>
                {t("common.save")}
              </Button>
            </form>
          </Row>
        )}
      </Card>

      <section className="grid gap-2">
        <div className="flex items-center gap-2">
          <h3 className="text-sm font-medium">{t("geoip.status")}</h3>
          <Button className="ml-auto" size="icon-sm" variant="ghost" aria-label={t("git.refresh")} title={t("git.refresh")} onClick={() => void load()}>
            <RefreshCwIcon />
          </Button>
        </div>
        <Card>
          <Row
            title={status?.loaded ? status.databaseType || t("geoip.database") : t("geoip.database")}
            description={
              status?.updating
                ? t("geoip.updating")
                : status?.loaded
                  ? t("geoip.loaded", {
                      built: status.builtAt ? timestampDate(status.builtAt).toLocaleDateString() : "—",
                      size: bytes(status.fileBytes),
                      updated: status.updatedAt ? timestampDate(status.updatedAt).toLocaleString() : "—",
                    })
                  : t("geoip.notLoaded")
            }
          >
            {status?.updating && <Spinner />}
          </Row>
          {status?.lastError && <p className="text-destructive px-4 py-3 text-sm break-words">{status.lastError}</p>}
          <Row title={t("geoip.lookup")} description={found ?? t("geoip.lookupHelp")} stretch>
            <form className="flex w-full gap-2" onSubmit={lookup}>
              <Input value={ip} onChange={(e) => setIp(e.target.value)} placeholder="203.0.113.7" className="sm:w-56" disabled={!status?.loaded} />
              <Button type="submit" size="sm" variant="outline" disabled={!status?.loaded || !ip.trim()}>
                {t("geoip.lookupButton")}
              </Button>
            </form>
          </Row>
        </Card>
        <LocationCreditLine credit={status?.credit} />
      </section>
    </div>
  );
}
