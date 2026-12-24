package me.alex4386.inaba.yoke.ui

import android.content.ClipData
import android.graphics.BitmapFactory
import android.graphics.drawable.Drawable
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusTarget
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.input.TransformedText
import androidx.compose.ui.text.input.VisualTransformation
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filterNotNull
import android.content.Context
import android.content.Intent
import android.text.format.Formatter
import android.webkit.MimeTypeMap
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.InsertDriveFile
import androidx.compose.material.icons.outlined.AudioFile
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.FilterList
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.NoteAdd
import androidx.compose.material.icons.outlined.PictureAsPdf
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.SearchOff
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.TableChart
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material.icons.filled.Folder as FolderFilled
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.zIndex
import androidx.core.content.FileProvider
import androidx.lifecycle.viewmodel.compose.viewModel
import com.connectrpc.Code
import com.connectrpc.ConnectException
import inaba.v1.Files
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.FileText
import me.alex4386.inaba.yoke.thread.Highlight
import me.alex4386.inaba.yoke.thread.ThreadFiles
import java.io.File

// A thread's folder: browse, search, view and edit files. More › Files, over the conversation as the changes are.
// Inaba Yoke's Files/FilesView.swift, FileSearch.swift, FileView.swift and FilePreviews.swift; a navigation stack and
// sheets there, pages kept by ThreadFiles and dialogs here.

/** Code as the viewer and the editor draw it: every line the same height, so the line numbers stay beside their lines. */
private val CodeStyle = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 13.sp, lineHeight = 18.sp)

/** What kind of file a name says it is, for another app to open or take it. */
private fun mimeOf(name: String, said: String = ""): String =
    MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase()) ?: said.substringBefore(';').trim().ifEmpty { "*/*" }

private fun iconOf(name: String): ImageVector = mimeOf(name).let {
    when {
        it.startsWith("image/") -> Icons.Outlined.Image
        it.startsWith("video/") -> Icons.Outlined.Movie
        it.startsWith("audio/") -> Icons.Outlined.AudioFile
        it == "application/pdf" -> Icons.Outlined.PictureAsPdf
        it == "*/*" || it.startsWith("text/") -> Icons.Outlined.Description
        else -> Icons.AutoMirrored.Outlined.InsertDriveFile
    }
}

/** The largest picture, PDF, video or sound fetched to be shown here; a larger one is for another app, as the rest is. */
private const val SHOWN_MAX = 32L shl 20

/** Where a file of the folder is kept here while another app is lent it. */
private fun lent(context: Context, path: String) = File(context.cacheDir, "shared/${path.substringAfterLast('/')}")

/** Hands a file kept here to another app: to open it, or to the share sheet to save or send. */
private fun hand(context: Context, file: File, mime: String, view: Boolean) {
    val uri = FileProvider.getUriForFile(context, context.fileAuthority, file)
    val intent = if (view) Intent(Intent.ACTION_VIEW).setDataAndType(uri, mime) else Intent(Intent.ACTION_SEND).setType(mime).putExtra(Intent.EXTRA_STREAM, uri)
    intent.clipData = ClipData.newRawUri(null, uri)
    intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    context.startActivity(if (view) intent else Intent.createChooser(intent, null))
}

@Composable
internal fun FilesScreen(app: YokeApp, vm: Conversation, link: Panel.File? = null, onLinked: () -> Unit = {}, onClose: () -> Unit) {
    val files = viewModel(key = "files") { ThreadFiles(app.inaba.value!!, vm.hostId, threadId = vm.threadId) }
    // A file an answer links to opens over where the person was.
    LaunchedEffect(link) {
        link?.let {
            onLinked()
            if (it.link.folder) files.openFolder(it.link.path) else files.open(it.link.path, it.link.line.takeIf { n -> n > 0 })
        }
    }
    // Watching a thread someone else drives: files are read, not changed.
    FilePages(files, vm.watching, onClose)
}

/** A project's own folder, from its new thread. */
@Composable
internal fun ProjectFilesScreen(inaba: Inaba, hostId: String, projectId: String, onClose: () -> Unit) =
    FilePages(viewModel(key = "files $projectId") { ThreadFiles(inaba, hostId, projectId = projectId) }, readOnly = false, onClose)

/** The page of the folder gone to, over the ones before it. */
@Composable
private fun FilePages(files: ThreadFiles, readOnly: Boolean, onClose: () -> Unit) {
    // Each page keeps its place in its list while another is over it.
    val holder = rememberSaveableStateHolder()
    // The composer under this screen lets go of the keyboard.
    val focus = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) {
        focus.clearFocus()
        keyboard?.hide()
    }
    val back = { if (!files.back()) onClose() }
    BackHandler(onBack = back)
    val page = files.stack.last()
    holder.SaveableStateProvider("${files.stack.size} ${page.path}") {
        if (page.file) FileScreen(files, page, readOnly, back) else FolderScreen(files, page.path, readOnly, back)
    }
}

/** A file or folder being named: a new one, or one renamed. */
private class Naming(val title: Int, val confirm: Int, val initial: String, val done: suspend (String) -> Unit)

