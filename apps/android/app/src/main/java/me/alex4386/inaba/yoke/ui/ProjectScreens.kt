package me.alex4386.inaba.yoke.ui

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.ImageDecoder
import android.graphics.Matrix
import android.graphics.Paint
import android.net.Uri
import android.os.Build
import android.util.Base64
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.CallSplit
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.DriveFolderUpload
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.FolderOff
import androidx.compose.material.icons.outlined.FormatQuote
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.TransformedText
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewModelScope
import com.connectrpc.getOrThrow
import inaba.v1.Browser
import inaba.v1.Host
import inaba.v1.InstructionsOuterClass.GetInstructionsRequest
import inaba.v1.InstructionsOuterClass.Instruction
import inaba.v1.InstructionsOuterClass.Instructions
import inaba.v1.InstructionsOuterClass.ProjectInstructions
import inaba.v1.InstructionsOuterClass.SaveProjectInstructionsRequest
import inaba.v1.Mcp
import inaba.v1.Server
import java.io.ByteArrayOutputStream
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.folderName
import me.alex4386.inaba.yoke.thread.fromHome
import me.alex4386.inaba.yoke.thread.joinPath
import me.alex4386.inaba.yoke.thread.nonEmptyLines
import me.alex4386.inaba.yoke.thread.ordered
import me.alex4386.inaba.yoke.thread.projectBrowserEntry
import me.alex4386.inaba.yoke.thread.showFlags
import me.alex4386.inaba.yoke.thread.shownName
import me.alex4386.inaba.yoke.thread.toggled
import me.alex4386.inaba.yoke.thread.underHome
import me.alex4386.inaba.yoke.thread.upFolder
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material3.OutlinedButton
import androidx.compose.ui.text.input.KeyboardType
import kotlinx.coroutines.delay
import inaba.v1.ProjectServiceClient

// Adding a project and a project's own settings: Inaba Yoke's Workspace/AddProjectView.swift and
// Workspace/ProjectSettingsView.swift (with InstructionRow and InstructionEditor of HostSettings/InstructionsView.swift).
// Sheets there; screens of their own here, a settings page taking the screen's place as New Thread's pages do.

private typealias Row = @Composable (ListItemShapes) -> Unit

/** Rows drawn as one group, as Settings groups them. */
private fun LazyListScope.group(rows: List<Row>) = itemsIndexed(rows) { i, row -> row(ListItemDefaults.segmentedShapes(i, rows.size)) }

private fun LazyListScope.gap() = item { Spacer(Modifier.height(16.dp)) }

/** A row that does something when tapped: opens a page (more), or acts at once. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ActionRow(label: String, icon: ImageVector?, shapes: ListItemShapes, danger: Boolean = false, more: Boolean = false, enabled: Boolean = true, onClick: () -> Unit) {
    val color = if (danger && enabled) MaterialTheme.colorScheme.error else Color.Unspecified
    SegmentedListItem(
        onClick = onClick,
        shapes = shapes,
        enabled = enabled,
        leadingContent = icon?.let { { if (color == Color.Unspecified) Icon(it, null) else Icon(it, null, tint = color) } },
        trailingContent = if (more) { { Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null) } } else null,
    ) { Text(label, color = color) }
}

/** In place of what could not be read yet: that it is on its way, or why it did not come and a way to ask again (loading in Shared.swift). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun BoxScope.Unread(error: String?, retry: () -> Unit) {
    if (error == null) {
        LoadingIndicator(Modifier.align(Alignment.Center))
    } else {
        Unavailable(Icons.Outlined.Warning, stringResource(R.string.couldnt_load), error) { Button(onClick = retry) { Text(stringResource(R.string.try_again)) } }
    }
}

/** Does one thing with the host and says why it could not; whether it did. */
internal suspend fun attempt(failed: (String) -> Unit, body: suspend () -> Unit): Boolean = try {
    body()
    true
} catch (e: CancellationException) {
    throw e
} catch (e: Exception) {
    failed(Problem.describe(e))
    false
}

@Composable
internal fun ProblemDialog(title: String, text: String, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(text) },
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.ok)) } },
    )
}

// Adding a project

