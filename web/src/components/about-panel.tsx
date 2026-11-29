import { ExternalLinkIcon } from "lucide-react";
import { useState } from "react";
import license from "../../../LICENSE?raw";
import { Card, Row } from "@/components/section-dialog";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Spinner } from "@/components/ui/spinner";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

const repository = "https://github.com/Alex4386/inaba";

/** What this inaba is: its version, where it comes from, its license, and the work of others it carries. */
export function AboutPanel({ version }: { version?: string }) {
  const { t } = useI18n();
  // The notices are long (some 470 KB); read only once someone opens them.
  const [notices, setNotices] = useState<string>();
  const loadNotices = (open: boolean) => {
    if (!open || notices !== undefined) return;
    import("../../../THIRD_PARTY_NOTICES.txt?raw").then((m) => setNotices(m.default), showError);
  };
  return (
    <div className="grid gap-4">
      <Card>
        <Row title="inaba" description={t("about.tagline")}>
          <span className="text-muted-foreground font-mono text-sm">{version || "dev"}</span>
        </Row>
        <Row title={t("about.source")} description={repository}>
          <a href={repository} target="_blank" rel="noreferrer" className="text-primary flex items-center gap-1 text-sm hover:underline">
            GitHub
            <ExternalLinkIcon className="size-3.5" />
          </a>
        </Row>
      </Card>
      <Text title={t("about.license")} description={t("about.licenseHelp")}>
        {license}
      </Text>
      <Text title={t("about.notices")} description={t("about.noticesHelp")} onOpen={loadNotices}>
        {notices ?? <Spinner />}
      </Text>
    </div>
  );
}

/** A long text, folded under its title until opened. */
function Text({ title, description, onOpen, children }: { title: string; description: string; onOpen?: (open: boolean) => void; children: React.ReactNode }) {
  return (
    <Collapsible onOpenChange={onOpen} className="rounded-xl border">
      <CollapsibleTrigger className="hover:bg-muted/50 grid w-full gap-0.5 rounded-xl px-4 py-3 text-left">
        <span className="text-sm font-medium">{title}</span>
        <span className="text-muted-foreground text-xs">{description}</span>
      </CollapsibleTrigger>
      <CollapsibleContent className="border-t">
        <pre className="max-h-96 overflow-auto p-4 font-mono text-xs whitespace-pre-wrap">{children}</pre>
      </CollapsibleContent>
    </Collapsible>
  );
}