/** One folder of the thread's folder: its folders, then its files. The top one also lists the files opened lately, and searches (FolderView). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun FolderScreen(files: ThreadFiles, path: String, readOnly: Boolean, onBack: () -> Unit) {
    val context = LocalContext.current
    val coroutines = rememberCoroutineScope()
    val copy = rememberCopy()
    val entries = files.folders[path]
    var error by remember { mutableStateOf("") }
    var refreshing by remember { mutableStateOf(false) }
    var naming by remember { mutableStateOf<Naming?>(null) }
    var deleting by remember { mutableStateOf<ThreadFiles.Page?>(null) }
    val root = path.isEmpty()
    val searching = root && files.searching

    suspend fun load() = attempt({ error = it }) {
        files.list(path)
        error = ""
    }
    // One already there, or any failure, shows below the list.
    fun act(block: suspend () -> Unit) {
        coroutines.launch { attempt({ error = it }, block) }
    }
    // Read again each time it shows, so coming back to it does not leave it stale.
    LaunchedEffect(path) { load() }

    fun create(parent: String, folder: Boolean) {
        naming = Naming(if (folder) R.string.new_folder else R.string.new_file, R.string.create, "") { name ->
            val made = if (parent.isEmpty()) name else "$parent/$name"
            files.create(made, folder)
            load()
            // A file just made is opened, as VS Code does.
            if (!folder) files.open(made)
        }
    }

    // A row's menu and the toolbar's, as VS Code's file tree has: making a file or folder in a folder, reading this one again, copying a path.
    @Composable
    fun Actions(folder: String, copied: String?, dismiss: () -> Unit) {
        if (!readOnly) {
            Item(stringResource(R.string.new_file_ellipsis), Icons.Outlined.NoteAdd) { dismiss(); create(folder, false) }
            Item(stringResource(R.string.new_folder_ellipsis), Icons.Outlined.CreateNewFolder) { dismiss(); create(folder, true) }
        }
        Item(stringResource(R.string.refresh), Icons.Outlined.Refresh) { dismiss(); act { load() } }
        if (copied != null) Item(stringResource(R.string.copy_path), Icons.Outlined.ContentCopy) { dismiss(); copy(copied) }
    }

    val closeSearch = {
        files.searching = false
        files.query = ""
    }
    BackHandler(searching, closeSearch)
    // A keyboard's Search in Files, Ctrl-Shift-F where the iPhone has Command-Shift-F (FilesView); the top folder's, where search is.
    val keys = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { keys.requestFocus() } }
    Scaffold(
        modifier = Modifier.onPreviewKeyEvent { e ->
            if (!root || !e.isShortcut(Key.F, shift = true)) return@onPreviewKeyEvent false
            files.searching = true
            true
        }.focusRequester(keys).focusTarget(),
        topBar = {
            if (searching) Column {
                TopAppBar(
                    title = { BarField(files.query, { files.query = it }, stringResource(R.string.search_in_files)) },
                    navigationIcon = { IconButton(onClick = closeSearch) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                    // What they choose is how lines are matched; names are matched one way.
                    actions = { if (files.scope != ThreadFiles.Scope.Names) SearchOptions(files) },
                )
                SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 8.dp)) {
                    val scopes = listOf(ThreadFiles.Scope.All to R.string.scope_all, ThreadFiles.Scope.Names to R.string.scope_names, ThreadFiles.Scope.Contents to R.string.scope_contents)
                    scopes.forEachIndexed { i, (scope, label) ->
                        SegmentedButton(files.scope == scope, { files.scope = scope }, SegmentedButtonDefaults.itemShape(i, scopes.size)) { Text(stringResource(label)) }
                    }
                }
            } else TopAppBar(
                title = { Text(if (root) stringResource(R.string.files) else path.substringAfterLast('/'), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                navigationIcon = { IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = {
                    if (root) IconButton(onClick = { files.searching = true }) { Icon(Icons.Outlined.Search, stringResource(R.string.search_in_files)) }
                    var open by remember { mutableStateOf(false) }
                    Box {
                        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
                        DropdownMenu(open, { open = false }) {
                            Actions(path, path.ifEmpty { null }) { open = false }
                            // Deleting the folder on screen, as an open file's menu deletes the file; the top of the thread's folder is not one to delete.
                            if (!readOnly && !root) {
                                HorizontalDivider()
                                Item(stringResource(R.string.delete_ellipsis), Icons.Outlined.Delete, danger = true) {
                                    open = false
                                    deleting = ThreadFiles.Page(path, file = false)
                                }
                            }
                        }
                    }
                },
            )
        },
    ) { padding ->
        Box(Modifier.padding(padding).fillMaxSize().imePadding()) {
            if (searching && files.query.isNotBlank()) SearchResults(files) else PullToRefreshBox(
                isRefreshing = refreshing,
                onRefresh = {
                    coroutines.launch {
                        refreshing = true
                        try {
                            load()
                        } finally {
                            refreshing = false
                        }
                    }
                },
                modifier = Modifier.fillMaxSize(),
            ) {
                LazyColumn(Modifier.fillMaxSize(), state = rememberLazyListState()) {
                    if (root && files.recents.isNotEmpty()) {
                        item(key = "/recent") { Header(stringResource(R.string.recent)) }
                        items(files.recents, key = { "/recent/$it" }) { p ->
                            FileRow(Icons.Outlined.History, p, head = true, onClick = { files.open(p) }) { dismiss ->
                                Item(stringResource(R.string.copy_path), Icons.Outlined.ContentCopy) { dismiss(); copy(p) }
                            }
                        }
                        item(key = "/files") { Header(stringResource(R.string.files)) }
                    }
                    items(entries.orEmpty(), key = { it.name }) { e ->
                        val full = if (root) e.name else "$path/${e.name}"
                        FileRow(
                            if (e.folder) Icons.Filled.FolderFilled else iconOf(e.name), e.name,
                            tint = if (e.folder) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                            size = if (e.folder) null else Formatter.formatShortFileSize(context, e.size),
                            onClick = { if (e.folder) files.openFolder(full) else files.open(full) },
                        ) { dismiss ->
                            Actions(if (e.folder) full else path, full, dismiss)
                            if (!e.folder) {
                                // The whole file, to save or send from here.
                                Item(stringResource(R.string.share), Icons.Outlined.Share) {
                                    dismiss()
                                    act {
                                        val to = lent(context, full)
                                        files.download(full, to)
                                        hand(context, to, mimeOf(e.name), view = false)
                                    }
                                }
                            }
                            if (!readOnly) {
                                HorizontalDivider()
                                Item(stringResource(R.string.rename_ellipsis), Icons.Outlined.Edit) {
                                    dismiss()
                                    // Never over another; a name already there is the host's to refuse.
                                    naming = Naming(R.string.rename, R.string.rename, e.name) { name ->
                                        if (name != e.name) {
                                            files.rename(full, if (root) name else "$path/$name")
                                            load()
                                        }
                                    }
                                }
                                Item(stringResource(R.string.delete_ellipsis), Icons.Outlined.Delete, danger = true) {
                                    dismiss()
                                    deleting = ThreadFiles.Page(full, file = !e.folder)
                                }
                            }
                        }
                    }
                    item(key = "/state") {
                        when {
                            entries?.isEmpty() == true -> Unavailable(Icons.Outlined.Folder, stringResource(R.string.empty_folder))
                            entries == null && error.isNotEmpty() -> Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.cant_open_the_folder), error) {
                                Button(onClick = { act { load() } }) { Text(stringResource(R.string.try_again)) }
                            }
                            entries == null -> Box(Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) { LoadingIndicator() }
                        }
                    }
                }
            }
            if (entries != null && error.isNotEmpty()) ProblemBanner(error, Modifier.align(Alignment.BottomCenter))
        }
    }
    naming?.let { n -> NameDialog(n, { naming = null }) { name -> act { n.done(name) } } }
    deleting?.let { d ->
        DeleteDialog(files, d, coroutines, { deleting = null }) { failed ->
            // The folder on screen is gone: back to the one it was in.
            if (failed != null) error = failed else if (d.path == path) onBack() else load()
        }
    }
}

/**
 * How lines are matched: its symbol is tinted while any is on, as a filter that is on (FilesView's Search Options), and
 * dotted and said to be which, for whoever does not see the tint.
 */
