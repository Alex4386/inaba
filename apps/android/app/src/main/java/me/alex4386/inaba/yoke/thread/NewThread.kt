package me.alex4386.inaba.yoke.thread

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.getOrThrow
import inaba.v1.Files
import inaba.v1.Host
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.RecentThreadChoice
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.LiveUpdates

/** A provider's name as the host shows it, or its id without one (shownName in InabaKit's Workspace.swift). */
val Host.Provider.shownName: String get() = displayName.ifEmpty { id }

/**
 * What an agent offers in the order it is shown: the options people reach for most (model, effort, access mode) first,
 * the agent's own order breaking ties (SessionOptionRows.ordered in AgentOptions.swift).
 */
fun List<Host.SessionOption>.ordered(): List<Host.SessionOption> {
    val first = listOf("model", "thought_level", "mode")
    // sortedBy is stable, so the agent's own order is kept within a rank.
    return sortedBy { o -> first.indexOf(o.category).takeIf { it >= 0 } ?: first.size }
}

/**
 * What a new thread is started with: the values the agent offered, as changed in the form, so that what the form shows
 * is what the thread gets (NewThreadView.start).
 */
fun startOptions(offered: List<Host.SessionOption>, chosen: Map<String, String>): Map<String, String> =
    offered.asReversed().associate { it.id to it.value } + chosen

/** The host may have taken the remembered model out of its picker since it was used. */
internal fun recentModelOption(provider: Host.Provider?, recent: RecentThreadChoice?): Map<String, String> {
    val model = recent?.model ?: return emptyMap()
    if (provider == null || provider.id != recent.provider) return emptyMap()
    val option = provider.optionsList.firstOrNull { option ->
        option.category == "model" && option.choicesList.any { it.value == model }
    } ?: return emptyMap()
    return mapOf(option.id to model)
}

/**
 * The models an agent offers that say what was typed, in their name or their id; those starred alone when favorites is
 * given (ModelList.shown in AgentOptions.swift).
 */
fun Host.SessionOption.models(query: String, favorites: Set<String>?): List<Host.SessionOption.Choice> {
    val q = query.trim()
    return choicesList.filter { c -> (favorites == null || c.value in favorites) && (q.isEmpty() || c.name.says(q) || c.value.says(q)) }
}

/**
 * Starting a thread on a host: its project, agent, the agent's options, worktree and first message
 * (NewThreadView.swift). projectId is the project it was opened for, or null to pick one.
 */
class NewThread(private val app: YokeApp, private val inaba: Inaba, val hostId: String, val projectId: String?) : ViewModel() {
    private val api get() = inaba.threads(hostId)

    var projects by mutableStateOf<List<Host.Project>?>(null)
        private set
    var picked by mutableStateOf("")
        private set
    var providers by mutableStateOf<List<Host.Provider>?>(null)
        private set
    private val recent = app.store.recentThreadChoice(hostId)
    private var providerId by mutableStateOf("")

    /** Option values changed here, by option id, for the agent picked. */
    private var editedOptions by mutableStateOf<Map<String, String>>(emptyMap())
    val chosen: Map<String, String>
        get() = if (project?.newThread?.provider == "") recentModelOption(provider, recent) + editedOptions else editedOptions
    var terminalMode by mutableStateOf(false)
    var text by mutableStateOf("")

    /** The files going with the first message. */
    var attachments by mutableStateOf<List<Host.Attachment>>(emptyList())
    val attaching = Reading(viewModelScope)

    /** How much of each file going up ahead of the first message the host has, by its place, while it starts. */
    val progress = mutableStateMapOf<Int, Float>()
    var git by mutableStateOf<Host.GitStatus?>(null)
        private set
    var worktree by mutableStateOf(false)
        private set

    /** Whether the host shows the project's files: not with the files module off, nor one of before files by project. */
    var files by mutableStateOf(false)
        private set
    var branch by mutableStateOf("")
    var base by mutableStateOf("")
    var branches by mutableStateOf<List<String>>(emptyList())
        private set
    var starting by mutableStateOf(false)
        private set
    var problem by mutableStateOf<String?>(null)

    /** The thread once started, for the screen to open: kept here, as the screen may be drawn anew while it is made. */
    var started by mutableStateOf<Host.Thread?>(null)
        private set

    /** The thread a send made before its first message failed, so sending again uses it rather than making another. */
    private var made: Host.Thread? = null
    private var reading: Job? = null

    val project: Host.Project? get() = projects?.find { it.id == picked }
    val provider: Host.Provider?
        get() = providers?.let { all -> all.find { it.id == providerId } ?: all.find { it.structured } ?: all.firstOrNull() }

    /** A chat rather than a terminal; offered as one until the agents are in, so typing need not wait. */
    val structured: Boolean get() = (provider?.structured ?: true) && !(terminalMode && provider?.terminal == true)
    val branchInvalid: Boolean get() = branch.trim().let { it.isNotEmpty() && !validBranchName(it) }
    val inRepository: Boolean get() = git?.repository == true
    val canStart: Boolean
        get() = project != null && provider != null && !starting && !(worktree && branchInvalid) && (!structured || text.isNotBlank() || attachments.isNotEmpty())

