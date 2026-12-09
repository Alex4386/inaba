/**
 * The path on the host that a link or a picture in an agent's answer points at, or undefined for one that is not a
 * file there: a web or mail address, a #fragment. A path is taken as written, relative to the thread's folder or in
 * full, as file:///home/me/shot.png, /tmp/shot.png, C:\Users\me\shot.png or docs/plan.md.
 */
export function hostPath(href: string): string | undefined {
  let path = href.trim();
  // A share on another machine is not a file of the host, written \\server\share or file:////server/share.
  if (/^(file:(\/\/)?)?[\\/]{2}[^\\/]/i.test(path) && !/^file:\/\/[^/]/i.test(path)) return;
  if (/^file:/i.test(path)) {
    // file:///C:/x is C:/x; file:///home/x is /home/x; file://host/x is left as the path on this host.
    path = path.replace(/^file:(\/\/[^/]*)?/i, "").replace(/^\/([a-z]:[\\/])/i, "$1");
  } else if (/^[a-z]:[\\/]/i.test(path)) {
    // A Windows drive, not a scheme.
    return path;
  } else if (/^[a-z][a-z\d+.-]*:/i.test(path) || path.startsWith("//")) {
    return;
  }
  path = path.replace(/[?#].*$/, "");
  if (!path) return;
  try {
    return decodeURIComponent(path);
  } catch {
    // A stray % stays as written.
    return path;
  }
}

const full = (path: string) => path.startsWith("/") || /^[a-z]:[\\/]/i.test(path);

/** Whether an address as Markdown gives it is a file: address or a Windows path, which name files of the host. */
export const isHostFile = (url: string) => /^file:/i.test(url) || /^[a-z]:[\\/]/i.test(url);

/** Whether a host path is in the thread's folder, by its text alone; the host checks again, through links too. */
export function inFolder(path: string, cwd: string): boolean {
  if (!full(path)) return !path.split(/[\\/]/).includes("..");
  const root = cwd.replace(/[\\/]+$/, "");
  return root !== "" && (path.startsWith(root + "/") || path.startsWith(root + "\\"));
}

/** The file: address of a host path, for the browser on the host: one relative is in the thread's folder. */
export function fileUrl(path: string, cwd: string): string {
  const whole = (full(path) ? path : `${cwd.replace(/[\\/]+$/, "")}/${path}`).replaceAll("\\", "/");
  return `file://${whole.startsWith("/") ? "" : "/"}${encodeURI(whole).replace(/[?#]/g, encodeURIComponent)}`;
}
