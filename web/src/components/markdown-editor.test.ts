import { getSchema } from "@tiptap/react";
import { MarkdownManager } from "@tiptap/markdown";
import { expect, test } from "vitest";
import { markdownExtensions } from "@/components/markdown-editor";

test("Markdown comes back out of the editor's document as it went in", () => {
  const md = "## Rules\n\nBe **brief** and *plain*, with `code`.\n\n- one\n- two\n\n1. first\n2. second\n\n```go\nfmt.Println(1)\n```";
  // The manager is what the editor parses and writes Markdown with; the schema check is what the editor's document would refuse.
  const manager = new MarkdownManager({ extensions: markdownExtensions });
  const doc = getSchema(markdownExtensions).nodeFromJSON(manager.parse(md));
  expect(manager.serialize(doc.toJSON())).toBe(md);
});
