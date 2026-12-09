package me.alex4386.inaba.yoke.thread

import com.google.protobuf.ListValue
import com.google.protobuf.Struct
import com.google.protobuf.Value
import me.alex4386.inaba.yoke.thread.FormSchema.Answer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Locale

class FormSchemaTest {
    private fun s(v: String) = Value.newBuilder().setStringValue(v).build()
    private fun n(v: Double) = Value.newBuilder().setNumberValue(v).build()
    private fun o(vararg kv: Pair<String, Value>) = Value.newBuilder().setStructValue(Struct.newBuilder().putAllFields(kv.toMap())).build()
    private fun l(vararg v: Value) = Value.newBuilder().setListValue(ListValue.newBuilder().addAllValues(v.toList())).build()

    // {"type":"object","properties":{"question_1":{"type":"array","title":"Which","items":{"anyOf":[{"const":"x","title":"X"},{"const":"y"}]}},
    //  "question_0":{"type":"string","description":"Pick one","oneOf":[{"const":"A","title":"A"}]},"question_0_custom":{"type":"string"},"n":{"type":"number"}}}
    private val schema = Struct.newBuilder()
        .putFields("type", s("object"))
        .putFields(
            "properties",
            o(
                "question_1" to o("type" to s("array"), "title" to s("Which"), "items" to o("anyOf" to l(o("const" to s("x"), "title" to s("X")), o("const" to s("y"))))),
                "question_0" to o("type" to s("string"), "description" to s("Pick one"), "oneOf" to l(o("const" to s("A"), "title" to s("A")))),
                "question_0_custom" to o("type" to s("string")),
                "n" to o("type" to s("number")),
            ),
        )
        .build()

    @Test fun aFormIsReadFilledAndSummed() {
        val fields = FormSchema.fields(schema)
        assertEquals(listOf("n", "question_0", "question_0_custom", "question_1"), fields.map { it.key })
        assertEquals(listOf("X", "y"), fields[3].choices?.map { it.title })
        assertTrue(fields[3].multiple)
        val content = FormSchema.content(
            fields,
            mapOf("n" to Answer.Text("3"), "question_0" to Answer.Text(""), "question_0_custom" to Answer.Text("B"), "question_1" to Answer.Picks(listOf("x", "y"))),
            Locale.US,
        )
        assertEquals(n(3.0), content.fieldsMap["n"])
        assertNull(content.fieldsMap["question_0"])
        assertEquals(n(1.5), FormSchema.content(fields, mapOf("n" to Answer.Text("1,5")), Locale.GERMANY).fieldsMap["n"])
        assertEquals(n(1.5), FormSchema.content(fields, mapOf("n" to Answer.Text("1.5")), Locale.US).fieldsMap["n"])
        assertEquals(s("nan"), FormSchema.content(fields, mapOf("n" to Answer.Text("nan")), Locale.US).fieldsMap["n"])
        assertEquals(s("lots"), FormSchema.content(fields, mapOf("n" to Answer.Text("lots")), Locale.US).fieldsMap["n"])
        val pairs = FormSchema.pairs("", fields, content)
        assertEquals(listOf("n", "Pick one", "Which"), pairs.map { it.first })
        assertEquals(listOf("3", "B", "x, y"), pairs.map { it.second })
        assertNull(FormSchema.webUrl("javascript:alert(1)"))
        assertNotNull(FormSchema.webUrl("https://example.com/a"))
    }

    @Test fun keysSortAsAPersonCounts() {
        assertEquals(listOf("question_2", "question_10"), listOf("question_10", "question_2").sortedWith(FormSchema.natural))
    }
}