@Composable
private fun SearchOptions(files: ThreadFiles) {
    val options = listOf(
        stringResource(R.string.match_case) to files.caseSensitive,
        stringResource(R.string.match_whole_word) to files.wholeWord,
        stringResource(R.string.use_regex) to files.regex,
    )
    Options(stringResource(R.string.search_options), options) { i ->
        when (i) {
            0 -> files.caseSensitive = !files.caseSensitive
            1 -> files.wholeWord = !files.wholeWord
            else -> files.regex = !files.regex
        }
    }
}

/** A menu of options each on or off, behind a filter's symbol tinted and dotted while any is on; onToggle gets which. */
@Composable
private fun Options(label: String, options: List<Pair<String, Boolean>>, onToggle: (Int) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val any = options.any { it.second }
    val on = options.filter { it.second }.joinToString(", ") { it.first }
    Box {
        IconButton(onClick = { open = true }, modifier = Modifier.semantics { if (on.isNotEmpty()) stateDescription = on }) {
            BadgedBox(badge = { if (any) Badge() }) {
                Icon(Icons.Outlined.FilterList, label, tint = if (any) MaterialTheme.colorScheme.primary else LocalContentColor.current)
            }
        }
        DropdownMenu(open, { open = false }) {
            options.forEachIndexed { i, (name, checked) -> Checked(name, checked) { onToggle(i) } }
        }
    }
}

/** What is under a tap, and under a long press its menu, as a row of the iPhone's lists has its context menu. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Held(onClick: () -> Unit, menu: @Composable ColumnScope.(dismiss: () -> Unit) -> Unit, content: @Composable () -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxWidth().combinedClickable(onLongClickLabel = stringResource(R.string.more), onLongClick = { open = true }, onClick = onClick)) {
        content()
        DropdownMenu(open, { open = false }) { menu { open = false } }
    }
}

/** A file or folder in a list: its symbol, its name or path (a path cut at its head, so the name shows), and a file's size. */
@Composable
private fun FileRow(
    icon: ImageVector, name: String, tint: Color = MaterialTheme.colorScheme.onSurfaceVariant, head: Boolean = false, size: String? = null,
    onClick: () -> Unit, menu: @Composable ColumnScope.(dismiss: () -> Unit) -> Unit,
) {
    Held(onClick, menu) {
        ListItem(
            headlineContent = { Text(name, maxLines = 1, overflow = if (head) TextOverflow.StartEllipsis else TextOverflow.Ellipsis) },
            leadingContent = { Icon(icon, null, tint = tint) },
            trailingContent = size?.let { { Text(it) } },
            colors = ListItemDefaults.colors(containerColor = Color.Transparent),
        )
    }
}

