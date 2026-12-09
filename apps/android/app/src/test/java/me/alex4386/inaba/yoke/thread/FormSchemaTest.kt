package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Value
import inaba.v1.Host
import me.alex4386.inaba.yoke.thread.FormSchema.Answer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.util.Locale

class FormSchemaTest {
    private fun s(v: String) = Value.newBuilder().setStringValue(v).build()
    private fun n(v: Double) = Value.newBuilder().setNumberValue(v).build()
    private fun field(key: String, type: String) = Host.FormField.newBuilder().setKey(key).setType(type).build()

    private val fields = listOf(field("n", "number"), field("question_0", "string"), field("question_0_custom", "string"), field("question_1", "array"))

    @Test fun answersAreSentAsTyped() {
        val content = FormSchema.content(
            fields,
            mapOf("n" to Answer.Text("3"), "question_0" to Answer.Text(""), "question_0_custom" to Answer.Text("B"), "question_1" to Answer.Picks(listOf("x", "y"))),
            Locale.US,
        )
        assertEquals(n(3.0), content.fieldsMap["n"])
        assertNull(content.fieldsMap["question_0"])
        assertEquals(s("B"), content.fieldsMap["question_0_custom"])
        assertEquals(listOf(s("x"), s("y")), content.fieldsMap["question_1"]!!.listValue.valuesList)
        assertEquals(n(1.5), FormSchema.content(fields, mapOf("n" to Answer.Text("1,5")), Locale.GERMANY).fieldsMap["n"])
        assertEquals(n(1.5), FormSchema.content(fields, mapOf("n" to Answer.Text("1.5")), Locale.US).fieldsMap["n"])
        assertEquals(s("nan"), FormSchema.content(fields, mapOf("n" to Answer.Text("nan")), Locale.US).fieldsMap["n"])
        assertEquals(s("lots"), FormSchema.content(fields, mapOf("n" to Answer.Text("lots")), Locale.US).fieldsMap["n"])
    }
}
