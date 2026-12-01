import { en, enOne } from "@/lib/locales/en";
import { type ReactNode, createContext, useCallback, useContext, useMemo, useState } from "react";
import { toast } from "sonner";

// shortcut: a flat dictionary with {name} placeholders and no plural rules; move to an
// i18n library once a language needs plurals or the strings need translators' tooling.
export type MessageKey = keyof typeof en;
type Dictionary = Record<MessageKey, string>;

/** Each language under its own name, for the picker. */
export const localeNames = { en: "English", ko: "한국어", ja: "日本語", "zh-Hans": "简体中文", "zh-Hant": "繁體中文" };
export type Locale = keyof typeof localeNames;

// English is in the main bundle as the fallback; every other language is a chunk of its own, fetched when chosen.
const loaders: Record<Exclude<Locale, "en">, () => Promise<Dictionary>> = {
  ko: () => import("@/lib/locales/ko").then((m) => m.ko),
  ja: () => import("@/lib/locales/ja").then((m) => m.ja),
  "zh-Hans": () => import("@/lib/locales/zh-Hans").then((m) => m.zhHans),
  "zh-Hant": () => import("@/lib/locales/zh-Hant").then((m) => m.zhHant),
};
const loaded: Partial<Record<Locale, Dictionary>> = { en };
// The language in use, once its strings are in: English until another has loaded.
let current: Locale = "en";
// The language asked for last: one picked while another was still loading wins over it.
let wanted: Locale = "en";

/**
 * Fetches a language's strings (once) and makes it the one in use, unless another was asked for
 * meanwhile; says whether it became the one in use. The page awaits this before it draws.
 */
export async function loadLocale(locale: Locale) {
  wanted = locale;
  if (locale !== "en") loaded[locale] ??= await loaders[locale]();
  if (wanted !== locale) return false;
  current = locale;
  return true;
}

/** A message in a loaded language, English where it has none. */
const lookup = (locale: Locale, key: MessageKey) => loaded[locale]?.[key] ?? en[key];

const LOCALE_KEY = "inaba.locale";

export function initialLocale(): Locale {
  const saved = localStorage.getItem(LOCALE_KEY);
  if (saved && saved in localeNames) return saved as Locale;
  return browserLocale(navigator.languages ?? [navigator.language]);
}

/** The first of the browser's languages inaba has; Chinese by its script, or its region when it names none. */
export function browserLocale(languages: readonly string[]): Locale {
  for (const tag of languages) {
    const lang = tag.toLowerCase();
    if (lang.startsWith("zh")) return /hant|-(tw|hk|mo)\b/.test(lang) ? "zh-Hant" : "zh-Hans";
    for (const locale of ["en", "ko", "ja"] as const) if (lang === locale || lang.startsWith(locale + "-")) return locale;
  }
  return "en";
}

export type Translate = (key: MessageKey, values?: Record<string, string>) => string;

const I18nContext = createContext<{ locale: Locale; setLocale: (locale: Locale) => void; t: Translate } | undefined>(undefined);

export function I18nProvider({ children }: { children: ReactNode }) {
  // The language main.tsx loaded before the first draw (English if it could not be fetched).
  const [locale, setLocaleState] = useState(() => current);
  const setLocale = useCallback((next: Locale) => {
    // Switches once the new language's strings are in, so no text shows in a language not yet loaded.
    loadLocale(next).then(
      (inUse) => {
        if (!inUse) return;
        localStorage.setItem(LOCALE_KEY, next);
        document.documentElement.lang = next;
        setLocaleState(next);
      },
      // The language's file could not be fetched: the page stays in the one it shows, and says why.
      () => toast.error(translateNow("errors.unreachable")),
    );
  }, []);
  const value = useMemo(() => {
    document.documentElement.lang = locale;
    // {name} is filled in; {{name}} is left as it is, for text that shows a placeholder of inaba's own.
    const t: Translate = (key, values) => ((locale === "en" && values?.count === "1" && enOne[key]) || lookup(locale, key)).replace(/(?<!\{)\{(\w+)\}(?!\})/g, (_, name: string) => values?.[name] ?? "");
    return { locale, setLocale, t };
  }, [locale, setLocale]);
  return <I18nContext value={value}>{children}</I18nContext>;
}

/** A message in the language in use, for what is said outside a component, as an error's text. */
export const translateNow = (key: MessageKey) => lookup(current, key);

export function useI18n() {
  const value = useContext(I18nContext);
  if (!value) throw new Error("useI18n needs an I18nProvider above it");
  return value;
}
