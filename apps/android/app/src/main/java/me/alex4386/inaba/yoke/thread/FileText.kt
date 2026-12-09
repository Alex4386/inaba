package me.alex4386.inaba.yoke.thread

import java.net.URLDecoder

/**
 * Reading a file of a thread's folder for a person: tables out of CSV, where a Markdown link leads, and the files
 * opened lately. InabaKit's GitFiles/FileText.swift and the FileRecents of Inaba Yoke's Files/FilesView.swift, which
 * libinaba has no routine for; FileTextTest holds the Swift's cases.
 */
object FileText {
    /** How a file opens rendered rather than as its source. */
    enum class Preview { Markdown, Csv, Tsv }

    fun preview(path: String): Preview? = when (path.substringAfterLast('/').substringAfterLast('.', "").lowercase()) {
        "md", "markdown" -> Preview.Markdown
        "csv" -> Preview.Csv
        "tsv" -> Preview.Tsv
        else -> null
    }

    /** Rows of a CSV or TSV: quoted fields may hold the separator, doubled quotes and line breaks. */
    fun table(text: String, separator: Char): List<List<String>> {
        val rows = ArrayList<List<String>>()
        var row = ArrayList<String>()
        val field = StringBuilder()
        var quoted = false
        var wasQuoted = false
        var i = 0
        while (i < text.length) {
            val c = text[i++]
            if (quoted) {
                if (c == '"') {
                    if (i < text.length && text[i] == '"') {
                        field.append('"')
                        i++
                    } else {
                        quoted = false
                    }
                } else {
                    field.append(c)
                }
            } else if (c == '"' && field.isEmpty() && !wasQuoted) {
                quoted = true
                wasQuoted = true
            } else if (c == separator) {
                row.add(field.toString())
                field.setLength(0)
                wasQuoted = false
            } else if (c == '\n') {
                row.add(field.toString())
                rows.add(row)
                row = ArrayList()
                field.setLength(0)
                wasQuoted = false
            } else if (c != '\r') {
                field.append(c)
            }
        }
        if (field.isNotEmpty() || row.isNotEmpty() || wasQuoted) {
            row.add(field.toString())
            rows.add(row)
        }
        return rows
    }

    private val scheme = Regex("^[A-Za-z][A-Za-z0-9+.-]*:")

    /**
     * The folder path a link in the file at `from` points to; null for a web or mail link, a #fragment, or one
     * climbing above the root. "/x" is taken from the root, as on a forge.
     */
    fun resolve(link: String, from: String): String? {
        var target = link.substringBefore('#').substringBefore('?')
        if (target.isEmpty() || scheme.containsMatchIn(target)) return null
        // A + is itself in a path, where the form decoder would make it a space.
        target = runCatching { URLDecoder.decode(target.replace("+", "%2B"), "UTF-8") }.getOrDefault(target)
        val steps = if (target.startsWith("/")) ArrayList() else ArrayList(from.split('/').filter { it.isNotEmpty() }.dropLast(1))
        for (step in target.split('/')) {
            when (step) {
                "", "." -> continue
                ".." -> if (steps.isEmpty()) return null else steps.removeAt(steps.size - 1)
                else -> steps.add(step)
            }
        }
        return if (steps.isEmpty()) null else steps.joinToString("/")
    }

    /** The files opened lately with one more opened: the latest first, each once, eight at most. */
    fun opened(recents: List<String>, path: String): List<String> = (listOf(path) + (recents - path)).take(8)

    /** The files opened lately without a path deleted or renamed, and what was under it. */
    fun forgotten(recents: List<String>, path: String): List<String> = recents.filterNot { it == path || it.startsWith("$path/") }
}
