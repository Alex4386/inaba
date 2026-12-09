package me.alex4386.inaba.yoke.thread

import inaba.v1.Browser

// What adding a project and its settings work out before asking the host, as the iPhone app has it: a change to one is
// a change to the other.

/** A folder inside another, with the separator the host uses (join in AddProjectView.swift). */
fun joinPath(base: String, name: String): String {
    val sep = if ('\\' in base && '/' !in base) "\\" else "/"
    return if (base.endsWith(sep)) base + name else base + sep + name
}

/** What a folder is called: the last part of its path, or the path itself at the top of the filesystem (title in AddProjectView.swift). */
fun folderName(path: String): String = path.split('/', '\\').lastOrNull { it.isNotEmpty() } ?: path

/** Whether a typed path starts at the home folder, which only the host knows. */
fun fromHome(path: String): Boolean = path == "~" || path.startsWith("~/")

/** A path typed from ~, under the home folder the host answered (load in AddProjectView.swift). */
fun underHome(path: String, home: String): String = if (path == "~") home else joinPath(home, path.drop(2))

/**
 * The folders gone through, after going up to the enclosing one: back to it when it was the one before, else in place
 * of this one, so going up never deepens them (up in AddProjectView.swift).
 */
fun upFolder(stack: List<String>, parent: String): List<String> = when {
    stack.dropLast(1).lastOrNull() == parent -> stack.dropLast(1)
    stack.isEmpty() -> listOf(parent)
    else -> stack.dropLast(1) + parent
}

/** What a project goes without, with one more or one fewer (toggled in ProjectSettingsView.swift). */
fun toggled(off: List<String>, key: String, on: Boolean): List<String> = if (on) off.filter { it != key } else off + key

/** Non-empty lines, trimmed: Chrome's switches, one per line (HostAdmin.nonEmptyLines in InabaKit). */
fun nonEmptyLines(text: String): List<String> = text.lines().map { it.trim(' ', '\t') }.filter { it.isNotEmpty() }

/** Chrome's switches as shown, with their dashes; the host keeps them without (HostAdmin.showFlags in InabaKit). */
fun showFlags(flags: List<String>): String = flags.joinToString("\n") { "--$it" }

/**
 * A project's entry in the host's browser settings: the named profile it picked ("" for its own) and its Chrome
 * switches; null when it has neither, so the entry goes (projectBrowserEntry in InabaKit's ProjectBrowser.swift).
 */
fun projectBrowserEntry(profile: String, flags: List<String>): Browser.BrowserProfile? =
    if (profile.isEmpty() && flags.isEmpty()) null else Browser.BrowserProfile.newBuilder().setProfile(profile).addAllFlags(flags).build()
