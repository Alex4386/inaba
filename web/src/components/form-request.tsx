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

/** Only a web page is opened: the URL is the agent's, and javascript: or file: ones are not followed. */
const isWeb = (url: string) => URL.canParse(url) && ["http:", "https:"].includes(new URL(url).protocol);

const shown = (v: JsonValue | undefined) => (Array.isArray(v) ? v.join(", ") : v === undefined || v === null ? "" : String(v));

// The free-text "Other" box Claude's AskUserQuestion puts after each question, question_<n>_custom.
const customSuffix = "_custom";

/**
 * Each question of an answered form with what was answered to it. A question's own "Other" box
 * counts toward its answer, not as a question; a lone question is the form's message, as the agent
 * sends it, and one of several is its description when it is a pick (the header is its title).
 */
export function answeredPairs(message: string, fields: Prop[], content: JsonObject | undefined): { question: string; answer: string }[] {
  const keys = new Set(fields.map((f) => f.key));
  const asked = fields.filter((f) => !(f.key.endsWith(customSuffix) && keys.has(f.key.slice(0, -customSuffix.length))));
  return asked.flatMap((f) => {
    const answer = [shown(content?.[f.key]), shown(content?.[f.key + customSuffix])].filter(Boolean).join(", ");
    if (!answer) return [];
    const question = (asked.length === 1 && message) || (f.choices && f.description) || f.title || f.description || f.key;
    return [{ question, answer }];
  });
}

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
        {!(answered && item.answer === "accept" && item.url === undefined) && <span className="wrap-anywhere">{item.message}</span>}
        {item.url !== undefined ? (
          answered ? (
            <span className="ml-2 text-xs">· {item.answer === "accept" ? t("form.opened") : item.answer === "decline" ? t("form.skipped") : t("chat.cancelled")}</span>
          ) : (
            <div className="flex flex-wrap items-center gap-1.5 py-1.5">
              {isWeb(item.url) && (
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
              )}
              <Button size="sm" variant="outline" disabled={!respond || sending !== undefined} onClick={() => send("decline")}>
                {t("form.skip")}
              </Button>
            </div>
          )
        ) : answered ? (
          item.answer === "accept" ? (
            <AnsweredForm pairs={answeredPairs(item.message, fields, item.content)} fallback={item.message} />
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

/**
 * An answered form, as one line of the questions and what was answered, that opens to each question
 * with its answer under it.
 */
function AnsweredForm({ pairs, fallback }: { pairs: { question: string; answer: string }[]; fallback: string }) {
  const [open, setOpen] = useState(false);
  if (pairs.length === 0) return <span className="wrap-anywhere">{fallback}</span>;
  return (
    <>
      <button type="button" aria-expanded={open} className="flex w-full min-w-0 items-baseline gap-2 text-left" onClick={() => setOpen((o) => !o)}>
        <span className="min-w-0 shrink truncate">{pairs.map((p) => p.question).join(" · ")}</span>
        <span className="text-foreground min-w-0 shrink-[2] truncate">{pairs.map((p) => p.answer).join(" · ")}</span>
      </button>
      {open && (
        <div className="mt-1 mb-1 flex flex-col gap-2">
          {pairs.map((p, i) => (
            <div key={i} className="flex flex-col gap-0.5">
              <p className="wrap-anywhere whitespace-pre-wrap">{p.question}</p>
              <p className="text-foreground wrap-anywhere ms-3 whitespace-pre-wrap">{p.answer}</p>
            </div>
          ))}
        </div>
      )}
    </>
  );
}
