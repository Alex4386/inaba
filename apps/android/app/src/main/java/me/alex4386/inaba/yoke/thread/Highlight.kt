package me.alex4386.inaba.yoke.thread

/**
 * Code coloured by its language: which stretches are keywords, strings, comments and so on. The iPhone app asks
 * highlight.js (App/Highlighting.swift), which Android has no counterpart of without a new dependency; this reads the
 * languages agents mostly write, by their words and quoting rather than by their grammar.
 * shortcut: a language not listed here shows plain, and what needs the grammar (a regex literal, a nested template)
 * is coloured as the text around it; take a highlighting library if people miss more.
 */
object Highlight {
    enum class Kind { Keyword, String, Comment, Literal, Title, Tag, Addition, Deletion }

    data class Span(val start: Int, val end: Int, val kind: Kind)

    /** Past this the code shows plain, as it is coloured where it is drawn. */
    const val LIMIT = 20_000

    /** The coloured stretches of the code, in order and apart; null for a language not known or code too long. */
    fun spans(code: String, language: String, limit: Int = LIMIT): List<Span>? {
        if (code.length > limit) return null
        return grammars[language.trim().lowercase()]?.invoke(code)
    }

    private fun isWord(c: Char) = c.isLetterOrDigit() || c == '_'

    /** A language read by its words: comments, strings, numbers, keywords, and names that are called or begin with a capital. */
    private class Words(
        keywords: String,
        literals: String = "true false null",
        val line: List<String> = listOf("//"),
        val block: List<Pair<String, String>> = listOf("/*" to "*/"),
        val quotes: String = "\"'",
        /** Quotes whose string runs over lines. */
        val long: List<String> = emptyList(),
        val ignoreCase: Boolean = false,
        val types: Boolean = true,
        /** What begins a variable or an annotation: $name, @Name. */
        val sigils: String = "",
        /** A string before a colon is a key, as in JSON. */
        val keys: Boolean = false,
        /** A line beginning with # is a directive, as in C. */
        val directives: Boolean = false,
    ) : (String) -> List<Span> {
        private val keywords = keywords.split(' ').toSet()
        private val literals = literals.split(' ').toSet()

        override fun invoke(code: String): List<Span> {
            val out = ArrayList<Span>()
            val n = code.length
            var i = 0
            var lineStart = true
            while (i < n) {
                val c = code[i]
                val start = i
                val atLineStart = lineStart
                if (c == '\n') lineStart = true else if (!c.isWhitespace()) lineStart = false
                val b = block.firstOrNull { code.startsWith(it.first, i) }
                val l = long.firstOrNull { code.startsWith(it, i) }
                when {
                    b != null -> {
                        i = code.indexOf(b.second, i + b.first.length).let { if (it < 0) n else it + b.second.length }
                        out += Span(start, i, Kind.Comment)
                    }
                    directives && atLineStart && c == '#' -> {
                        i++
                        while (i < n && isWord(code[i])) i++
                        out += Span(start, i, Kind.Keyword)
                    }
                    line.any { code.startsWith(it, i) } -> {
                        i = code.indexOf('\n', i).let { if (it < 0) n else it }
                        out += Span(start, i, Kind.Comment)
                    }
                    l != null -> {
                        i = closing(code, i + l.length, l, sameLine = false) ?: n
                        out += Span(start, i, Kind.String)
                    }
                    c in quotes -> {
                        val end = closing(code, i + 1, c.toString(), sameLine = true)
                        // A quote never closed on its line is an apostrophe or a lifetime, not a string.
                        if (end == null) {
                            i++
                        } else {
                            i = end
                            var after = i
                            while (after < n && code[after] == ' ') after++
                            out += Span(start, i, if (keys && after < n && code[after] == ':') Kind.Literal else Kind.String)
                        }
                    }
                    c.isDigit() -> {
                        while (i < n && (isWord(code[i]) || code[i] == '.')) i++
                        out += Span(start, i, Kind.Literal)
                    }
                    c in sigils && i + 1 < n && (code[i + 1].isLetter() || code[i + 1] == '_' || code[i + 1] == '{') -> {
                        i++
                        while (i < n && isWord(code[i])) i++
                        out += Span(start, i, Kind.Literal)
                    }
                    c.isLetter() || c == '_' -> {
                        while (i < n && isWord(code[i])) i++
                        val word = code.substring(start, i).let { if (ignoreCase) it.lowercase() else it }
                        val kind = when {
                            word in keywords -> Kind.Keyword
                            word in literals -> Kind.Literal
                            i < n && code[i] == '(' -> Kind.Title
                            types && word[0].isUpperCase() -> Kind.Title
                            else -> null
                        }
                        if (kind != null) out += Span(start, i, kind)
                    }
                    else -> i++
                }
            }
            return out
        }

        /** Just past the quote that closes a string begun before from; null when there is none (on its line, for sameLine). */
        private fun closing(code: String, from: Int, quote: String, sameLine: Boolean): Int? {
            var i = from
            while (i < code.length) {
                when {
                    code[i] == '\\' -> i++
                    sameLine && code[i] == '\n' -> return null
                    code.startsWith(quote, i) -> return i + quote.length
                }
                i++
            }
            return null
        }
    }

