import { describe, expect, it, vi } from "vitest";
import { type Locale, browserLocale, loadLocale, localeNames, translateNow } from "@/lib/i18n";
import { en } from "@/lib/locales/en";
import { ja } from "@/lib/locales/ja";
import { ko } from "@/lib/locales/ko";
import { zhHans } from "@/lib/locales/zh-Hans";
import { zhHant } from "@/lib/locales/zh-Hant";

// Every language, read from its file, as the app loads them on demand.
const dictionaries: Record<Locale, Record<keyof typeof en, string>> = { en, ko, ja, "zh-Hans": zhHans, "zh-Hant": zhHant };

describe("browserLocale", () => {
  it("takes the first language inaba has, Chinese by script or region", () => {
    expect(browserLocale(["fr-FR", "ko-KR"])).toBe("ko");
    expect(browserLocale(["ja"])).toBe("ja");
    expect(browserLocale(["zh-CN"])).toBe("zh-Hans");
    expect(browserLocale(["zh-TW"])).toBe("zh-Hant");
    expect(browserLocale(["zh-HK"])).toBe("zh-Hant");
    expect(browserLocale(["zh-Hant-CN"])).toBe("zh-Hant");
    expect(browserLocale(["zh"])).toBe("zh-Hans");
    expect(browserLocale(["kok", "de"])).toBe("en");
  });
});

it("every language fills in the placeholders English does", () => {
  const holes = (text: string) => [...text.matchAll(/\{+\w+\}+/g)].map((m) => m[0]).sort();
  for (const [locale, words] of Object.entries(dictionaries))
    for (const [key, text] of Object.entries(en)) expect(holes(words[key as keyof typeof words]), `${locale} ${key}`).toEqual(holes(text));
});

it("loads each language and switches to it, and back to English", async () => {
  expect(Object.keys(dictionaries).sort()).toEqual(Object.keys(localeNames).sort());
  for (const locale of Object.keys(localeNames) as Locale[]) {
    await loadLocale(locale);
    expect(translateNow("signIn.username"), locale).toBe(dictionaries[locale]["signIn.username"]);
  }
  await loadLocale("en");
  expect(translateNow("signIn.username")).toBe("Username");
});

it("the language picked last wins over one still loading", async () => {
  // A fresh copy of the module, so neither language is cached yet and both are really in flight.
  vi.resetModules();
  const fresh = await import("@/lib/i18n");
  const [ja, ko] = await Promise.all([fresh.loadLocale("ja"), fresh.loadLocale("ko")]);
  expect([ja, ko]).toEqual([false, true]);
  expect(fresh.translateNow("signIn.username")).toBe(dictionaries.ko["signIn.username"]);
});