/** Asks for a name, for a new file or folder or one renamed; one left empty is not given. */
@Composable
private fun NameDialog(naming: Naming, onDismiss: () -> Unit, onName: (String) -> Unit) {
    var name by remember { mutableStateOf(naming.initial) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(naming.title)) },
        text = {
            OutlinedTextField(
                name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.name)) },
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
            )
        },
        confirmButton = {
            TextButton(enabled = name.isNotBlank(), onClick = {
                onDismiss()
                onName(name.trim())
            }) { Text(stringResource(naming.confirm)) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

/**
 * Asks before deleting a file or folder for good, naming it, then deletes it; done gets why it could not be, or null
 * once it is gone (deleteConfirmation). The delete runs in the screen's scope, as the dialog is gone by then.
 */
@Composable
private fun DeleteDialog(files: ThreadFiles, entry: ThreadFiles.Page, scope: CoroutineScope, onDismiss: () -> Unit, done: suspend (String?) -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.delete_title, entry.path.substringAfterLast('/'))) },
        text = { Text(stringResource(if (entry.file) R.string.delete_file_detail else R.string.delete_folder_detail)) },
        confirmButton = {
            TextButton(onClick = {
                onDismiss()
                scope.launch {
                    var failed: String? = null
                    attempt({ failed = it }) { files.delete(entry.path) }
                    done(failed)
                }
            }) { Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

/** Files by name and lines by content, each shown as its call answers (FileSearchResults). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun SearchResults(files: ThreadFiles) {
    val copy = rememberCopy()
    LaunchedEffect(files.query, files.scope, files.caseSensitive, files.wholeWord, files.regex) { files.search() }
    val found = files.found
    val names = found?.names
    val matches = found?.matches
    val error = found?.error.orEmpty()
    val any = names?.isEmpty() == false || matches?.isEmpty() == false
    // The host sends lines in path order, so each file's lines are together.
    val byFile = remember(matches) {
        val out = ArrayList<Pair<String, ArrayList<Files.GrepFilesResponse.Match>>>()
        for (m in matches.orEmpty()) {
            if (out.lastOrNull()?.first == m.path) out.last().second.add(m) else out.add(m.path to arrayListOf(m))
        }
        out
    }
    val menu: @Composable ColumnScope.(String, () -> Unit) -> Unit = { path, dismiss ->
        Item(stringResource(R.string.copy_path), Icons.Outlined.ContentCopy) { dismiss(); copy(path) }
    }
    LazyColumn(Modifier.fillMaxSize(), state = rememberLazyListState()) {
        // A failed half (a bad regular expression) is said above what the other found.
        if (error.isNotEmpty() && any) item(key = "/error") {
            Row(Modifier.padding(horizontal = 16.dp, vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Outlined.WarningAmber, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (!names.isNullOrEmpty()) {
            item(key = "/names") { Header(stringResource(R.string.files)) }
            items(names, key = { "/name/$it" }) { p -> FileRow(iconOf(p), p, head = true, onClick = { files.open(p) }) { dismiss -> menu(p, dismiss) } }
        }
        for ((path, lines) in byFile) {
            item(key = "/in/$path") {
                Text(
                    path, maxLines = 1, overflow = TextOverflow.StartEllipsis, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 20.dp, bottom = 4.dp),
                )
            }
            items(lines) { m -> Held({ files.open(path, m.line) }, { dismiss -> menu(path, dismiss) }) { MatchRow(m) } }
        }
        if (found?.truncated == true) item(key = "/truncated") {
            Text(stringResource(R.string.search_truncated), Modifier.padding(16.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        item(key = "/state") {
            val scope = found?.key?.get(1)
            when {
                error.isNotEmpty() && !any -> Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.cant_search), error)
                !any && (names != null || scope == ThreadFiles.Scope.Contents) && (matches != null || scope == ThreadFiles.Scope.Names) ->
                    Unavailable(Icons.Outlined.SearchOff, stringResource(R.string.no_results, files.query.trim()))
                names == null && matches == null -> Box(Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) { LoadingIndicator() }
            }
        }
    }
}

/** A line that matched: its number, and the line with the match marked (MatchRow). */
@Composable
private fun MatchRow(match: Files.GrepFilesResponse.Match) {
    val marked = remember(match) {
        // The match is in UTF-16 units, as the host counts and as a String here does.
        val start = match.matchStart.coerceIn(0, match.text.length)
        val end = match.matchEnd.coerceIn(start, match.text.length)
        buildAnnotatedString {
            append(match.text)
            addStyle(SpanStyle(background = Color.Yellow.copy(alpha = 0.4f), fontWeight = FontWeight.Bold), start, end)
        }
    }
    val said = stringResource(R.string.line_context, match.line, match.text)
    CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp).clearAndSetSemantics { contentDescription = said }, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(match.line.toString(), style = CodeStyle, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(marked, style = CodeStyle, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
    }
}

/**
 * A file of the thread's folder, read first: text with line numbers, Markdown and tables rendered, a picture to zoom,
 * anything else for another app. Edit opens the text to change and save; a save the file changed under (the agent
 * edited it meanwhile) is refused, and the file can be read again (FileView).
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun FileScreen(files: ThreadFiles, page: ThreadFiles.Page, watching: Boolean, onBack: () -> Unit) {
    val path = page.path
    val name = path.substringAfterLast('/')
    val context = LocalContext.current
    val coroutines = rememberCoroutineScope()
    val copy = rememberCopy()
    var file by remember { mutableStateOf<Files.ReadFileResponse?>(null) }
    // Outside the thread's folder, as the host says, files are only viewed.
    val readOnly = watching || file?.outside == true
    var error by remember { mutableStateOf("") }
    // The text as last read or saved, the version it is at, and what the editor holds while editing: with the thread's
    // screen, so a rotation in the middle of an edit comes back to it.
    val edit = remember(page) { files.edit(page) }
    var text by edit::text
    var version by edit::version
    var draft by edit::draft
    var saving by remember { mutableStateOf(false) }
    var stale by edit::stale
    // A search result is a line of the source.
    var source by remember { mutableStateOf(page.line != null) }
    var discarding by rememberSaveable { mutableStateOf(false) }
    var reloading by rememberSaveable { mutableStateOf(false) }
    var saveError by rememberSaveable { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf(false) }
    var finding by remember { mutableStateOf(false) }
    var find by remember { mutableStateOf("") }
    var findIndex by remember { mutableIntStateOf(0) }
    var findTotal by remember { mutableIntStateOf(0) }
    var image by remember { mutableStateOf<ImageBitmap?>(null) }
    // A picture that moves, and what else shows in the page with all of it here (FilePreviews.kt).
    var moving by remember { mutableStateOf<Drawable?>(null) }
    var media by remember { mutableStateOf<Media?>(null) }
    // A picture's size in pixels, for under it; and whether a binary file is shown as text anyway (Open Anyway), read-only.
    var pixels by remember { mutableStateOf<Pair<Int, Int>?>(null) }
    var forced by remember { mutableStateOf(false) }
    // Find's options, and what Replace puts in while editing (the system's find bar on the iPhone).
    var matchCase by remember { mutableStateOf(false) }
    var wholeWord by remember { mutableStateOf(false) }
    var replacement by remember { mutableStateOf("") }
    // The viewer's place, kept while editing so Cancel comes back to where the editor was; the line the editor starts
    // at, and the one its cursor starts on: one view reads and edits on the iPhone, so Edit keeps the place there.
    val list = rememberSaveable(saver = LazyListState.Saver) { LazyListState() }
    var centred by rememberSaveable { mutableStateOf(false) }
    var editAt by rememberSaveable { mutableStateOf(0 to 0) }
    var editTop by rememberSaveable { mutableIntStateOf(0) }
    // Whether all of what is not text is here yet (in `shared`), and whether it is on its way.
    var whole by remember { mutableStateOf(false) }
    var fetching by remember { mutableStateOf(false) }
    val preview = remember(path) { FileText.preview(path) }
    // Whether the text shows as code, rather than a preview, a picture or nothing.
    val code = text != null && (preview == null || source || draft != null)
    val dirty = draft != null && draft != text
    // This file's bytes, for another app: what is not text as soon as it is read, text when it is shared.
    val shared = remember(path) { lent(context, path) }

    // Read while an edit is held (the screen made again by a rotation), what was typed stays, over the text and version it
    // was typed over, so a save still tells a file that changed since; `discard` is Reload, which gives it up.
    suspend fun load(discard: Boolean = false) = attempt({ error = it }) {
        val f = files.read(path)
        val mime = f.mimeType
        val isText = mime.startsWith("text/") || listOf("json", "xml", "javascript", "yaml", "toml").any { it in mime }
        var picture: ImageBitmap? = null
        var moves: Drawable? = null
        var bounds: Pair<Int, Int>? = null
        var here = false
        val kind = if (isText) null else mediaOf(mime, mimeOf(name))
        if (!isText) {
            // ReadFile stops at 1 MiB, where a picture or a PDF would show broken: the rest of one comes by the raw route.
            // Anything larger, a long video or an archive of gigabytes, is not fetched to be looked at: Open and Share ask for it.
            val shows = kind != null && f.size <= SHOWN_MAX
            if (!f.truncated) withContext(Dispatchers.IO) {
                shared.parentFile?.mkdirs()
                shared.writeBytes(f.data.toByteArray())
            } else if (shows) files.download(path, shared)
            here = !f.truncated || shows
            if (shows && kind == Media.Picture) {
                moves = withContext(Dispatchers.IO) { animated(shared, mimeOf(name, mime)) }
                if (moves == null) picture = withContext(Dispatchers.Default) { decodeImage(shared.readBytes(), 2048)?.asImageBitmap() }
                bounds = withContext(Dispatchers.IO) {
                    BitmapFactory.Options().apply { inJustDecodeBounds = true }.also { BitmapFactory.decodeFile(shared.path, it) }
                        .takeIf { it.outWidth > 0 && it.outHeight > 0 }?.let { it.outWidth to it.outHeight }
                }
            }
        }
        image = picture
        moving = moves
        pixels = bounds
        media = if (here && kind != null && kind != Media.Picture && f.size <= SHOWN_MAX) kind else null
        whole = here
        file = f
        error = ""
        if (discard || draft == null) {
            text = if (isText) f.data.toStringUtf8() else null
            forced = false
            version = f.version
            stale = false
            draft = null
        }
    }
    LaunchedEffect(path) { load() }

    // What is not text, all of it here, fetched now when opening the file left it on the host.
    suspend fun fetch() {
        if (whole) return
        fetching = true
        try {
            files.download(path, shared)
            whole = true
        } finally {
            fetching = false
        }
    }

    fun save() {
        val saved = draft ?: return
        if (!dirty || saving) return
        saving = true
        coroutines.launch {
            try {
                version = files.write(path, saved, version)
                text = saved
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if ((e as? ConnectException)?.code == Code.ABORTED) stale = true else saveError = Problem.describe(e)
            } finally {
                saving = false
            }
        }
    }

    // The file as it is on the host now, to save or send; a text cut at 1 MiB comes whole by the raw route.
    fun share() {
        val f = file ?: return
        val shown = text
        coroutines.launch {
            attempt({ problem = it }) {
                // A binary file opened as text is shared as its bytes, not as what was decoded of them.
                if (shown == null || forced) fetch()
                else if (f.truncated) files.download(path, shared)
                else withContext(Dispatchers.IO) {
                    shared.parentFile?.mkdirs()
                    shared.writeText(shown)
                }
                hand(context, shared, mimeOf(name, f.mimeType), view = false)
            }
        }
    }

    // Editing begins where the viewer is: at its first line, the cursor on the search's line when it is in view (FileView).
    fun edit() {
        val first = list.firstVisibleItemIndex
        val mark = page.line?.minus(1)
        val cursor = mark?.takeIf { m -> code && list.layoutInfo.visibleItemsInfo.any { it.index == m } } ?: first
        editAt = (if (code) first else 0) to (if (code) cursor else 0)
        editTop = editAt.first
        draft = text
    }
    // Back from editing, the viewer is where the editor was.
    val editing = draft != null
    LaunchedEffect(editing) { if (!editing && editTop > 0) list.requestScrollToItem(editTop) }

    // Find while editing: where the draft has what is looked for, to step through and replace.
    val editHits by produceState(emptyList<IntRange>(), draft, find, matchCase, wholeWord, finding) {
        val d = draft
        value = if (!finding || d == null || find.isBlank()) emptyList() else withContext(Dispatchers.Default) { FileText.finds(d, find, matchCase, wholeWord) }
    }
    LaunchedEffect(editHits, editing) { if (editing) findTotal = editHits.size }
    // Found again at the moment, so a Replace never goes by matches a replace before it moved.
    fun replace(all: Boolean) {
        val d = draft ?: return
        val hits = FileText.finds(d, find, matchCase, wholeWord)
        if (all) draft = FileText.replaced(d, hits, replacement)
        else hits.getOrNull(findIndex.coerceAtMost(hits.size - 1))?.let { draft = d.replaceRange(it, replacement) }
    }

    val cancel = { if (dirty) discarding = true else draft = null }
    val closeFind = {
        finding = false
        find = ""
    }
    // While editing, Back is the way out of the edit; it asks before losing what was typed.
    BackHandler(draft != null, cancel)
    BackHandler(finding, closeFind)
    val step = { by: Int -> if (findTotal > 0) findIndex = (findIndex + by + findTotal) % findTotal }
    // A keyboard's Save, Find and Find Next / Previous, Ctrl where the iPhone has Command (FileView, CodeTextView).
    val keys = remember { FocusRequester() }
    // Back to the screen once Find and the editor are gone, so the keys still reach here.
    LaunchedEffect(finding, editing) { if (!finding && !editing) runCatching { keys.requestFocus() } }
    Scaffold(
        modifier = Modifier.onPreviewKeyEvent { e ->
            when {
                e.isShortcut(Key.S) -> if (draft != null && !readOnly) save()
                e.isShortcut(Key.F) && code -> finding = true
                finding && e.isShortcut(Key.G) -> step(1)
                finding && e.isShortcut(Key.G, shift = true) -> step(-1)
                else -> return@onPreviewKeyEvent false
            }
            true
        }.focusRequester(keys).focusTarget(),
        topBar = {
            if (finding) Column {
                FindBar(find, { find = it; findIndex = 0 }, stringResource(R.string.find), findIndex, findTotal, step, closeFind) {
                    // While editing, Save stays beside Find, as the iPhone's toolbar stays over its find bar.
                    if (draft != null) {
                        if (saving) CircularProgressIndicator(Modifier.padding(horizontal = 12.dp).size(20.dp), strokeWidth = 2.dp)
                        else TextButton(onClick = ::save, enabled = dirty) { Text(stringResource(R.string.save)) }
                    }
                    Options(
                        stringResource(R.string.find_options),
                        listOf(stringResource(R.string.match_case) to matchCase, stringResource(R.string.match_whole_word) to wholeWord),
                    ) { i -> if (i == 0) matchCase = !matchCase else wholeWord = !wholeWord; findIndex = 0 }
                }
                // Replace, on the text being edited only.
                if (draft != null) Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(
                        replacement, { replacement = it }, Modifier.weight(1f), singleLine = true, placeholder = { Text(stringResource(R.string.replace_with)) },
                        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
                    )
                    TextButton(onClick = { replace(all = false) }, enabled = editHits.isNotEmpty()) { Text(stringResource(R.string.replace)) }
                    TextButton(onClick = { replace(all = true) }, enabled = editHits.isNotEmpty()) { Text(stringResource(R.string.replace_all)) }
                }
            } else TopAppBar(
                title = { Text(name, maxLines = 1, overflow = TextOverflow.MiddleEllipsis) },
                navigationIcon = {
                    if (draft != null) IconButton(onClick = cancel) { Icon(Icons.Outlined.Close, stringResource(R.string.cancel)) }
                    else IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) }
                },
                actions = {
                    // Not what is cut at 1 MiB: saving it would cut the file.
                    // Nor a binary file opened as text: saving what was decoded of it would change its bytes.
                    if (text != null && !forced && !readOnly && file?.truncated == false) {
                        when {
                            draft == null -> TextButton(onClick = ::edit) { Text(stringResource(R.string.edit)) }
                            saving -> CircularProgressIndicator(Modifier.padding(horizontal = 12.dp).size(20.dp), strokeWidth = 2.dp)
                            else -> TextButton(onClick = ::save, enabled = dirty) { Text(stringResource(R.string.save)) }
                        }
                    }
                    var open by remember { mutableStateOf(false) }
                    Box {
                        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
                        DropdownMenu(open, { open = false }) {
                            if (code) Item(stringResource(R.string.find), Icons.Outlined.Search) { open = false; finding = true }
                            // The editor's lines are never wrapped.
                            if (code && draft == null) Checked(stringResource(R.string.wrap_lines), files.wrap) { open = false; files.wrap = !files.wrap }
                            Item(stringResource(R.string.copy_path), Icons.Outlined.ContentCopy) { open = false; copy(path) }
                            if (file != null) Item(stringResource(R.string.share), Icons.Outlined.Share) { open = false; share() }
                            if (!readOnly) {
                                HorizontalDivider()
                                Item(stringResource(R.string.delete_ellipsis), Icons.Outlined.Delete, danger = true) { open = false; deleting = true }
                            }
                        }
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            val f = file
            val shown = text
            if (preview != null && shown != null && draft == null && !finding) {
                val how = stringResource(R.string.how_to_show_file)
                SingleChoiceSegmentedButtonRow(Modifier.align(Alignment.CenterHorizontally).padding(bottom = 4.dp).semantics { contentDescription = how }) {
                    SegmentedButton(!source, { source = false }, SegmentedButtonDefaults.itemShape(0, 2)) { Text(stringResource(R.string.preview)) }
                    SegmentedButton(source, { source = true }, SegmentedButtonDefaults.itemShape(1, 2)) { Text(stringResource(R.string.source)) }
                }
            }
            if (f?.outside == true) FileBanner(stringResource(R.string.file_outside), MaterialTheme.colorScheme.surfaceContainerHighest)
            if (f != null && f.truncated && shown != null) {
                FileBanner(stringResource(R.string.file_truncated, Formatter.formatShortFileSize(context, f.size)), MaterialTheme.colorScheme.surfaceContainerHighest)
            }
            if (stale) {
                FileBanner(stringResource(R.string.file_stale), Orange.copy(alpha = 0.25f)) {
                    TextButton(onClick = { if (dirty) reloading = true else coroutines.launch { load(discard = true) } }) { Text(stringResource(R.string.reload)) }
                }
            }
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                val editing = draft
                val picture = image
                val moves = moving
                when {
                    error.isNotEmpty() -> Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.cant_open_file), error) {
                        Button(onClick = { coroutines.launch { load() } }) { Text(stringResource(R.string.try_again)) }
                    }
                    f == null -> LoadingIndicator()
                    shown != null && editing != null -> CodeEditor(
                        editing, { draft = it }, path, editAt, { editTop = it },
                        if (finding) editHits else emptyList(), findIndex.coerceAtMost(editHits.size - 1),
                    )
                    shown != null && code -> CodeView(
                        shown, path, page.line, page.line.takeUnless { centred }, { centred = true }, list, files.wrap,
                        if (finding) find else "", matchCase, wholeWord, findIndex,
                    ) { findTotal = it }
                    shown != null && preview == FileText.Preview.Markdown -> Box(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp)) {
                        // A link to another file of the folder opens it here; any other goes to the browser.
                        SelectionContainer { Markdown(shown, onLink = { link -> FileText.resolve(link, path)?.let { files.open(if (path.startsWith("/")) "/$it" else it); true } ?: false }) }
                    }
                    shown != null && preview == FileText.Preview.Svg ->
                        if (f.truncated) Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.too_large_title), stringResource(R.string.too_large_detail, Formatter.formatShortFileSize(context, f.size)))
                        else SvgPreview(shown, name)
                    shown != null -> TablePreview(remember(shown) { FileText.table(shown, if (preview == FileText.Preview.Tsv) '\t' else ',') })
                    moves != null || picture != null -> Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
                        Box(Modifier.weight(1f).fillMaxWidth()) {
                            if (moves != null) AnimatedPicture(moves, name) else if (picture != null) SharpImage(picture, shared, name)
                        }
                        pixels?.let { (w, h) ->
                            Text(
                                stringResource(R.string.image_info, w, h, Formatter.formatShortFileSize(context, f.size)), Modifier.padding(8.dp),
                                style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    media == Media.Pdf -> PdfPreview(shared)
                    media == Media.Video || media == Media.Audio -> MediaPreview(shared, audio = media == Media.Audio) {
                        Unavailable(iconOf(name), name, Formatter.formatShortFileSize(context, f.size))
                    }
                    // What the platform has no previewer for (office documents, archives), or what is too large to fetch:
                    // shown as text anyway, or handed to an app that reads it, or to the share sheet when none does.
                    else -> Unavailable(iconOf(name), stringResource(R.string.binary_file_not_shown), stringResource(R.string.binary_detail, Formatter.formatShortFileSize(context, f.size))) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                            TextButton(onClick = {
                                forced = true
                                text = f.data.toStringUtf8()
                            }) { Text(stringResource(R.string.open_anyway)) }
                            Button(enabled = !fetching, onClick = {
                                val mime = mimeOf(name, f.mimeType)
                                coroutines.launch {
                                    attempt({ problem = it }) {
                                        fetch()
                                        runCatching { hand(context, shared, mime, view = true) }.onFailure { runCatching { hand(context, shared, mime, view = false) } }
                                    }
                                }
                            }) {
                                // A large one takes a while to come; leaving the screen stops it.
                                if (fetching) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else Text(stringResource(R.string.open))
                            }
                        }
                    }
                }
            }
        }
    }
    if (discarding) {
        LosingDialog(R.string.stop_editing_title, R.string.discard_changes, { discarding = false }) { draft = null }
    }
    if (reloading) {
        LosingDialog(R.string.reload_title, R.string.reload, { reloading = false }) { coroutines.launch { load(discard = true) } }
    }
    saveError?.let { Said(stringResource(R.string.cant_save), it) { saveError = null } }
    problem?.let { Said(stringResource(R.string.something_went_wrong), it) { problem = null } }
    if (deleting) {
        // Once the file is deleted there is nothing left to show here.
        DeleteDialog(files, page, coroutines, { deleting = false }) { failed -> if (failed != null) problem = failed else onBack() }
    }
}

/** Asks before what was typed since the last save is lost. */
@Composable
private fun LosingDialog(title: Int, confirm: Int, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(title)) },
        text = { Text(stringResource(R.string.changes_lost)) },
        confirmButton = {
            TextButton(onClick = {
                onDismiss()
                onConfirm()
            }) { Text(stringResource(confirm), color = MaterialTheme.colorScheme.error) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.keep_editing)) } },
    )
}

