package me.alex4386.inaba.yoke.ui

import android.text.format.DateUtils
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.History
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import com.google.protobuf.Timestamp
import inaba.v1.Server
import kotlin.coroutines.cancellation.CancellationException
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.browserName

// A sign-in in full, a browser's or an app's: the device it is on and every address it was used from, the server's
// ListSignInAddresses (SignInView in Settings/SessionsView.swift, SignInDetail in the web UI's profile-panel.tsx).

/** What a sign-in's page shows of it, from its row in the list. */
internal class SignInFacts(
    val id: String, val title: String, val device: String, val os: String, val model: String, val appVersion: String,
    val createdIp: String, val created: Timestamp,
)

internal fun factsOf(s: Server.LoginSession) =
    SignInFacts(s.id, s.device.ifEmpty { browserName(s.userAgent) }, s.device, s.os, s.model, s.appVersion, s.createdIp, s.createdAt)

internal fun factsOf(a: Server.SignedInApp) = SignInFacts(a.id, a.clientName.ifEmpty { a.name }, a.device, a.os, a.model, a.appVersion, a.createdIp, a.createdAt)

/** Where an address is, as the server says: its place, or that it is inside a network. */
@Composable
internal fun placeOf(location: String, localNetwork: Boolean): String = if (localNetwork) stringResource(R.string.local_network) else location

/** Whom the server's location database asks to be credited, under a list with its locations; tapped, its page. */
@Composable
internal fun CreditFooter(credit: Server.LocationCredit?) {
    if (credit == null || credit.text.isEmpty()) return
    val uri = LocalUriHandler.current
    Text(
        credit.text,
        Modifier.clickable(enabled = credit.url.isNotEmpty()) { uri.openUri(credit.url) }.padding(horizontal = 16.dp, vertical = 8.dp),
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, textDecoration = TextDecoration.Underline,
    )
}

/** A sign-in's page, in its list's place until back. */
@Composable
internal fun SignInPage(inaba: Inaba, facts: SignInFacts, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    val context = LocalContext.current
    var read by remember { mutableStateOf<Server.ListSignInAddressesResponse?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        try {
            read = inaba.auth.listSignInAddresses(Server.ListSignInAddressesRequest.newBuilder().setId(facts.id).build()).getOrThrow()
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
    }
    val at = { t: Timestamp -> DateUtils.formatDateTime(context, ThreadLog.ms(t), DATE or DateUtils.FORMAT_SHOW_TIME) }
    val shown = listOf(
        R.string.device to facts.device, R.string.system to facts.os, R.string.model to facts.model, R.string.app_version to facts.appVersion,
        R.string.signed_in_from to facts.createdIp, R.string.signed_in to at(facts.created),
    ).filter { it.second.isNotEmpty() }
    AccountList(
        facts.title, onBack, read?.addressesList, error, load,
        top = {
            item {
                Group(shown.map { (label, value) -> { shapes -> ValueRow(stringResource(label), shapes) { Plain(value) } } })
            }
            item { Header(stringResource(R.string.addresses)) }
        },
        empty = { Unavailable(Icons.Outlined.History, stringResource(R.string.no_addresses), stringResource(R.string.addresses_detail)) },
    ) { list ->
        items(list, key = { it.ip }) { a ->
            ListItem(
                headlineContent = { Text(a.ip, fontFamily = FontFamily.Monospace) },
                supportingContent = {
                    Column {
                        placeOf(a.location, a.localNetwork).takeIf { it.isNotEmpty() }?.let { Text(it) }
                        Text(stringResource(R.string.first_last_seen, at(a.firstSeen), at(a.lastSeen)))
                    }
                },
                colors = ListItemDefaults.colors(),
            )
        }
        item { Footer(stringResource(R.string.addresses_detail)) }
        item { CreditFooter(read?.locationCredit) }
    }
}
