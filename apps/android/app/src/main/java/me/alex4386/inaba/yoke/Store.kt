package me.alex4386.inaba.yoke

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import me.alex4386.inaba.yoke.thread.ProjectSort
import me.alex4386.inaba.yoke.thread.TerminalSort
import me.alex4386.inaba.yoke.thread.TerminalTheme

/** How notifications reach this device. */
enum class PushMode {
    /** None. */
    OFF,

    /** Over the app's own connection to the server (WatchNotifications), kept by a foreground service. */
    DIRECT,

    /** Through FCM and the push relay, sealed to this device's key: play builds only. */
    RELAY,
}

internal data class RecentThreadChoice(val provider: String, val model: String?)

/**
 * What the app keeps: the server it signed in to and its API token, the token sealed with a key the
 * Android Keystore holds, so the file alone does not give it away; and how notifications come.
 */
class Store(context: Context) {
    private val prefs = context.getSharedPreferences("yoke", Context.MODE_PRIVATE)

    var server: String?
        get() = prefs.getString("server", null)
        set(v) = prefs.edit().putString("server", v).apply()

    var token: String?
        get() = prefs.getString("token", null)?.let { runCatching { String(open(it)) }.getOrNull() }
        set(v) = prefs.edit().putString("token", v?.let { seal(it.toByteArray()) }).apply()

    /** The token's id, to end the sign-in on the server when signing out. */
    var tokenId: String?
        get() = prefs.getString("tokenId", null)
        set(v) = prefs.edit().putString("tokenId", v).apply()

    /** The sign-in under way: the PKCE verifier, kept while the browser has the person. */
    var verifier: String?
        get() = prefs.getString("verifier", null)
        set(v) = prefs.edit().putString("verifier", v).apply()

    /** The server the sign-in under way is for. */
    var pendingServer: String?
        get() = prefs.getString("pendingServer", null)
        set(v) = prefs.edit().putString("pendingServer", v).apply()

    /** How every host's projects are ordered, as iOS keeps it (projectSort). */
    var projectSort: ProjectSort
        get() = runCatching { ProjectSort.valueOf(prefs.getString("projectSort", null)!!) }.getOrDefault(ProjectSort.RECENT)
        set(v) = prefs.edit().putString("projectSort", v.name).apply()

    /** How every host's terminals are ordered, as iOS keeps it (terminalSort). */
    var terminalSort: TerminalSort
        get() = runCatching { TerminalSort.valueOf(prefs.getString("terminalSort", null)!!) }.getOrDefault(TerminalSort.OLDEST)
        set(v) = prefs.edit().putString("terminalSort", v.name).apply()

    /** Whether the first screen is Recent, every host's threads in one list, rather than the hosts, as iOS keeps it (recentThreads). */
    var recentThreads: Boolean
        get() = prefs.getBoolean("recentThreads", false)
        set(v) = prefs.edit().putBoolean("recentThreads", v).apply()

    /** Whether a host's screen lists its own terminals rather than its threads, as iOS keeps it (hostTerminalsShown). */
    var hostTerminals: Boolean
        get() = prefs.getBoolean("hostTerminalsShown", false)
        set(v) = prefs.edit().putBoolean("hostTerminalsShown", v).apply()

    /** The models starred in an agent's list of them: one's own, so they stay on this device, as iOS keeps them (favoriteModels). */
    var favoriteModels: Set<String>
        get() = prefs.getStringSet("favoriteModels", null).orEmpty()
        set(v) = prefs.edit().putStringSet("favoriteModels", v).apply()

    /** The last thread made on the host from this device, for Pick Each Time. */
    internal fun recentThreadChoice(hostId: String): RecentThreadChoice? {
        val provider = prefs.getString("recentThreadChoice.$hostId.provider", null) ?: return null
        val model = prefs.getString("recentThreadChoice.$hostId.model", null)
        return RecentThreadChoice(provider, model)
    }

    internal fun rememberThreadChoice(hostId: String, choice: RecentThreadChoice) {
        prefs.edit()
            .putString("recentThreadChoice.$hostId.provider", choice.provider)
            .putString("recentThreadChoice.$hostId.model", choice.model)
            .apply()
    }

    /** The hosts whose first-run guide was dismissed, on this device, as iOS keeps them (welcomeDismissed). */
    var welcomeDismissed: Set<String>
        get() = prefs.getStringSet("welcomeDismissed", null).orEmpty()
        set(v) = prefs.edit().putStringSet("welcomeDismissed", v).apply()

    var pushMode: PushMode
        get() = runCatching { PushMode.valueOf(prefs.getString("pushMode", null)!!) }.getOrDefault(PushMode.OFF)
        set(v) = prefs.edit().putString("pushMode", v.name).apply()

    /** The server's id for this device in relay mode, to take it off when turned off or signing out. */
    var relayDevice: String?
        get() = prefs.getString("relayDevice", null)
        set(v) = prefs.edit().putString("relayDevice", v).apply()

    /** The name it was registered under first, kept so registering again each time the app comes back does not re-date it (Inaba.device). */
    var relayLabel: String?
        get() = prefs.getString("relayLabel", null)
        set(v) = prefs.edit().putString("relayLabel", v).apply()

