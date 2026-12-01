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