    /** A patch: lines added and taken away, and where they are. */
    private fun diff(code: String): List<Span> = lines(code) { line, at, out ->
        val kind = when {
            line.startsWith("@@") -> Kind.Literal
            line.startsWith("+++") || line.startsWith("---") || line.startsWith("diff ") || line.startsWith("index ") -> Kind.Comment
            line.startsWith("+") -> Kind.Addition
            line.startsWith("-") -> Kind.Deletion
            else -> null
        }
        if (kind != null && line.isNotEmpty()) out += Span(at, at + line.length, kind)
    }

    private val configKey = Regex("""^(\s*(?:-\s+)*)([\w.\-/ ]+?|"[^"]*"|'[^']*')(\s*[:=])(?=\s|$)""")
    private val configValue = Regex("""("(?:[^"\\]|\\.)*"|'[^']*')|(\s#.*$)|(?<![\w.\-])(true|false|null|yes|no|on|off|~|-?\d[\w.:\-]*)(?![\w.\-])""")

    /** Settings a line each: YAML, TOML, INI, .env. Keys, quoted values, comments and sections. */
    private fun config(code: String): List<Span> = lines(code) { line, at, out ->
        val trimmed = line.trimStart()
        val indent = line.length - trimmed.length
        when {
            trimmed.startsWith("#") || trimmed.startsWith(";") -> out += Span(at + indent, at + line.length, Kind.Comment)
            trimmed.startsWith("[") && trimmed.trimEnd().endsWith("]") -> out += Span(at + indent, at + line.trimEnd().length, Kind.Title)
            else -> {
                val key = configKey.find(line)
                var from = 0
                if (key != null) {
                    out += Span(at + key.groups[2]!!.range.first, at + key.groups[2]!!.range.last + 1, Kind.Tag)
                    from = key.range.last + 1
                }
                for (m in configValue.findAll(line, from)) {
                    val kind = if (m.groups[1] != null) Kind.String else if (m.groups[2] != null) Kind.Comment else Kind.Literal
                    out += Span(at + m.range.first, at + m.range.last + 1, kind)
                    if (kind == Kind.Comment) break
                }
            }
        }
    }

    private fun lines(code: String, each: (line: String, at: Int, out: MutableList<Span>) -> Unit): List<Span> {
        val out = ArrayList<Span>()
        var at = 0
        for (line in code.split('\n')) {
            each(line, at, out)
            at += line.length + 1
        }
        return out
    }

    /** HTML and XML: comments, tags, their attributes and the values given them. */
    private fun markup(code: String): List<Span> {
        val out = ArrayList<Span>()
        val n = code.length
        var i = 0
        while (i < n) {
            if (code.startsWith("<!--", i)) {
                val end = code.indexOf("-->", i + 4).let { if (it < 0) n else it + 3 }
                out += Span(i, end, Kind.Comment)
                i = end
            } else if (code[i] == '<' && i + 1 < n && (code[i + 1].isLetter() || code[i + 1] == '/' || code[i + 1] == '!' || code[i + 1] == '?')) {
                i++
                if (i < n && (code[i] == '/' || code[i] == '!' || code[i] == '?')) i++
                var start = i
                while (i < n && (isWord(code[i]) || code[i] == '-' || code[i] == ':' || code[i] == '.')) i++
                if (i > start) out += Span(start, i, Kind.Tag)
                while (i < n && code[i] != '>') {
                    val c = code[i]
                    if (c == '"' || c == '\'') {
                        val end = code.indexOf(c, i + 1).let { if (it < 0) n else it + 1 }
                        out += Span(i, end, Kind.String)
                        i = end
                    } else if (c.isLetter() || c == '_' || c == '@' || c == ':') {
                        start = i
                        while (i < n && (isWord(code[i]) || code[i] == '-' || code[i] == ':' || code[i] == '@' || code[i] == '.')) i++
                        out += Span(start, i, Kind.Literal)
                    } else {
                        i++
                    }
                }
            } else {
                i++
            }
        }
        return out
    }

