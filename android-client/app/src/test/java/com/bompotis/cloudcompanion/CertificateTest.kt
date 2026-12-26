// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.CloudSocket
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.Rest
import com.bompotis.cloudcompanion.api.ServerAddress
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.tls.HandshakeCertificates
import okhttp3.tls.HeldCertificate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.fail
import org.junit.Test
import java.net.BindException
import java.util.concurrent.TimeUnit

/**
 * The server's certificate. The app trusts what the phone trusts and nothing else: here the "phone" trusts one authority.
 * A server that comes back with a certificate from anywhere else is not talked to, and the app says it is the certificate,
 * not that the server is away.
 */
class CertificateTest {
    private fun authority(name: String) = HeldCertificate.Builder().certificateAuthority(0).commonName(name).build()
    private fun signed(by: HeldCertificate, host: String = "localhost") = HeldCertificate.Builder().signedBy(by).addSubjectAlternativeName(host).commonName(host).build()
    private fun server(c: HeldCertificate, port: Int = 0): MockWebServer {
        for (left in 50 downTo 0) {
            val s = MockWebServer().apply { useHttps(HandshakeCertificates.Builder().heldCertificate(c).build().sslSocketFactory(), false) }
            try {
                s.start(port)
                return s
            } catch (e: BindException) { // the port of the server before it may be taken for a moment
                if (left == 0) throw e
                Thread.sleep(100)
            }
        }
        error("not reached")
    }
    private fun phoneTrusting(a: HeldCertificate): OkHttpClient {
        val h = HandshakeCertificates.Builder().addTrustedCertificate(a.certificate).build()
        return OkHttpClient.Builder().sslSocketFactory(h.sslSocketFactory(), h.trustManager).connectTimeout(5, TimeUnit.SECONDS).build()
    }
    private fun said(block: () -> Unit): String = try { block(); fail("the call went through"); "" } catch (e: ApiException) { e.message.orEmpty() }

    @Test fun aCertificateThePhoneDoesNotTrustIsNeverAcceptedAndSaidAsThat() {
        val board = authority("The board's root")
        val http = phoneTrusting(board)
        val first = server(signed(board))
        val port = first.port
        val address = ServerAddress.parse("https://localhost:$port")
        first.enqueue(MockResponse().setBody("""{"password":false,"required":false}"""))
        Rest(http, address).open("GET", "/auth/status") // the certificate the phone trusts: it works

        // the board renews its certificate, signed by the same root: nothing to accept, it goes on working
        first.shutdown()
        val renewed = server(signed(board), port)
        renewed.enqueue(MockResponse().setBody("""{"password":false,"required":false}"""))
        Rest(http, address).open("GET", "/auth/status")
        assertEquals(1, renewed.requestCount)
        renewed.shutdown()

        // something answers at the address with a certificate from elsewhere (a board set up again, or not the board at all)
        val other = server(signed(authority("Another root")), port)
        other.enqueue(MockResponse().setBody("""{"password":false,"required":false}"""))
        assertEquals(Rest.UNTRUSTED, said { Rest(http, address).open("GET", "/auth/status") })
        assertEquals(Rest.UNTRUSTED, said { Rest(http, address).call(Creds("dev-1", ByteArray(32) { 1 }), "GET", "/phe/usage") })
        assertEquals(Rest.UNTRUSTED, said { runBlocking { CloudSocket(http, address).connect(Creds("dev-1", ByteArray(32) { 1 })) } })
        assertEquals("nothing reached it, not even a first request", 0, other.requestCount)
        other.shutdown()

        // a certificate of the right root for another name is not this server's either
        val wrongName = server(signed(board, "elsewhere.example"), port)
        assertEquals(Rest.UNTRUSTED, said { Rest(http, address).open("GET", "/auth/status") })
        assertEquals(0, wrongName.requestCount)
        wrongName.shutdown()

        // and a server that is not there is still said as that
        assertEquals(Rest.UNREACHABLE, said { Rest(http, address).open("GET", "/auth/status") })
        assertNotEquals(Rest.UNREACHABLE, Rest.UNTRUSTED)
    }

    @Test fun whatCountsAsTheCertificate() {
        val trust = javax.net.ssl.SSLHandshakeException("handshake").apply { initCause(java.security.cert.CertificateException(java.security.cert.CertPathValidatorException("Trust anchor for certification path not found."))) }
        assertEquals(Rest.UNTRUSTED, Rest.unreachable(trust))
        assertEquals(Rest.UNTRUSTED, Rest.unreachable(javax.net.ssl.SSLPeerUnverifiedException("Hostname 192.168.1.20 not verified")))
        assertEquals(Rest.UNTRUSTED, Rest.unreachable(javax.net.ssl.SSLHandshakeException("x").apply { initCause(java.security.cert.CertificateExpiredException("NotAfter")) }))
        assertEquals(Rest.UNREACHABLE, Rest.unreachable(java.net.ConnectException("refused")))
        assertEquals(Rest.UNREACHABLE, Rest.unreachable(java.net.SocketTimeoutException("timeout")))
        assertEquals(Rest.UNREACHABLE, Rest.unreachable(javax.net.ssl.SSLHandshakeException("no protocols in common")))
    }
}