/**
 * Adding a project: Local Directory, Clone Repository or New Project first, as on the web and the iPhone (AddProjectView). Local
 * Directory is the host's folders, from its home, gone into one at a time or reached by a path typed; the folder on
 * screen becomes the project (ProjectFolderPicker). Clone Repository takes a git URL and the path to clone to, which
 * follows the URL into the host's clone folder, or one picked with Browse… in the same folders (CloneProjectForm). New
 * Project takes a name and the folder its new folder goes in, and makes it a git repository unless turned off.
 * Either way a new thread in the project opens. The system's back goes to the page before; the bar's Close leaves.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AddProjectScreen(inaba: Inaba, workspace: HostWorkspace, to: HostRoutes) {
    val api = remember(inaba, workspace.hostId) { inaba.projects(workspace.hostId) }
    val scope = rememberCoroutineScope()
    // The folders gone through; none is the home folder. Absolute, or from ~.
    var stack by rememberSaveable { mutableStateOf(listOf<String>()) }
    // Which page: null the choice, then LOCAL, CLONE, NEW, or PICK or PICK_NEW (the folders, for the clone's or the new one's).
    var mode by rememberSaveable { mutableStateOf<String?>(null) }
    // The clone's form, kept here as Browse… takes its place: the URL, the path, whether the person edited it, and the
    // folder Browse… picked (empty is the host's clone folder).
    var url by rememberSaveable { mutableStateOf("") }
    var target by rememberSaveable { mutableStateOf("") }
    var edited by rememberSaveable { mutableStateOf(false) }
    var parent by rememberSaveable { mutableStateOf("") }
    // The new project's form: its name, the folder Browse… picked (empty is the host's clone folder), and git init.
    var newName by rememberSaveable { mutableStateOf("") }
    var newParent by rememberSaveable { mutableStateOf("") }
    var newGit by rememberSaveable { mutableStateOf(true) }
    val path = stack.lastOrNull().orEmpty()
    var listing by remember(path) { mutableStateOf<Host.ListDirectoryResponse?>(null) }
    var error by remember(path) { mutableStateOf<String?>(null) }
    var typed by remember(path) { mutableStateOf("") }
    var tries by remember { mutableIntStateOf(0) }
    var adding by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val cantOpen = stringResource(R.string.cant_open_folder_detail)
    val background = MaterialTheme.colorScheme.surfaceContainer
    LaunchedEffect(path, tries) {
        val list: suspend (String) -> Host.ListDirectoryResponse = { api.listDirectory(Host.ListDirectoryRequest.newBuilder().setPath(it).build()).getOrThrow() }
        try {
            // ~ is the home folder, which only the host knows: an empty path lists it.
            val home = if (!fromHome(path)) null else try {
                list("").path
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = cantOpen
                return@LaunchedEffect
            }
            listing = list(if (home == null) path else underHome(path, home))
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
    }
    BackHandler(enabled = mode != null && stack.isEmpty()) { mode = when (mode) { PICK -> CLONE; PICK_NEW -> NEW; else -> null } }
    BackHandler(enabled = stack.isNotEmpty()) { stack = stack.dropLast(1) }
    val go = { p: String -> stack = stack + p }
    val add = {
        val folder = listing
        if (folder != null && !adding) {
            adding = true
            scope.launch {
                try {
                    val made = api.createProject(Host.CreateProjectRequest.newBuilder().setCwd(folder.path).build()).getOrThrow()
                    workspace.refresh()
                    to.added(made)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = Problem.describe(e)
                } finally {
                    adding = false
                }
            }
        }
    }
    if (mode == null) {
        AddProjectChoice(background, to) { picked ->
            stack = emptyList()
            if (picked == NEW) newName = ""
            mode = picked
        }
        return
    }
    if (mode == NEW) {
        NewProjectForm(api, workspace, to, background, newName, { newName = it }, newParent, newGit, { newGit = it }, back = { mode = null }) {
            stack = emptyList()
            mode = PICK_NEW
        }
        return
    }
    if (mode == CLONE) {
        val form = CloneForm(url, target, edited, parent)
        CloneProjectForm(api, workspace, to, background, form, { url = it }, { t, e -> target = t; edited = e }, back = { mode = null }) {
            stack = emptyList()
            mode = PICK
        }
        return
    }
    val shown = listing
    Scaffold(
        containerColor = background,
        topBar = {
            TopAppBar(
                title = { Text(shown?.let { folderName(it.path) } ?: stringResource(R.string.add_project), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                navigationIcon = { IconButton(onClick = to::back) { Icon(Icons.Filled.Close, stringResource(R.string.cancel)) } },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = background, scrolledContainerColor = background),
            )
        },
        bottomBar = {
            val picking = mode == PICK || mode == PICK_NEW
            Button(
                onClick = {
                    if (mode == PICK_NEW && shown != null) {
                        newParent = shown.path
                        stack = emptyList()
                        mode = NEW
                    } else if (picking && shown != null) {
                        // Back to the form, the path following the URL into the folder picked.
                        parent = shown.path
                        edited = false
                        stack = emptyList()
                        mode = CLONE
                    } else {
                        add()
                    }
                },
                enabled = shown != null && !adding, modifier = Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(16.dp),
            ) {
                if (adding) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                else Text(stringResource(if (picking) R.string.choose_this_folder else R.string.use_this_folder))
            }
        },
    ) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
        ) {
            item {
                val mono = MaterialTheme.typography.bodyLarge.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)
                OutlinedTextField(
                    typed, { typed = it }, Modifier.fillMaxWidth().padding(bottom = 8.dp), singleLine = true, textStyle = mono,
                    label = { Text(stringResource(R.string.go_to_folder)) }, placeholder = { Text("/path/to/folder", style = mono) },
                    // A path reads left to right in every language.
                    supportingText = shown?.let { { Text(it.path, style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)) } },
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { typed.trim().takeIf { it.isNotEmpty() }?.let(go) }),
                )
            }
            if (shown == null) {
                item {
                    Box(Modifier.fillMaxWidth().padding(top = 48.dp)) {
                        val why = error
                        if (why == null) {
                            LoadingIndicator(Modifier.align(Alignment.Center))
                        } else {
                            Unavailable(Icons.Outlined.FolderOff, stringResource(R.string.cant_open_folder), why) { Button(onClick = { tries++ }) { Text(stringResource(R.string.try_again)) } }
                        }
                    }
                }
                return@LazyColumn
            }
            val git = @Composable { Icon(Icons.AutoMirrored.Outlined.CallSplit, stringResource(R.string.git_repository)) }
            val folder = @Composable { Icon(Icons.Outlined.Folder, null) }
            group(buildList<Row> {
                if (shown.parent.isNotEmpty()) add { shapes -> ActionRow(stringResource(R.string.enclosing_folder), Icons.Outlined.DriveFolderUpload, shapes) { stack = upFolder(stack, shown.parent) } }
                for (e in shown.entriesList) {
                    add { shapes ->
                        SegmentedListItem(onClick = { go(joinPath(shown.path, e.name)) }, shapes = shapes, leadingContent = if (e.git) git else folder) { Text(e.name) }
                    }
                }
            })
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.cant_add_folder), it) { problem = null } }
}

private const val LOCAL = "local"
private const val CLONE = "clone"
private const val PICK = "pick"
private const val NEW = "new"
private const val PICK_NEW = "picknew"

/** Add Project's first page: a folder already on the host, a repository cloned to it, or a new folder made on it. */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun AddProjectChoice(background: Color, to: HostRoutes, pick: (String) -> Unit) {
    Scaffold(
        containerColor = background,
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.add_project)) },
                navigationIcon = { IconButton(onClick = to::back) { Icon(Icons.Filled.Close, stringResource(R.string.cancel)) } },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = background, scrolledContainerColor = background),
            )
        },
    ) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
        ) {
            group(listOf(
                { shapes -> ActionRow(stringResource(R.string.local_directory), Icons.Outlined.Folder, shapes, more = true) { pick(LOCAL) } },
                { shapes -> ActionRow(stringResource(R.string.clone_repository), Icons.Outlined.Download, shapes, more = true) { pick(CLONE) } },
                { shapes -> ActionRow(stringResource(R.string.new_project), Icons.Outlined.CreateNewFolder, shapes, more = true) { pick(NEW) } },
            ))
        }
    }
}

