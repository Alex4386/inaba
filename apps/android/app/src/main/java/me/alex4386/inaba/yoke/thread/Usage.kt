package me.alex4386.inaba.yoke.thread

import inaba.v1.Host

// What a host's agents used, as its Usage page counts and draws it: the sums of Inaba Yoke's HostUsageView.swift,
// which Swift Charts stacks there by itself.

/** Whether the host's agents reported what they spent: the page then counts cost, and tokens otherwise (HostUsageView.byCost). */
val Host.UsageSummary.byCost: Boolean get() = currency.isNotEmpty()

/** What a total counts for on the page: its cost, or its tokens (HostUsageView.value). */
fun usageValue(t: Host.UsageTotals, byCost: Boolean): Double = if (byCost) t.cost else t.totalTokens.toDouble()

/** How much of the whole a part is, 0 to 1; null when the whole is nothing, so no meter is drawn (HostUsageView.groups). */
fun usageShare(part: Host.UsageTotals, whole: Host.UsageTotals, byCost: Boolean): Double? =
    usageValue(whole, byCost).takeIf { it > 0 }?.let { usageValue(part, byCost) / it }

/** One day's bar of the chart: each provider's part of it, in the order the host sends them, from the bottom up. */
data class DayBar(val date: String, val parts: List<Pair<String, Double>>) {
    val height: Double get() = parts.sumOf { it.second }
}

/** The chart's bars, a day each, oldest first, with the days nothing was used (HostUsageView.chart's bars). */
fun dayBars(s: Host.UsageSummary): List<DayBar> = dayBars(s.daysList, s.byCost)

/** The same from days alone, as the server sends them for every host added up, each day's groups being hosts. */
fun dayBars(days: List<Host.UsageSummary.Day>, byCost: Boolean): List<DayBar> =
    days.map { d -> DayBar(d.date, d.providersList.map { it.id to usageValue(it.totals, byCost) }.filter { it.second > 0 }) }

/** Which bar is at x in a chart that wide; null when there is none. */
fun barAt(x: Float, width: Float, bars: Int): Int? = if (bars <= 0 || width <= 0) null else (x / width * bars).toInt().coerceIn(0, bars - 1)

/**
 * The values a chart's value axis marks, from 0 up to the first at or over top, a round step apart (1, 2 or 5 times a
 * power of ten), at most most steps: what Swift Charts picks by itself for HostUsageView's chart.
 */
fun axisTicks(top: Double, most: Int = 4): List<Double> {
    if (top <= 0) return listOf(0.0)
    val raw = top / most
    val power = Math.pow(10.0, Math.floor(Math.log10(raw)))
    val step = listOf(1.0, 2.0, 5.0, 10.0).map { it * power }.first { it >= raw * (1 - 1e-9) }
    return (0..Math.ceil(top / step - 1e-9).toInt()).map { it * step }
}
