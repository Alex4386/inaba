package me.alex4386.inaba.yoke.ui

import androidx.core.net.toUri
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.res.stringResource
import android.content.ClipData
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.launch
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.mikepenz.markdown.compose.elements.MarkdownCodeBlock
import com.mikepenz.markdown.compose.elements.MarkdownCodeFence
import com.mikepenz.markdown.m3.Markdown
import com.mikepenz.markdown.m3.elements.MarkdownCheckBox
import com.mikepenz.markdown.m3.markdownTypography
import com.mikepenz.markdown.compose.components.markdownComponents
import com.mikepenz.markdown.model.rememberMarkdownState
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.R

/**
 * The agent's markdown, in Material 3's type and colors. Code is in a box with its language and Copy; links open in a
 * Custom Tab, as iOS opens them in Safari's view. Mermaid shows as code.
 */
@Composable
fun Markdown(text: String, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val links = remember(context) {
        object : UriHandler {
            override fun openUri(uri: String) {
                runCatching { CustomTabsIntent.Builder().build().launchUrl(context, uri.toUri()) }
            }
        }
    }
    // Parsed at once the first time, so a row comes in at its height and the list does not jump; streamed text after
    // keeps what was drawn while the rest is parsed.
    val state = rememberMarkdownState(text, retainState = true, immediate = true)
    val type = MaterialTheme.typography
    CompositionLocalProvider(LocalUriHandler provides links) {
        Markdown(
            markdownState = state,
            modifier = modifier.fillMaxWidth(),
            typography = markdownTypography(
                h1 = type.headlineSmall, h2 = type.titleLarge, h3 = type.titleMedium, h4 = type.titleSmall, h5 = type.titleSmall, h6 = type.titleSmall,
                text = type.bodyLarge, paragraph = type.bodyLarge, ordered = type.bodyLarge, bullet = type.bodyLarge, list = type.bodyLarge,
                code = type.bodySmall.copy(fontFamily = FontFamily.Monospace),
            ),
            components = markdownComponents(
                checkbox = { MarkdownCheckBox(it.content, it.node, it.typography.text) },
                codeFence = { MarkdownCodeFence(it.content, it.node, it.typography.code) { code, language, style -> CodeBox(code, language, style) } },
                codeBlock = { MarkdownCodeBlock(it.content, it.node, it.typography.code) { code, language, style -> CodeBox(code, language, style) } },
            ),
        )
    }
}

/** A block of code: its language and Copy above it, scrolled sideways rather than wrapped. */
@Composable
private fun CodeBox(code: String, language: String?, style: TextStyle) {
    val copy = rememberCopy()
    var copied by remember { mutableStateOf(false) }
    LaunchedEffect(copied) {
        if (copied) {
            delay(2000)
            copied = false
        }
    }
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        Column {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = 12.dp)) {
                Text(language.orEmpty(), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(Modifier.weight(1f))
                TextButton(onClick = {
                    copy(code)
                    copied = true
                }) {
                    Icon(Icons.Outlined.ContentCopy, null, Modifier.size(16.dp))
                    Spacer(Modifier.size(6.dp))
                    Text(stringResource(if (copied) R.string.copied else R.string.copy))
                }
            }
            Text(code, style = style, modifier = Modifier.horizontalScroll(rememberScrollState()).padding(start = 12.dp, end = 12.dp, bottom = 12.dp), softWrap = false)
        }
    }
}

/** Puts text on the clipboard, as Copy does. */
@Composable
fun rememberCopy(): (String) -> Unit {
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    return { text -> scope.launch { clipboard.setClipEntry(ClipEntry(ClipData.newPlainText(null, text))) } }
}
