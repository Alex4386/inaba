import { useSyncExternalStore } from "react";
import type { Translate } from "@/lib/i18n";

// Preferences of this browser, not of the account: they stay on the device.

/** One saved preference: its raw value, a setter, and listeners for the hooks that show it. */
// shortcut: no "storage" event listener, so other open tabs keep their look, fonts and toggles until reload (keybindings listens itself); listen here if that bites.
export function localPref(key: string) {
  const listeners = new Set<() => void>();
  // What was set while storage is blocked (cookies off, some private windows), so it applies until the page reloads.
  let blocked: string | null = null;
  const changed = () => {
    for (const listener of listeners) listener();
  };
  /** Saves without telling the hooks, for a caller that tells them itself once the change is in. */
  const write = (value: string | null) => {
    try {
      if (value === null) localStorage.removeItem(key);
      else localStorage.setItem(key, value);
    } catch {
      blocked = value;
    }
  };
  return {
    get(): string | null {
      try {
        return localStorage.getItem(key);
      } catch {
        return blocked;
      }
    },
    write,
    set(value: string | null) {
      write(value);
      changed();
    },
    changed,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}

const notify = localPref("inaba.notify");
export const setNotify = (on: boolean) => notify.set(on ? "on" : "off");
/** Whether to show a toast when a thread other than the open one finishes or asks. On unless turned off. */
export const notifyEnabled = () => notify.get() !== "off";
export const useNotify = () => useSyncExternalStore(notify.subscribe, notifyEnabled);

// The column of ticks beside a thread's chat, one per message of the user's. On unless turned off.
const chatMap = localPref("inaba.chatMap");
export const setChatMap = (on: boolean) => chatMap.set(on ? "on" : "off");
export const chatMapEnabled = () => chatMap.get() !== "off";
export const useChatMap = () => useSyncExternalStore(chatMap.subscribe, chatMapEnabled);

// A remote desktop's picture on a touch screen used as a trackpad, rather than clicked where touched. Off unless turned on.
const desktopTrackpad = localPref("inaba.desktopTrackpad");
export const setDesktopTrackpad = (on: boolean) => desktopTrackpad.set(on ? "on" : "off");
export const useDesktopTrackpad = () => useSyncExternalStore(desktopTrackpad.subscribe, () => desktopTrackpad.get() === "on");

// The language new threads' agents talk in: the app's own by default, whatever one writes in with "auto",
// or one picked. A BCP 47 tag, as the host takes it.
const agentLanguage = localPref("inaba.agentLanguage");
export const setAgentLanguage = (choice: string) => agentLanguage.set(choice);
/** The choice as saved: "interface" (the default), "auto", or a language's tag. */
export const agentLanguageChoice = () => agentLanguage.get() || "interface";
export const useAgentLanguage = () => useSyncExternalStore(agentLanguage.subscribe, agentLanguageChoice);

/** The tag a new thread is made with for a choice, given the app's language; empty leaves it to the agent. */
export const agentLanguageTag = (choice: string, locale: string) => (choice === "interface" ? locale : choice === "auto" ? "" : choice);

// The terminals' text size, in pixels.
const terminalSize = localPref("inaba.terminalFontSize");
export const terminalFontSizes = [10, 11, 12, 13, 14, 15, 16, 18, 20, 22, 24];

export function terminalFontSize(): number {
  const size = Number(terminalSize.get());
  return terminalFontSizes.includes(size) ? size : 13;
}

export const setTerminalFontSize = (size: number) => terminalSize.set(String(size));
export const useTerminalFontSize = () => useSyncExternalStore(terminalSize.subscribe, terminalFontSize);

// The terminals' colors: "global" (the default) as the app's theme is, "system" the system's light or dark apart
// from the app's, or always light or dark.
const terminalThemePref = localPref("inaba.terminalTheme");
export type TerminalTheme = "global" | "system" | "light" | "dark";
export const terminalTheme = (): TerminalTheme => {
  const v = terminalThemePref.get();
  return v === "system" || v === "light" || v === "dark" ? v : "global";
};
export const setTerminalTheme = (v: TerminalTheme) => terminalThemePref.set(v);
export const useTerminalTheme = () => useSyncExternalStore(terminalThemePref.subscribe, terminalTheme);

// Whether the file editor wraps long lines. Off unless turned on.
const wrap = localPref("inaba.files.wrap");
export const setWordWrap = (on: boolean) => wrap.set(on ? "on" : "off");
export const useWordWrap = () => useSyncExternalStore(wrap.subscribe, () => wrap.get() === "on");

// The font code is shown in: the editor, terminals, diffs and code in messages. Empty is JetBrains Mono, which inaba carries.
const codeFontPref = localPref("inaba.codeFont");
// Hangul is in no code font here: it falls to Pretendard rather than the generic monospace, GulimChe in Korean Windows.
const codeFallback = '"JetBrains Mono Variable", "Pretendard Variable", monospace';
export const builtInCodeFonts = [
  { family: "", label: "JetBrains Mono" },
  { family: "monospace", label: "" },
] as const;
// While the code font is still being fetched its stack ends in a spare monospace, so the stack
// changes once it is in: Monaco and the terminal measure their cells again only when their font
// changes, and the page draws without waiting for the font.
let fontLoads = 0;

/** The chosen code font's family: "" for JetBrains Mono, "monospace" for the system's own. */
export const codeFont = () => codeFontPref.get() ?? "";

/** The CSS font stack for code: the chosen family first, the bundled ones after it for anything it lacks. */
export function codeFontStack(family = codeFont()): string {
  const stack = family === "monospace" ? `ui-monospace, SFMono-Regular, Menlo, "Cascadia Mono", Consolas, ${codeFallback}` : family ? `${JSON.stringify(family)}, ${codeFallback}` : codeFallback;
  return fontLoads > 0 ? `${stack}, monospace` : stack;
}

/** Fetches the web fonts the code font needs, then tells what set it in code (Monaco, the terminal) to measure again. */
export function loadCodeFont(): Promise<void> {
  fontLoads++;
  const done = () => {
    fontLoads--;
    applyCodeFont();
    codeFontPref.changed();
  };
  return document.fonts.load(`13px ${codeFontStack()}`).then(done, done);
}

/** Puts the code font where styles read it: Tailwind's font-mono and the diff view's own variable. */
export function applyCodeFont() {
  const stack = codeFontStack();
  document.documentElement.style.setProperty("--font-mono", stack);
  document.documentElement.style.setProperty("--diffs-font-family", stack);
}

export function setCodeFont(family: string) {
  // The hooks hear of it once the font is in (loadCodeFont), so Monaco and the terminal measure the new one.
  codeFontPref.write(family);
  void loadCodeFont();
  applyCodeFont();
}

/** The code font stack, following changes, for what sets its font in code: Monaco and the terminal. */
export const useCodeFont = () => useSyncExternalStore(codeFontPref.subscribe, codeFontStack);

// The font of the rest of the UI. Empty is Pretendard, which inaba carries itself.
const uiFontPref = localPref("inaba.uiFont");
export const builtInUiFonts = [
  { family: "", label: "Pretendard" },
  { family: "Geist Variable", label: "Geist" },
  { family: "system-ui", label: "" },
] as const;
// --cjk-font is a font for Han characters in the page's language; see index.css.
const uiFallback = "var(--cjk-font), system-ui, -apple-system, sans-serif";

/** The chosen UI font's family: "" for Pretendard, "system-ui" for the system's own. */
export const uiFont = () => uiFontPref.get() ?? "";

/** The CSS font stack for the UI: the chosen family first, the system's after it for anything it lacks. */
export function uiFontStack(family = uiFont()): string {
  if (family === "system-ui") return uiFallback;
  return `${JSON.stringify(family || "Pretendard Variable")}, ${uiFallback}`;
}

/** Puts the UI font where styles read it, the --ui-font variable behind Tailwind's font-sans. */
export function applyUiFont() {
  document.documentElement.style.setProperty("--ui-font", uiFontStack());
}

export function setUiFont(family: string) {
  uiFontPref.write(family);
  applyUiFont();
  uiFontPref.changed();
}

/** The UI font stack, following changes. */
export const useUiFont = () => useSyncExternalStore(uiFontPref.subscribe, uiFontStack);

/** The light/dark choices next-themes takes, as the pickers offer them. */
export const themeOptions = (t: Translate) => [
  { value: "system", label: t("user.themeSystem") },
  { value: "light", label: t("user.themeLight") },
  { value: "dark", label: t("user.themeDark") },
];

// The look of this browser's UI: a preset of neutral tones, an accent color and how round corners are.
const theme = localPref("inaba.theme");
export const themePresets = ["neutral", "cool", "warm", "contrast"] as const;
export type ThemePreset = (typeof themePresets)[number];
/** accent is "" for the preset's own primary; radius is in rem, as --radius is. */
export type ThemePrefs = { preset: ThemePreset; accent: string; radius: number };
export const defaultTheme: ThemePrefs = { preset: "neutral", accent: "", radius: 0.625 };
export const radiusRange = { min: 0, max: 1.25, step: 0.125 };

/** A "#rrggbb" color in lower case, or undefined for anything else. The leading # is optional. */
export function parseHex(text: string): string | undefined {
  const m = /^#?([0-9a-f]{6})$/i.exec(text.trim());
  return m ? `#${m[1].toLowerCase()}` : undefined;
}

/** WCAG relative luminance of a "#rrggbb" color, 0 for black to 1 for white. */
export function luminance(hex: string): number {
  const n = Number.parseInt(hex.slice(1), 16);
  const [r, g, b] = [n >> 16, (n >> 8) & 255, n & 255].map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** Near-white or near-black, whichever contrasts more with the color, for text drawn on it. */
export function readableForeground(hex: string): string {
  const l = luminance(hex);
  return 1.05 / (l + 0.05) >= (l + 0.05) / 0.05 ? "#fafafa" : "#0a0a0a";
}

/** WCAG contrast ratio of two "#rrggbb" colors, 1 to 21. */
export function contrastRatio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

/** Whether the accent fades into the page in light or dark mode: under 3:1, WCAG's floor for buttons and focus rings. */
export function accentLowContrast(accent: string): boolean {
  // shortcut: white and #0a0a0a stand in for every preset's light and dark --background (all within a few % of them, oklch tokens aren't parsed); read the computed token if a preset strays.
  return contrastRatio(accent, "#ffffff") < 3 || contrastRatio(accent, "#0a0a0a") < 3;
}

let themeCache: { raw: string | null; prefs: ThemePrefs } | undefined;

/** The saved look, each field checked since storage can hold anything; a bad field falls back to its default. */
export function themePrefs(): ThemePrefs {
  const raw = theme.get();
  // The same object while nothing changed, as useSyncExternalStore needs.
  if (themeCache?.raw === raw) return themeCache.prefs;
  let saved: Partial<Record<keyof ThemePrefs, unknown>> = {};
  try {
    saved = JSON.parse(raw ?? "{}") ?? {};
  } catch {
    // Not JSON: the defaults.
  }
  const r = saved.radius;
  const prefs: ThemePrefs = {
    preset: themePresets.includes(saved.preset as ThemePreset) ? (saved.preset as ThemePreset) : defaultTheme.preset,
    accent: typeof saved.accent === "string" ? (parseHex(saved.accent) ?? "") : "",
    radius: typeof r === "number" && r >= radiusRange.min && r <= radiusRange.max ? r : defaultTheme.radius,
  };
  themeCache = { raw, prefs };
  return prefs;
}

/** Puts the look on the root element: the preset as data-preset (index.css has its tokens) and the rest as inline tokens, which win in light and dark alike. */
export function applyTheme() {
  const { preset, accent, radius } = themePrefs();
  const root = document.documentElement;
  if (preset === "neutral") delete root.dataset.preset;
  else root.dataset.preset = preset;
  const fg = accent && readableForeground(accent);
  for (const name of ["--primary", "--ring", "--sidebar-primary", "--sidebar-ring"]) {
    if (accent) root.style.setProperty(name, accent);
    else root.style.removeProperty(name);
  }
  for (const name of ["--primary-foreground", "--sidebar-primary-foreground"]) {
    if (fg) root.style.setProperty(name, fg);
    else root.style.removeProperty(name);
  }
  root.style.setProperty("--radius", `${radius}rem`);
}

/** Saves part of the look, or all of it back to the defaults with no argument. */
export function setThemePrefs(change?: Partial<ThemePrefs>) {
  theme.write(change ? JSON.stringify({ ...themePrefs(), ...change }) : null);
  applyTheme();
  theme.changed();
}

export const useThemePrefs = () => useSyncExternalStore(theme.subscribe, themePrefs);

// main.tsx imports this module before it renders, so the saved look is on before anything draws.
if (typeof document !== "undefined") applyTheme();

// Opening a thread hides the tabs in its dock that are other threads': only its own show, and another thread's come
// back through Open Tabs or the sidebar's Open in New Tab. On unless turned off.
const ownTabs = localPref("inaba.ownTabs");
export const setOwnTabs = (on: boolean) => ownTabs.set(on ? "on" : "off");
export const ownTabsOnly = () => ownTabs.get() !== "off";
// The thread just picked to open, as a click does, not one shown again by a reload: only that hides the others' tabs.
let picked: string | undefined;
export const pickThread = (id: string) => void (picked = id);
export const pickedThread = (id: string) => {
  const was = picked === id;
  if (was) picked = undefined;
  return was;
};
export const useOwnTabs = () => useSyncExternalStore(ownTabs.subscribe, ownTabsOnly);

// Motion cut down to none: turned on here, or asked for by the system (prefers-reduced-motion), either one. The CSS
// (index.css) stops the animations and transitions; reducedMotion() tells a script's own scrolling.
const reduceMotion = localPref("inaba.reduceMotion");
const applyMotion = () => document.documentElement.toggleAttribute("data-reduce-motion", reduceMotion.get() === "on");
export const setReduceMotion = (on: boolean) => {
  reduceMotion.write(on ? "on" : null);
  applyMotion();
  reduceMotion.changed();
};
export const useReduceMotion = () => useSyncExternalStore(reduceMotion.subscribe, () => reduceMotion.get() === "on");
export const reducedMotion = () => reduceMotion.get() === "on" || matchMedia("(prefers-reduced-motion: reduce)").matches;
if (typeof document !== "undefined") applyMotion();
