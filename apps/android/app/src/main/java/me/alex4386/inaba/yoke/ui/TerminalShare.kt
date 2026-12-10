package me.alex4386.inaba.yoke.ui

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.BackHand
import androidx.compose.material.icons.outlined.SmartToy
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import inaba.v1.Host
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.ShareActions
import me.alex4386.inaba.yoke.thread.ShareMode
import me.alex4386.inaba.yoke.thread.mode

// A thread's shell handed to the thread's own agent: the banner over it. Host terminals are never handed to an agent
// (decisions.md). The web's terminal-share.tsx; Inaba Yoke's TerminalShare.swift.

/** Over a terminal shared with an agent: who has it, what the agent last did, and, for one who may, taking it back. */
@Composable
internal fun ShareBanner(share: Host.TerminalShare?, actions: ShareActions?) {
    val mode = share.mode ?: return
    val thread = share!!.threadTitle.ifEmpty { stringResource(R.string.this_thread) }
    val said = stringResource(
        when (mode) {
            ShareMode.PERSON -> R.string.you_have_it_back
            ShareMode.AGENT -> R.string.agent_has_terminal
            ShareMode.IDLE -> R.string.shared_with_thread_agent
        },
        thread,
    )
    val text = if (mode != ShareMode.PERSON && share.agentAction.isNotEmpty()) "$said · ${share.agentAction}" else said
    Banner(if (mode == ShareMode.PERSON) Icons.Outlined.BackHand else Icons.Outlined.SmartToy, text) {
        if (actions != null) {
            if (mode == ShareMode.PERSON) TextButton(onClick = actions.giveBack) { Text(stringResource(R.string.give_back)) }
            else TextButton(onClick = actions.hold) { Text(stringResource(R.string.take_back)) }
            TextButton(onClick = actions.stop) { Text(stringResource(R.string.stop_sharing)) }
        }
    }
}
