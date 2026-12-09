package me.alex4386.inaba.yoke.thread

import java.text.NumberFormat
import java.util.Locale

// Figures of a host's machine as people read them: InabaKit's Amount.swift, with what Foundation formats there done here.

/**
 * A count of bytes in the units memory is counted in, 1024 to the next: "512 MB", "15.5 GB". Mirrors Amount.bytes,
 * which is ByteCountFormatter's memory style: no fraction for bytes and KB, one digit for MB, two from GB up.
 * A uint64 past Long's range arrives negative, and is the largest there is.
 */
fun bytes(n: Long, locale: Locale = Locale.getDefault()): String {
    var value = (if (n < 0) Long.MAX_VALUE else n).toDouble()
    var unit = 0
    while (value >= 1024 && unit < BYTE_UNITS.lastIndex) {
        value /= 1024
        unit++
    }
    val number = NumberFormat.getNumberInstance(locale).apply { maximumFractionDigits = minOf(maxOf(unit - 1, 0), 2) }
    return number.format(value) + " " + BYTE_UNITS[unit]
}

private val BYTE_UNITS = listOf("bytes", "KB", "MB", "GB", "TB", "PB", "EB")

/** How full, 0 to 1; null when the whole is not known (Amount.share). */
fun share(used: Long, total: Long): Double? = if (total == 0L) null else used.toDouble() / total.toDouble()

enum class UptimeUnit { DAYS, HOURS, MINUTES }

/**
 * How long a machine has been up, as its two largest units of days, hours and minutes: what Amount.uptime hands
 * Duration's formatter (maximumUnitCount 2). Under a minute it is no minutes.
 */
fun uptimeParts(seconds: Long): List<Pair<Long, UptimeUnit>> {
    val s = if (seconds < 0) Long.MAX_VALUE else seconds
    val parts = listOf(s / 86_400 to UptimeUnit.DAYS, s % 86_400 / 3_600 to UptimeUnit.HOURS, s % 3_600 / 60 to UptimeUnit.MINUTES)
    return parts.dropWhile { it.first == 0L }.take(2).filter { it.first != 0L }.ifEmpty { listOf(0L to UptimeUnit.MINUTES) }
}

/** How long a thread may sit quiet before the host archives it, in days, as the web offers; 0 never (HostSettingsView.archiveChoices). */
val ARCHIVE_DAYS = listOf(0, 1, 3, 7, 14, 30, 90)

/** The choices of days, with the one the host has: a value set elsewhere that is not one of them still shows. */
fun archiveChoices(current: Int): List<Int> = (ARCHIVE_DAYS + current).distinct().sorted()