@Composable
private fun Said(title: String, text: String, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(text) },
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.ok)) } },
    )
}

/** Something to know about the file shown, over it, and what to do about it when there is something. */
@Composable
private fun FileBanner(text: String, color: Color, action: (@Composable () -> Unit)? = null) {
    Surface(color = color, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp).semantics { liveRegion = LiveRegionMode.Polite }) {
        Row(Modifier.padding(start = 16.dp, end = 8.dp, top = 8.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(text, Modifier.weight(1f), style = MaterialTheme.typography.bodySmall)
            action?.invoke()
        }
    }
}

/** How many columns of the code font a line takes: the wide letters of Chinese, Japanese and Korean take two. */
private fun cells(line: String): Int {
    var n = 0
    for (c in line) n += if (c.code < 0x2E80) 1 else 2
    return n
}

/**
 * Each line of a text coloured by its language, the text coloured as one so a line keeps the comment or string a line
 * above opened (FileText.lines in the Swift); null for a language Highlight does not read, or a text too long.
 */
private fun colouredLines(code: String, lines: List<AnnotatedString>, language: String, dark: Boolean): List<AnnotatedString>? {
    // Coloured off the main thread, so ten times what a conversation's code block may be.
    val spans = Highlight.spans(code, language, limit = 200_000) ?: return null
    var from = 0
    var start = 0
    return lines.map { line ->
        val end = start + line.length
        while (from < spans.size && spans[from].end <= start) from++
        buildAnnotatedString {
            append(line.text)
            var k = from
            while (k < spans.size && spans[k].start < end) {
                val (a, b) = maxOf(spans[k].start, start) - start to minOf(spans[k].end, end) - start
                if (b > a) addStyle(SpanStyle(color = codeColor(spans[k].kind, dark)), a, b)
                k++
            }
        }.also { start = end + 1 }
    }
}

