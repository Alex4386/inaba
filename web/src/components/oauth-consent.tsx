import { BotIcon, ShieldAlertIcon } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { auth } from "@/api";
import { Logo } from "@/components/logo";
import { Alert, AlertDescription } from "@/components/reui/alert";
import { Badge } from "@/components/reui/badge";
import { ScopeChecks } from "@/components/scope-checks";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import type { Authorization, User } from "@/gen/inaba/v1/server_pb";
import { errorText } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { authorizationQuery } from "@/lib/mcp-access";

/**
 * The consent page of an MCP client's OAuth sign-in, /ui/oauth/authorize?client_id=…: who it is by its own
 * claim, where the browser goes back to, and what it may do as the signed-in person. A request the server
 * refuses is an error page here and never goes back to the client; only Allow and Deny send the browser on.
 */
export function OAuthConsent({ query: search, user, onSwitch }: { query: string; user: User; onSwitch: () => void }) {
  const { t } = useI18n();
  const query = useMemo(() => authorizationQuery(search), [search]);
  const [asked, setAsked] = useState<Authorization>();
  const [scopes, setScopes] = useState<string[]>([]);
  const [failed, setFailed] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    auth.getAuthorization(query).then(
      (a) => {
        setAsked(a);
        setScopes(a.scopes);
      },
      (e) => setFailed(errorText(e)),
    );
  }, [query]);

  const answer = (deny: boolean) => {
    setBusy(true);
    setError("");
    auth.authorize({ query, deny, scopes: deny ? [] : scopes }).then(
      // The page stays busy: the browser is leaving for the client.
      (r) => location.assign(r.redirectUrl),
      (e) => {
        setError(errorText(e));
        setBusy(false);
      },
    );
  };

  return (
    <main className="bg-muted grid min-h-svh place-items-center p-4">
      <div className="grid w-full max-w-md gap-6">
        <div className="flex items-center justify-center gap-2 text-lg font-semibold">
          <div className="bg-primary text-primary-foreground flex size-8 items-center justify-center rounded-lg">
            <Logo className="size-5" />
          </div>
          inaba
        </div>
        <div className="bg-card grid gap-5 rounded-xl border p-6 shadow-xs">
          {failed ? (
            <div className="grid justify-items-center gap-3 py-2 text-center">
              <div className="bg-muted text-muted-foreground flex size-12 items-center justify-center rounded-full">
                <ShieldAlertIcon className="size-6" />
              </div>
              <h1 className="font-medium">{t("oauth.failed")}</h1>
              <p className="text-muted-foreground text-sm">{t("oauth.failedHelp")}</p>
              <Alert variant="destructive">
                <AlertDescription>{failed}</AlertDescription>
              </Alert>
              <Button className="mt-2" onClick={() => location.replace(import.meta.env.BASE_URL)}>
                {t("device.open")}
              </Button>
            </div>
          ) : !asked ? (
            <Spinner className="justify-self-center" />
          ) : (
            <>
              <div className="grid justify-items-center gap-3 text-center">
                <div className="bg-muted text-muted-foreground flex size-12 items-center justify-center rounded-full">
                  <BotIcon className="size-6" />
                </div>
                <h1 className="font-medium break-words">{t("oauth.title", { name: asked.clientName })}</h1>
                <p className="text-muted-foreground text-sm">{t("oauth.nameClaim")}</p>
                {asked.firstTime && (
                  <Badge size="sm" variant="warning-light">
                    {t("oauth.firstTime")}
                  </Badge>
                )}
              </div>
              <div className="bg-muted/50 grid gap-0.5 rounded-lg border p-3">
                <span className="text-muted-foreground text-xs">{t("oauth.returnsToLabel")}</span>
                <span className="text-base font-semibold break-all">{asked.redirectHost || t("oauth.thisDevice")}</span>
                <span className="text-muted-foreground text-xs">{t("oauth.returnsHelp")}</span>
              </div>
              <div className="grid gap-2">
                <span className="text-sm font-medium">{t("oauth.scopes")}</span>
                <ScopeChecks value={scopes} onChange={setScopes} disabled={busy} />
              </div>
              <div className="flex items-center justify-between gap-2 text-sm">
                <span className="text-muted-foreground min-w-0 truncate">{t("oauth.signedInAs", { name: user.name })}</span>
                <Button size="sm" variant="link" disabled={busy} onClick={onSwitch}>
                  {t("oauth.switch")}
                </Button>
              </div>
              {error && (
                <Alert variant="destructive">
                  <AlertDescription>{error}</AlertDescription>
                </Alert>
              )}
              <div className="grid grid-cols-2 gap-2">
                <Button variant="outline" disabled={busy} onClick={() => answer(true)}>
                  {t("device.deny")}
                </Button>
                <Button disabled={busy || scopes.length === 0} onClick={() => answer(false)}>
                  {busy && <Spinner data-icon="inline-start" />}
                  {t("oauth.allow")}
                </Button>
              </div>
            </>
          )}
        </div>
      </div>
    </main>
  );
}
