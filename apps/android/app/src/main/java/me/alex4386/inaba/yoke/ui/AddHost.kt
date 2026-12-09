package me.alex4386.inaba.yoke.ui

import android.content.Intent
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.FormatListNumbered
import androidx.compose.material.icons.outlined.Drafts
import androidx.compose.material.icons.outlined.Pin
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import me.alex4386.inaba.yoke.R

private const val RELEASES = "https://github.com/Alex4386/inaba/releases"
private const val MAC_APP = "https://github.com/Alex4386/inaba/releases/latest"

/**
 * How to add a host: the install script in one line for the server signed in to, the steps by hand a level down, and
 * joining a host from here too (AddHostView.swift).
 */
@Composable
internal fun AddHostScreen(server: String, onBack: () -> Unit, onManual: () -> Unit, onInvite: () -> Unit) {
    Setup(stringResource(R.string.add_a_host), onBack) {
        item { Header(stringResource(R.string.run_on_that_machine)) }
        item { CommandRow("curl -fsSL $server/install.sh | sh", ListItemDefaults.segmentedShapes(0, 2), stringResource(R.string.macos_and_linux)) }
        item { CommandRow("irm $server/install.ps1 | iex", ListItemDefaults.segmentedShapes(1, 2), "Windows") }
        item { Footer(stringResource(R.string.install_explain)) }
        item { EntryRow(stringResource(R.string.set_up_by_hand), Icons.Outlined.FormatListNumbered, onClick = onManual) }
        item { Footer(stringResource(R.string.set_up_by_hand_detail)) }
        item { EntryRow(stringResource(R.string.join_with_invite), Icons.Outlined.Drafts, onClick = onInvite) }
        item { Footer(stringResource(R.string.join_with_invite_detail)) }
    }
}

/** Adding a host step by step, where the install script does not go, and approving the machine from here (ManualSetupView). */
@Composable
internal fun ManualSetupScreen(server: String, onBack: () -> Unit, onCode: () -> Unit) {
    val context = LocalContext.current
    val browse = { url: String -> runCatching { CustomTabsIntent.Builder().build().launchUrl(context, url.toUri()) }; Unit }
    val one = ListItemDefaults.segmentedShapes(0, 1)
    Setup(stringResource(R.string.set_up_by_hand), onBack) {
        item { Header(stringResource(R.string.on_a_mac)) }
        item { EntryRow(stringResource(R.string.download_inaba_app), Icons.Outlined.Download) { browse(MAC_APP) } }
        item { Footer(stringResource(R.string.on_a_mac_detail)) }
        item { Header(stringResource(R.string.setup_download)) }
        item { EntryRow(stringResource(R.string.github_releases), Icons.AutoMirrored.Outlined.OpenInNew) { browse(RELEASES) } }
        item { Footer(stringResource(R.string.setup_download_detail)) }
        item { Header(stringResource(R.string.setup_run)) }
        item { CommandRow("inaba login --server $server", one) }
        item { Header(stringResource(R.string.setup_approve)) }
        item { EntryRow(stringResource(R.string.enter_the_code), Icons.Outlined.Pin, ListItemDefaults.segmentedShapes(0, 2), onCode) }
        item { CommandRow("inaba connect", ListItemDefaults.segmentedShapes(1, 2)) }
        item { Footer(stringResource(R.string.setup_approve_detail)) }
        item { Header(stringResource(R.string.setup_stay_up)) }
        item { CommandRow("inaba ezmode install", one) }
        item { Footer(stringResource(R.string.setup_stay_up_detail)) }
    }
}

/** A screen of grouped rows under headers, laid out as Settings is. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun Setup(title: String, onBack: () -> Unit, rows: LazyListScope.() -> Unit) {
    Screen(title, onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize().imePadding(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
            content = rows,
        )
    }
}

/** A row that leads somewhere: another screen, or a page in the browser. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun EntryRow(title: String, icon: ImageVector, shapes: ListItemShapes = ListItemDefaults.segmentedShapes(0, 1), onClick: () -> Unit) {
    SegmentedListItem(onClick = onClick, shapes = shapes, leadingContent = { Icon(icon, null) }) { Text(title) }
}

/** A command to run on the machine, to copy or send there, under the label of the systems it is for (CommandRow). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun CommandRow(command: String, shapes: ListItemShapes, label: String? = null) {
    val context = LocalContext.current
    val copy = rememberCopy()
    SegmentedListItem(
        shapes = shapes,
        overlineContent = label?.let { { Text(it) } },
        trailingContent = {
            Row {
                IconButton(onClick = { copy(command) }) { Icon(Icons.Outlined.ContentCopy, stringResource(R.string.copy)) }
                IconButton(onClick = {
                    runCatching { context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, command), null)) }
                }) { Icon(Icons.Outlined.Share, stringResource(R.string.share)) }
            }
        },
    ) { SelectionContainer { Text(command, fontFamily = FontFamily.Monospace) } }
}
