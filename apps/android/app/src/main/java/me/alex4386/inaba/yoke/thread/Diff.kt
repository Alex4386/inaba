package me.alex4386.inaba.yoke.thread

/** One file of a unified diff, as GitService.GetDiff gives it (DiffFile in InabaKit's GitFiles/Diff.swift). */
data class DiffFile(
    /** Where it is now, or was when deleted. */
    val path: String,
    val oldPath: String,
    val change: Change = Change.Modified,
    val binary: Boolean = false,
    val hunks: List<DiffHunk> = emptyList(),
) {
    /** Each with the letter git status uses for it. */
    enum class Change(val letter: String) { Modified("M"), Added("A"), Deleted("D"), Renamed("R") }

    val additions: Int get() = hunks.sumOf { h -> h.lines.count { it.kind == DiffLine.Kind.Added } }
    val deletions: Int get() = hunks.sumOf { h -> h.lines.count { it.kind == DiffLine.Kind.Removed } }
    /** Too big to draw unasked: thousands of rows, or a line of minified text, hang the screen. */
    val large: Boolean get() = hunks.sumOf { it.lines.size } > LARGE_LINES || hunks.any { h -> h.lines.any { it.text.length > LARGE_LINE } }

    companion object {
        const val LARGE_LINES = 1000
        const val LARGE_LINE = 2000
    }
}

data class DiffHunk(
    /** The @@ line, with the function git names after it. */
    val header: String,
    val lines: List<DiffLine> = emptyList(),
) {
    /** Rows for a side-by-side view: each run of removed lines beside the added lines that follow it. */
    val sideBySide: List<Pair<DiffLine?, DiffLine?>>
        get() {
            val rows = mutableListOf<Pair<DiffLine?, DiffLine?>>()
            val removed = mutableListOf<DiffLine>()
            val added = mutableListOf<DiffLine>()
            fun flush() {
                for (i in 0 until maxOf(removed.size, added.size)) rows += removed.getOrNull(i) to added.getOrNull(i)
                removed.clear()
                added.clear()
            }
            for (line in lines) {
                when (line.kind) {
                    DiffLine.Kind.Removed -> {
                        if (added.isNotEmpty()) flush()
                        removed += line
                    }
                    DiffLine.Kind.Added -> added += line
                    DiffLine.Kind.Context, DiffLine.Kind.Note -> {
                        flush()
                        rows += line to line
                    }
                }
            }
            flush()
            return rows
        }
}

data class DiffLine(
    val kind: Kind,
    /** Line numbers before and after; null on the side the line is not on. */
    val old: Int? = null,
    val new: Int? = null,
    val text: String,
) {
    enum class Kind { Context, Added, Removed, Note }
}

/**
 * Reads a `git diff` patch. InabaKit's Diff (GitFiles/Diff.swift) written again, as libinaba has no routine for it:
 * the host sends the patch as git wrote it, and each client reads it. DiffTest holds the Swift's own cases.
 * shortcut: a second copy of the Swift; move both to libinaba's yoke subset when one of them has to change.
 */
object Diff {
    /** Every file of a `git diff` patch, in its order. */
    fun parse(patch: String): List<DiffFile> {
        class File(var path: String, var oldPath: String) {
            var change = DiffFile.Change.Modified
            var binary = false
            val hunks = mutableListOf<Pair<String, MutableList<DiffLine>>>()
        }
        val files = mutableListOf<File>()
        var oldLine = 0
        var newLine = 0
        for (line in patch.split('\n')) {
            if (line.startsWith("diff --git ")) {
                val (a, b) = gitPaths(line.removePrefix("diff --git "))
                files += File(b, a)
                continue
            }
            val f = files.lastOrNull() ?: continue
            if (f.hunks.isEmpty()) {
                // The file's header, before its first hunk.
                when {
                    line.startsWith("new file mode") -> f.change = DiffFile.Change.Added
                    line.startsWith("deleted file mode") -> f.change = DiffFile.Change.Deleted
                    line.startsWith("rename from ") -> {
                        f.oldPath = unquote(line.drop(12))
                        f.change = DiffFile.Change.Renamed
                    }
                    line.startsWith("rename to ") -> f.path = unquote(line.drop(10))
                    line.startsWith("Binary files ") || line.startsWith("GIT binary patch") -> f.binary = true
                    line.startsWith("--- ") -> sidePath(line, "a/")?.let { f.oldPath = it }
                    line.startsWith("+++ ") -> sidePath(line, "b/")?.let { f.path = it }
                }
                if (f.change == DiffFile.Change.Deleted) f.path = f.oldPath
            }
            if (line.startsWith("@@")) {
                val (o, n) = hunkStart(line)
                oldLine = o
                newLine = n
                f.hunks += line to mutableListOf()
                continue
            }
            val lines = f.hunks.lastOrNull()?.second ?: continue
            val text = line.drop(1)
            when (line.firstOrNull()) {
                '+' -> lines += DiffLine(DiffLine.Kind.Added, new = newLine++, text = text)
                '-' -> lines += DiffLine(DiffLine.Kind.Removed, old = oldLine++, text = text)
                ' ' -> lines += DiffLine(DiffLine.Kind.Context, old = oldLine++, new = newLine++, text = text)
                '\\' -> lines += DiffLine(DiffLine.Kind.Note, text = text.trim(' ', '\t'))
                else -> {}
            }
        }
        return files.map { f -> DiffFile(f.path, f.oldPath, f.change, f.binary, f.hunks.map { DiffHunk(it.first, it.second) }) }
    }

