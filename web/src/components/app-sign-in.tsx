import { SmartphoneIcon } from "lucide-react";
import { useState } from "react";
import { auth } from "@/api";
import { Logo } from "@/components/logo";
import { Alert, AlertDescription } from "@/components/reui/alert";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { errorText } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** Where an app's challenge waits while its user signs in, which may leave the page for an identity provider. */
export const APP_CHALLENGE_KEY = "inaba.appChallenge";

/**
 * The page an app opens in the system's browser, /ui/?app=CHALLENGE, once its user has signed in here any
 * way the server offers: asked first, since any app could open this page while the browser is signed in,
 * then sent back to the app with a code only its own verifier turns into a token.
 */
export function AppSignIn({ challenge, name, onDone }: { challenge: string; name: string; onDone: () => void }) {
  const { t } = useI18n();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const go = () => {
    setBusy(true);
    setError("");
    auth.createAppCode({ challenge }).then(
      (r) => {
        sessionStorage.removeItem(APP_CHALLENGE_KEY);
        location.href = r.callbackUrl;
      },
      (e) => {
        setError(errorText(e));
        setBusy(false);
      },
    );
  };
  return (
    <main className="bg-muted grid min-h-svh place-items-center p-4">
      <div className="grid w-full max-w-sm gap-6">
        <div className="flex items-center justify-center gap-2 text-lg font-semibold">
          <div className="bg-primary text-primary-foreground flex size-8 items-center justify-center rounded-lg">
            <Logo className="size-5" />
          </div>
          inaba
        </div>
        <div className="bg-card grid justify-items-center gap-4 rounded-xl border p-6 text-center shadow-xs">
          <div className="bg-muted text-muted-foreground flex size-12 items-center justify-center rounded-full">
            <SmartphoneIcon className="size-6" />
          </div>
          <h1 className="font-medium">{t("appSignIn.title")}</h1>
          <p className="text-muted-foreground text-sm">{t("appSignIn.help", { name })}</p>
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <div className="grid w-full gap-2">
            <Button onClick={go} disabled={busy}>
              {busy && <Spinner data-icon="inline-start" />}
              {t("appSignIn.continue")}
            </Button>
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => {
                sessionStorage.removeItem(APP_CHALLENGE_KEY);
                onDone();
              }}
            >
              {t("device.cancel")}
            </Button>
          </div>
        </div>
      </div>
    </main>
  );
}
