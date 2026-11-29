import type { JsonObject, JsonValue } from "@bufbuild/protobuf";
import { ExternalLinkIcon, MessageCircleQuestionIcon } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldDescription, FieldLabel, FieldSet, FieldLegend } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Switch } from "@/components/ui/switch";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/lib/i18n";
import type { Item } from "@/lib/thread-log";

type Choice = { value: string; title: string; description?: string };
type Prop = { key: string; type: string; title?: string; description?: string; choices?: Choice[]; multiple?: boolean };

const str = (v: JsonValue | undefined) => (typeof v === "string" ? v : undefined);
const obj = (v: JsonValue | undefined) => (v && typeof v === "object" && !Array.isArray(v) ? v : undefined);

/** The choices of a oneOf/anyOf of titled consts, or of an enum. */
function choicesOf(p: JsonObject | undefined): Choice[] | undefined {
  if (!p) return undefined;
  const titled = (Array.isArray(p.oneOf) && p.oneOf) || (Array.isArray(p.anyOf) && p.anyOf);
  if (titled)
    return titled.map(obj).flatMap((o) => {
      const value = str(o?.const);
      return value === undefined ? [] : [{ value, title: str(o?.title) ?? value, description: str(o?.description) }];
    });
  if (Array.isArray(p.enum)) return p.enum.flatMap((v) => (typeof v === "string" ? [{ value: v, title: v }] : []));
  return undefined;
}

/** The form's fields, in the order the agent listed them. Only flat properties, as ACP forms have. */
export function fieldsOf(schema: JsonObject): Prop[] {
  return Object.entries(obj(schema.properties) ?? {}).flatMap(([key, v]) => {
    const p = obj(v);
    if (!p) return [];
    const type = str(p.type) ?? "string";
    const multiple = type === "array";
    return [{ key, type, title: str(p.title), description: str(p.description), choices: choicesOf(multiple ? obj(p.items) : p), multiple }];
  });
}

/** The answers worth sending: empty strings and empty picks are left out, so the agent reads them as skipped. */
export function answersOf(fields: Prop[], values: Record<string, JsonValue>): JsonObject {
  const out: JsonObject = {};
  for (const f of fields) {
    const v = values[f.key];
    if (v === undefined || v === "" || (Array.isArray(v) && v.length === 0)) continue;
    out[f.key] = f.type === "number" || f.type === "integer" ? Number(v) : v;
  }
  return out;
}

