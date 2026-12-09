package me.alex4386.inaba.yoke.ui

import androidx.core.net.toUri
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.runtime.rememberUpdatedState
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
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.mikepenz.markdown.compose.elements.MarkdownCodeBlock
import com.mikepenz.markdown.annotator.annotatorSettings
import com.mikepenz.markdown.annotator.buildMarkdownAnnotatedString
import com.mikepenz.markdown.compose.components.MarkdownComponent
import com.mikepenz.markdown.compose.elements.MarkdownCodeFence
import com.mikepenz.markdown.compose.elements.MarkdownText
import com.mikepenz.markdown.m3.Markdown
import com.mikepenz.markdown.m3.elements.MarkdownCheckBox
import com.mikepenz.markdown.m3.markdownTypography
import com.mikepenz.markdown.compose.components.markdownComponents
import com.mikepenz.markdown.model.rememberMarkdownState
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.Highlight
import me.alex4386.inaba.yoke.thread.ThreadText
import org.intellij.markdown.IElementType
import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.ast.findChildOfType

/** What find in the conversation looks for, marked wherever it is drawn (MarkdownText.swift's findQuery). */
internal val LocalFind = compositionLocalOf { "" }

private val Found = Color.Yellow.copy(alpha = 0.45f)

/** Text with what is being found marked. */
internal fun marked(text: AnnotatedString, find: String): AnnotatedString {
    val ranges = ThreadText.matches(find.trim(), text.text)
    if (ranges.isEmpty()) return text
    return buildAnnotatedString {
        append(text)
        ranges.forEach { addStyle(SpanStyle(background = Found), it.first, it.last + 1) }
    }
}

/** Plain text with what is being found marked. */
@Composable
internal fun plain(text: String): AnnotatedString {
    val find = LocalFind.current
    return remember(text, find) { marked(AnnotatedString(text), find) }
}

/**
 * The agent's markdown, in Material 3's type and colors. Code is in a box with its language and Copy; links open in a
 * Custom Tab, as iOS opens them in Safari's view. Mermaid shows as code.
 */
@Composable
fun Markdown(text: String, modifier: Modifier = Modifier, onLink: ((String) -> Boolean)? = null) {
    val context = LocalContext.current
    // A link the screen takes itself, as one to a file beside the file shown, opens no browser.
    val taken by rememberUpdatedState(onLink)
    val links = remember(context) {
        object : UriHandler {
            override fun openUri(uri: String) {
                if (taken?.invoke(uri) == true) return
                runCatching { CustomTabsIntent.Builder().build().launchUrl(context, uri.toUri()) }
            }
        }
    }
    // Parsed at once the first time, so a row comes in at its height and the list does not jump; streamed text after
    // keeps what was drawn while the rest is parsed.
    val state = rememberMarkdownState(text, retainState = true, immediate = true)
    val type = MaterialTheme.typography
    val finding = LocalFind.current.isNotBlank()
    // Paragraphs and headings are drawn here only while something is looked for, to mark it; otherwise the library's own.
    // shortcut: what is found inside a table's cells is counted but not marked, as the library draws those whole.
    val found: (TextStyle, IElementType?) -> MarkdownComponent? = { style, child -> if (finding) ({ Marked(it.content, it.node.let { n -> child?.let(n::findChildOfType) ?: n }, style) }) else null }
    val standard = markdownComponents()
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
                paragraph = found(type.bodyLarge, null) ?: standard.paragraph,
                heading1 = found(type.headlineSmall, MarkdownTokenTypes.ATX_CONTENT) ?: standard.heading1,
                heading2 = found(type.titleLarge, MarkdownTokenTypes.ATX_CONTENT) ?: standard.heading2,
                heading3 = found(type.titleMedium, MarkdownTokenTypes.ATX_CONTENT) ?: standard.heading3,
                heading4 = found(type.titleSmall, MarkdownTokenTypes.ATX_CONTENT) ?: standard.heading4,
                heading5 = found(type.titleSmall, MarkdownTokenTypes.ATX_CONTENT) ?: standard.heading5,
                heading6 = found(type.titleSmall, MarkdownTokenTypes.ATX_CONTENT) ?: standard.heading6,
            ),
        )
    }
}

/** A paragraph or heading as the library draws it, with what is being found marked. */
@Composable
private fun Marked(content: String, node: org.intellij.markdown.ast.ASTNode, style: TextStyle) {
    val find = LocalFind.current
    val settings = annotatorSettings()
    val text = remember(content, node, style, find) {
        marked(
            buildAnnotatedString {
                pushStyle(style.toSpanStyle())
                buildMarkdownAnnotatedString(content, node, settings)
                pop()
            },
            find,
        )
    }
    MarkdownText(text, node, style = style)
}

/** GitHub's colours for code, light and dark, as the web's shiki and the iPhone app's highlight.js draw it. */
internal fun codeColor(kind: Highlight.Kind, dark: Boolean): Color = Color(
    when (kind) {
        Highlight.Kind.Keyword -> if (dark) 0xFFFF7B72 else 0xFFD73A49
        Highlight.Kind.String -> if (dark) 0xFFA5D6FF else 0xFF032F62
        Highlight.Kind.Comment -> if (dark) 0xFF8B949E else 0xFF6A737D
        Highlight.Kind.Literal -> if (dark) 0xFF79C0FF else 0xFF005CC5
        Highlight.Kind.Title -> if (dark) 0xFFD2A8FF else 0xFF6F42C1
        Highlight.Kind.Tag, Highlight.Kind.Addition -> if (dark) 0xFF7EE787 else 0xFF22863A
        Highlight.Kind.Deletion -> if (dark) 0xFFFFA198 else 0xFFB31D28
    },
)

/** Code coloured by its language; plain when the language is not known, or the code is longer than the limit. */
internal fun coloured(code: String, language: String?, dark: Boolean, limit: Int = Highlight.LIMIT): AnnotatedString {
    val spans = Highlight.spans(code, language.orEmpty(), limit) ?: return AnnotatedString(code)
    return buildAnnotatedString {
        append(code)
        spans.forEach { addStyle(SpanStyle(color = codeColor(it.kind, dark)), it.start, it.end) }
    }
}

/**
 * A block of code: its language and Copy above it, coloured by its language, scrolled sideways rather than wrapped,
 * and selectable (CodeBlock in MarkdownText.swift).
 */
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
    val dark = MaterialTheme.colorScheme.surface.luminance() < 0.5f
    val find = LocalFind.current
    val text = remember(code, language, dark, find) { marked(coloured(code, language, dark), find) }
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        // Code reads left to right whatever the language around it.
        CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
            Column {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = 12.dp)) {
                    Text(language.orEmpty(), style = MaterialTheme.typography.labelMedium.copy(fontFamily = FontFamily.Monospace), color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.weight(1f))
                    TextButton(onClick = {
                        copy(code)
                        copied = true
                    }) {
                        Icon(if (copied) Icons.Outlined.Check else Icons.Outlined.ContentCopy, null, Modifier.size(16.dp))
                        Spacer(Modifier.size(6.dp))
                        Text(stringResource(if (copied) R.string.copied else R.string.copy))
                    }
                }
                HorizontalDivider()
                SelectionContainer {
                    Text(text, style = style, modifier = Modifier.horizontalScroll(rememberScrollState()).padding(12.dp), softWrap = false)
                }
            }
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
