package me.alex4386.inaba.yoke

import com.connectrpc.Code
import com.connectrpc.ConnectException
import java.net.UnknownHostException
import javax.net.ssl.SSLHandshakeException
import org.junit.Assert.assertEquals
import org.junit.Test

class ProblemTest {
    @Test
    fun theNetworksFailuresAreSaidInYokesWords() {
        val noHost = ConnectException(Code.UNAVAILABLE, exception = UnknownHostException("inaba.example.com"))
        assertEquals(Problem.Kind.UNREACHABLE, Problem.kind(noHost, online = true))
        // The same failure with no network at all is the device's, not the server's.
        assertEquals(Problem.Kind.OFFLINE, Problem.kind(noHost, online = false))
        assertEquals(Problem.Kind.OFFLINE, Problem.kind(UnknownHostException("x"), online = false))
        // A certificate is not trusted with or without a network.
        assertEquals(Problem.Kind.UNTRUSTED, Problem.kind(ConnectException(Code.UNAVAILABLE, exception = SSLHandshakeException("bad")), online = false))
        assertEquals(Problem.Kind.UNREACHABLE, Problem.kind(ConnectException(Code.DEADLINE_EXCEEDED), online = true))
        // A host's call through libinaba's proxy fails as a bare 502, with nothing under it.
        assertEquals(Problem.Kind.OFFLINE, Problem.kind(ConnectException(Code.UNAVAILABLE), online = false))
        // Plain http, which the app's network policy refuses.
        assertEquals(Problem.Kind.NEEDS_HTTPS, Problem.kind(ConnectException(Code.UNAVAILABLE, exception = java.net.UnknownServiceException("CLEARTEXT communication to x not permitted")), online = true))
        assertEquals(Problem.Kind.SIGNED_OUT, Problem.kind(ConnectException(Code.UNAUTHENTICATED, message = "invalid token"), online = true))
    }

    @Test
    fun theServersErrorsAreSaidAsItPutThem() {
        val refused = ConnectException(Code.PERMISSION_DENIED, message = "only the owner may")
        assertEquals(null, Problem.kind(refused, online = true))
        assertEquals("only the owner may", Problem.describe(refused))
    }
}