/** The clone's form as Add Project keeps it. */
private class CloneForm(val url: String, val target: String, val edited: Boolean, val parent: String)

/**
 * Clone Repository: the git URL, and the path it is cloned to on the host, which follows the URL (the host reads the
 * repository's name from it) into the host's clone folder or the folder picked, until the person edits it.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CloneProjectForm(
    api: ProjectServiceClient, workspace: HostWorkspace, to: HostRoutes, background: Color, form: CloneForm,
    setUrl: (String) -> Unit, setTarget: (String, Boolean) -> Unit, back: () -> Unit, browse: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var cloning by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(form.url, form.parent, form.edited) {
        if (form.edited) return@LaunchedEffect
        delay(250)
        val got = try {
            api.getCloneTarget(Host.GetCloneTargetRequest.newBuilder().setUrl(form.url).setFolder(form.parent).build()).getOrThrow()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            return@LaunchedEffect
        }
        setTarget(got.path, false)
    }
    val clone = {
        if (!cloning) {
            cloning = true
            scope.launch {
                try {
                    val req = Host.CloneProjectRequest.newBuilder().setUrl(form.url.trim()).setPath(form.target.trim()).build()
                    val made = api.cloneProject(req).getOrThrow()
                    workspace.refresh()
                    to.added(made)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = Problem.describe(e)
                } finally {
                    cloning = false
                }
            }
        }
    }
    val mono = MaterialTheme.typography.bodyLarge.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)
    Scaffold(
        containerColor = background,
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.clone_repository)) },
                navigationIcon = { IconButton(onClick = back, enabled = !cloning) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = background, scrolledContainerColor = background),
            )
        },
        bottomBar = {
            Button(
                onClick = { clone() }, enabled = !cloning && form.url.isNotBlank() && form.target.isNotBlank(),
                modifier = Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(16.dp),
            ) {
                if (cloning) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else Text(stringResource(R.string.clone))
            }
        },
    ) { padding ->
        Column(Modifier.padding(padding).padding(horizontal = 16.dp).fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(
                form.url, setUrl, Modifier.fillMaxWidth(), singleLine = true, enabled = !cloning, textStyle = mono,
                label = { Text(stringResource(R.string.git_url)) }, placeholder = { Text(stringResource(R.string.clone_placeholder)) },
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Next),
            )
            OutlinedTextField(
                form.target, { setTarget(it, true) }, Modifier.fillMaxWidth(), singleLine = true, enabled = !cloning, textStyle = mono,
                label = { Text(stringResource(R.string.path)) },
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, imeAction = ImeAction.Done),
            )
            OutlinedButton(onClick = browse, enabled = !cloning) {
                Icon(Icons.Outlined.Folder, null, Modifier.size(18.dp))
                Spacer(Modifier.width(8.dp))
                Text(stringResource(R.string.browse))
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.cant_clone_repository), it) { problem = null } }
}

/**
 * New Project: a name, and the folder its new folder goes in, the host's clone folder until Browse… picks another; the
 * host makes the folder, a git repository of it unless turned off, and adds it as a project (NewProjectForm in
 * AddProjectView.swift).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun NewProjectForm(
    api: ProjectServiceClient, workspace: HostWorkspace, to: HostRoutes, background: Color, name: String, setName: (String) -> Unit,
    parent: String, git: Boolean, setGit: (Boolean) -> Unit, back: () -> Unit, browse: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var making by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    var cloneFolder by remember { mutableStateOf("") }
    LaunchedEffect(Unit) {
        cloneFolder = try {
            api.getCloneTarget(Host.GetCloneTargetRequest.getDefaultInstance()).getOrThrow().folder
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            return@LaunchedEffect
        }
    }
    val folder = parent.ifEmpty { cloneFolder }
    val trimmed = name.trim()
    val ok = trimmed.isNotEmpty() && folder.isNotEmpty() && '/' !in trimmed && '\\' !in trimmed
    val make = {
        if (!making && ok) {
            making = true
            scope.launch {
                try {
                    val req = Host.CreateProjectRequest.newBuilder().setCwd(joinPath(folder, trimmed)).setCreate(true).setGitInit(git).build()
                    val made = api.createProject(req).getOrThrow()
                    workspace.refresh()
                    to.added(made)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = Problem.describe(e)
                } finally {
                    making = false
                }
            }
        }
    }
    val mono = MaterialTheme.typography.bodyLarge.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)
    Scaffold(
        containerColor = background,
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.new_project)) },
                navigationIcon = { IconButton(onClick = back, enabled = !making) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = background, scrolledContainerColor = background),
            )
        },
        bottomBar = {
            Button(
                onClick = { make() }, enabled = !making && ok,
                modifier = Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(16.dp),
            ) {
                if (making) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else Text(stringResource(R.string.create))
            }
        },
    ) { padding ->
        Column(Modifier.padding(padding).padding(horizontal = 16.dp).fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(
                name, setName, Modifier.fillMaxWidth(), singleLine = true, enabled = !making,
                label = { Text(stringResource(R.string.name)) },
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, imeAction = ImeAction.Done),
            )
            OutlinedTextField(
                folder, {}, Modifier.fillMaxWidth(), singleLine = true, readOnly = true, enabled = !making, textStyle = mono,
                label = { Text(stringResource(R.string.location)) },
            )
            OutlinedButton(onClick = browse, enabled = !making) {
                Icon(Icons.Outlined.Folder, null, Modifier.size(18.dp))
                Spacer(Modifier.width(8.dp))
                Text(stringResource(R.string.browse))
            }
            androidx.compose.foundation.layout.Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.create_git_repository), Modifier.weight(1f))
                Switch(git, setGit, enabled = !making)
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.cant_create_project), it) { problem = null } }
}

// A project's settings

/** At most this much of a picture, as the data: URL the host keeps (ProjectSettingsView.usePhoto). */
internal const val MAX_ICON = 256 shl 10

