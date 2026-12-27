import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";

// The strings' provider needs a page; the keys stand for the words here.
vi.mock("@/lib/i18n", () => ({ useI18n: () => ({ t: (key: string) => key }) }));

import { type AnswerLinks, AnswerLinksContext, Markdown } from "./markdown";

const text = "![shot](/tmp/scratch/mock-1.png) ![web](https://example.com/a.png) [page](mock.html) [out](/tmp/scratch/mock.html) [site](http://localhost:3000/) [mail](mailto:a@b.c)";
const html = (links?: AnswerLinks) =>
  renderToStaticMarkup(
    <AnswerLinksContext value={links}>
      <Markdown>{text}</Markdown>
    </AnswerLinksContext>,
  );

test("an answer's pictures and links reach the host's files in a thread", () => {
  const links: AnswerLinks = {
    cwd: "/home/me/app",
    picture: (path) => `/raw?inline=1&path=${path}`,
    file: (path) => (path.startsWith("/") ? undefined : `/raw?path=${path}`),
    onHost: () => {},
  };
  const out = html(links);
  // A picture of the host comes from the host; one of the web from where it is.
  expect(out).toContain('src="/raw?inline=1&amp;path=/tmp/scratch/mock-1.png"');
  expect(out).toContain('src="https://example.com/a.png"');
  // The browser chooser is only for web addresses. A local file can still be downloaded while it has no Files link.
  expect(out).toContain('<a href="/raw?path=mock.html" target="_blank" rel="noopener noreferrer">page</a>');
  expect(out).toMatch(/<a[^>]*href="http:\/\/localhost:3000\/"[^>]*aria-haspopup="menu"/);
  // A file unavailable through Files stays available to copy by its path.
  expect(out).toContain('<a href="file:///tmp/scratch/mock.html" title="chat.hostFile">out</a>');
  expect(out).toContain('<a href="mailto:a@b.c">mail</a>');
});

test("a file: address and a Windows path reach the host's files too, and a share on another machine never", () => {
  const links: AnswerLinks = { cwd: "C:\\work", picture: (path) => `/raw?inline=1&path=${path}`, file: () => undefined, onHost: () => {} };
  const out = renderToStaticMarkup(
    <AnswerLinksContext value={links}>
      <Markdown>{"![a](file:///tmp/x.png) ![b](<C:/Users/me/x.png>) [e](file:///tmp/x.html) ![c](file:////evil/share/a.png)"}</Markdown>
    </AnswerLinksContext>,
  );
  expect(out).toContain('src="/raw?inline=1&amp;path=/tmp/x.png"');
  expect(out).toContain('src="/raw?inline=1&amp;path=C:/Users/me/x.png"');
  expect(out).toContain('<a href="file:///tmp/x.html"');
  expect(out).not.toContain("evil/share/a.png\"");
  expect(out).not.toContain("path=//evil");
});

test("without a host's browser a link opens here, and a file it cannot have says so", () => {
  const out = html({ cwd: "/home/me/app", picture: (path) => `/raw?inline=1&path=${path}`, file: (path) => (path.startsWith("/") ? undefined : `/raw?path=${path}`) });
  expect(out).toContain('<a href="http://localhost:3000/" target="_blank" rel="noopener noreferrer">site</a>');
  expect(out).toContain('<a href="/raw?path=mock.html" target="_blank" rel="noopener noreferrer">page</a>');
  expect(out).not.toContain("aria-haspopup");
});

test("outside a thread Markdown is a document's", () => {
  const out = html();
  expect(out).toContain('src="/tmp/scratch/mock-1.png"');
  expect(out).toContain('<a href="mock.html">page</a>');
  expect(out).toContain('<a href="http://localhost:3000/" target="_blank" rel="noopener noreferrer">site</a>');
});

test("with no files module a host's picture says what it was", () => {
  expect(html({ cwd: "/home/me/app" })).toContain(">shot</span>");
});
