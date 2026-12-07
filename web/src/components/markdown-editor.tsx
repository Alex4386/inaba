import { Markdown } from "@tiptap/markdown";
import { type Editor, EditorContent, useEditor, useEditorState } from "@tiptap/react";
import StarterKit from "@tiptap/starter-kit";
import { BoldIcon, CodeIcon, Columns2Icon, HeadingIcon, ItalicIcon, ListIcon, ListOrderedIcon, SquareCodeIcon } from "lucide-react";
import { type KeyboardEvent, useEffect, useRef, useState } from "react";
import { proseClass } from "@/components/markdown";
import { Separator } from "@/components/ui/separator";
import { Textarea } from "@/components/ui/textarea";
import { Toggle } from "@/components/ui/toggle";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { useI18n } from "@/lib/i18n";

/** What the editor reads and writes Markdown with; the test round-trips through the same. */
export const markdownExtensions = [StarterKit, Markdown];

type Tool = { name: string; label: string; icon: typeof BoldIcon; active: (e: Editor) => boolean; run: (e: Editor) => unknown };

/** Markdown text edited as it reads, with the source beside it when asked; the value stays Markdown. */
export function MarkdownEditor({ value, onChange, onSubmit, label }: { value: string; onChange: (markdown: string) => void; onSubmit: () => void; label: string }) {
  const { t } = useI18n();
  const [split, setSplit] = useState(false);
  // What the editor last wrote, so the value coming back is not parsed into it again (that would move the caret).
  const written = useRef(value);
  // Cmd/Ctrl+S or +Enter saves from either side, in place of the browser's Save Page or a line break.
  const submitKey = (event: KeyboardEvent | globalThis.KeyboardEvent) => {
    if (!(event.metaKey || event.ctrlKey) || (event.key !== "s" && event.key !== "Enter")) return false;
    event.preventDefault();
    onSubmit();
    return true;
  };
  const editor = useEditor({
    extensions: markdownExtensions,
    content: value,
    contentType: "markdown",
    editorProps: { attributes: { "aria-label": label, class: "min-h-full outline-none" }, handleKeyDown: (_, event) => submitKey(event) },
    onUpdate: ({ editor }) => {
      written.current = editor.getMarkdown();
      onChange(written.current);
    },
  });
  // Typed in the source, or a different instruction opened.
  useEffect(() => {
    if (value === written.current) return;
    written.current = value;
    editor.commands.setContent(value, { contentType: "markdown", emitUpdate: false });
  }, [editor, value]);

  const tools: Tool[][] = [
    [
      { name: "bold", label: t("editor.bold"), icon: BoldIcon, active: (e) => e.isActive("bold"), run: (e) => e.chain().focus().toggleBold().run() },
      { name: "italic", label: t("editor.italic"), icon: ItalicIcon, active: (e) => e.isActive("italic"), run: (e) => e.chain().focus().toggleItalic().run() },
      { name: "code", label: t("editor.code"), icon: CodeIcon, active: (e) => e.isActive("code"), run: (e) => e.chain().focus().toggleCode().run() },
    ],
    [
      { name: "heading", label: t("editor.heading"), icon: HeadingIcon, active: (e) => e.isActive("heading"), run: (e) => e.chain().focus().toggleHeading({ level: 2 }).run() },
      { name: "bulletList", label: t("editor.bulletList"), icon: ListIcon, active: (e) => e.isActive("bulletList"), run: (e) => e.chain().focus().toggleBulletList().run() },
      { name: "orderedList", label: t("editor.orderedList"), icon: ListOrderedIcon, active: (e) => e.isActive("orderedList"), run: (e) => e.chain().focus().toggleOrderedList().run() },
      { name: "codeBlock", label: t("editor.codeBlock"), icon: SquareCodeIcon, active: (e) => e.isActive("codeBlock"), run: (e) => e.chain().focus().toggleCodeBlock().run() },
    ],
  ];
  const active = useEditorState({ editor, selector: ({ editor }) => Object.fromEntries(tools.flat().map((tool) => [tool.name, tool.active(editor)])) });

  return (
    <div className="flex h-full flex-col overflow-hidden rounded-md border">
      <div className="flex items-center gap-0.5 border-b p-1">
        {tools.map((group, i) => [
          i > 0 && <Separator key={i} orientation="vertical" className="mx-1 h-5" />,
          ...group.map((tool) => <ToolToggle key={tool.name} label={tool.label} icon={tool.icon} pressed={active[tool.name]} onPressedChange={() => tool.run(editor)} />),
        ])}
        <ToolToggle label={t("editor.split")} icon={Columns2Icon} pressed={split} onPressedChange={setSplit} className="ml-auto" />
      </div>
      <div className={cn("grid min-h-0 flex-1", split && "grid-cols-2 divide-x")}>
        {split && <Textarea value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={submitKey} aria-label={label} className="field-sizing-fixed h-full resize-none rounded-none border-0 font-mono text-[13px] focus-visible:ring-0 md:text-[13px] dark:bg-transparent" />}
        <EditorContent editor={editor} className={cn(proseClass, "overflow-auto p-3 [&_.ProseMirror]:min-h-full")} />
      </div>
    </div>
  );
}

function ToolToggle({ label, icon: Icon, pressed, onPressedChange, className }: { label: string; icon: typeof BoldIcon; pressed: boolean; onPressedChange: (pressed: boolean) => void; className?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger render={<Toggle size="sm" aria-label={label} pressed={pressed} onPressedChange={onPressedChange} className={className} />}>
        <Icon />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

export default MarkdownEditor;
