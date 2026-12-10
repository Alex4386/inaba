package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class UsageTest {
    private fun totals(cost: Double, tokens: Long) = Host.UsageTotals.newBuilder().setCost(cost).setTotalTokens(tokens).build()

    private fun group(id: String, cost: Double, tokens: Long) = Host.UsageSummary.Group.newBuilder().setId(id).setTotals(totals(cost, tokens)).build()

    private fun summary(currency: String) = Host.UsageSummary.newBuilder().setCurrency(currency)
        .addDays(Host.UsageSummary.Day.newBuilder().setDate("2026-12-01").addProviders(group("claude", 2.0, 300)).addProviders(group("codex", 0.0, 100)))
        .addDays(Host.UsageSummary.Day.newBuilder().setDate("2026-12-02"))
        .build()

    @Test
    fun barsStackEachDayByProviderInCostOrTokens() {
        val cost = dayBars(summary("USD"))
        // A provider with nothing of what is counted has no part; a day with nothing still has its place.
        assertEquals(listOf(DayBar("2026-12-01", listOf("claude" to 2.0)), DayBar("2026-12-02", emptyList())), cost)
        val tokens = dayBars(summary(""))
        assertEquals(listOf("claude" to 300.0, "codex" to 100.0), tokens[0].parts)
        assertEquals(400.0, tokens[0].height, 0.0)
        assertEquals(0.0, tokens[1].height, 0.0)
    }

    @Test
    fun aShareIsOfTheWholeAndNoneOfNothing() {
        assertEquals(0.25, usageShare(totals(1.0, 0), totals(4.0, 0), byCost = true)!!, 0.0)
        assertEquals(0.5, usageShare(totals(0.0, 50), totals(0.0, 100), byCost = false)!!, 0.0)
        assertNull(usageShare(totals(0.0, 50), totals(0.0, 100), byCost = true))
    }

    @Test
    fun aTouchFindsItsBar() {
        assertEquals(0, barAt(0f, 300f, 30))
        assertEquals(15, barAt(155f, 300f, 30))
        // Dragged past either end, it is the bar at that end.
        assertEquals(29, barAt(400f, 300f, 30))
        assertEquals(0, barAt(-5f, 300f, 30))
        assertNull(barAt(10f, 300f, 0))
    }

    @Test
    fun theAxisStepsRoundlyToTheTallestBar() {
        assertEquals(listOf(0.0, 2.0, 4.0, 6.0, 8.0), axisTicks(7.3))
        assertEquals(listOf(0.0, 50_000.0, 100_000.0, 150_000.0), axisTicks(120_000.0))
        assertEquals(listOf(0.0, 1.0), axisTicks(1.0, most = 1))
        assertEquals(listOf(0.0, 0.05, 0.1), axisTicks(0.1, most = 2).map { Math.round(it * 100) / 100.0 })
        // Nothing used: the baseline alone.
        assertEquals(listOf(0.0), axisTicks(0.0))
    }
}