/**
 * A text file read: line numbers, coloured by its language, lines scrolling sideways together or wrapped, what Find
 * looks for marked, and the line a search led to marked and brought to the middle. Selectable (CodeView in
 * FilePreviews.swift, which is Runestone's).
 * shortcut: unwrapped, the lines are as wide as the widest, up to 60,000 pixels (some 7,000 letters), past which a line
 * is cut; Wrap Lines shows it whole. A file with longer lines than that is not one to read on a phone.
 */
@Composable
private fun CodeView(
    text: String, path: String, mark: Int?, centre: Int?, onCentred: () -> Unit, list: LazyListState, wrap: Boolean,
    find: String, matchCase: Boolean, wholeWord: Boolean, findIndex: Int, onFound: (Int) -> Unit,
) {
    val dark = MaterialTheme.colorScheme.surface.luminance() < 0.5f
    val shown = remember(text) { text.replace("\r\n", "\n").replace("\t", "    ") }
    val plain = remember(shown) { shown.split('\n').map(::AnnotatedString) }
    val lines by produceState(plain, plain, dark) {
        value = plain
        withContext(Dispatchers.Default) { colouredLines(shown, plain, path.substringAfterLast('/').substringAfterLast('.', ""), dark) }?.let { value = it }
    }
    // Each match as its line and its place in it, in reading order.
    val hits by produceState(emptyList<Pair<Int, IntRange>>(), plain, find, matchCase, wholeWord) {
        value = if (find.isBlank()) emptyList() else withContext(Dispatchers.Default) {
            plain.flatMapIndexed { i, line -> FileText.finds(line.text, find, matchCase, wholeWord).map { i to it } }
        }
    }
    LaunchedEffect(hits) { onFound(hits.size) }
    val byLine = remember(hits) { hits.withIndex().groupBy { it.value.first } }

    val sideways = rememberScrollState()
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val cell = remember(density) { measurer.measure("0", CodeStyle).size.width }
    val digits = lines.size.toString().length
    val widest = remember(plain) { plain.maxOf { cells(it.text) } }
    val surface = MaterialTheme.colorScheme.surface
    val faint = MaterialTheme.colorScheme.onSurfaceVariant
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val viewport = constraints.maxWidth
        val height = constraints.maxHeight
        // The number's column and its padding, the widest line, and a little room after it.
        val width = with(density) { ((digits + 4 + widest).toLong() * cell).coerceIn(viewport.toLong(), 60_000L).toInt().toDp() }
        // Once: coming back from editing keeps the place the editor had.
        if (centre != null && centre in 1..lines.size) LaunchedEffect(centre) {
            // After the first layout, so there are lines to scroll to.
            snapshotFlow { list.layoutInfo.totalItemsCount }.first { it > 0 }
            list.scrollToItem(centre - 1, -height / 3)
            onCentred()
        }
        LaunchedEffect(findIndex, hits) {
            val (line, range) = hits.getOrNull(findIndex) ?: return@LaunchedEffect
            list.animateScrollToItem(line, -height / 3)
            if (!wrap) sideways.animateScrollTo(maxOf(0, (digits + 2 + range.first) * cell - viewport / 2))
        }
        // Code reads left to right whatever the language around it.
        CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
            SelectionContainer {
                LazyColumn(if (wrap) Modifier.fillMaxSize() else Modifier.fillMaxHeight().horizontalScroll(sideways).width(width), state = list) {
                    items(lines.size) { i ->
                        val found = byLine[i]
                        val line = if (found == null) lines[i] else remember(lines[i], found, findIndex) {
                            buildAnnotatedString {
                                append(lines[i])
                                for (hit in found) {
                                    val color = if (hit.index == findIndex) Orange.copy(alpha = 0.6f) else Color.Yellow.copy(alpha = 0.45f)
                                    addStyle(SpanStyle(background = color), hit.value.second.first, hit.value.second.last + 1)
                                }
                            }
                        }
                        val said = stringResource(R.string.line_context, i + 1, plain[i].text)
                        Row(
                            Modifier.fillMaxWidth().then(if (i + 1 == mark) Modifier.background(Color.Yellow.copy(alpha = 0.25f)) else Modifier)
                                .clearAndSetSemantics { contentDescription = said },
                        ) {
                            DisableSelection {
                                // The numbers stay at the edge while the lines scroll sideways under them.
                                Text(
                                    (i + 1).toString().padStart(digits), style = CodeStyle, color = faint,
                                    modifier = Modifier.zIndex(1f).offset { IntOffset(if (wrap) 0 else sideways.value, 0) }.background(surface).padding(horizontal = 8.dp),
                                )
                            }
                            Text(line, style = CodeStyle, softWrap = wrap, modifier = if (wrap) Modifier.weight(1f).padding(end = 8.dp) else Modifier)
                        }
                    }
                }
            }
        }
    }
}

