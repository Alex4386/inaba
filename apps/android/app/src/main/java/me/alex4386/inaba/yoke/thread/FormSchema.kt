package me.alex4386.inaba.yoke.thread

import com.google.protobuf.ListValue
import com.google.protobuf.Struct
import com.google.protobuf.Value
import inaba.v1.Host
import java.text.NumberFormat
import java.text.ParsePosition
import java.util.Locale

val Host.FormField.numeric get() = type == "number" || type == "integer"

/**
 * The answer to a form the agent asks: InabaKit's FormSchema.swift content (web's form-request.tsx). The fields themselves
 * come read and ordered from the host's log (internal/threadlog); numbers are read here, in the person's own locale.
 */
object FormSchema {
    /** What a person typed or picked for a field. */
    sealed interface Answer {
        data class Text(val text: String) : Answer
        data class Flag(val on: Boolean) : Answer
        data class Picks(val values: List<String>) : Answer
    }

    /**
     * The answers worth sending: empty strings and empty picks are left out. A number is read as the person's locale
     * writes it; one that does not read as a finite number goes as the text typed, as NaN cannot be written in JSON.
     */
    fun content(fields: List<Host.FormField>, answers: Map<String, Answer>, locale: Locale = Locale.getDefault()): Struct {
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
}
