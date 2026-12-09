package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import kotlin.math.roundToInt

/**
 * Which of the agent's options go where: the model, its effort, its switches and the access mode in one place, and the
 * rest after them (OptionGroups in Inaba Yoke's Options.swift). An agent with no model to pick has only the rest.
 */
class OptionGroups(options: List<Host.SessionOption>) {
    val model = options.firstOrNull { it.category == "model" && !it.boolean }
    val effort = if (model == null) null else options.firstOrNull { it.category == "thought_level" && !it.boolean }
    val switches = if (model == null) emptyList() else options.filter { it.boolean && (it.category == "model_config" || it.category == "speed") }
    val mode = if (model == null) null else options.firstOrNull { it.category == "mode" && !it.boolean }

    /** The options people reach for most come first; the agent's own order breaks ties. */
    val rest: List<Host.SessionOption> = (listOfNotNull(model, effort, mode) + switches).map { it.id }.toSet().let { grouped -> options.filter { it.id !in grouped }.ordered() }

    /** What the composer's button says: the model (or the agent's name without one) and its effort, unless that is the default. */
    fun label(agent: String): String = listOfNotNull(
        model?.let { m -> m.choicesList.find { it.value == m.value }?.name ?: m.value } ?: agent,
        effort?.takeIf { it.value != "default" }?.let { e -> e.choicesList.find { it.value == e.value }?.name },
    ).joinToString(" · ")
}

/** A share of a whole in percent, never past 100, as the usage meter says it (UsageMeter in Composer.swift). */
fun percent(fraction: Double): Int = (minOf(1.0, fraction) * 100).roundToInt()

/** How full the agent's context window is, from 0 to 1; 0 while its size is not known. */
val Host.Usage.share: Double get() = if (size > 0) minOf(1.0, used.toDouble() / size.toDouble()) else 0.0

/** The rate-limit window nearest its end among those past 90%, which the meter warns of; null when none is. */
val Host.Usage.fullest: Host.UsageLimit? get() = limitsList.filter { it.usedFraction >= 0.9 }.maxByOrNull { it.usedFraction }

/**
 * What the agent predicts the person sends next, offered while it is idle and nothing is typed: the first as the
 * placeholder, the others to tap (Composer.offered in Composer.swift). Null when nothing is offered.
 */
fun offered(suggestions: List<String>, busy: Boolean, typed: String): List<String>? =
    suggestions.takeIf { !busy && typed.isBlank() && it.isNotEmpty() }