/**
 * A picked picture, made a square PNG of side pixels, filled from its middle, as the data: URL the host keeps
 * (Picture.dataURL in HostSettingsSupport.swift); null when it is no picture.
 */
internal fun pictureDataURL(context: Context, uri: Uri, side: Int = 128): String? = runCatching {
    val picked = if (Build.VERSION.SDK_INT >= 28) {
        ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, uri)) { decoder, info, _ ->
            // Drawn onto a canvas, which takes no hardware bitmap; and a photo is not held whole to make an icon of it.
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            decoder.setTargetSampleSize(max(1, min(info.size.width, info.size.height) / side))
        }
    } else {
        // shortcut: before Android 9 a photo's EXIF rotation is not applied, so one taken sideways stays sideways; use ExifInterface if that matters.
        context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it) }
    } ?: return null
    val scale = max(side.toFloat() / picked.width, side.toFloat() / picked.height)
    val square = Bitmap.createBitmap(side, side, Bitmap.Config.ARGB_8888)
    val place = Matrix().apply {
        setScale(scale, scale)
        postTranslate((side - picked.width * scale) / 2, (side - picked.height * scale) / 2)
    }
    Canvas(square).drawBitmap(picked, place, Paint(Paint.FILTER_BITMAP_FLAG))
    val png = ByteArrayOutputStream().also { square.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
    "data:image/png;base64," + Base64.encodeToString(png, Base64.NO_WRAP)
}.getOrNull()

/**
 * A project as changed here, ahead of the host's answer, so a control does not snap back meanwhile. Each change is
 * saved as it is made, for everyone on the host; a failure is said, and the project goes back to what the host has.
 */
private class ProjectEdits(private val inaba: Inaba, private val workspace: HostWorkspace, first: Host.Project) {
    var project by mutableStateOf(first)
        private set
    var name by mutableStateOf(first.name)
    var problem by mutableStateOf<String?>(null)

    fun change(local: Host.Project.Builder.() -> Unit, request: Host.UpdateProjectRequest.Builder.() -> Unit) {
        project = project.toBuilder().apply(local).build()
        val id = project.id
        // In the host's scope, not the screen's: a switch flipped on the way out is still saved.
        workspace.viewModelScope.launch {
            try {
                inaba.projects(workspace.hostId).updateProject(Host.UpdateProjectRequest.newBuilder().setProjectId(id).apply(request).build()).getOrThrow()
                workspace.refresh()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Problem.describe(e)
                workspace.refresh()
                workspace.project(id)?.let {
                    project = it
                    name = it.name
                }
            }
        }
    }

    fun rename() {
        val n = name.trim()
        if (n.isNotEmpty() && n != project.name) change({ setName(n) }) { setName(n) }
    }

    fun setDefaults(edit: Host.NewThreadDefaults.Builder.() -> Unit) {
        val d = project.newThread.toBuilder().apply(edit).build()
        change({ setNewThread(d) }) { setNewThread(d) }
    }

    fun setTools(edit: Host.ProjectTools.Builder.() -> Unit) {
        val t = project.tools.toBuilder().apply(edit).build()
        change({ setTools(t) }) { setTools(t) }
    }
}

