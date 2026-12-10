package me.alex4386.inaba.yoke.ui

import android.Manifest
import android.content.pm.PackageManager
import android.icu.text.ListFormatter
import android.os.Build
import android.text.format.DateUtils
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.NotificationsActive
import androidx.compose.material.icons.outlined.NotificationsOff
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.PhoneIphone
import androidx.compose.material.icons.outlined.Tag
import androidx.compose.material.icons.outlined.Webhook
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.Push
import me.alex4386.inaba.yoke.thread.ChannelEvents
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.capped

// Settings > Notifications: Inaba Yoke's Settings/DevicesView.swift, ChannelsView.swift, ChannelForm.swift and
// MutedView.swift. How this device itself gets them (Off, From the server, FCM) is chosen in Settings, above the
// rows that lead here.

/** How long ago, as the system says it: "5 minutes ago", "Yesterday". */
private fun ago(ms: Long): String = DateUtils.getRelativeTimeSpanString(ms, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString()

/** A question before something is taken away: its name, what follows, and the word that does it, in the error color. */
@Composable
internal fun ConfirmDialog(title: String, text: String, confirm: String, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(text) },
        confirmButton = {
            TextButton(onClick = {
                onDismiss()
                onConfirm()
            }) { Text(confirm, color = MaterialTheme.colorScheme.error) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

// Devices

/**
 * Every device of the account that gets notifications: browsers and apps, to test or remove, under whether this one
 * gets them (DevicesView.swift). Which of Android's two ways they come by is Settings' to choose; turned on here, it is
 * the one Push.best picks.
 */
@Composable
internal fun DevicesScreen(app: YokeApp, inaba: Inaba, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var mode by remember { mutableStateOf(app.store.pushMode) }
    val failure by Push.problem.collectAsState()
    // Whether the system lets the app post any.
    var allowed by remember { mutableStateOf(NotificationManagerCompat.from(context).areNotificationsEnabled()) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { allowed = NotificationManagerCompat.from(context).areNotificationsEnabled() }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { allowed = it }
    var turning by remember { mutableStateOf(false) }
    var devices by remember { mutableStateOf<List<Server.PushDevice>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var removing by remember { mutableStateOf<Server.PushDevice?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var sent by remember { mutableStateOf<String?>(null) }
    // The id the server gave this device, when its notifications come through FCM.
    var own by remember { mutableStateOf(app.store.relayDevice) }
    // Over its own connection it is no device of the server's, so the list has no row for it: said, not left to wonder at.
    val direct = mode == PushMode.DIRECT
    val browser = stringResource(R.string.browser)
    val name = { d: Server.PushDevice -> d.label.ifEmpty { browser } }
    val load: suspend () -> Unit = {
        error = null
        attempt({ error = it }) { devices = inaba.notifications.listDevices(Server.ListDevicesRequest.getDefaultInstance()).getOrThrow().devicesList }
    }
    val test = { d: Server.PushDevice ->
        scope.launch {
            attempt({ problem = it }) {
                inaba.notifications.testDevice(Server.TestDeviceRequest.newBuilder().setId(d.id).build()).getOrThrow()
                sent = name(d)
                load()
            }
        }
        Unit
    }
    val remove = { d: Server.PushDevice ->
        scope.launch {
            attempt({ problem = it }) {
                inaba.notifications.deleteDevice(Server.DeleteDeviceRequest.newBuilder().setId(d.id).build()).getOrThrow()
                devices = devices?.filter { it.id != d.id }
                // Its own: forgotten here too, and registered again when the app is next opened (Pusher.removed; MainActivity.onStart).
                if (d.id == own) {
                    app.store.relayDevice = null
                    own = null
                }
            }
        }
        Unit
    }
    val turn = { on: Boolean ->
        if (!turning) {
            turning = true
            scope.launch {
                try {
                    Push.choose(app, if (on) Push.best(inaba) else PushMode.OFF)
                    // The battery prompt, should it be the app's own connection.
                    if (on) Push.turnedOn.value++
                    mode = app.store.pushMode
                    own = app.store.relayDevice
                    if (on && Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                        permission.launch(Manifest.permission.POST_NOTIFICATIONS)
                    }
                    load()
                } finally {
                    turning = false
                }
            }
        }
    }
    // Registered since the list was read, as it is a moment after being turned on: its row is there to see.
    val registrations by Push.registrations.collectAsState()
    LaunchedEffect(registrations) {
        if (devices != null) {
            own = app.store.relayDevice
            load()
        }
    }
    AccountList(
        stringResource(R.string.devices), onBack, devices, error, load,
        top = {
            item(key = "this device") {
                ListItem(
                    checked = mode != PushMode.OFF, onCheckedChange = { turn(it) },
                    enabled = !turning,
                    trailingContent = { Switch(mode != PushMode.OFF, null, enabled = !turning) },
                ) { Text(stringResource(R.string.get_notifications_here)) }
            }
            if (mode != PushMode.OFF) {
                item(key = "this device's state") {
                    when {
                        // On, and the system shows none of it: where to turn them on.
                        !allowed -> {
                            TextButton(onClick = { Push.notificationSettings(context) }, Modifier.padding(horizontal = 4.dp)) { Text(stringResource(R.string.turn_on_in_settings)) }
                            Footer(stringResource(R.string.notifications_denied))
                        }
                        mode == PushMode.RELAY && failure != null -> {
                            TextButton(onClick = { Push.apply(app) }, Modifier.padding(horizontal = 4.dp)) { Text(stringResource(R.string.try_again)) }
                            Footer(failure!!, MaterialTheme.colorScheme.error)
                        }
                        mode == PushMode.RELAY -> Footer(stringResource(R.string.push_sealed_detail))
                        else -> Footer(stringResource(R.string.devices_direct_detail))
                    }
                }
            }
        },
        empty = {
            Unavailable(Icons.Outlined.NotificationsOff, stringResource(R.string.no_devices), stringResource(R.string.no_devices_detail))
        },
    ) { list ->
        items(list, key = { it.id }) { d ->
            val platform = stringResource(
                when (d.platform) {
                    Server.PushPlatform.PUSH_PLATFORM_APNS -> R.string.platform_apple
                    Server.PushPlatform.PUSH_PLATFORM_FCM -> R.string.platform_android
                    else -> R.string.platform_web
                },
            )
            ActedRow(
                name(d),
                if (d.hasLastUsedAt()) stringResource(R.string.device_last_used, platform, ago(ThreadLog.ms(d.lastUsedAt))) else stringResource(R.string.device_never_used, platform),
                listOf(
                    RowAction(R.string.send_test, Icons.AutoMirrored.Outlined.Send, swipe = true) { test(d) },
                    RowAction(R.string.remove, Icons.Outlined.Delete, danger = true) { removing = d },
                ),
                leading = {
                    Icon(
                        when (d.platform) {
                            Server.PushPlatform.PUSH_PLATFORM_APNS -> Icons.Outlined.PhoneIphone
                            Server.PushPlatform.PUSH_PLATFORM_FCM -> Icons.Outlined.PhoneAndroid
                            else -> Icons.Outlined.Language
                        },
                        null,
                    )
                },
                trailing = if (d.id == own) ({ Text(stringResource(R.string.this_device)) }) else null,
            )
        }
    }
    removing?.let { d ->
        ConfirmDialog(
            name(d), stringResource(if (d.id == own) R.string.remove_this_device_detail else R.string.remove_device_detail),
            stringResource(R.string.remove_device), { removing = null },
        ) { remove(d) }
    }
    sent?.let { ProblemDialog(stringResource(R.string.test_sent), stringResource(R.string.test_sent_detail, it)) { sent = null } }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

// Channels

/** A field of where a channel delivers, named as in its config message. */
private class ChannelField(val key: String, val label: Int, val secure: Boolean = false, val optional: Boolean = false, val placeholder: String = "", val url: Boolean = false)

/** A channel's kind: its name, mark, help, and the fields where it delivers (ChannelKind in ChannelsView.swift). */
private enum class ChannelKind(val brand: String, val icon: ImageVector, val help: Int, val fields: List<ChannelField>) {
    // Named by the app's own word; the others by their makers'.
    WEBHOOK("", Icons.Outlined.Webhook, R.string.channel_help_webhook, listOf(ChannelField("url", R.string.address, placeholder = "https://", url = true))),
    NTFY(
        "ntfy", Icons.Outlined.NotificationsActive, R.string.channel_help_ntfy,
        listOf(
            ChannelField("serverUrl", R.string.server, placeholder = "https://ntfy.sh", url = true), ChannelField("topic", R.string.topic),
            ChannelField("accessToken", R.string.access_token_optional, secure = true, optional = true),
        ),
    ),
    DISCORD("Discord", Icons.Outlined.Forum, R.string.channel_help_discord, listOf(ChannelField("webhookUrl", R.string.webhook_address, secure = true, placeholder = "https://discord.com/api/webhooks/…"))),
    SLACK("Slack", Icons.Outlined.Tag, R.string.channel_help_slack, listOf(ChannelField("webhookUrl", R.string.webhook_address, secure = true, placeholder = "https://hooks.slack.com/…"))),
    TELEGRAM("Telegram", Icons.AutoMirrored.Outlined.Send, R.string.channel_help_telegram, listOf(ChannelField("botToken", R.string.bot_token, secure = true), ChannelField("chatId", R.string.chat_id)));

    @Composable
    fun title(): String = brand.ifEmpty { stringResource(R.string.webhook) }

    /** Where it delivers, from the fields as typed. */
    fun config(to: Server.NotificationChannel.Builder, typed: Map<String, String>) {
        val f = { key: String -> typed[key].orEmpty().trim() }
        when (this) {
            WEBHOOK -> to.setWebhook(Server.WebhookChannel.newBuilder().setUrl(f("url")))
            NTFY -> to.setNtfy(Server.NtfyChannel.newBuilder().setServerUrl(f("serverUrl")).setTopic(f("topic")).setAccessToken(f("accessToken")))
            DISCORD -> to.setDiscord(Server.DiscordChannel.newBuilder().setWebhookUrl(f("webhookUrl")))
            SLACK -> to.setSlack(Server.SlackChannel.newBuilder().setWebhookUrl(f("webhookUrl")))
            TELEGRAM -> to.setTelegram(Server.TelegramChannel.newBuilder().setBotToken(f("botToken")).setChatId(f("chatId")))
        }
    }

    companion object {
        fun of(c: Server.NotificationChannel): ChannelKind = when (c.configCase) {
            Server.NotificationChannel.ConfigCase.WEBHOOK -> WEBHOOK
            Server.NotificationChannel.ConfigCase.NTFY -> NTFY
            Server.NotificationChannel.ConfigCase.DISCORD -> DISCORD
            Server.NotificationChannel.ConfigCase.SLACK -> SLACK
            Server.NotificationChannel.ConfigCase.TELEGRAM -> TELEGRAM
            else -> entries.find { it.name.equals(c.kind, ignoreCase = true) } ?: WEBHOOK
        }
    }
}

/** What a channel is called: its label, or its kind's name. */
@Composable
private fun channelName(c: Server.NotificationChannel): String = c.label.ifEmpty { ChannelKind.of(c).title() }

/** An event's name as people read it, by the server's name for it; one newer than this build shows as the server names it (ChannelKind.event). */
@Composable
private fun eventName(event: String): String = when (event) {
    "turn.ended" -> stringResource(R.string.event_turn_ended)
    "turn.failed" -> stringResource(R.string.event_turn_failed)
    "input.needed" -> stringResource(R.string.event_input_needed)
    "agent.notified" -> stringResource(R.string.event_agent_notified)
    else -> event
}

/** The account's other ways to hear about threads beside its devices: webhook, ntfy, Discord, Slack, Telegram (ChannelsView.swift). */
@Composable
internal fun ChannelsScreen(inaba: Inaba, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    var channels by remember { mutableStateOf<List<Server.NotificationChannel>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var adding by rememberSaveable { mutableStateOf(false) }
    // By id, kept with what is typed in its sheet when the activity is made again.
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    val editing = editingId?.let { id -> channels?.find { it.id == id } }
    var removing by remember { mutableStateOf<Server.NotificationChannel?>(null) }
    var busy by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var tested by remember { mutableStateOf<Pair<String, Server.ChannelDelivery>?>(null) }
    // A new webhook's signing secret, shown this once. Kept over rotation: it cannot be asked for again.
    var secret by rememberSaveable { mutableStateOf("") }
    val load: suspend () -> Unit = {
        error = null
        attempt({ error = it }) { channels = inaba.notifications.listChannels(Server.ListChannelsRequest.getDefaultInstance()).getOrThrow().channelsList }
    }
    val toggle = { c: Server.NotificationChannel, on: Boolean ->
        scope.launch {
            val put = { enabled: Boolean -> channels = channels?.map { if (it.id == c.id) it.toBuilder().setEnabled(enabled).build() else it } }
            // The switch stays where it was put while the server answers.
            put(on)
            busy = c.id
            attempt({
                put(c.enabled)
                problem = it
            }) {
                // Where it delivers is set once and comes back without its credentials: not sent again.
                inaba.notifications.updateChannel(
                    Server.NotificationChannel.newBuilder().setId(c.id).setLabel(c.label).addAllEvents(c.eventsList).setAutomationsOnly(c.automationsOnly).setEnabled(on).build(),
                ).getOrThrow()
                load()
            }
            busy = null
        }
        Unit
    }
    val test = { c: Server.NotificationChannel, name: String ->
        if (busy == null) {
            scope.launch {
                busy = c.id
                attempt({ problem = it }) {
                    tested = name to inaba.notifications.testChannel(Server.TestChannelRequest.newBuilder().setId(c.id).build()).getOrThrow()
                    load()
                }
                busy = null
            }
        }
    }
    val remove = { c: Server.NotificationChannel ->
        scope.launch {
            attempt({ problem = it }) {
                inaba.notifications.deleteChannel(Server.DeleteChannelRequest.newBuilder().setId(c.id).build()).getOrThrow()
                channels = channels?.filter { it.id != c.id }
            }
        }
        Unit
    }
    AccountList(
        stringResource(R.string.channels), onBack, channels, error, load,
        actions = { IconButton(onClick = { adding = true }) { Icon(Icons.Filled.Add, stringResource(R.string.add_channel)) } },
        empty = {
            Unavailable(Icons.Outlined.Notifications, stringResource(R.string.no_channels), stringResource(R.string.no_channels_detail)) {
                Button(onClick = { adding = true }) { Text(stringResource(R.string.add_channel)) }
            }
        },
    ) { list ->
        items(list, key = { it.id }) { c ->
            val name = channelName(c)
            val names = c.eventsList.map { eventName(it) }
            val events = when {
                names.isEmpty() -> stringResource(R.string.all_events)
                // The language's own "a, b and c"; a comma below Android 8, which has no such list.
                Build.VERSION.SDK_INT >= 26 -> ListFormatter.getInstance().format(names)
                else -> names.joinToString(", ")
            }
            val last = if (c.hasLastDelivery()) c.lastDelivery else null
            val failed = last != null && last.error.isNotEmpty()
            val delivery = when {
                last == null -> stringResource(R.string.nothing_sent_yet)
                failed -> null
                else -> stringResource(R.string.channel_delivered, last.status, ago(ThreadLog.ms(last.time)))
            }
            ActedRow(
                name,
                listOfNotNull(events, if (c.automationsOnly) stringResource(R.string.automations_only) else null, delivery).joinToString("\n"),
                listOf(
                    RowAction(R.string.send_test, Icons.AutoMirrored.Outlined.Send, swipe = true) { test(c, name) },
                    RowAction(R.string.edit, Icons.Outlined.Edit) { editingId = c.id },
                    RowAction(R.string.delete, Icons.Outlined.Delete, danger = true) { removing = c },
                ),
                // Both from the end, as the iPhone's row has them (ChannelsView).
                swipeFromEnd = true,
                busy = busy == c.id,
                leading = { Icon(ChannelKind.of(c).icon, null) },
                // Its own stop for TalkBack, so named by its channel.
                trailing = { Switch(c.enabled, { toggle(c, it) }, Modifier.semantics { contentDescription = name }) },
                failure = if (failed && last != null) stringResource(R.string.channel_failed, ago(ThreadLog.ms(last.time)), last.error) else null,
            )
        }
        item { Footer(stringResource(R.string.channels_detail)) }
    }
    if (adding || editing != null) {
        ChannelSheet(
            inaba, editing,
            onDismiss = {
                adding = false
                editingId = null
            },
            onSaved = {
                adding = false
                editingId = null
                secret = it
                scope.launch { load() }
            },
        )
    }
    if (secret.isNotEmpty()) {
        // Left with Done alone, not by a tap beside it nor by back: it cannot be shown again.
        AlertDialog(
            onDismissRequest = {},
            properties = DialogProperties(dismissOnBackPress = false, dismissOnClickOutside = false),
            title = { Text(stringResource(R.string.signing_secret)) },
            text = { SecretShown(stringResource(R.string.signing_secret), secret, stringResource(R.string.signing_secret_detail)) },
            confirmButton = { TextButton(onClick = { secret = "" }) { Text(stringResource(R.string.done)) } },
        )
    }
    removing?.let { c ->
        ConfirmDialog(channelName(c), stringResource(R.string.delete_channel_detail), stringResource(R.string.delete_channel), { removing = null }) { remove(c) }
    }
    tested?.let { (name, d) ->
        ProblemDialog(
            stringResource(if (d.error.isEmpty()) R.string.delivered else R.string.not_delivered),
            d.error.ifEmpty { stringResource(R.string.channel_answered, name, d.status) },
        ) { tested = null }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/**
 * Adding a channel: its kind and where it delivers, then which events; or changing one's label and events, as where it
 * delivers is set once (ChannelForm.swift). onSaved is given a new webhook's signing secret, empty for any other.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun ChannelSheet(inaba: Inaba, existing: Server.NotificationChannel?, onDismiss: () -> Unit, onSaved: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    // What is typed is kept when the activity is made again: turned, or back from the app a token was copied in.
    var kind by rememberSaveable { mutableStateOf(existing?.let(ChannelKind::of) ?: ChannelKind.WEBHOOK) }
    var fields by rememberSaveable { mutableStateOf(mapOf<String, String>()) }
    var label by rememberSaveable { mutableStateOf(existing?.label.orEmpty()) }
    var events by rememberSaveable { mutableStateOf(ChannelEvents.chosen(existing?.eventsList.orEmpty())) }
    var automationsOnly by rememberSaveable { mutableStateOf(existing?.automationsOnly ?: false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val ready = !busy && events.isNotEmpty() && (existing != null || kind.fields.all { it.optional || fields[it.key].orEmpty().isNotBlank() })
    val save = {
        scope.launch {
            val req = Server.NotificationChannel.newBuilder().setLabel(label.trim()).addAllEvents(ChannelEvents.wire(events, existing?.eventsList.orEmpty())).setAutomationsOnly(automationsOnly)
            busy = true
            attempt({ error = it }) {
                if (existing != null) {
                    inaba.notifications.updateChannel(req.setId(existing.id).setEnabled(existing.enabled).build()).getOrThrow()
                    onSaved("")
                } else {
                    kind.config(req, fields)
                    onSaved(inaba.notifications.createChannel(req.build()).getOrThrow().secret)
                }
            }
            busy = false
        }
        Unit
    }
    val one = ListItemDefaults.segmentedShapes(0, 1)
    RowsSheet(stringResource(if (existing == null) R.string.add_channel else R.string.edit_channel), onDismiss) {
        if (existing == null) {
            val kinds = ChannelKind.entries.map { Pick(it.name, it.title(), it.icon) }
            PickerRow(stringResource(R.string.kind), kind.name, kinds, one, Modifier.padding(top = 16.dp)) {
                kind = ChannelKind.valueOf(it)
                fields = emptyMap()
            }
            Footer(stringResource(kind.help))
            Header(stringResource(R.string.where_it_delivers))
            for (f in kind.fields) {
                OutlinedTextField(
                    fields[f.key].orEmpty(), { fields = fields + (f.key to it) }, Modifier.fillMaxWidth().padding(top = 8.dp), singleLine = true,
                    label = { Text(stringResource(f.label)) },
                    placeholder = if (f.placeholder.isEmpty()) null else ({ Text(f.placeholder) }),
                    visualTransformation = if (f.secure) PasswordVisualTransformation() else VisualTransformation.None,
                    keyboardOptions = KeyboardOptions(
                        capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false,
                        keyboardType = if (f.secure) KeyboardType.Password else if (f.url) KeyboardType.Uri else KeyboardType.Text,
                    ),
                )
            }
        } else {
            ValueRow(stringResource(R.string.kind), one) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Icon(kind.icon, null)
                    Plain(kind.title())
                }
            }
            Footer(stringResource(R.string.channel_kind_fixed))
        }
        Header(stringResource(R.string.label))
        OutlinedTextField(
            label, { label = capped(it) }, Modifier.fillMaxWidth().padding(top = 8.dp), singleLine = true,
            label = { Text(stringResource(R.string.label)) },
            placeholder = { Text(kind.title()) },
        )
        Header(stringResource(R.string.events))
        Group(
            ChannelEvents.all.map<String, SheetRow> { e ->
                { shapes -> SwitchRow(eventName(e), e in events, shapes) { on -> events = if (on) events + e else events - e } }
            } + { shapes -> SwitchRow(stringResource(R.string.automations_only), automationsOnly, shapes) { automationsOnly = it } },
        )
        if (events.isEmpty()) Footer(stringResource(R.string.choose_event), MaterialTheme.colorScheme.error)
        if (error.isNotEmpty()) Footer(error, MaterialTheme.colorScheme.error)
        Row(Modifier.fillMaxWidth().padding(top = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End), verticalAlignment = Alignment.CenterVertically) {
            TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) }
            Button(onClick = save, enabled = ready) {
                val doing = stringResource(if (existing == null) R.string.add else R.string.save)
                if (busy) CircularProgressIndicator(Modifier.size(18.dp).semantics { contentDescription = doing }, strokeWidth = 2.dp) else Text(doing)
            }
        }
    }
}

// Muted

/**
 * The threads and projects muted on each host, to unmute. Muting quiets finished turns only; questions and failures
 * still notify (MutedView.swift).
 */
@Composable
internal fun MutedScreen(inaba: Inaba, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var groups by remember { mutableStateOf<List<Pair<Server.Host, List<Server.Snooze>>>?>(null) }
    val names = remember { mutableStateMapOf<String, String>() }
    var error by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val project = Server.SnoozeKind.SNOOZE_KIND_PROJECT
    val load: suspend () -> Unit = {
        error = null
        attempt({ error = it }) {
            val now = System.currentTimeMillis()
            val found = inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList.mapNotNull { h ->
                val live = inaba.notifications.listSnoozes(Server.ListSnoozesRequest.newBuilder().setHostId(h.id).build()).getOrThrow().snoozesList
                    .filter { !it.hasUntil() || ThreadLog.ms(it.until) > now }
                    .map { it.toBuilder().setHostId(h.id).build() }
                if (live.isEmpty()) null else h to live
            }.sortedBy { it.first.name.lowercase() }
            groups = found
            // Names are a nicety: anything the host cannot answer stays shown by its id.
            for ((h, snoozes) in found) {
                if (!h.online) continue
                if (snoozes.any { it.kind == project }) {
                    runCatching { inaba.projects(h.id).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow().projectsList }
                        .getOrNull()?.forEach { names[it.id] = it.name }
                }
                val threads = inaba.threads(h.id)
                for (s in snoozes) {
                    if (s.kind == project) continue
                    runCatching { threads.getThread(Host.GetThreadRequest.newBuilder().setThreadId(s.targetId).build()).getOrThrow() }
                        .getOrNull()?.title?.takeIf { it.isNotEmpty() }?.let { names[s.targetId] = it }
                }
            }
        }
    }
    val clear = { s: Server.Snooze ->
        scope.launch {
            attempt({ problem = it }) {
                inaba.notifications.clearSnooze(Server.ClearSnoozeRequest.newBuilder().setHostId(s.hostId).setKind(s.kind).setTargetId(s.targetId).build()).getOrThrow()
                groups = groups?.mapNotNull { (h, list) ->
                    val left = list.filter { it.targetId != s.targetId || it.hostId != s.hostId }
                    if (left.isEmpty()) null else h to left
                }
            }
        }
        Unit
    }
    AccountList(
        stringResource(R.string.muted), onBack, groups, error, load,
        empty = { Unavailable(Icons.Outlined.NotificationsOff, stringResource(R.string.nothing_muted), stringResource(R.string.nothing_muted_detail)) },
    ) { list ->
        for ((h, snoozes) in list) {
            item(key = h.id) { Header(h.name) }
            items(snoozes, key = { "${h.id}/${it.kind.number}/${it.targetId}" }) { s ->
                ActedRow(
                    names[s.targetId] ?: s.targetId,
                    if (s.hasUntil()) stringResource(R.string.until, DateUtils.formatDateTime(context, ThreadLog.ms(s.until), DATE or DateUtils.FORMAT_SHOW_TIME)) else stringResource(R.string.forever),
                    listOf(RowAction(R.string.unmute, Icons.Outlined.Notifications, swipe = true) { clear(s) }),
                    // Which of the two it is, said as well as drawn.
                    leading = {
                        if (s.kind == project) Icon(Icons.Outlined.Folder, stringResource(R.string.project)) else Icon(Icons.Outlined.ChatBubbleOutline, stringResource(R.string.thread))
                    },
                    trailing = { TextButton(onClick = { clear(s) }) { Text(stringResource(R.string.unmute)) } },
                    // One whose name could not be read shows its id, in the type of one.
                    titleFont = if (s.targetId in names) null else FontFamily.Monospace,
                )
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