    private val HEADING = Regex("""^#{1,6}\s""")
    private val LIST = Regex("""^\s*(?:[-*+]|\d+[.)])\s""")
    private val INLINE = Regex("""`[^`\n]+`|\*\*[^*\n]+\*\*|__[^_\n]+__|(?<=\])\([^)\s]+\)|<!--.*?-->""")

    /**
     * Markdown as it is written: headings, quotes, list marks, code between backticks or fences, bold, and a link's
     * address. By its lines rather than its grammar, as the rest here.
     */
    private fun markdown(code: String): List<Span> {
        val out = ArrayList<Span>()
        var at = 0
        var fence: Int? = null
        for (line in code.split('\n')) {
            val end = at + line.length
            val text = line.trimStart()
            when {
                text.startsWith("```") || text.startsWith("~~~") -> {
                    if (fence == null) fence = at else {
                        out += Span(fence, end, Kind.String)
                        fence = null
                    }
                }
                fence != null -> {}
                HEADING.containsMatchIn(text) -> out += Span(at, end, Kind.Title)
                text.startsWith(">") -> out += Span(at, end, Kind.Comment)
                else -> {
                    val mark = LIST.find(line)?.also { out += Span(at + it.range.first, at + it.range.last, Kind.Keyword) }
                    for (m in INLINE.findAll(line, mark?.range?.last ?: 0)) {
                        val kind = when (m.value[0]) {
                            '`' -> Kind.String
                            '(' -> Kind.Tag
                            '<' -> Kind.Comment
                            else -> Kind.Literal
                        }
                        out += Span(at + m.range.first, at + m.range.last + 1, kind)
                    }
                }
            }
            at = end + 1
        }
        // A fence never closed runs to the end, as it is drawn.
        fence?.let { out += Span(it, code.length, Kind.String) }
        return out
    }

    private const val C = "auto break case char const continue default do double else enum extern float for goto if inline int long register " +
        "restrict return short signed sizeof static struct switch typedef union unsigned void volatile while bool"
    private const val JS = "as async await break case catch class const continue debugger default delete do else export extends finally for from " +
        "function get if import in instanceof let new of return set static super switch this throw try typeof var void while with yield"