    private val tests = Regex("""(^|/)(tests?|__tests__)/|_test\.go$|\.test\.[cm]?[jt]sx?$|\.spec\.[^/]+$""")

    /** shortcut: guesses test files from common naming conventions only, as the web UI and the Swift do; upgrade to per-project patterns if a repository names its tests otherwise. */
    fun isTest(path: String): Boolean = tests.containsMatchIn(path)

    /** "a/x b/x" from a diff --git line; a path with spaces is the same on both sides unless renamed, which its own lines say. */
    internal fun gitPaths(line: String): Pair<String, String> {
        val s = unquote(line)
        val at = s.lastIndexOf(" b/")
        return if (s.startsWith("a/") && at >= 0) s.substring(2, maxOf(2, at)) to s.substring(at + 3) else s to s
    }

    /** The path of a --- or +++ line, null for /dev/null. */
    internal fun sidePath(line: String, prefix: String): String? {
        // A quoted path writes its tabs as \t, so a raw tab only ever starts the trailer.
        val p = unquote(line.drop(4).substringBefore('\t'))
        if (p == "/dev/null") return null
        return if (p.startsWith(prefix)) p.drop(2) else p
    }

    /**
     * Paths as git writes them: one with a quote, a backslash or a control character comes in quotes with C escapes,
     * its octal ones being UTF-8 bytes. The host turns off quoting of other non-ASCII names, but an older host does not.
     */
    internal fun unquote(s: String): String {
        val bytes = s.toByteArray()
        val out = java.io.ByteArrayOutputStream(bytes.size)
        var quoted = false
        var i = 0
        fun octal(b: Byte) = b.toInt() in '0'.code..'7'.code
        while (i < bytes.size) {
            val c = bytes[i++]
            if (c == '"'.code.toByte()) {
                quoted = !quoted
                continue
            }
            if (!quoted || c != '\\'.code.toByte() || i >= bytes.size) {
                out.write(c.toInt())
                continue
            }
            val e = bytes[i++]
            when {
                octal(e) -> {
                    var value = e - '0'.code
                    repeat(2) { if (i < bytes.size && octal(bytes[i])) value = value * 8 + (bytes[i++] - '0'.code) }
                    out.write(value)
                }
                else -> out.write(
                    when (e.toInt().toChar()) {
                        'a' -> 0x07
                        'b' -> 0x08
                        't' -> 0x09
                        'n' -> 0x0A
                        'v' -> 0x0B
                        'f' -> 0x0C
                        'r' -> 0x0D
                        else -> e.toInt() // \" and \\
                    },
                )
            }
        }
        return out.toString("UTF-8")
    }

    /** The first old and new line numbers of "@@ -12,3 +14,5 @@". */
    internal fun hunkStart(line: String): Pair<Int, Int> {
        val parts = line.split(' ').filter { it.isNotEmpty() }
        fun start(prefix: Char) = parts.firstOrNull { it.first() == prefix }?.drop(1)?.substringBefore(',')?.toIntOrNull() ?: 1
        return start('-') to start('+')
    }
}
