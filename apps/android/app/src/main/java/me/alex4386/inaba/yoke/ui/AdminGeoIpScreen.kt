package me.alex4386.inaba.yoke.ui

import android.text.format.DateUtils
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.bytes

/**
 * GeoIP, for administrators: whether the server names where sign-ins were used from, from which database, how it
 * stands, and an address to try (GeoIpView in Admin/GeoIpView.swift, geoip-panel.tsx in the web UI). A database is
 * uploaded from the web UI: a phone rarely holds an MMDB file, and the web UI takes one of any size.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun GeoIpScreen(inaba: Inaba, to: AdminRoutes) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var state by remember { mutableStateOf<Server.GeoIp?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var path by rememberSaveable { mutableStateOf("") }
    var ip by rememberSaveable { mutableStateOf("") }
    var found by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        attempt({ error = it }) {
            state = inaba.admin.getGeoIp(Server.GetGeoIpRequest.getDefaultInstance()).getOrThrow()
            error = null
        }
    }
    val settings = state?.settings
    val status = state?.status
    val source = settings?.source?.takeIf { it != Server.GeoIpSource.GEO_IP_SOURCE_UNSPECIFIED } ?: Server.GeoIpSource.GEO_IP_SOURCE_DB_IP_LITE
    LaunchedEffect(settings?.path) { if (settings != null) path = settings.path }
    // A download runs on the server after the switch: its status is read again until it is over.
    val waiting = settings?.enabled == true && (status?.updating == true || (status?.loaded != true && status?.lastError.isNullOrEmpty()))
    if (waiting) Every(3000, waiting) { load() }
    val save = { change: Server.GeoIpSettings.Builder.() -> Unit ->
        scope.launch {
            busy = true
            val request = Server.GeoIpSettings.newBuilder().setEnabled(settings?.enabled ?: false).setSource(source).setPath(settings?.path.orEmpty()).apply(change).build()
            attempt({ problem = it }) { state = inaba.admin.setGeoIp(request).getOrThrow() }
            busy = false
        }
        Unit
    }
    val lookup = {
        scope.launch {
            val local = context.getString(R.string.local_network)
            val nowhere = context.getString(R.string.geoip_nowhere)
            attempt({ found = it }) {
                val r = inaba.admin.lookupGeoIp(Server.LookupGeoIpRequest.newBuilder().setIp(ip.trim()).build()).getOrThrow()
                found = if (r.localNetwork) local else r.location.ifEmpty { nowhere }
            }
        }
        Unit
    }
    val at = { t: com.google.protobuf.Timestamp -> DateUtils.formatDateTime(context, ThreadLog.ms(t), DATE or DateUtils.FORMAT_SHOW_TIME) }
    AdminScreen(stringResource(R.string.geoip), to::back, state != null, error, load) {
        item { Footer(stringResource(R.string.geoip_detail)) }
        item {
            Group(buildList<SheetRow> {
                add { SwitchRow(stringResource(R.string.geoip_enabled), settings?.enabled == true, it, detail = stringResource(R.string.geoip_enabled_detail), enabled = !busy) { on -> save { setEnabled(on) } } }
                add {
                    PickerRow(
                        stringResource(R.string.geoip_source), source.number.toString(),
                        listOf(
                            Pick(Server.GeoIpSource.GEO_IP_SOURCE_DB_IP_LITE.number.toString(), stringResource(R.string.geoip_dbip)),
                            Pick(Server.GeoIpSource.GEO_IP_SOURCE_UPLOADED.number.toString(), stringResource(R.string.geoip_uploaded)),
                            Pick(Server.GeoIpSource.GEO_IP_SOURCE_FILE.number.toString(), stringResource(R.string.geoip_file)),
                        ) + if (!status?.maxmindEdition.isNullOrEmpty() || source == Server.GeoIpSource.GEO_IP_SOURCE_MAXMIND) {
                            // MaxMind is offered only when the server's configuration file sets up an account.
                            listOf(Pick(Server.GeoIpSource.GEO_IP_SOURCE_MAXMIND.number.toString(), stringResource(R.string.geoip_maxmind, status?.maxmindEdition.orEmpty())))
                        } else emptyList(),
                        it, enabled = !busy,
                    ) { picked -> save { setSource(Server.GeoIpSource.forNumber(picked.toInt())) } }
                }
                if (source == Server.GeoIpSource.GEO_IP_SOURCE_FILE) add { shapes ->
                    SegmentedListItem(shapes = shapes, trailingContent = { TextButton(onClick = { save { setPath(path.trim()) } }, enabled = !busy && path.isNotBlank()) { Text(stringResource(R.string.save)) } }) {
                        OutlinedTextField(path, { path = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.geoip_path)) }, keyboardOptions = CODE)
                    }
                }
            })
        }
        item {
            Footer(stringResource(when (source) {
                Server.GeoIpSource.GEO_IP_SOURCE_FILE -> R.string.geoip_path_detail
                Server.GeoIpSource.GEO_IP_SOURCE_MAXMIND -> R.string.geoip_maxmind_detail
                Server.GeoIpSource.GEO_IP_SOURCE_UPLOADED -> if (status?.hasUpload == true) R.string.geoip_upload_detail else R.string.geoip_no_upload
                else -> R.string.geoip_dbip_detail
            }))
        }
        item { Header(stringResource(R.string.geoip_status)) }
        item {
            Group(buildList<SheetRow> {
                when {
                    status?.updating == true -> add { shapes ->
                        SegmentedListItem(shapes = shapes, trailingContent = { CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp) }) { Text(stringResource(R.string.geoip_updating)) }
                    }
                    status?.loaded == true -> {
                        add { ValueRow(stringResource(R.string.database), it) { Plain(status.databaseType) } }
                        add { ValueRow(stringResource(R.string.geoip_built), it) { Plain(at(status.builtAt)) } }
                        add { ValueRow(stringResource(R.string.geoip_size), it) { Plain(bytes(status.fileBytes)) } }
                        add { ValueRow(stringResource(R.string.geoip_updated), it) { Plain(at(status.updatedAt)) } }
                    }
                    else -> add { shapes -> SegmentedListItem(shapes = shapes) { Text(stringResource(R.string.geoip_not_loaded)) } }
                }
            })
        }
        status?.lastError?.takeIf { it.isNotEmpty() }?.let { item { Footer(it, MaterialTheme.colorScheme.error) } }
        if (status?.loaded == true) {
            item { Header(stringResource(R.string.geoip_lookup)) }
            item {
                SegmentedListItem(
                    shapes = ListItemDefaults.segmentedShapes(0, 1),
                    supportingContent = found?.let { { Text(it) } },
                    trailingContent = { TextButton(onClick = lookup, enabled = ip.isNotBlank()) { Text(stringResource(R.string.geoip_lookup_button)) } },
                ) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        OutlinedTextField(ip, { ip = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.ip_address)) }, keyboardOptions = CODE)
                    }
                }
            }
        }
        item { CreditFooter(status?.credit?.takeIf { status.hasCredit() }) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