    private val c = Words(C, "true false NULL nullptr", directives = true)
    private val cpp = Words(
        "$C alignas alignof catch class concept constexpr consteval constinit const_cast co_await co_return co_yield decltype delete " +
            "dynamic_cast explicit export final friend mutable namespace new noexcept operator override private protected public " +
            "reinterpret_cast requires static_assert static_cast template this thread_local throw try typeid typename using virtual",
        "true false NULL nullptr", directives = true,
    )
    private val java = Words(
        "abstract assert boolean break byte case catch char class const continue default do double else enum exports extends final finally " +
            "float for goto if implements import instanceof int interface long module native new package permits private protected public " +
            "record requires return sealed short static strictfp super switch synchronized this throw throws transient try var void volatile while yield",
        sigils = "@", long = listOf("\"\"\""),
    )
    private val kotlin = Words(
        "abstract actual annotation as break by catch class companion const constructor continue crossinline data do else enum expect " +
            "external final finally for fun get if import in infix init inline inner interface internal is lateinit noinline object open " +
            "operator out override package private protected public reified return sealed set super suspend tailrec this throw try " +
            "typealias val value var vararg when where while",
        sigils = "@", long = listOf("\"\"\""),
    )
    private val swift = Words(
        "actor any as associatedtype async await break case catch class continue convenience default defer deinit didSet do else enum " +
            "extension fallthrough fileprivate final for func get guard if import in indirect infix init inout internal is lazy let " +
            "mutating nonisolated open operator override postfix prefix private protocol public repeat required rethrows return self Self " +
            "set some static struct subscript super switch throw throws try typealias unowned var weak where while willSet",
        "true false nil", sigils = "@#", long = listOf("\"\"\""),
    )
    private val go = Words(
        "break case chan const continue default defer else fallthrough for func go goto if import interface map package range return " +
            "select struct switch type var any bool byte error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr",
        "true false nil iota", quotes = "\"'", long = listOf("`"),
    )
    private val rust = Words(
        "as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return " +
            "self Self static struct super trait type unsafe use where while bool char f32 f64 i8 i16 i32 i64 i128 isize str u8 u16 u32 u64 u128 usize",
        // Not ': it marks lifetimes far more often than characters.
        "true false None Some Ok Err", quotes = "\"",
    )
    private val js = Words(JS, "true false null undefined NaN Infinity", long = listOf("`"))
    private val ts = Words(
        "$JS abstract any boolean declare enum implements interface is keyof namespace never number object override private protected " +
            "public readonly satisfies string symbol type unique unknown",
        "true false null undefined NaN Infinity", long = listOf("`"), sigils = "@",
    )
    private val python = Words(
        "and as assert async await break case class continue def del elif else except finally for from global if import in is lambda " +
            "match nonlocal not or pass raise return try while with yield self",
        "True False None", line = listOf("#"), block = emptyList(), long = listOf("\"\"\"", "'''"), sigils = "@",
    )
    private val ruby = Words(
        "alias and begin break case class def defined do else elsif end ensure for if in module next not or redo rescue retry return " +
            "self super then undef unless until when while yield require require_relative attr_accessor attr_reader attr_writer",
        "true false nil", line = listOf("#"), block = listOf("=begin" to "=end"), sigils = "@$:",
    )
    private val php = Words(
        "abstract and array as break callable case catch class clone const continue declare default do echo else elseif empty enum " +
            "extends final finally fn for foreach function global if implements include include_once instanceof interface isset list " +
            "match namespace new or print private protected public readonly require require_once return static switch throw trait try " +
            "unset use var while yield",
        "true false null TRUE FALSE NULL", line = listOf("//", "#"), sigils = "$",
    )
    private val csharp = Words(
        "abstract as async await base bool break byte case catch char checked class const continue decimal default delegate do double " +
            "else enum event explicit extern finally fixed float for foreach get goto if implicit in init int interface internal is lock " +
            "long namespace new object operator out override params private protected public readonly record ref required return sbyte " +
            "sealed set short sizeof stackalloc static string struct switch this throw try typeof uint ulong unchecked unsafe ushort " +
            "using var virtual void volatile where while yield",
        directives = true,
    )
    private val shell = Words(
        "if then else elif fi for while until do done case esac in function select time return exit break continue local export " +
            "readonly declare unset shift source alias set trap eval exec echo cd",
        "true false", line = listOf("#"), block = emptyList(), types = false, sigils = "$",
    )
    private val sql = Words(
        "add all alter and as asc begin between by case check column commit constraint create cross database default delete desc " +
            "distinct drop else end exists foreign from full group having if in index inner insert into is join key left like limit " +
            "not offset on or order outer primary references returning right rollback select set table then transaction union unique " +
            "update values view when where with",
        "true false null", line = listOf("--"), ignoreCase = true, types = false,
    )
    private val json = Words("", line = listOf("//"), quotes = "\"", types = false, keys = true)
    private val css = Words("", line = emptyList(), types = false, sigils = "@")
    private val scss = Words("", types = false, sigils = "@$")
    private val lua = Words(
        "and break do else elseif end for function goto if in local not or repeat return then until while",
        "true false nil", line = listOf("--"), block = listOf("--[[" to "]]"),
    )
    private val dart = Words(
        "abstract as assert async await base break case catch class const continue covariant default deferred do dynamic else enum " +
            "export extends extension external factory final finally for get if implements import in interface is late library mixin " +
            "new on operator part required rethrow return sealed set show static super switch sync this throw try typedef var void " +
            "when while with yield",
        sigils = "@", long = listOf("'''", "\"\"\""),
    )
    private val scala = Words(
        "abstract case catch class def do else enum export extends final finally for given if implicit import lazy match new object " +
            "override package private protected return sealed super then this throw trait try type using val var while with yield",
        sigils = "@", long = listOf("\"\"\""),
    )
    private val perl = Words(
        "my our local sub if elsif else unless while until for foreach do return use package require last next redo print die and or not",
        "undef", line = listOf("#"), block = emptyList(), types = false, sigils = "$@%",
    )
    private val r = Words("function if else for while repeat break next return in library require", "TRUE FALSE NULL NA NaN Inf", line = listOf("#"), block = emptyList(), types = false)
    private val powershell = Words(
        "begin break catch class continue data do dynamicparam else elseif end enum exit filter finally for foreach from function if " +
            "in param process return switch throw trap try until using while",
        "\$true \$false \$null", line = listOf("#"), block = listOf("<#" to "#>"), ignoreCase = true, types = false, sigils = "$",
    )
    private val proto = Words(
        "syntax package import option message enum service rpc returns stream repeated optional required oneof map reserved extend " +
            "bool bytes double fixed32 fixed64 float int32 int64 sfixed32 sfixed64 sint32 sint64 string uint32 uint64",
    )
    private val docker = Words(
        "FROM RUN CMD LABEL MAINTAINER EXPOSE ENV ADD COPY ENTRYPOINT VOLUME USER WORKDIR ARG ONBUILD STOPSIGNAL HEALTHCHECK SHELL AS",
        "", line = listOf("#"), block = emptyList(), types = false, sigils = "$",
    )
    private val elixir = Words(
        "after alias and case catch cond def defdelegate defexception defguard defimpl defmacro defmodule defp defprotocol defstruct do " +
            "else end fn for if import in not or quote raise receive require rescue try unless unquote use when with",
        "true false nil", line = listOf("#"), block = emptyList(), long = listOf("\"\"\""), sigils = "@:",
    )
    // Not ': it ends names (x') far more often than it quotes a character.
    private val haskell = Words(
        "case class data default deriving do else foreign forall if import in infix infixl infixr instance let module newtype of " +
            "qualified then type where",
        "True False Nothing", line = listOf("--"), block = listOf("{-" to "-}"), quotes = "\"",
    )
    private val zig = Words(
        "addrspace align allowzero and anyframe anytype asm async await break callconv catch comptime const continue defer else enum " +
            "errdefer error export extern fn for if inline linksection noalias noinline nosuspend opaque or orelse packed pub resume " +
            "return struct suspend switch test threadlocal try union unreachable usingnamespace var volatile while",
        "true false null undefined", block = emptyList(), sigils = "@",
    )
    private val make = Words("ifeq ifneq ifdef ifndef else endif include define endef export", "", line = listOf("#"), block = emptyList(), types = false, sigils = "$")