/**
 * A text file being changed: the same letters, line numbers and colours as it is read in, lines never wrapped, nothing
 * corrected or capitalised for the person; the line the cursor is on marked across the text and its number, and what
 * Find finds marked, the one stepped to selected (CodeView in FilePreviews.swift, Runestone, while editable). It opens
 * at the line `at` gives first, its cursor on the line it gives second, and tells onTop the line at its top.
 * shortcut: the system's text field, which lays the whole text out again on each key, slow on a file near the 1 MiB
 * that is read; the colours are worked out again a moment after typing stops, so they lag behind what was just typed.
 * Take a code editor view if people edit large files here.
 */
@Composable
private fun CodeEditor(
    draft: String, onChange: (String) -> Unit, path: String, at: Pair<Int, Int>, onTop: (Int) -> Unit, hits: List<IntRange>, current: Int,
) {
    val dark = MaterialTheme.colorScheme.surface.luminance() < 0.5f
    fun lineStart(n: Int): Int {
        var i = 0
        repeat(n) { i = draft.indexOf('\n', i) + 1; if (i == 0) return draft.length }
        return i
    }
    var field by remember { mutableStateOf(TextFieldValue(draft, TextRange(lineStart(at.second)))) }
    // Text changed from outside (Replace) is taken in, the cursor kept where it can be; counted, so the match then
    // stepped to is selected, where one moved by typing is not, which would pull the cursor away.
    var outside by remember { mutableIntStateOf(0) }
    if (field.text != draft) {
        field = TextFieldValue(draft, TextRange(minOf(field.selection.min, draft.length)))
        outside++
    }
    val spans by produceState<List<Highlight.Span>?>(null, draft, dark) {
        // Once typing rests, as each key would colour the whole text again.
        if (value != null) delay(150)
        value = withContext(Dispatchers.Default) { Highlight.spans(draft, path.substringAfterLast('/').substringAfterLast('.', ""), limit = 200_000) }
    }
    val transformation = remember(spans, hits, current, dark) {
        VisualTransformation { t ->
            val n = t.length
            TransformedText(
                buildAnnotatedString {
                    append(t)
                    // Coloured for the text a moment ago: what lies past its end now is left out.
                    spans?.forEach { if (it.start < n) addStyle(SpanStyle(color = codeColor(it.kind, dark)), it.start, minOf(it.end, n)) }
                    hits.forEachIndexed { i, h ->
                        if (h.last < n) addStyle(SpanStyle(background = if (i == current) Orange.copy(alpha = 0.6f) else Color.Yellow.copy(alpha = 0.45f)), h.first, h.last + 1)
                    }
                },
                OffsetMapping.Identity,
            )
        }
    }
    val count = remember(draft) { draft.count { it == '\n' } + 1 }
    val numbers = remember(count) { (1..count).joinToString("\n") }
    val vertical = rememberScrollState()
    val sideways = rememberScrollState()
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    val focus = remember { FocusRequester() }
    val lineColor = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.07f)
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val height = constraints.maxHeight
        val width = constraints.maxWidth
        LaunchedEffect(Unit) {
            val l = snapshotFlow { layout }.filterNotNull().first()
            vertical.scrollTo(l.getLineTop(at.first.coerceIn(0, l.lineCount - 1)).toInt())
            runCatching { focus.requestFocus() }
            snapshotFlow { layout?.getLineForVerticalPosition(vertical.value.toFloat()) }.collect { it?.let(onTop) }
        }
        // The match stepped to is selected and brought into view.
        val hit = hits.getOrNull(current)
        LaunchedEffect(current, hits.isEmpty(), outside) {
            val h = hit ?: return@LaunchedEffect
            field = field.copy(selection = TextRange(h.first, h.last + 1))
            val l = layout ?: return@LaunchedEffect
            val line = l.getLineForOffset(h.first.coerceAtMost(l.layoutInput.text.length))
            val (top, bottom) = l.getLineTop(line) to l.getLineBottom(line)
            if (top < vertical.value || bottom > vertical.value + height) vertical.animateScrollTo(maxOf(0, (top - height / 3).toInt()))
            val x = l.getHorizontalPosition(h.first.coerceAtMost(l.layoutInput.text.length), true)
            if (x < sideways.value || x > sideways.value + width * 2 / 3) sideways.animateScrollTo(maxOf(0, (x - width / 2).toInt()))
        }
        CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
            Row(
                Modifier.fillMaxSize().verticalScroll(vertical).drawBehind {
                    // The cursor's line, behind its number and its text (Runestone's line selection).
                    val l = layout ?: return@drawBehind
                    val line = l.getLineForOffset(field.selection.start.coerceAtMost(l.layoutInput.text.length))
                    drawRect(lineColor, Offset(0f, l.getLineTop(line)), Size(size.width, l.getLineBottom(line) - l.getLineTop(line)))
                },
            ) {
                Text(numbers, style = CodeStyle, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.End, modifier = Modifier.padding(horizontal = 8.dp).clearAndSetSemantics {})
                BasicTextField(
                    field, { v -> field = v; if (v.text != draft) onChange(v.text) },
                    textStyle = CodeStyle.copy(color = MaterialTheme.colorScheme.onSurface), cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
                    visualTransformation = transformation, onTextLayout = { layout = it },
                    modifier = Modifier.weight(1f).horizontalScroll(sideways).padding(end = 16.dp).focusRequester(focus),
                )
            }
        }
    }
}

