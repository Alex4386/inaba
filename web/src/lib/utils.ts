export { cn } from "cn"

/** The fewest characters a password has, however it is set: rules.MinPassword on the Go side. */
export const minPassword = 8;
/** The most characters a host's, project's or display name has: rpc.MaxName on the Go side. */
export const maxName = 64;
/** Where inaba's source and releases are (selfupdate.Repo on GitHub). */
export const repository = "https://github.com/Alex4386/inaba";

/** The names a host's path goes through, whichever slashes its system writes. */
export function pathNames(path: string): string[] {
  return path
    .replaceAll("\\", "/")
    .split("/")
    .filter((name) => name !== "");
}

/** A long folder path cut down to its last two names, which are what tell folders apart. */
export function shortPath(path: string): string {
  const names = pathNames(path);
  const tail = names.slice(-2);
  return tail.length < names.length ? ["…", ...tail].join("/") : path;
}

/** An argument as a POSIX shell takes it: as it is when plain, single-quoted otherwise. */
export const quoted = (arg: string) => (/^[\w@%+=:,./-]+$/.test(arg) ? arg : `'${arg.replaceAll("'", `'\\''`)}'`);

const durationUnits = [
  ["days", 86_400],
  ["hours", 3_600],
  ["minutes", 60],
  ["seconds", 1],
] as const;

/**
 * A span of time in the reader's language, by its two largest units down to smallest:
 * "3d 4h", "5시간 12분", "42s". Less than one smallest unit reads as zero of it.
 */
export function formatDuration(seconds: number, locale: string, smallest: "minutes" | "seconds" = "seconds"): string {
  const units = durationUnits.slice(0, durationUnits.findIndex(([unit]) => unit === smallest) + 1);
  let rest = Math.max(0, Math.round(seconds));
  const counts = units.map(([unit, size]) => {
    const n = Math.floor(rest / size);
    rest -= n * size;
    return [unit, n] as const;
  });
  const first = counts.findIndex(([, n]) => n > 0);
  // Browsers before Chrome 129, Safari 16.4 and Firefox 136 have no Intl.DurationFormat:
  // there its narrow style is built from each unit's own narrow number, in a narrow unit list.
  if (typeof Intl.DurationFormat !== "function") {
    const shown = first === -1 ? [[smallest, 0] as const] : counts.slice(first, first + 2).filter(([, n]) => n > 0);
    const parts = shown.map(([unit, n]) => new Intl.NumberFormat(locale, { style: "unit", unit: unit.slice(0, -1), unitDisplay: "narrow" }).format(n));
    return new Intl.ListFormat(locale, { type: "unit", style: "narrow" }).format(parts);
  }
  if (first === -1) {
    // The formatter leaves out units at zero, which would leave nothing to say.
    return new Intl.DurationFormat(locale, { style: "narrow", [`${smallest}Display`]: "always" }).format({ [smallest]: 0 });
  }
  return new Intl.DurationFormat(locale, { style: "narrow" }).format(Object.fromEntries(counts.slice(first, first + 2)));
}

/** A path on the host in a folder, with the folder's own separator: a Windows host's has backslashes. */
export const inFolder = (folder: string, name: string) => {
  const sep = folder.includes("\\") && !folder.includes("/") ? "\\" : "/";
  return folder.endsWith(sep) ? folder + name : folder + sep + name;
};