    /** By the names a fence gives a language, as highlight.js's aliases. */
    private val grammars: Map<String, (String) -> List<Span>> = buildMap {
        fun add(grammar: (String) -> List<Span>, vararg names: String) = names.forEach { put(it, grammar) }
        add(c, "c", "h")
        add(cpp, "cpp", "c++", "cc", "cxx", "hpp", "hh", "objectivec", "objc", "objective-c", "mm", "arduino", "ino")
        add(java, "java", "groovy", "gradle")
        add(kotlin, "kotlin", "kt", "kts")
        add(swift, "swift")
        add(go, "go", "golang")
        add(rust, "rust", "rs")
        add(js, "javascript", "js", "jsx", "mjs", "cjs")
        add(ts, "typescript", "ts", "tsx", "mts", "cts")
        add(python, "python", "py", "python3", "gyp")
        add(ruby, "ruby", "rb", "gemspec", "podspec")
        add(php, "php")
        add(csharp, "csharp", "cs", "c#")
        add(shell, "bash", "sh", "shell", "zsh", "console", "shellsession", "fish")
        add(sql, "sql", "pgsql", "postgres", "postgresql", "mysql", "sqlite")
        add(json, "json", "jsonc", "json5")
        add(css, "css")
        add(scss, "scss", "less")
        add(lua, "lua")
        add(dart, "dart")
        add(scala, "scala")
        add(perl, "perl", "pl", "pm")
        add(r, "r")
        add(elixir, "elixir", "ex", "exs")
        add(haskell, "haskell", "hs")
        add(zig, "zig")
        add(powershell, "powershell", "ps", "ps1", "pwsh")
        add(proto, "protobuf", "proto")
        add(docker, "dockerfile", "docker")
        add(make, "makefile", "make", "mk")
        add(::diff, "diff", "patch")
        add(::config, "yaml", "yml", "toml", "ini", "properties", "env", "dotenv")
        add(::markdown, "markdown", "md", "mdx")
        add(::markup, "html", "xml", "svg", "xhtml", "plist", "vue", "svelte")
    }
}
