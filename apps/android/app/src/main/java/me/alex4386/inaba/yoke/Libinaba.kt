package me.alex4386.inaba.yoke

import inaba.v1.Embed
import org.json.JSONArray
import org.json.JSONObject

/**
 * libinaba's yoke subset (cmd/libinaba, over JNI in jni.go): the business routines yoke shares with the host,
 * written once in Go. Each throws IllegalArgumentException with Go's message when it fails.
 */
object Libinaba {
    init {
        System.loadLibrary("inaba")
    }

    /** A server's address from what was typed (internal/rules.ServerURL). */
    fun serverURL(typed: String): String = String(serverURL(typed.toByteArray()))

    /**
     * The version an agent's npx or uvx command is locked to, "" when it follows the newest; null when it runs no such
     * package, so there is nothing to lock (internal/rules.PackageVersion).
     */
    fun packageVersion(command: List<String>): String? =
        try {
            String(packageVersion(JSONArray(command).toString().toByteArray()))
        } catch (_: IllegalArgumentException) {
            null
        }

    /** The command with its package locked to version, or at @latest for an empty one (internal/rules.WithPackageVersion). */
    fun withPackageVersion(command: List<String>, version: String): List<String> {
        val out = JSONArray(String(withPackageVersion(JSONObject().put("command", JSONArray(command)).put("version", version).toString().toByteArray())))
        return List(out.length()) { out.getString(it) }
    }

    /**
     * The tabs a thread's layout (Thread.layout) says its driver uses in windows of their own on the web
     * (internal/rules.PoppedOut): none for a layout that cannot be read.
     */
    fun layoutPopouts(layout: String): List<Embed.PoppedOutTab> = Embed.PoppedOutTabs.parseFrom(layoutPopouts(layout.toByteArray())).tabsList

    /**
     * A touch screen used as a trackpad over a desktop's picture (internal/rules.Trackpad): a handle for one picture's
     * touches, given back with trackpadFree.
     */
    external fun trackpadNew(): Long

    external fun trackpadFree(pad: Long)

    /** Feeds it the JSON of a rules.TouchEvent: the JSON array of the rules.PointerAct to send. */
    fun trackpadFeed(pad: Long, event: String): String = String(trackpadFeed(pad, event.toByteArray()))

    /** Opens a notification the server sealed to this device (internal/pushseal): its JSON. */
    external fun pushOpen(key: ByteArray, sealed: ByteArray): ByteArray

    /**
     * Which shown notifications withdrawals remove (internal/rules.Withdrawn): takes the JSON
     * {"shown":[{tag, at}],"withdraw":[{tag, before}]}, answers the JSON array of the shown ones' indexes.
     */
    fun pushWithdrawn(request: String): String = String(pushWithdrawn(request.toByteArray()))

    /** The public half of the device's 32-byte X25519 private key. */
    external fun pushPublicKey(key: ByteArray): ByteArray

    /**
     * Where the proxy for the server serves on the loopback address (internal/peerlink): it carries a call to a host
     * straight to it over WebRTC when it can, through the server's relay otherwise. Throws when libinaba was built
     * without webrtc.
     */
    fun peerBase(server: String): String = String(peerBase(server.toByteArray()))

    /**
     * The certificates, as PEM, the proxy is to trust for the server in place of the system's: Go reads Android's own
     * roots, but neither those the person installed nor those the app brings. Closes a proxy already serving.
     */
    fun peerRoots(pem: String) { peerRoots(pem.toByteArray()) }

    /** Whether calls to the host go straight to it now. */
    fun peerDirect(host: String): Boolean = peerDirect(host.toByteArray())

    /** Drops the direct connections and has the proxy listen again: for coming back to the front, or a new network. */
    external fun peerReset()

    private external fun serverURL(typed: ByteArray): ByteArray
    private external fun packageVersion(command: ByteArray): ByteArray
    private external fun withPackageVersion(request: ByteArray): ByteArray
    private external fun pushWithdrawn(request: ByteArray): ByteArray
    private external fun layoutPopouts(layout: ByteArray): ByteArray
    private external fun trackpadFeed(pad: Long, event: ByteArray): ByteArray
    private external fun peerBase(server: ByteArray): ByteArray
    private external fun peerDirect(host: ByteArray): Boolean
    private external fun peerRoots(pem: ByteArray): ByteArray?
}
