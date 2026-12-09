package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ComposerTest {
    private fun option(id: String, category: String = "", value: String = "", boolean: Boolean = false, vararg choices: Pair<String, String>) =
        Host.SessionOption.newBuilder().setId(id).setCategory(category).setValue(value).setBoolean(boolean)
            .addAllChoices(choices.map { Host.SessionOption.Choice.newBuilder().setValue(it.first).setName(it.second).build() }).build()

    @Test
    fun optionsAreGroupedAroundTheModel() {
        val g = OptionGroups(
            listOf(
                option("web"), option("fast", "speed", boolean = true), option("access", "mode"), option("m", "model", "big", false, "big" to "Big One"),
                option("effort", "thought_level", "high", false, "high" to "High"), option("mode2", "mode"),
            ),
        )
        assertEquals("m", g.model?.id)
        assertEquals("effort", g.effort?.id)
        assertEquals(listOf("fast"), g.switches.map { it.id })
        assertEquals("access", g.mode?.id)
        // A second mode is not the mode, and comes before what has no category.
        assertEquals(listOf("mode2", "web"), g.rest.map { it.id })
        assertEquals("Big One · High", g.label("Agent"))
    }

    @Test
    fun withoutAModelEverythingIsTheRest() {
        val g = OptionGroups(listOf(option("fast", "speed", boolean = true), option("effort", "thought_level", "high"), option("m", "model", boolean = true)))
        assertNull(g.model)
        assertNull(g.effort)
        assertEquals(listOf("m", "effort", "fast"), g.rest.map { it.id })
        assertEquals("Agent", g.label("Agent"))
    }

    @Test
    fun theLabelLeavesOutADefaultEffortAndNamesAnUnlistedModelByItsId() {
        val g = OptionGroups(listOf(option("m", "model", "odd"), option("effort", "thought_level", "default", false, "default" to "Default")))
        assertEquals("odd", g.label("Agent"))
    }

    @Test
    fun usageIsAShareAndTheFullestLimitPastNinety() {
        val limit = { name: String, f: Double -> Host.UsageLimit.newBuilder().setName(name).setUsedFraction(f).build() }
        val u = Host.Usage.newBuilder().setUsed(150).setSize(200).addLimits(limit("5h", 0.5)).addLimits(limit("week", 0.93)).addLimits(limit("opus", 1.2)).build()
        assertEquals(0.75, u.share, 0.0)
        assertEquals("opus", u.fullest?.name)
        assertEquals(100, percent(u.fullest!!.usedFraction))
        assertEquals(93, percent(0.93))
        val none = Host.Usage.newBuilder().setUsed(5).addLimits(limit("5h", 0.89)).build()
        assertEquals(0.0, none.share, 0.0)
        assertNull(none.fullest)
    }

    @Test
    fun suggestionsAreOfferedOnlyToAnIdleEmptyBox() {
        assertEquals(listOf("a", "b"), offered(listOf("a", "b"), busy = false, typed = "  "))
        assertNull(offered(listOf("a"), busy = true, typed = ""))
        assertNull(offered(listOf("a"), busy = false, typed = "x"))
        assertNull(offered(emptyList(), busy = false, typed = ""))
    }
}
