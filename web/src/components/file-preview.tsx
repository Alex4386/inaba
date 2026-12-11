import Papa from "papaparse";
import { useMemo, useState } from "react";
import { Markdown } from "@/components/markdown";
import { bytes } from "@/components/metrics";
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";

/** Which rendered view a file has, from its name; undefined when it is only shown as source. */
export function previewKind(path: string): "markdown" | "csv" | "tsv" | "svg" | undefined {
  const ext = path.split(".").at(-1)?.toLowerCase();
  if (ext === "md" || ext === "markdown") return "markdown";
  if (ext === "csv" || ext === "tsv" || ext === "svg") return ext;
}

// shortcut: renders at most this many rows without virtualizing, upgrade to a virtual list if bigger tables matter.
const MAX_ROWS = 1000;

/**
 * The folder path a link in the file at `from` points to, or undefined when it is not a file of the folder
 * (a web or mail link, a #fragment, or one climbing above the root). "/x" is taken from the root, as on a forge.
 */
export function linkTarget(from: string, href: string): string | undefined {
  if (/^[a-z][a-z\d+.-]*:/i.test(href) || href.startsWith("//") || href.startsWith("#")) return;
  const bare = href.replace(/[?#].*$/, "");
  if (!bare) return;
  let name = bare;
  try {
    name = decodeURIComponent(bare);
  } catch {
    // A stray % stays as written.
  }
  const out = name.startsWith("/") ? [] : from.split("/").slice(0, -1);
  for (const part of name.split("/")) {
    if (part === "..") {
      if (!out.pop()) return;
    } else if (part && part !== ".") out.push(part);
  }
  return out.length ? out.join("/") : undefined;
}

/** A file rendered as a reader sees it: Markdown as a page, CSV and TSV as a table, SVG as a picture. */
export function FilePreview({ kind, text, path, onOpen, truncated }: { kind: "markdown" | "csv" | "tsv" | "svg"; text: string; path: string; onOpen: (path: string) => void; /** The file's whole size when only its start was read. */ truncated?: bigint }) {
  if (kind === "svg") return truncated === undefined ? <SvgPreview text={text} alt={path} /> : <TooLarge size={truncated} />;
  if (kind === "markdown")
    return (
      <div
        className="min-h-0 flex-1 overflow-auto p-4"
        // A relative link would navigate the whole app away and drop unsaved edits: open it here instead.
        // Web links pass through, since Markdown already sends them to a new tab.
        onClickCapture={(e) => {
          const href = (e.target as Element).closest("a")?.getAttribute("href");
          if (href == null || /^(https?|mailto):/i.test(href)) return;
          e.preventDefault();
          const target = linkTarget(path, href);
          if (target) onOpen(target);
        }}
      >
        <Markdown>{text}</Markdown>
      </div>
    );
  return <TablePreview text={text} separator={kind === "csv" ? "," : "\t"} />;
}

// An SVG is drawn only as an <img> from a data: URL of its text: that way it runs no script and loads nothing remote,
// and opened as a page of its own (a new tab from the picture) it gets an opaque origin, where a blob: URL would be the app's.
function SvgPreview({ text, alt }: { text: string; alt: string }) {
  const url = useMemo(() => `data:image/svg+xml;base64,${btoa(Array.from(new TextEncoder().encode(text), (b) => String.fromCharCode(b)).join(""))}`, [text]);
  return <ImageView src={url} alt={alt} />;
}

function TooLarge({ size }: { size: bigint }) {
  const { t } = useI18n();
  return (
    <Empty>
      <EmptyHeader>
        <EmptyTitle>{t("files.tooLargeTitle")}</EmptyTitle>
        <EmptyDescription>{t("files.tooLargeDetail", { size: bytes(size) })}</EmptyDescription>
      </EmptyHeader>
    </Empty>
  );
}

/** A picture fitted to the pane, shown at its actual size on a click, with its pixel size (and file size, when known) under it. */
export function ImageView({ src, alt, size, onError }: { src: string; alt: string; size?: bigint; onError?: () => void }) {
  const { t } = useI18n();
  const [actual, setActual] = useState(false);
  const [px, setPx] = useState<{ width: number; height: number }>();
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="relative min-h-0 flex-1 overflow-auto">
        <img
          src={src}
          alt={alt}
          className={cn("rounded-md border", actual ? "m-3 max-w-none cursor-zoom-out" : "absolute inset-3 m-auto max-h-[calc(100%-1.5rem)] max-w-[calc(100%-1.5rem)] cursor-zoom-in object-contain")}
          onClick={() => setActual((a) => !a)}
          onLoad={(e) => setPx({ width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight })}
          onError={onError}
        />
      </div>
      {px && <p className="text-muted-foreground border-t px-3 py-1 text-xs">{size === undefined ? `${px.width} × ${px.height}` : t("files.imageInfo", { width: String(px.width), height: String(px.height), size: bytes(size) })}</p>}
    </div>
  );
}

function TablePreview({ text, separator }: { text: string; separator: "," | "\t" }) {
  const { t } = useI18n();
  // Blank lines are spacing in the file, not empty records.
  const rows = useMemo(() => Papa.parse<string[]>(text, { delimiter: separator, skipEmptyLines: true }).data, [text, separator]);
  if (rows.length === 0) return <p className="text-muted-foreground p-4 text-sm">{t("files.emptyTable")}</p>;
  const [head, ...body] = rows;
  return (
    <div className="min-h-0 flex-1 overflow-auto">
      {body.length > MAX_ROWS && <p className="text-muted-foreground border-b px-3 py-1.5 text-xs">{t("files.rowsCapped", { shown: String(MAX_ROWS), total: String(body.length) })}</p>}
      <Table className="text-xs">
        <TableHeader className="bg-muted/50">
          <TableRow>
            {head.map((cell, i) => (
              <TableHead key={i}>{cell}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {body.slice(0, MAX_ROWS).map((row, r) => (
            <TableRow key={r}>
              {row.map((cell, i) => (
                <TableCell key={i} className="whitespace-pre">
                  {cell}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
