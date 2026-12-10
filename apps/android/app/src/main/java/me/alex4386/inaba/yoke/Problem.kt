package me.alex4386.inaba.yoke

import android.content.Context
import android.net.ConnectivityManager
import com.connectrpc.Code
import com.connectrpc.ConnectException
import java.io.IOException
import java.net.UnknownServiceException
import javax.net.ssl.SSLHandshakeException
import javax.net.ssl.SSLPeerUnverifiedException

/**
 * What went wrong, said for a person: the network's own failures in yoke's words (and language), the server's errors
 * as it put them. Inaba Yoke's Problem.swift, with Android's exceptions in place of URLError's codes.
 */
object Problem {
    /** A failure yoke has its own words for. */
    enum class Kind(val text: Int) {
        OFFLINE(R.string.problem_offline),
        UNTRUSTED(R.string.problem_untrusted),
        UNREACHABLE(R.string.problem_unreachable),
        NEEDS_HTTPS(R.string.problem_needs_https),
        SIGNED_OUT(R.string.problem_signed_out),
    }

    /** The app, for its strings and whether the device has a network; set as it starts. Without it the error's own words are said. */
    var app: Context? = null

    /** Which of yoke's own sentences says this error, or null where the server's words do; online is whether the device has a network at all. */
    fun kind(e: Throwable, online: Boolean): Kind? {
        // The network's failure under a Connect error, as urlError in the Swift finds URLSession's.
        val under = generateSequence((e as? ConnectException)?.exception ?: e) { it.cause }.take(8).firstOrNull { it is IOException }
        if (under is SSLHandshakeException || under is SSLPeerUnverifiedException) return Kind.UNTRUSTED
        // Plain http to a server outside the local network: the app's own clients refuse it before connecting (Inaba.localOnly).
        if (under is UnknownServiceException) return Kind.NEEDS_HTTPS
        if (under != null) return if (online) Kind.UNREACHABLE else Kind.OFFLINE
        return when ((e as? ConnectException)?.code) {
            // A host's calls go through libinaba's proxy (internal/peerlink), which answers a failed connection with a bare 502:
            // no IOException under it, so whether the device has a network says which it is.
            Code.UNAVAILABLE, Code.DEADLINE_EXCEEDED -> if (online) Kind.UNREACHABLE else Kind.OFFLINE
            // The server's own words are for API clients; to the person, the sign-in is what ended.
            Code.UNAUTHENTICATED -> Kind.SIGNED_OUT
            else -> null
        }
    }

    fun describe(e: Throwable): String {
        val context = app
        val online = context?.getSystemService(ConnectivityManager::class.java)?.activeNetwork != null
        return kind(e, online)?.let { context?.getString(it.text) } ?: e.message?.ifEmpty { null } ?: e.toString()
    }
}
