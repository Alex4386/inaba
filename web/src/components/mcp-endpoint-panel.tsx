import { useEffect, useState } from "react";
import { admin } from "@/api";
import { Secret } from "@/components/dialogs";
import { Card, Row } from "@/components/section-dialog";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import type { McpEndpoint } from "@/gen/inaba/v1/server_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** For administrators: whether other AI agents may use inaba as the people who let them, at /mcp; off until turned on. */
export function McpEndpointPanel() {
  const { t } = useI18n();
  const [state, setState] = useState<McpEndpoint>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    admin.getMcpEndpoint({}).then(setState, showError);
  }, []);
  const enabled = !!state?.settings?.enabled;
  const save = (on: boolean) => {
    setBusy(true);
    admin
      .setMcpEndpoint({ enabled: on })
      .then(setState, showError)
      .finally(() => setBusy(false));
  };

  if (!state) return <Spinner />;
  return (
    <div className="grid gap-6">
      <Card>
        <Row title={t("mcpEndpoint.enabled")} description={t("mcpEndpoint.enabledHelp")}>
          <Switch checked={enabled} disabled={busy} onCheckedChange={save} />
        </Row>
        {enabled && state.url && (
          <Row title={t("mcpEndpoint.url")} description={t(state.oauth ? "mcpEndpoint.urlHelp" : "mcpEndpoint.noOAuth")} stretch>
            <Secret value={state.url} />
          </Row>
        )}
        {enabled && !state.url && <p className="text-muted-foreground px-4 py-3 text-sm">{t("mcpEndpoint.noOAuth")}</p>}
      </Card>
    </div>
  );
}