/**
 * One project's own settings, as the web UI's: its name and picture, pinning and archiving it, its folder, and removing
 * it here; what its new threads start with, its agent tools, instructions and browser each on a page of its own
 * (ProjectSettingsView).
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ProjectSettingsScreen(store: Store, inaba: Inaba, workspace: HostWorkspace, projectId: String, to: HostRoutes) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val copy = rememberCopy()
    val background = MaterialTheme.colorScheme.surfaceContainer
    var tries by remember { mutableIntStateOf(0) }
    // Opened with nothing read yet, as when the app comes back from being put away.
    LaunchedEffect(workspace, tries) {
        if (workspace.projects == null) workspace.refresh()
        if (!workspace.providersRead || workspace.host == null) workspace.refreshAccount()
    }
    val listed = workspace.project(projectId)
    // Removed, here or elsewhere: there is nothing left to set.
    val gone = workspace.projects != null && listed == null
    LaunchedEffect(gone) { if (gone) to.back() }
    val edits = remember(listed != null) { listed?.let { ProjectEdits(inaba, workspace, it) } }
    if (edits == null) {
        Screen("", onBack = to::back, background = background) { padding -> Box(Modifier.padding(padding).fillMaxSize()) { if (!gone) Unread(workspace.error) { tries++ } } }
        return
    }
    val project = edits.project
    var modules by remember { mutableStateOf(emptyList<Host.Module>()) }
    LaunchedEffect(workspace) {
        runCatching { inaba.modules(workspace.hostId).listModules(Host.ListModulesRequest.getDefaultInstance()).getOrThrow() }.onSuccess { modules = it.modulesList }
    }
    // A module's page is linked only where it runs.
    val runs = { name: String -> modules.any { it.name == name && it.enabled && it.error.isEmpty() } }
    val toolModules = modules.filter { it.agentTools }
    val maySeeHost = workspace.may(Server.Permission.PERMISSION_HOST_SETTINGS)
    var page by rememberSaveable { mutableStateOf<String?>(null) }
    val tooLarge = stringResource(R.string.picture_too_large)
    val photo = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) {
            scope.launch {
                val url = withContext(Dispatchers.IO) { pictureDataURL(context, uri) } ?: return@launch
                if (url.length > MAX_ICON) edits.problem = tooLarge else edits.change({ setIcon(url) }) { setIcon(url) }
            }
        }
    }
    BackHandler(enabled = page != null) { page = null }
    val leave = { page = null }
    when (page) {
        "new" -> NewThreadsPage(store, workspace, edits, leave)
        "tools" -> ToolsPage(inaba, workspace, edits, toolModules, leave)
        "instructions" -> InstructionsPage(inaba, workspace.hostId, project.id, leave)
        "browser" -> BrowserPage(inaba, workspace.hostId, project.id, leave)
        "reach" -> ReachPage(inaba, workspace.hostId, project.id, leave)
        else -> Screen(project.name, onBack = to::back, background = background) { padding ->
            LazyColumn(
                Modifier.padding(padding).fillMaxSize().imePadding(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
            ) {
                item { Header(stringResource(R.string.name)) }
                item {
                    OutlinedTextField(
                        edits.name, { edits.name = it }, Modifier.fillMaxWidth(), singleLine = true,
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done), keyboardActions = KeyboardActions(onDone = { edits.rename() }),
                    )
                }
                if (edits.name.trim().let { it.isNotEmpty() && it != project.name }) {
                    item { Button(onClick = edits::rename, modifier = Modifier.padding(top = 8.dp)) { Text(stringResource(R.string.save_name)) } }
                }
                item { Footer(stringResource(R.string.name_detail)) }
                gap()
                group(buildList<Row> {
                    add { shapes -> SegmentedListItem(shapes = shapes, trailingContent = { ProjectIcon(project, 40.dp) }) { Text(stringResource(R.string.icon)) } }
                    add { shapes ->
                        ActionRow(stringResource(if (project.icon.isEmpty()) R.string.use_picture else R.string.change_picture), Icons.Outlined.Image, shapes) {
                            photo.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                        }
                    }
                    if (project.icon.isNotEmpty()) {
                        add { shapes -> ActionRow(stringResource(R.string.remove_picture), Icons.Outlined.Delete, shapes, danger = true) { edits.change({ setIcon("") }) { setIcon("") } } }
                    }
                })
                item { Footer(stringResource(R.string.icon_detail)) }
                gap()
                group(listOf<Row>(
                    { shapes -> SwitchRow(stringResource(R.string.pin_to_top), project.pinned, shapes) { on -> edits.change({ setPinned(on) }) { setPinned(on) } } },
                    { shapes -> SwitchRow(stringResource(R.string.archived), project.archived, shapes) { on -> edits.change({ setArchived(on) }) { setArchived(on) } } },
                ))
                item { Footer(stringResource(R.string.pin_archive_detail)) }
                gap()
                item { AutoResumeRow(inaba, workspace.hostId, projectId = project.id) }
                gap()
                item { AutoContinueRow(inaba, workspace.hostId, projectId = project.id) }
                gap()
                group(listOf<Row>(
                    { shapes ->
                        SegmentedListItem(
                            shapes = shapes,
                            supportingContent = {
                                // A path reads left to right in every language.
                                SelectionContainer { Text(project.cwd, style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)) }
                            },
                        ) { Text(stringResource(R.string.folder)) }
                    },
                    { shapes -> ActionRow(stringResource(R.string.copy_path), Icons.Outlined.ContentCopy, shapes) { copy(project.cwd) } },
                ))
                gap()
                // Split as the web UI's tabs are, so each part is found without scrolling past the rest.
                group(buildList<Row> {
                    add { shapes -> ActionRow(stringResource(R.string.new_threads), Icons.Outlined.AddComment, shapes, more = true) { page = "new" } }
                    if (toolModules.isNotEmpty()) add { shapes -> ActionRow(stringResource(R.string.agent_tools), Icons.Outlined.Build, shapes, more = true) { page = "tools" } }
                    if (runs("instructions")) add { shapes -> ActionRow(stringResource(R.string.instructions), Icons.Outlined.FormatQuote, shapes, more = true) { page = "instructions" } }
                    if (runs("browser") && maySeeHost) add { shapes -> ActionRow(stringResource(R.string.browser), Icons.Outlined.Language, shapes, more = true) { page = "browser" } }
                    if (runs("agent-tools")) add { shapes -> ActionRow(stringResource(R.string.reach_title), Icons.Outlined.Hub, shapes, more = true) { page = "reach" } }
                })
                gap()
                item {
                    ActionRow(stringResource(R.string.remove_project_ellipsis), Icons.Outlined.Delete, ListItemDefaults.segmentedShapes(0, 1), danger = true) { workspace.removing = project }
                }
            }
        }
    }
    // Removing asks here; once removed the screen leaves, and a failure is said over the list it leaves to.
    WorkspaceDialogs(workspace)
    edits.problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { edits.problem = null } }
}

/** What a new thread in the project starts with: its agent, or one picked each time, that agent's options, and where it starts. */
@Composable
private fun NewThreadsPage(store: Store, workspace: HostWorkspace, edits: ProjectEdits, onBack: () -> Unit) {
    val defaults = edits.project.newThread
    val provider = workspace.providers.find { it.id == defaults.provider }
    var modelOption by rememberSaveable { mutableStateOf<String?>(null) }
    val model = provider?.optionsList?.find { it.id == modelOption }
    if (model != null) {
        ModelList(store, model, defaults.optionsMap[model.id] ?: model.value, onBack = { modelOption = null }) {
            edits.setDefaults { putOptions(model.id, it) }
            modelOption = null
        }
        return
    }
    Screen(stringResource(R.string.new_threads), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
        ) {
            group(buildList<Row> {
                add { shapes ->
                    val picks = listOf(Pick("", stringResource(R.string.pick_each_time))) + workspace.providers.map { Pick(it.id, it.shownName) }
                    // Another agent's options are not this one's.
                    PickerRow(stringResource(R.string.agent), defaults.provider, picks, shapes) { id -> edits.setDefaults { setProvider(id).clearOptions() } }
                }
                for (o in provider?.optionsList.orEmpty().ordered()) {
                    add { shapes -> OptionRow(o, defaults.optionsMap[o.id] ?: o.value, shapes, onModel = { modelOption = o.id }) { v -> edits.setDefaults { putOptions(o.id, v) } } }
                }
                add { shapes ->
                    val picks = listOf(Pick("false", stringResource(R.string.project_folder)), Pick("true", stringResource(R.string.new_worktree)))
                    PickerRow(stringResource(R.string.start_in), defaults.worktree.toString(), picks, shapes) { on -> edits.setDefaults { setWorktree(on == "true") } }
                }
            })
            item { Footer(stringResource(R.string.new_threads_detail)) }
        }
    }
}

