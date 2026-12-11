package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.res.stringResource
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R

/**
 * MCP connections, for administrators: whether other AI agents may use inaba at /mcp as the people who let them,
 * off until one turns it on (built as GeoIpScreen is).
 */
@Composable
internal fun McpEndpointScreen(inaba: Inaba, to: AdminRoutes) {
    val scope = rememberCoroutineScope()
    var state by remember { mutableStateOf<Server.McpEndpoint?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        attempt({ error = it }) {
            state = inaba.admin.getMcpEndpoint(Server.GetMcpEndpointRequest.getDefaultInstance()).getOrThrow()
            error = null
        }
    }
    val on = state?.settings?.enabled == true
    AdminScreen(stringResource(R.string.mcp_connections), to::back, state != null, error, load) {
        item {
            Group(buildList<SheetRow> {
                add {
                    SwitchRow(stringResource(R.string.mcp_allow), on, it, detail = stringResource(R.string.mcp_allow_detail), enabled = !busy) { enabled ->
                        scope.launch {
                            busy = true
                            attempt({ problem = it }) { state = inaba.admin.setMcpEndpoint(Server.McpEndpointSettings.newBuilder().setEnabled(enabled).build()).getOrThrow() }
                            busy = false
                        }
                    }
                }
                state?.url?.takeIf { on && it.isNotEmpty() }?.let { url -> add { ValueRow(stringResource(R.string.address), it) { SelectionContainer { Plain(url) } } } }
            })
        }
        if (on) item { Footer(stringResource(if (state?.oauth == true) R.string.mcp_oauth else R.string.mcp_no_oauth)) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
