import { useId } from "react";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldLabel } from "@/components/ui/field";
import { useI18n } from "@/lib/i18n";
import { scopes, withScope } from "@/lib/mcp-access";

/** A checkbox for each scope an MCP client may get, with what it allows; checking Act checks Read. */
export function ScopeChecks({ value, onChange, disabled }: { value: string[]; onChange: (next: string[]) => void; disabled?: boolean }) {
  const { t } = useI18n();
  const id = useId();
  return (
    <div className="grid gap-3">
      {scopes.map((s) => (
        <Field key={s.scope} orientation="horizontal">
          <Checkbox id={`${id}-${s.scope}`} checked={value.includes(s.scope)} disabled={disabled} onCheckedChange={(on) => onChange(withScope(value, s.scope, on === true))} />
          <FieldLabel htmlFor={`${id}-${s.scope}`} className="flex-col items-start gap-0 font-normal">
            {t(s.label)}
            <span className="text-muted-foreground text-xs">{t(s.help)}</span>
          </FieldLabel>
        </Field>
      ))}
    </div>
  );
}