    /** This device's X25519 private key for notifications sealed to it (play's FCM), made on first use. */
    var pushKey: ByteArray?
        get() = prefs.getString("pushKey", null)?.let { runCatching { open(it) }.getOrNull() }
        set(v) = prefs.edit().putString("pushKey", v?.let(::seal)).apply()

    /**
     * The sign-in on another device under way: its server, and the code StartAppLogin gave (serialized, sealed, as the
     * device code fetches a token), so it is picked up again when Android ended the app while the person approved it.
     */
    var deviceLogin: Pair<String, ByteArray>?
        get() {
            val server = prefs.getString("deviceLoginServer", null) ?: return null
            val code = prefs.getString("deviceLogin", null)?.let { runCatching { open(it) }.getOrNull() } ?: return null
            return server to code
        }
        set(v) = prefs.edit().putString("deviceLoginServer", v?.first).putString("deviceLogin", v?.second?.let(::seal)).apply()

    /** A way for notifications to come was chosen, Off among them: what allowing the system's prompt turns on by itself does not choose over it. */
    var pushChosen: Boolean
        // An install from before this key picked its way in Settings, which wrote pushMode: that choice stands.
        get() = prefs.getBoolean("pushChosen", prefs.contains("pushMode"))
        set(v) = prefs.edit().putBoolean("pushChosen", v).apply()

    /** The client a reply written into a notification is sent from, apart from any window's (Pusher.replyClient). */
    val replyClient: String
        get() = prefs.getString("replyClient", null) ?: UUID.randomUUID().toString().also { prefs.edit().putString("replyClient", it).apply() }

    /** The battery prompt was answered Not Now: shown again only from Settings. */
    var batteryAsked: Boolean
        get() = prefs.getBoolean("batteryAsked", false)
        set(v) = prefs.edit().putBoolean("batteryAsked", v).apply()

    /** The system was asked to allow notifications as a thread started or a message was sent: once, as iOS asks (Pusher.ask). */
    var notificationsAsked: Boolean
        get() = prefs.getBoolean("notificationsAsked", false)
        set(v) = prefs.edit().putBoolean("notificationsAsked", v).apply()

    /** How diffs are laid out (split, wrap, hideTests, ignoreWhitespace): one's own taste, kept on this device, under the names iOS keeps them by (diff.wrap). */
    fun diffOption(name: String): Boolean = prefs.getBoolean("diff.$name", false)

    fun setDiffOption(name: String, on: Boolean) = prefs.edit().putBoolean("diff.$name", on).apply()

    /** The terminals' colors, under the name and values iOS keeps them by (terminalTheme). */
    var terminalTheme: TerminalTheme
        get() = TerminalTheme.entries.find { it.key == prefs.getString("terminalTheme", null) } ?: TerminalTheme.GLOBAL
        set(v) = prefs.edit().putString("terminalTheme", v.key).apply()

    /** The language new threads' agents talk in: "interface" (the app's own), "auto" (whatever is written to them) or a tag, under the name and values iOS keeps it by (agentLanguage). */
    var agentLanguage: String
        get() = prefs.getString("agentLanguage", null) ?: "interface"
        set(v) = prefs.edit().putString("agentLanguage", v).apply()

    /** The thread's browser is given the window of a desktop, for pages that will not fit the phone, under the name iOS keeps it by (browserDesktop). */
    var browserDesktop: Boolean
        get() = prefs.getBoolean("browserDesktop", false)
        set(v) = prefs.edit().putBoolean("browserDesktop", v).apply()

    /** The desktop's picture is used as a trackpad, rather than clicked where touched, as iOS keeps it (desktopTrackpad). */
    var desktopTrackpad: Boolean
        get() = prefs.getBoolean("desktopTrackpad", false)
        set(v) = prefs.edit().putBoolean("desktopTrackpad", v).apply()

    /** Haptic Feedback: the open thread is felt as its answer comes in, a message is sent, and its turn ends, asks or fails. Off until turned on, under the name iOS keeps it by (hapticFeedback). */
    var hapticFeedback: Boolean
        get() = prefs.getBoolean("hapticFeedback", false)
        set(v) = prefs.edit().putBoolean("hapticFeedback", v).apply()

    /** What was typed into a thread's composer and not sent yet. */
    fun draft(threadId: String): String = prefs.getString("draft.$threadId", null) ?: ""

    fun setDraft(threadId: String, text: String) {
        prefs.edit().apply { if (text.isEmpty()) remove("draft.$threadId") else putString("draft.$threadId", text) }.apply()
    }

    /** With the sign-in goes this device's notification key: one still on its way for the account cannot be opened (Pusher.forget). */
    fun signOut() {
        prefs.edit().remove("server").remove("token").remove("tokenId").remove("relayDevice").remove("relayLabel").remove("pushKey").apply()
    }

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(KEY, null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply {
            init(
                KeyGenParameterSpec.Builder(KEY, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .build(),
            )
        }.generateKey()
    }

    private fun seal(plain: ByteArray): String {
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key()) }
        return Base64.encodeToString(c.iv + c.doFinal(plain), Base64.NO_WRAP)
    }

    private fun open(sealed: String): ByteArray {
        val b = Base64.decode(sealed, Base64.NO_WRAP)
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, b, 0, 12)) }
        return c.doFinal(b, 12, b.size - 12)
    }

    private companion object {
        const val KEY = "yoke.store"
    }
}
