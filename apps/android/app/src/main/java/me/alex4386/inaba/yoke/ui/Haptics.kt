package me.alex4386.inaba.yoke.ui

import android.content.Context
import android.media.AudioAttributes
import android.os.Build
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.VibrationEffect.Composition
import android.os.Vibrator
import android.os.VibratorManager
import android.provider.Settings
import android.view.HapticFeedbackConstants
import android.view.View
import me.alex4386.inaba.yoke.thread.Feel

/**
 * Plays what the open thread is felt as (Feel), as finely as the phone can: the vibrator's primitives where it has them
 * (Android 11 on, most Pixels and recent Galaxies), a swell of an envelope for a turn done where it can draw one (Android
 * 16), the predefined effects before that, and the view's own haptic constants on a phone with neither. Always as touch
 * feedback, so the system's touch feedback setting, its strength and its off switch, apply. As Haptics.swift.
 */
internal class Haptics(private val view: View) {
    private val vibrator = vibrator(view.context)

    companion object {
        /** The phone's vibrator; none on a tablet or a Chromebook without one, where Settings shows no Haptics. */
        fun vibrator(context: Context): Vibrator? = (
            if (Build.VERSION.SDK_INT >= 31) {
                context.getSystemService(VibratorManager::class.java)?.defaultVibrator
            } else {
                @Suppress("DEPRECATION")
                context.getSystemService(Vibrator::class.java)
            }
            )?.takeIf { it.hasVibrator() }
    }

    private fun has(vararg primitives: Int) = Build.VERSION.SDK_INT >= 30 && vibrator?.areAllPrimitivesSupported(*primitives) == true

    private fun hasEffect(effect: Int) = Build.VERSION.SDK_INT >= 29 &&
        // Android 10 cannot ask, and plays its nearest; from 11 an effect the hardware lacks is not tried.
        (Build.VERSION.SDK_INT < 30 || vibrator?.areAllEffectsSupported(effect) != Vibrator.VIBRATION_EFFECT_SUPPORT_NO)

    // Low tick, thud: Android 12 on.
    private val lowTick = Build.VERSION.SDK_INT >= 31 && has(Composition.PRIMITIVE_LOW_TICK)
    private val thud = Build.VERSION.SDK_INT >= 31 && has(Composition.PRIMITIVE_THUD)

    fun play(feel: Feel) {
        when (feel) {
            is Feel.Tick -> tick(feel.strength)
            Feel.Sent -> compose(listOf(Triple(Composition.PRIMITIVE_CLICK, 0.6f, 0))) ?: effect(VibrationEffect.EFFECT_CLICK) ?: perform(HapticFeedbackConstants.VIRTUAL_KEY)
            // A light then a firmer tap, as iOS's success.
            Feel.Done -> swell() ?: compose(listOf(Triple(Composition.PRIMITIVE_TICK, 0.5f, 0), Triple(Composition.PRIMITIVE_CLICK, 0.9f, 90)))
                ?: effect(VibrationEffect.EFFECT_CLICK) ?: perform(if (Build.VERSION.SDK_INT >= 30) HapticFeedbackConstants.CONFIRM else HapticFeedbackConstants.VIRTUAL_KEY)
            // A firm then a lighter tap, as iOS's warning.
            Feel.NeedsYou -> compose(listOf(Triple(Composition.PRIMITIVE_CLICK, 1f, 0), Triple(Composition.PRIMITIVE_CLICK, 0.5f, 140)))
                ?: effect(VibrationEffect.EFFECT_DOUBLE_CLICK) ?: perform(HapticFeedbackConstants.LONG_PRESS)
            // Three quick taps, the last heavy, as iOS's error.
            Feel.Failed -> compose(listOf(Triple(Composition.PRIMITIVE_CLICK, 0.8f, 0), Triple(Composition.PRIMITIVE_CLICK, 0.8f, 60), Triple(if (thud) Composition.PRIMITIVE_THUD else Composition.PRIMITIVE_CLICK, 1f, 60)))
                ?: effect(VibrationEffect.EFFECT_HEAVY_CLICK) ?: perform(if (Build.VERSION.SDK_INT >= 30) HapticFeedbackConstants.REJECT else HapticFeedbackConstants.LONG_PRESS)
        }
    }

    /** The answer's text coming in: a tick as light as the text was little, the low tick for the least where there is one. */
    private fun tick(strength: Float) {
        val primitive = if (lowTick && strength < 0.5f) Composition.PRIMITIVE_LOW_TICK else Composition.PRIMITIVE_TICK
        compose(listOf(Triple(primitive, strength, 0)))
            ?: perform(if (Build.VERSION.SDK_INT >= 34) HapticFeedbackConstants.SEGMENT_FREQUENT_TICK else -1)
            ?: effect(VibrationEffect.EFFECT_TICK)
            ?: perform(HapticFeedbackConstants.CLOCK_TICK)
    }

    /** Primitives in a row, each with its scale and its delay after the one before; null where they cannot be played. */
    private fun compose(steps: List<Triple<Int, Float, Int>>): Unit? {
        if (Build.VERSION.SDK_INT < 30 || !has(*steps.map { it.first }.toIntArray())) return null
        val c = VibrationEffect.startComposition()
        for ((p, scale, delay) in steps) c.addPrimitive(p, scale.coerceIn(0f, 1f), delay)
        return vibrate(c.compose())
    }

    /** A turn done as a short swell rather than taps, where the vibrator draws envelopes (Android 16); never needed. */
    private fun swell(): Unit? {
        if (Build.VERSION.SDK_INT < 36) return null
        val v = vibrator ?: return null
        if (!v.areEnvelopeEffectsSupported()) return null
        val info = v.envelopeEffectInfo
        // Each point at least as long as the hardware allows, and the whole within its longest.
        val step = maxOf(30L, info.minControlPointDurationMillis)
        if (info.maxSize < 3 || step * 3 > info.maxDurationMillis || step > info.maxControlPointDurationMillis) return null
        val effect = runCatching {
            VibrationEffect.BasicEnvelopeBuilder().setInitialSharpness(0.3f)
                .addControlPoint(0.5f, 0.4f, step)
                .addControlPoint(0.9f, 0.7f, step)
                .addControlPoint(0f, 0.7f, step)
                .build()
        }.getOrNull() ?: return null
        return vibrate(effect)
    }

    private fun effect(id: Int): Unit? = if (hasEffect(id)) vibrate(VibrationEffect.createPredefined(id)) else null

    /** The view's own, which the system's touch feedback setting governs by itself; -1 for none on this Android. */
    private fun perform(constant: Int): Unit? = if (constant >= 0 && view.performHapticFeedback(constant)) Unit else null

    private fun vibrate(effect: VibrationEffect): Unit? {
        val v = vibrator ?: return null
        if (Build.VERSION.SDK_INT >= 33) {
            v.vibrate(effect, VibrationAttributes.createForUsage(VibrationAttributes.USAGE_TOUCH))
        } else {
            // Before 13 the vibrator does not ask the touch feedback setting itself: here it is asked.
            if (Settings.System.getInt(view.context.contentResolver, Settings.System.HAPTIC_FEEDBACK_ENABLED, 1) == 0) return Unit
            @Suppress("DEPRECATION")
            v.vibrate(effect, AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ASSISTANCE_SONIFICATION).setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build())
        }
        return Unit
    }
}