    init {
        viewModelScope.launch {
            val p = async { runCatching { inaba.projects(hostId).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow().projectsList } }
            val a = async { runCatching { api.listProviders(Host.ListProvidersRequest.getDefaultInstance()).getOrThrow().providersList } }
            p.await().onSuccess { list ->
                projects = list
                if (picked.isEmpty()) pick(projectId ?: list.firstOrNull { !it.archived }?.id.orEmpty())
            }.onFailure { problem = Conversation.describe(it) }
            a.await().onSuccess { providers = it }.onFailure {
                providers = emptyList()
                problem = Conversation.describe(it)
            }
        }
    }

    /** The project's defaults, then whether it is a git repository, and its branches when a worktree is wanted. */
    fun pick(id: String) {
        picked = id
        val p = project ?: return
        val defaults = p.newThread
        // Pick Each Time starts from the last thread made on this host on this device.
        providerId = defaults.provider.ifEmpty { recent?.provider.orEmpty() }
        editedOptions = defaults.optionsMap
        worktree = defaults.worktree
        made = null
        // The last project's repository says nothing about this one's.
        git = null
        files = false
        base = ""
        branch = ""
        branches = emptyList()
        reading?.cancel()
        reading = viewModelScope.launch {
            launch { files = runCatching { inaba.files(hostId).listFolder(Files.ListFolderRequest.newBuilder().setProjectId(id).build()).getOrThrow() }.isSuccess }
            git = runCatching { inaba.git(hostId).getStatus(Host.GetGitStatusRequest.newBuilder().setProjectId(id).build()).getOrThrow() }.getOrNull()
            readBranches()
        }
    }

    /** Another agent offers other options, so what was chosen for the last one goes. */
    fun pickProvider(id: String) {
        providerId = id
        editedOptions = emptyMap()
    }

    fun choose(option: String, value: String) {
        editedOptions = editedOptions + (option to value)
    }

    fun wantWorktree(on: Boolean) {
        worktree = on
        if (on && branches.isEmpty()) viewModelScope.launch { readBranches() }
    }

    /** Read once a worktree is wanted; the current branch is the base unless another is picked. */
    private suspend fun readBranches() {
        val id = picked
        if (!worktree || !inRepository) return
        val r = runCatching { inaba.git(hostId).listBranches(Host.ListBranchesRequest.newBuilder().setProjectId(id).build()).getOrThrow() }.getOrNull()
        if (id != picked) return
        branches = r?.branchesList.orEmpty()
        // A detached HEAD has no current branch; HEAD names that commit to git.
        if (r != null && base.isEmpty()) base = r.current.ifEmpty { "HEAD" }
    }

    /**
     * Makes the thread and sends its first message, then says it started. language is the tag its agent talks in;
     * tooLong is what to say of a message over the most an agent takes.
     */
    fun start(language: String, maxChars: Int, tooLong: String) {
        val (project, provider) = (project ?: return) to (provider ?: return)
        if (!canStart) return
        val message = text.trim()
        if (message.length > maxChars) {
            problem = tooLong
            return
        }
        val chat = structured
        val files = attachments
        starting = true
        viewModelScope.launch {
            try {
                val thread = made ?: run {
                    val req = Host.CreateThreadRequest.newBuilder().setProvider(provider.id).setProjectId(project.id)
                        .setMode(if (chat) Host.ThreadMode.THREAD_MODE_STRUCTURED else Host.ThreadMode.THREAD_MODE_TERMINAL)
                        .putAllOptions(startOptions(provider.optionsList, chosen))
                        .setLanguage(language)
                    // The worktree switch only shows in a repository, so a project's default cannot ask for one elsewhere.
                    if (worktree && inRepository) req.setWorktree(Host.Worktree.newBuilder().setBranch(branch.trim()).setBase(base))
                    api.createThread(req.build()).getOrThrow().also { created ->
                        made = created
                        val model = created.optionsList.firstOrNull { it.category == "model" }?.value
                        app.store.rememberThreadChoice(hostId, RecentThreadChoice(created.provider, model))
                    }
                }
                if (chat && (message.isNotEmpty() || files.isNotEmpty())) {
                    val sent = Upload.prepare(app, api, thread.id, files, 0, progress)
                    api.startTurn(Host.StartTurnRequest.newBuilder().setThreadId(thread.id).setText(message).addAllAttachments(sent).build()).getOrThrow()
                    LiveUpdates.start(app, hostId, thread.id, thread.title.ifEmpty { provider.shownName }, thread.activitySeq)
                }
                started = thread
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Conversation.describe(e)
            } finally {
                starting = false
                progress.clear()
            }
        }
    }

    // The agent's own sessions for the project's folder (ImportSessionsView).

    /** The sessions the agent keeps for the folder; null when the agent does not list its sessions. */
    suspend fun sessions(provider: Host.Provider, project: Host.Project): List<Host.ProviderSession>? = try {
        api.listProviderSessions(Host.ListProviderSessionsRequest.newBuilder().setProvider(provider.id).setProjectId(project.id).build()).getOrThrow().sessionsList
    } catch (e: ConnectException) {
        if (e.code == Code.UNIMPLEMENTED) null else throw e
    }

    /** Makes a thread of a session, which goes on with it. */
    suspend fun take(s: Host.ProviderSession, provider: Host.Provider, project: Host.Project, language: String): Host.Thread = api.createThread(
        Host.CreateThreadRequest.newBuilder().setProvider(provider.id).setProjectId(project.id).setNativeSessionId(s.id).setTitle(s.title).setLanguage(language).build(),
    ).getOrThrow()

    suspend fun thread(id: String): Host.Thread = api.getThread(Host.GetThreadRequest.newBuilder().setThreadId(id).build()).getOrThrow()
}
