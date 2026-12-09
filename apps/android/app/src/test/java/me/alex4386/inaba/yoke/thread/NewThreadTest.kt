package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Test

class NewThreadTest {
    private fun option(id: String, category: String = "", value: String = "") = Host.SessionOption.newBuilder().setId(id).setCategory(category).setValue(value).build()

    @Test
    fun theOptionsReachedForMostComeFirst() {
        val offered = listOf(option("web"), option("access", "mode"), option("plan"), option("effort", "thought_level"), option("m", "model"))
        assertEquals(listOf("m", "effort", "access", "web", "plan"), offered.ordered().map { it.id })
    }

    @Test
    fun aThreadStartsWithWhatWasOfferedAsChanged() {
        val offered = listOf(option("m", "model", "small"), option("web", value = "true"), option("m", "model", "again"))
        assertEquals(mapOf("m" to "large", "web" to "true", "old" to "x"), startOptions(offered, mapOf("m" to "large", "old" to "x")))
        // Offered twice, the first one counts.
        assertEquals("small", startOptions(offered, emptyMap())["m"])
    }

    @Test
    fun modelsAreFoundByNameOrIdAndByStar() {
        val o = Host.SessionOption.newBuilder()
            .addChoices(Host.SessionOption.Choice.newBuilder().setValue("a-1").setName("Alpha"))
            .addChoices(Host.SessionOption.Choice.newBuilder().setValue("b-2").setName("Beta"))
            .build()
        assertEquals(listOf("a-1", "b-2"), o.models(" ", null).map { it.value })
        assertEquals(listOf("a-1"), o.models("ALP", null).map { it.value })
        assertEquals(listOf("b-2"), o.models("-2", null).map { it.value })
        assertEquals(listOf("b-2"), o.models("", setOf("b-2")).map { it.value })
        assertEquals(emptyList<String>(), o.models("alpha", setOf("b-2")).map { it.value })
    }
}
