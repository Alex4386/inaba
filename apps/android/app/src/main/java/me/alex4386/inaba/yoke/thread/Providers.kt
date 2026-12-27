package me.alex4386.inaba.yoke.thread

import inaba.v1.Host

// The text forms a host's agents are edited in, and what is worked out of them and the ACP registry: InabaKit's
// HostAdmin.swift, and the sums of Inaba Yoke's HostSettings/ProvidersView.swift and AddProviderView.swift.

/** A status this old is checked again when the list opens (ProvidersView.load). */
private const val STALE_MS = 600_000L

/** "KEY=value" lines, as env files read, to a map; a line without the separator is a key with no value. Mirrors HostAdmin.pairs. */
fun pairs(text: String, separator: String): Map<String, String> = buildMap {
    for (raw in text.lines()) {
        val line = raw.trim()
        if (line.isEmpty()) continue
        val at = line.indexOf(separator)
        if (at < 0) put(line, "") else put(line.substring(0, at).trim(), line.substring(at + separator.length).trim())
    }
}

/** A map back to its lines, sorted by key so it reads the same each time. Mirrors HostAdmin.lines. */
fun pairLines(pairs: Map<String, String>, separator: String): String = pairs.toSortedMap().map { (k, v) -> "$k$separator$v" }.joinToString("\n")

/** A command as typed, split at spaces. Mirrors HostAdmin.words. */
// shortcut: an argument holding a space cannot be written this way, as in the web UI and iOS; edit the config file for that.
fun words(text: String): List<String> = text.split(Regex("\\s+")).filter { it.isNotEmpty() }

/**
 * Whether id can name an agent, so Add is off for one the host would refuse. iOS asks libinaba (HostAdmin.validProviderID);
 * its JNI has no such call yet, so this is a copy of internal/rules/provider.go's rule, and the host still has the last word.
 */
fun validProviderID(id: String): Boolean = Regex("[a-z0-9][a-z0-9_-]{0,39}").matches(id)

/** The package an agent of the registry runs, without its version. */
private fun packageOf(a: Host.AcpAgent): String? {
    // The package npx or uvx runs, or else the program itself: agy, not the acp that several are started with.
    val name = a.commandList.getOrNull(when (a.commandList.firstOrNull()) { "npx" -> 2; "uvx" -> 1; else -> 0 }) ?: return null
    // A scope's @ leads the name; a version's follows it.
    val at = name.lastIndexOf('@')
    return (if (at > 0) name.substring(0, at) else name).substringBefore("==")
}

/**
 * The picture for a provider: its own, else the registry's for the agent its command runs, else for the one its id
 * names; null when it has none. Mirrors HostAdmin.agentIcon.
 */
fun agentIcon(id: String, command: List<String>, icon: String, registry: List<Host.AcpAgent>): String? {
    if (icon.isNotEmpty()) return icon
    val ran = registry.firstOrNull { a ->
        val name = packageOf(a)
        !name.isNullOrEmpty() && command.any { it == name || it.startsWith("$name@") || it.startsWith("$name==") }
    }
    // The id the host suggests is made free with -2, -3…: claude-2 is still Claude.
    val base = { s: String -> s.replace(Regex("-\\d+$"), "") }
    val named = registry.firstOrNull { it.id == id || it.id == "$id-acp" || (it.providerId.isNotEmpty() && base(it.providerId) == base(id)) }
    return (ran ?: named)?.icon?.ifEmpty { null }
}

/** Whether an agent that is offered was never checked, or long enough ago to check again (ProvidersView.load). */
fun providersStale(configs: List<Host.ProviderConfig>, now: Long = System.currentTimeMillis()): Boolean =
    configs.any { it.enabled && !it.builtin && (!it.status.hasCheckedAt() || ThreadLog.ms(it.status.checkedAt) < now - STALE_MS) }

/** When the agents were last checked, in milliseconds; null when none was (ProvidersView.checkedAt). */
fun providersCheckedAt(configs: List<Host.ProviderConfig>): Long? = configs.filter { it.status.hasCheckedAt() }.maxOfOrNull { ThreadLog.ms(it.status.checkedAt) }

/** The provider an agent of the registry would be added as, to look over before adding (AddProviderView.config). */
fun providerFrom(a: Host.AcpAgent): Host.ProviderConfig = Host.ProviderConfig.newBuilder()
    // A host too old to suggest an id offers the registry's.
    .setId(a.providerId.ifEmpty { a.id }).setDisplayName(a.name).setEnabled(true)
    .addAllCommand(a.commandList).putAllEnv(a.envMap).addAllTerminal(a.terminalList).addAllTerminalResume(a.terminalResumeList)
    .build()

/** The registry's agents that say what was typed, in their name or what they are; all of them for nothing typed. */
fun agentsMatching(agents: List<Host.AcpAgent>, query: String): List<Host.AcpAgent> {
    val q = query.trim().lowercase()
    return agents.filter { q.isEmpty() || q in it.name.lowercase() || q in it.description.lowercase() }
}

/** A provider's models that say what was typed, in their name or value (ProviderModelsView.listed). */
fun modelsMatching(models: List<Host.SessionOption.Choice>, query: String): List<Host.SessionOption.Choice> {
    val q = query.trim().lowercase()
    return models.filter { q.isEmpty() || q in it.name.lowercase() || q in it.value.lowercase() }
}

/** A provider with these of its models left out of the pickers, in the models' own order (ProviderModelsView.save). */
fun hidingModels(saved: Host.ProviderConfig, hidden: Set<String>): Host.ProviderConfig =
    saved.toBuilder().clearHiddenModels().addAllHiddenModels(saved.modelsList.map { it.value }.filter { it in hidden }).build()

/**
 * A provider as edited on its page: what the page can change laid over what the host has. A built-in one keeps how it
 * runs; the commands are as typed, split at spaces, and a variable without a name is left out, the last of a name
 * winning (ProviderDetailView.edited).
 */
fun editedProvider(
    saved: Host.ProviderConfig, icon: String, displayName: String, enabled: Boolean, promptSuggestions: Boolean,
    command: String, terminal: String, resume: String, env: List<Pair<String, String>>,
): Host.ProviderConfig {
    val c = saved.toBuilder().setIcon(icon).setDisplayName(displayName).setEnabled(enabled)
    if (saved.builtin) return c.build()
    return c.setNoPromptSuggestions(!promptSuggestions)
        .clearCommand().addAllCommand(words(command)).clearTerminal().addAllTerminal(words(terminal)).clearTerminalResume().addAllTerminalResume(words(resume))
        .clearEnv().putAllEnv(env.map { it.first.trim() to it.second }.filter { it.first.isNotEmpty() }.toMap())
        .build()
}