/**
 * Which of the tools the host gives agents this project's agents get: each module's, and each MCP server's. As the web
 * UI's, the servers are listed only to those who may see the host's settings (ProjectToolsSection).
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun ToolsPage(inaba: Inaba, workspace: HostWorkspace, edits: ProjectEdits, modules: List<Host.Module>, onBack: () -> Unit) {
    val tools = edits.project.tools
    val projectId = edits.project.id
    var servers by remember { mutableStateOf(emptyList<Mcp.McpServer>()) }
    var serversShown by rememberSaveable { mutableStateOf(true) }
    val maySeeHost = workspace.may(Server.Permission.PERMISSION_HOST_SETTINGS)
    LaunchedEffect(maySeeHost) {
        if (!maySeeHost) return@LaunchedEffect
        runCatching { inaba.mcp(workspace.hostId).listMcpServers(Mcp.ListMcpServersRequest.getDefaultInstance()).getOrThrow() }
            .onSuccess { r -> servers = r.serversList.filter { it.enabled && (it.projectIdsList.isEmpty() || projectId in it.projectIdsList) } }
    }
    Screen(stringResource(R.string.agent_tools), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
        ) {
            // A group a module, its MCP servers in it under its switch, as Settings groups a switch and what it turns on.
            for ((i, m) in modules.withIndex()) {
                val moduleOn = m.name !in tools.offModulesList
                if (i > 0) gap()
                group(buildList<Row> {
                    // Toggled in what the project has as the switch is flipped, not as the row was drawn: two flipped quickly both count.
                    add { shapes ->
                        SwitchRow(m.title.ifEmpty { m.name }, moduleOn, shapes, detail = m.description) { on ->
                            edits.setTools { toggled(offModulesList.toList(), m.name, on).let { clearOffModules().addAllOffModules(it) } }
                        }
                    }
                    if (m.name != "mcp" || servers.isEmpty()) return@buildList
                    add { shapes ->
                        SegmentedListItem(
                            onClick = { serversShown = !serversShown },
                            modifier = Modifier.folds(serversShown) { serversShown = !serversShown },
                            shapes = shapes,
                            trailingContent = { Value("%,d".format(servers.size), if (serversShown) Icons.Filled.ExpandLess else Icons.Filled.ExpandMore) },
                        ) { Text(stringResource(R.string.mcp_servers)) }
                    }
                    if (!serversShown) return@buildList
                    for (s in servers) {
                        add { shapes ->
                            SwitchRow(
                                s.name, moduleOn && s.id !in tools.offMcpServersList, shapes,
                                detail = stringResource(R.string.mcp_server_is, s.url.ifEmpty { s.command }), enabled = moduleOn,
                            ) { on -> edits.setTools { toggled(offMcpServersList.toList(), s.id, on).let { clearOffMcpServers().addAllOffMcpServers(it) } } }
                        }
                    }
                })
            }
            item { Footer(stringResource(R.string.agent_tools_detail)) }
        }
    }
}

/**
 * Which of the host's instructions this project's agents are told, and the project's own after them, as the web UI's
 * (ProjectInstructionsView). Its own are tapped to edit, switched on and off, and swiped or held to delete (InstructionRow).
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun InstructionsPage(inaba: Inaba, hostId: String, projectId: String, onBack: () -> Unit) {
    val api = remember(inaba, hostId) { inaba.instructions(hostId) }
    val scope = rememberCoroutineScope()
    val colors = MaterialTheme.colorScheme
    var loaded by remember { mutableStateOf<Instructions?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    var tries by remember { mutableIntStateOf(0) }
    // Kept across the activity being made again (turned, the theme changed), with what its editor has typed.
    var editing by rememberSaveable(stateSaver = Saver<Instruction?, ByteArray>({ it?.toByteArray() }, { Instruction.parseFrom(it) })) { mutableStateOf<Instruction?>(null) }
    var deleting by remember { mutableStateOf<Instruction?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val own = loaded?.projectsMap?.get(projectId) ?: ProjectInstructions.getDefaultInstance()
    // The host keeps the project's whole, so saves go one at a time in the order they were made, each built from the one before.
    val order = remember { Mutex() }
    val saves = remember { intArrayOf(0) }
    LaunchedEffect(tries) {
        try {
            loaded = api.getInstructions(GetInstructionsRequest.getDefaultInstance()).getOrThrow()
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
        refreshing = false
    }
    // Changes what the project has as it is now, not as the row was drawn, shows it at once and saves its whole: two
    // switches flipped quickly both count, as on the tools page. Throws so an editor stays open on a failure.
    val store: suspend (ProjectInstructions.Builder.() -> Unit) -> Unit = { change ->
        // An editor brought back (the phone turned) is up before the list is read: saving from nothing would delete the rest.
        val had = loaded ?: api.getInstructions(GetInstructionsRequest.getDefaultInstance()).getOrThrow()
        val save = ++saves[0]
        val next = (had.projectsMap[projectId] ?: ProjectInstructions.getDefaultInstance()).toBuilder().apply(change).build()
        loaded = had.toBuilder().putProjects(projectId, next).build()
        try {
            val answer = order.withLock {
                api.saveProjectInstructions(SaveProjectInstructionsRequest.newBuilder().setProjectId(projectId).setInstructions(next).build()).getOrThrow()
            }
            // A later save has what is newer on screen already; its answer has this one in it.
            if (save == saves[0]) loaded = answer
        } catch (e: Exception) {
            // What was shown was not kept: what the host has is read again.
            tries++
            throw e
        }
    }
    // In place of the one with its id, or added at the end.
    val put: suspend (Instruction) -> Unit = { i ->
        store { ownList.toList().let { own -> clearOwn().addAllOwn(if (i.id.isEmpty()) own + i else own.map { if (it.id == i.id) i else it }) } }
    }
    val save = { next: suspend () -> Unit ->
        scope.launch {
            try {
                next()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Problem.describe(e)
            }
        }
        Unit
    }
    val footer = stringResource(R.string.project_instructions_detail)
    editing?.let { i ->
        InstructionEditor(i, footer, onBack = { editing = null }) { put(it) }
        return
    }
    Screen(stringResource(R.string.instructions), onBack = onBack, background = colors.surfaceContainer) { padding ->
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.padding(padding).fillMaxSize()) {
            val all = loaded
            if (all == null) {
                Unread(error) { tries++ }
                return@PullToRefreshBox
            }
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
            ) {
                val fromHost = all.hostList.filter { it.enabled }
                if (fromHost.isNotEmpty()) {
                    item { Header(stringResource(R.string.hosts_instructions)) }
                    group(fromHost.map<Instruction, Row> { i ->
                        { shapes ->
                            SwitchRow(i.name, i.id !in own.offList, shapes, detail = i.text, detailLines = 2) { on ->
                                save { store { toggled(offList.toList(), i.id, on).let { clearOff().addAllOff(it) } } }
                            }
                        }
                    })
                }
                item { Header(stringResource(R.string.project_instructions)) }
                group(own.ownList.map<Instruction, Row> { i ->
                    { shapes ->
                        SwitchedRow(
                            i.name, i.enabled, shapes, onEdit = { editing = i }, onDelete = { deleting = i },
                            onTurn = { on -> save { store { ownList.map { if (it.id == i.id) it.toBuilder().setEnabled(on).build() else it }.let { clearOwn().addAllOwn(it) } } } },
                        ) { Text(i.text, maxLines = 2, overflow = TextOverflow.Ellipsis) }
                    }
                } + { shapes -> ActionRow(stringResource(R.string.add_instruction), Icons.Filled.Add, shapes) { editing = Instruction.newBuilder().setEnabled(true).build() } })
                item { Footer(footer) }
            }
        }
    }
    deleting?.let { i ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.delete_title, i.name)) },
            text = { Text(stringResource(R.string.delete_instruction_detail)) },
            confirmButton = {
                TextButton(onClick = {
                    deleting = null
                    save { store { ownList.filter { it.id != i.id }.let { clearOwn().addAllOwn(it) } } }
                }) { Text(stringResource(R.string.delete), color = colors.error) }
            },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/**
 * One of the things a host or a project keeps in a list and turns on and off, an instruction or an MCP server: tapped
 * to edit, switched on and off, swiped or held to edit or delete (InstructionRow in InstructionsView.swift, and the
 * row of McpServersView.swift).
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun SwitchedRow(
    title: String, on: Boolean, shapes: ListItemShapes, onEdit: () -> Unit, onDelete: () -> Unit, onTurn: (Boolean) -> Unit,
    icon: ImageVector? = null, detail: @Composable () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    val turnedOn = stringResource(R.string.turned_on)
    val actions = listOf(
        SwipeAction(R.string.edit, Icons.Outlined.Edit, colors.secondary, colors.onSecondary, onEdit),
        SwipeAction(R.string.delete, Icons.Outlined.Delete, colors.error, colors.onError, onDelete),
    )
    SwipeActions(emptyList(), actions, shapes.shape) {
        Box {
            SegmentedListItem(
                onClick = onEdit,
                onLongClick = { menu = true },
                onLongClickLabel = stringResource(R.string.more),
                shapes = shapes,
                leadingContent = icon?.let { { Icon(it, null) } },
                supportingContent = detail,
                trailingContent = { Switch(on, onTurn, Modifier.semantics { contentDescription = "$turnedOn, $title" }) },
            ) { Text(title) }
            DropdownMenu(menu, { menu = false }) {
                Item(stringResource(R.string.edit), Icons.Outlined.Edit) {
                    menu = false
                    onEdit()
                }
                Item(stringResource(R.string.delete), Icons.Outlined.Delete, danger = true) {
                    menu = false
                    onDelete()
                }
            }
        }
    }
}

/** One instruction, written: its name and what the agent is told; saved from the bar, and left open with why when it could not be (InstructionEditor). */
@Composable
internal fun InstructionEditor(instruction: Instruction, footer: String, onBack: () -> Unit, save: suspend (Instruction) -> Unit) {
    val scope = rememberCoroutineScope()
    var name by rememberSaveable { mutableStateOf(instruction.name) }
    var text by rememberSaveable { mutableStateOf(instruction.text) }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    BackHandler(onBack = onBack)
    Screen(
        stringResource(if (instruction.id.isEmpty()) R.string.add_instruction else R.string.edit_instruction),
        onBack = onBack,
        background = MaterialTheme.colorScheme.surfaceContainer,
        actions = {
            if (busy) {
                CircularProgressIndicator(Modifier.padding(horizontal = 16.dp).size(24.dp), strokeWidth = 2.dp)
            } else {
                TextButton(
                    enabled = name.isNotBlank() && text.isNotBlank(),
                    onClick = {
                        busy = true
                        scope.launch {
                            try {
                                save(instruction.toBuilder().setName(name).setText(text).build())
                                onBack()
                            } catch (e: CancellationException) {
                                throw e
                            } catch (e: Exception) {
                                problem = Problem.describe(e)
                            } finally {
                                busy = false
                            }
                        }
                    },
                ) { Text(stringResource(R.string.save)) }
            }
        },
    ) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize().imePadding(), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp)) {
            item { OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.name)) }) }
            item { Footer(footer) }
            // Markdown, as agents read it, coloured as it is typed, as the iPhone's editor colours it.
            item {
                val dark = MaterialTheme.colorScheme.surface.luminance() < 0.5f
                OutlinedTextField(
                    text, { text = it }, Modifier.fillMaxWidth().padding(top = 8.dp), minLines = 12, label = { Text(stringResource(R.string.agent_is_told)) },
                    textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
                    visualTransformation = remember(dark) { VisualTransformation { TransformedText(coloured(it.text, "markdown", dark), OffsetMapping.Identity) } },
                )
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/**
 * Whose browser profile a project's threads use and their Chrome switches, kept in the host's browser settings; linked
 * only where the host has the browser module, to those who may see its settings (ProjectBrowserSection).
 */
@Composable
private fun BrowserPage(inaba: Inaba, hostId: String, projectId: String, onBack: () -> Unit) {
    val api = remember(inaba, hostId) { inaba.browser(hostId) }
    val scope = rememberCoroutineScope()
    var settings by remember { mutableStateOf<Browser.BrowserSettings?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    var saving by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    var resetting by remember { mutableStateOf(false) }
    // The named profile picked; empty for the project's own.
    var profile by rememberSaveable { mutableStateOf("") }
    var flags by rememberSaveable { mutableStateOf("") }
    // Whether they were taken from the host once: read again after the activity is made again, what was typed stays.
    var taken by rememberSaveable { mutableStateOf(false) }
    val take = {
        val own = settings?.projectsMap?.get(projectId)
        profile = own?.profile.orEmpty()
        flags = showFlags(own?.flagsList.orEmpty())
    }
    LaunchedEffect(tries) {
        try {
            settings = api.getBrowserSettings(Browser.GetBrowserSettingsRequest.getDefaultInstance()).getOrThrow()
            error = null
            if (!taken) take()
            taken = true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
    }
    // The module's settings are saved as a whole, as the web UI's useModuleSettings does (ModuleSettings.save).
    val write = { call: suspend () -> Browser.BrowserSettings, then: () -> Unit ->
        if (!saving) {
            saving = true
            scope.launch {
                try {
                    settings = call()
                    then()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = Problem.describe(e)
                    then()
                } finally {
                    saving = false
                }
            }
        }
    }
    val store = {
        settings?.let { s ->
            val entry = projectBrowserEntry(profile, nonEmptyLines(flags))
            val next = s.toBuilder().apply { if (entry == null) removeProjects(projectId) else putProjects(projectId, entry) }.build()
            write({ api.saveBrowserSettings(next).getOrThrow() }, take)
        }
        Unit
    }
    Screen(stringResource(R.string.browser), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        val s = settings
        if (s == null) {
            Box(Modifier.padding(padding).fillMaxSize()) { Unread(error) { tries++ } }
            return@Screen
        }
        LazyColumn(
            Modifier.padding(padding).fillMaxSize().imePadding(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            item {
                val picks = listOf(Pick("", stringResource(R.string.project_own))) + s.profilesList.map { Pick(it, it) }
                PickerRow(stringResource(R.string.browser_profile), profile, picks, ListItemDefaults.segmentedShapes(0, 1)) { p ->
                    if (!saving) {
                        profile = p
                        store()
                    }
                }
            }
            item {
                val mono = MaterialTheme.typography.bodyLarge.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)
                OutlinedTextField(
                    flags, { flags = it }, Modifier.fillMaxWidth(), enabled = !saving, minLines = 2, maxLines = 6, textStyle = mono,
                    label = { Text(stringResource(R.string.chrome_switches)) }, placeholder = { Text("--proxy-server=http://127.0.0.1:8080", style = mono) },
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
                )
            }
            item { Button(onClick = store, enabled = !saving, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.save)) } }
            // A named profile is shared, so it is reset or deleted in the host's settings, where its other projects show.
            if (profile.isEmpty()) {
                item {
                    TextButton(onClick = { resetting = true }, enabled = !saving, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.reset_profile), color = if (saving) Color.Unspecified else MaterialTheme.colorScheme.error)
                    }
                }
            }
            item { Footer(stringResource(R.string.browser_detail)) }
        }
    }
    if (resetting) {
        AlertDialog(
            onDismissRequest = { resetting = false },
            title = { Text(stringResource(R.string.reset_title, stringResource(R.string.this_projects_profile))) },
            text = { Text(stringResource(R.string.reset_detail)) },
            confirmButton = {
                TextButton(onClick = {
                    resetting = false
                    write({ api.deleteBrowserProfile(Browser.DeleteBrowserProfileRequest.newBuilder().setProjectId(projectId).build()).getOrThrow() }) {}
                }) { Text(stringResource(R.string.reset), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { resetting = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