/**
 * A CSV or TSV as a table: its first row bold over a line, cells of three lines at most, scrolled both ways (TablePreview).
 * shortcut: draws at most a thousand rows, all at once, as the iPhone app and the web UI do; a lazy grid if bigger tables matter.
 */
@Composable
private fun TablePreview(rows: List<List<String>>) {
    if (rows.isEmpty()) {
        Unavailable(Icons.Outlined.TableChart, stringResource(R.string.no_rows))
        return
    }
    val limit = 1000
    val shown = rows.take(limit)
    val columns = shown.maxOf { it.size }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).horizontalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Layout(content = {
            shown.forEachIndexed { r, row ->
                for (c in 0 until columns) {
                    Text(row.getOrElse(c) { "" }, fontWeight = if (r == 0) FontWeight.SemiBold else null, maxLines = 3, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall)
                }
            }
            HorizontalDivider()
        }) { measurables, _ ->
            val (gapX, gapY) = 16.dp.roundToPx() to 6.dp.roundToPx()
            val cellsOf = measurables.dropLast(1).map { it.measure(Constraints(maxWidth = 280.dp.roundToPx())) }
            val widths = IntArray(columns) { c -> shown.indices.maxOf { r -> cellsOf[r * columns + c].width } }
            val heights = IntArray(shown.size) { r -> (0 until columns).maxOf { c -> cellsOf[r * columns + c].height } }
            val width = widths.sum() + gapX * (columns - 1)
            val line = measurables.last().measure(Constraints.fixedWidth(width))
            layout(width, heights.sum() + gapY * (shown.size - 1)) {
                var y = 0
                for (r in shown.indices) {
                    var x = 0
                    for (c in 0 until columns) {
                        cellsOf[r * columns + c].place(x, y)
                        x += widths[c] + gapX
                    }
                    y += heights[r] + gapY
                }
                line.place(0, heights[0] + gapY / 2)
            }
        }
        if (rows.size > limit) {
            Text(stringResource(R.string.showing_first_rows, limit, rows.size), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
