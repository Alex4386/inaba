import { useEffect } from "react";
import { useInTab } from "@/lib/in-tab";
import { projectColor, projectInitial } from "@/components/project-tree";
import type { Project } from "@/gen/inaba/v1/host_pb";

const appName = "inaba";

/** The page's title for what is shown: its parts, most particular first, then the app's name. */
export const pageTitle = (...parts: (string | undefined)[]) => [...parts.filter(Boolean), appName].join(" · ");

const escapeXML = (s: string) => s.replace(/[<>&"']/g, (c) => `&#${c.charCodeAt(0)};`);

/** A project's own picture, or its initial on its color, as the sidebar shows it. */
export function projectFavicon(project: Project): { href: string; blob?: Blob } {
  if (project.icon) return { href: project.icon };
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="${projectColor(project)}"/><text x="16" y="16" dy=".35em" text-anchor="middle" font-family="system-ui,sans-serif" font-size="18" font-weight="600" fill="#fff">${escapeXML(projectInitial(project))}</text></svg>`;
  const blob = new Blob([svg], { type: "image/svg+xml" });
  return { href: "", blob };
}

/**
 * Sets the browser tab's title, and its icon to the project's while one is shown, for as long as
 * the calling view is; leaving puts back the app's. One view a time calls it: the page's own.
 */
export function useHead(title: string, project?: Project, front?: boolean) {
  // Of the tabs shown, only the one in front titles the browser's.
  const tab = useInTab();
  const behind = (front ?? tab) === false;
  useEffect(() => {
    if (behind) return;
    document.title = title;
    return () => {
      document.title = appName;
    };
  }, [title, behind]);
  const icon = project && (project.icon || `${project.id}\n${project.name}`);
  useEffect(() => {
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
    if (!link || !project || behind) return;
    const before = { href: link.getAttribute("href") ?? "", type: link.type };
    const { href, blob } = projectFavicon(project);
    const url = blob ? URL.createObjectURL(blob) : href;
    link.type = blob ? "image/svg+xml" : "";
    link.href = url;
    return () => {
      link.setAttribute("href", before.href);
      link.type = before.type;
      if (blob) URL.revokeObjectURL(url);
    };
  }, [icon, behind]); // eslint-disable-line react-hooks/exhaustive-deps
}

/** useHead for a view that is not a component of its own. */
export function Head({ title, project }: { title: string; project?: Project }) {
  useHead(title, project);
  return null;
}
