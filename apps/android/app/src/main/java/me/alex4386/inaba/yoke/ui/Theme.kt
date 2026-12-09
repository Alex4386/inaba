package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.MaterialExpressiveTheme
import androidx.compose.material3.MotionScheme
import android.os.Build
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.expressiveLightColorScheme
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalContext

/** Material 3 Expressive, in the wallpaper's colors as the system's own apps are. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun YokeTheme(content: @Composable () -> Unit) {
    val context = LocalContext.current
    MaterialExpressiveTheme(
        colorScheme = when {
            // Before Android 12 there are no wallpaper colors: Material's own.
            Build.VERSION.SDK_INT < 31 -> if (isSystemInDarkTheme()) darkColorScheme() else expressiveLightColorScheme()
            isSystemInDarkTheme() -> dynamicDarkColorScheme(context)
            else -> dynamicLightColorScheme(context)
        },
        motionScheme = MotionScheme.expressive(),
        content = content,
    )
}
