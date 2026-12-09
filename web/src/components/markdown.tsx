import { type ComponentProps, createContext, useContext, useState } from "react";
import ReactMarkdown, { type Components, defaultUrlTransform } from "react-markdown";
import remarkGfm from "remark-gfm";
import { CodeBlock, codeLanguage } from "@/components/code-block";
import { MermaidBlock } from "@/components/mermaid-block";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useI18n } from "@/lib/i18n";
import { fileUrl, hostPath, isHostFile } from "@/lib/host-path";

/**
 * Where what an agent's answer points at is reached, in a thread: its pictures and links name files of the host and
 * addresses only the host may reach, as a page it serves on localhost.
 */
export interface AnswerLinks {
  /** The thread's folder on the host, which a relative path is in. */
  cwd: string;
  /** The address this browser shows a picture of the host from, by its path there. */
  picture?: (path: string) => string;
  /** The address this browser opens a file of the host at, or undefined for one it cannot have. */
  file?: (path: string) => string | undefined;
  /** Opens an address in the thread's browser on the host; left out where the person may not, or it has none. */
  onHost?: (url: string) => void;
}

/** Set around a thread's conversation; without it Markdown is a document's, whose links are plain. */
export const AnswerLinksContext = createContext<AnswerLinks | undefined>(undefined);

const isWeb = (href: string) => /^https?:\/\//i.test(href);

/** A link: in a thread, one the person opens here or in the thread's browser on the host, asked where both can. */
function Anchor({ node: _node, href = "", children, ...props }: ComponentProps<"a"> & { node?: unknown }) {
  const { t } = useI18n();
  const links = useContext(AnswerLinksContext);
  // Web links leave the app for a new tab, without handing it this window.
  const tab = { target: "_blank", rel: "noopener noreferrer" };
  const plain = (
    <a href={href} {...props} {...(isWeb(href) && tab)}>
      {children}
    </a>
  );
  if (!links) return plain;
  const path = isWeb(href) ? undefined : hostPath(href);
  if (!isWeb(href) && path === undefined) return plain;
  const here = path === undefined ? href : links.file?.(path);
  const there = links.onHost && (() => links.onHost?.(path === undefined ? href : fileUrl(path, links.cwd)));
  if (here && there)
    return (
      <DropdownMenu>
        {/* A link still, to the keyboard and to a pointer over it; its address is where it opens here. */}
        <DropdownMenuTrigger nativeButton={false} render={<a href={here} {...props} onClick={(e) => e.preventDefault()} />}>
          {children}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-auto whitespace-nowrap">
          <DropdownMenuItem onClick={() => window.open(here, "_blank", "noopener,noreferrer")}>{t("chat.openHere")}</DropdownMenuItem>
          <DropdownMenuItem onClick={there}>{t("chat.openOnHost")}</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    );
  if (here)
    return (
      <a href={here} {...props} {...tab}>
        {children}
      </a>
    );
  // A file of the host this browser cannot have: in the host's browser, or nowhere, rather than as a page of the app.
  // Its address is the file's own, which a browser does not open from a page: copied, it says where the file is.
  return (
    <a
      href={fileUrl(path ?? href, links.cwd)}
      {...props}
      title={there ? t("chat.openOnHost") : t("chat.hostFile")}
      onClick={(e) => {
        e.preventDefault();
        there?.();
      }}
    >
      {children}
    </a>
  );
}

/** A picture: in a thread, one of the host's files is fetched from the host; one that cannot be says what it was. */
function Picture({ node: _node, src, alt, ...props }: ComponentProps<"img"> & { node?: unknown }) {
  const links = useContext(AnswerLinksContext);
  const [failed, setFailed] = useState(false);
  const path = links && typeof src === "string" ? hostPath(src) : undefined;
  // In a thread, what is neither a file of the host nor on the web (a share on another machine) is not fetched at all.
  const elsewhere = typeof src === "string" && (!links || /^(https?:|data:|blob:)/i.test(src)) ? src : undefined;
  const from = path === undefined ? elsewhere : links?.picture?.(path);
  if (failed || !from) return <span className="text-muted-foreground italic">{alt || path || String(src ?? "")}</span>;
  return <img src={from} alt={alt} loading="lazy" {...props} onError={() => setFailed(true)} />;
}

const components: Components = {
  // A fenced block arrives as <pre><code class="language-x">; inline code has no pre and stays as it is.
  pre({ node, children }) {
    const code = node?.children[0];
    if (code?.type !== "element" || code.tagName !== "code") return <pre>{children}</pre>;
    const text = code.children.map((c) => (c.type === "text" ? c.value : "")).join("").replace(/\n$/, "");
    const lang = codeLanguage(code.properties.className);
    return lang === "mermaid" ? <MermaidBlock source={text} /> : <CodeBlock code={text} lang={lang} />;
  },
  a: Anchor,
  img: Picture,
};

// In a thread, the host's files keep their addresses for Anchor and Picture, which never hand them to this
// browser as they are; anything else is cleaned as ever.
const hostUrls = (url: string) => (isHostFile(url) ? url : defaultUrlTransform(url));

/** How Markdown reads in the app, also in the editor that writes it. */
export const proseClass = "prose prose-sm dark:prose-invert prose-pre:bg-muted prose-pre:text-foreground prose-code:before:content-none prose-code:after:content-none max-w-none wrap-anywhere";

/** An agent's message, rendered: headings, lists, tables, code. Raw HTML in it is shown as text, never run. */
export function Markdown({ children }: { children: string }) {
  const links = useContext(AnswerLinksContext);
  return (
    <div className={proseClass}>
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={components} urlTransform={links ? hostUrls : undefined}>
        {children}
      </ReactMarkdown>
    </div>
  );
}
