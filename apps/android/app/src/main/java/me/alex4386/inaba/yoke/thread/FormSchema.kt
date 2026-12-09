package me.alex4386.inaba.yoke.thread

import com.google.protobuf.ListValue
import com.google.protobuf.Struct
import com.google.protobuf.Value
import java.net.URI
import java.text.NumberFormat
import java.text.ParsePosition
import java.util.Locale

/** The form an agent asks the person to fill in, from its JSON schema: InabaKit's FormSchema.swift (web's form-request.tsx). */
object FormSchema {
    data class Choice(val value: String, val title: String, val description: String? = null)

    data class Field(val key: String, val type: String, val title: String?, val description: String?, val choices: List<Choice>?, val multiple: Boolean) {
        val label get() = title ?: key
        val numeric get() = type == "number" || type == "integer"
    }

    /** What a person typed or picked for a field. */
    sealed interface Answer {
        data class Text(val text: String) : Answer
        data class Flag(val on: Boolean) : Answer
        data class Picks(val values: List<String>) : Answer
    }

    private fun string(v: Value?) = v?.takeIf { it.kindCase == Value.KindCase.STRING_VALUE }?.stringValue
    private fun obj(v: Value?) = v?.takeIf { it.kindCase == Value.KindCase.STRUCT_VALUE }?.structValue
    private fun list(v: Value?) = v?.takeIf { it.kindCase == Value.KindCase.LIST_VALUE }?.listValue?.valuesList

    /** The choices of a oneOf/anyOf of titled consts, or of an enum. */
    private fun choices(p: Struct?): List<Choice>? {
        p ?: return null
        val titled = listOf("oneOf", "anyOf").firstNotNullOfOrNull { list(p.fieldsMap[it]) }
        if (titled != null) {
            return titled.mapNotNull { v ->
                val o = obj(v)
                val value = string(o?.fieldsMap?.get("const")) ?: return@mapNotNull null
                Choice(value, string(o?.fieldsMap?.get("title")) ?: value, string(o?.fieldsMap?.get("description")))
            }
        }
        return list(p.fieldsMap["enum"])?.mapNotNull { v -> string(v)?.let { Choice(it, it) } }
    }

    /** Keys in the order a person reads them: question_2 before question_10, as Swift's localizedStandardCompare. */
    val natural = Comparator<String> { a, b ->
        var i = 0
        var j = 0
        while (i < a.length && j < b.length) {
            if (a[i].isDigit() && b[j].isDigit()) {
                val si = i
                val sj = j
                while (i < a.length && a[i].isDigit()) i++
                while (j < b.length && b[j].isDigit()) j++
                val x = a.substring(si, i).trimStart('0')
                val y = b.substring(sj, j).trimStart('0')
                val c = if (x.length != y.length) x.length - y.length else x.compareTo(y)
                if (c != 0) return@Comparator c
            } else {
                val c = a[i].lowercaseChar().compareTo(b[j].lowercaseChar())
                if (c != 0) return@Comparator c
                i++
                j++
            }
        }
        (a.length - i) - (b.length - j)
    }

    /**
     * The form's fields. Only flat properties, as ACP forms have.
     * shortcut: a Struct keeps no order, so fields go by key (question_0 before question_1), not as the agent listed them.
     */
    fun fields(schema: Struct): List<Field> {
        val properties = obj(schema.fieldsMap["properties"])?.fieldsMap ?: emptyMap()
        return properties.keys.sortedWith(natural).mapNotNull { key ->
            val p = obj(properties[key]) ?: return@mapNotNull null
            val type = string(p.fieldsMap["type"]) ?: "string"
            val multiple = type == "array"
            Field(key, type, string(p.fieldsMap["title"]), string(p.fieldsMap["description"]), choices(if (multiple) obj(p.fieldsMap["items"]) else p), multiple)
        }
    }

    /**
     * The answers worth sending: empty strings and empty picks are left out. A number is read as the person's locale
     * writes it; one that does not read as a finite number goes as the text typed, as NaN cannot be written in JSON.
     */
    fun content(fields: List<Field>, answers: Map<String, Answer>, locale: Locale = Locale.getDefault()): Struct {
        val out = Struct.newBuilder()
        for (f in fields) {
            when (val a = answers[f.key]) {
                is Answer.Text -> if (a.text.isNotEmpty()) {
                    val n = if (f.numeric) number(a.text, locale) else null
                    out.putFields(f.key, if (n != null && n.isFinite()) Value.newBuilder().setNumberValue(n).build() else text(a.text))
                }
                is Answer.Flag -> out.putFields(f.key, Value.newBuilder().setBoolValue(a.on).build())
                is Answer.Picks -> if (a.values.isNotEmpty()) {
                    out.putFields(f.key, Value.newBuilder().setListValue(ListValue.newBuilder().addAllValues(a.values.map(::text))).build())
                }
                null -> {}
            }
        }
        return out.build()
    }

    private fun text(s: String) = Value.newBuilder().setStringValue(s).build()

    private fun number(s: String, locale: Locale): Double? {
        val pos = ParsePosition(0)
        val n = NumberFormat.getInstance(locale).parse(s, pos)
        return if (n != null && pos.index == s.length) n.toDouble() else s.toDoubleOrNull()
    }

    /** A value as a line of text: a list joined, a number as written. */
    fun shown(v: Value?): String = when (v?.kindCase) {
        Value.KindCase.STRING_VALUE -> v.stringValue
        Value.KindCase.BOOL_VALUE -> v.boolValue.toString()
        Value.KindCase.NUMBER_VALUE -> v.numberValue.let { if (it == Math.rint(it) && Math.abs(it) < 1e15) it.toLong().toString() else it.toString() }
        Value.KindCase.LIST_VALUE -> v.listValue.valuesList.joinToString(", ") { shown(it) }
        else -> ""
    }

    // The free-text "Other" box Claude's AskUserQuestion puts after each question, question_<n>_custom.
    private const val CUSTOM = "_custom"

    /**
     * Each question of an answered form with what was answered to it. A question's own "Other" box counts toward its
     * answer; a lone question is the form's message, and one of several is its description when it is a pick.
     */
    fun pairs(message: String, fields: List<Field>, content: Struct?): List<Pair<String, String>> {
        val keys = fields.map { it.key }.toSet()
        val asked = fields.filter { !(it.key.endsWith(CUSTOM) && it.key.removeSuffix(CUSTOM) in keys) }
        return asked.mapNotNull { f ->
            val answer = listOf(shown(content?.fieldsMap?.get(f.key)), shown(content?.fieldsMap?.get(f.key + CUSTOM))).filter { it.isNotEmpty() }.joinToString(", ")
            if (answer.isEmpty()) return@mapNotNull null
            val lone = if (asked.size == 1 && message.isNotEmpty()) message else null
            val question = lone ?: (if (f.choices != null) f.description else null) ?: f.title ?: f.description ?: f.key
            question to answer
        }
    }

    /** Only a web page is opened: the URL is the agent's, and javascript: or file: ones are not followed. */
    fun webUrl(s: String): URI? {
        val u = runCatching { URI(s) }.getOrNull() ?: return null
        return u.takeIf { it.scheme?.lowercase() in setOf("http", "https") && it.host != null }
    }
}