/** The host a page is on, shown so the person sees where it takes them before opening it. */
export function hostOf(url: string) {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

const shown = (v: JsonValue | undefined) => (Array.isArray(v) ? v.join(", ") : v === undefined || v === null ? "" : String(v));

/** A form the agent asks the person to fill in, such as Claude's AskUserQuestion; once answered, what was answered. */
export function FormRequestView({
  item,
  respond,
}: {
  item: Extract<Item, { type: "form" }>;
  respond?: (requestId: string, optionId: string, content?: JsonObject) => unknown;
}) {
  const { t } = useI18n();
  const fields = fieldsOf(item.schema);
  const [values, setValues] = useState<Record<string, JsonValue>>({});
  const [sending, setSending] = useState<string>();
  const set = (key: string, v: JsonValue) => setValues((now) => ({ ...now, [key]: v }));
  const send = (option: string, content?: JsonObject) => {
    setSending(option);
    void Promise.resolve(respond?.(item.requestId, option, content)).finally(() => setSending(undefined));
  };
  const answered = item.answer !== undefined;

  return (
    <div className={answered ? "text-muted-foreground flex min-h-6 items-start gap-2 text-sm leading-6" : "text-foreground flex min-h-6 items-start gap-2 text-sm leading-6"}>
      <span className="flex h-6 w-4 shrink-0 items-center justify-center [&>svg]:size-4">
        <MessageCircleQuestionIcon />
      </span>
      <div className="min-w-0 flex-1">
        <span className="wrap-anywhere">{item.message}</span>
        {item.url !== undefined ? (
          answered ? (
            <span className="ml-2 text-xs">· {item.answer === "accept" ? t("form.opened") : item.answer === "decline" ? t("form.skipped") : t("chat.cancelled")}</span>
          ) : (
            <div className="flex flex-wrap items-center gap-1.5 py-1.5">
              <Button
                size="sm"
                disabled={!respond || sending !== undefined}
                title={item.url}
                onClick={() => {
                  // Opened by the person's own click, so the browser lets it through; the page goes on from there.
                  window.open(item.url, "_blank", "noopener,noreferrer");
                  send("accept");
                }}
              >
                <ExternalLinkIcon data-icon="inline-start" />
                {t("form.opens", { host: hostOf(item.url) })}
              </Button>
              <Button size="sm" variant="outline" disabled={!respond || sending !== undefined} onClick={() => send("decline")}>
                {t("form.skip")}
              </Button>
            </div>
          )
        ) : answered ? (
          item.answer === "accept" ? (
            <ul className="mt-0.5 text-xs">
              {fields.map((f) => {
                const v = shown(item.content?.[f.key]);
                return v ? (
                  <li key={f.key} className="wrap-anywhere">
                    {f.title ?? f.description ?? f.key}: <span className="text-foreground">{v}</span>
                  </li>
                ) : null;
              })}
            </ul>
          ) : (
            <span className="ml-2 text-xs">· {item.answer === "decline" ? t("form.skipped") : t("chat.cancelled")}</span>
          )
        ) : (
          <form
            className="flex flex-col gap-4 py-2"
            onSubmit={(e) => {
              e.preventDefault();
              send("accept", answersOf(fields, values));
            }}
          >
            {fields.map((f) => {
              const label = f.title ?? f.key;
              const id = `${item.requestId}-${f.key}`;
              if (f.choices && f.multiple) {
                const picked = (values[f.key] as string[] | undefined) ?? [];
                return (
                  <FieldSet key={f.key}>
                    <FieldLegend variant="label">{label}</FieldLegend>
                    {f.description && <FieldDescription>{f.description}</FieldDescription>}
                    {f.choices.map((c) => (
                      <Field key={c.value} orientation="horizontal">
                        <Checkbox
                          id={`${id}-${c.value}`}
                          checked={picked.includes(c.value)}
                          onCheckedChange={(on) => set(f.key, on ? [...picked, c.value] : picked.filter((v) => v !== c.value))}
                        />
                        <FieldLabel htmlFor={`${id}-${c.value}`} className="flex-col items-start gap-0 font-normal">
                          {c.title}
                          {c.description && <span className="text-muted-foreground text-xs">{c.description}</span>}
                        </FieldLabel>
                      </Field>
                    ))}
                  </FieldSet>
                );
              }
              if (f.choices) {
                return (
                  <FieldSet key={f.key}>
                    <FieldLegend variant="label">{label}</FieldLegend>
                    {f.description && <FieldDescription>{f.description}</FieldDescription>}
                    <RadioGroup value={(values[f.key] as string | undefined) ?? ""} onValueChange={(v) => set(f.key, v as string)}>
                      {f.choices.map((c) => (
                        <Field key={c.value} orientation="horizontal">
                          <RadioGroupItem id={`${id}-${c.value}`} value={c.value} />
                          <FieldLabel htmlFor={`${id}-${c.value}`} className="flex-col items-start gap-0 font-normal">
                            {c.title}
                            {c.description && <span className="text-muted-foreground text-xs">{c.description}</span>}
                          </FieldLabel>
                        </Field>
                      ))}
                    </RadioGroup>
                  </FieldSet>
                );
              }
              if (f.type === "boolean") {
                return (
                  <Field key={f.key} orientation="horizontal">
                    <Switch id={id} checked={values[f.key] === true} onCheckedChange={(on) => set(f.key, on)} />
                    <FieldLabel htmlFor={id} className="font-normal">
                      {label}
                    </FieldLabel>
                  </Field>
                );
              }
              const numeric = f.type === "number" || f.type === "integer";
              return (
                <Field key={f.key}>
                  <FieldLabel htmlFor={id}>{label}</FieldLabel>
                  <Input
                    id={id}
                    type={numeric ? "number" : "text"}
                    step={f.type === "integer" ? 1 : undefined}
                    value={shown(values[f.key])}
                    placeholder={f.description}
                    onChange={(e) => set(f.key, e.target.value)}
                  />
                </Field>
              );
            })}
            <div className="flex flex-wrap gap-1.5">
              <Button type="submit" size="sm" disabled={!respond || sending !== undefined}>
                {sending === "accept" && <Spinner data-icon="inline-start" />}
                {t("form.submit")}
              </Button>
              <Button type="button" size="sm" variant="outline" disabled={!respond || sending !== undefined} onClick={() => send("decline")}>
                {sending === "decline" && <Spinner data-icon="inline-start" />}
                {t("form.skip")}
              </Button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
