// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.CredentialStore
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.Distributor
import com.bompotis.cloudcompanion.api.Distributor.Reg
import com.bompotis.cloudcompanion.api.Pace
import com.bompotis.cloudcompanion.api.Reach
import com.bompotis.cloudcompanion.api.ServerAddress
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.Session.Status
import com.bompotis.cloudcompanion.api.Wake
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetAddress
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors

/** Push for other apps: what this app does as a UnifiedPush distributor (AND_3.1.0), with FakeCloud as the server. */
class DistributorTest {
    private val cloud = FakeCloud().apply { features = listOf("zoom", "tabs", "beat", "push", "access") }
    private val http = OkHttpClient()
    private val thread = Executors.newSingleThreadExecutor()
    private val main = thread.asCoroutineDispatcher()
    private val scope = CoroutineScope(SupervisorJob() + main)

    private class Saved : CredentialStore {
        var saved: CredentialStore.Saved? = null
        override fun load() = saved
        override fun save(address: String, creds: Creds) { saved = CredentialStore.Saved(address, creds) }
        override fun clear() { saved = null }
    }

    private class Alarms : Wake {
        val set = ConcurrentHashMap<String, Pair<Long, () -> Unit>>()
        override fun set(name: String, afterMs: Long, run: () -> Unit) { set[name] = afterMs to run }
        override fun cancel(name: String) { set.remove(name) }
        fun ring(name: String) { (set.remove(name) ?: error("no alarm $name is set: ${set.keys}")).second() }
    }

    private class Kept : Distributor.Regs {
        val regs = ConcurrentHashMap<String, Reg>()
        val told = CopyOnWriteArrayList<String>()
        val mids = CopyOnWriteArrayList<Long>()
        override fun all() = regs.values.sortedBy { it.token }
        override fun put(r: Reg) { regs[r.token] = r }
        override fun remove(token: String) { regs.remove(token) }
        override fun known(app: String) = app in told
        override fun know(app: String, told: Boolean) { if (told) this.told += app else this.told -= app }
        override fun fresh(mid: Long) = mids.addIfAbsent(mid)
        @Volatile override var purge = false
        override fun forget() { regs.clear(); told.clear(); mids.clear(); purge = false }
    }

    /** The apps on the phone: every broadcast to one, in words. */
    private class Phone : Distributor.Apps {
        val got = CopyOnWriteArrayList<String>()
        val gone = CopyOnWriteArrayList<String>()
        @Volatile var want = "normal"
        override fun endpoint(app: String, token: String, url: String, id: String) { got += "$app $token endpoint ${url.substringAfter("/push/")}"; check(id.isNotEmpty() && url.startsWith("http")) }
        override fun message(app: String, token: String, body: ByteArray, id: String) { got += "$app $token message ${String(body)} #$id" }
        override fun failed(app: String, token: String, reason: String) { got += "$app $token failed $reason" }
        override fun unregistered(app: String, token: String) { got += "$app $token unregistered" }
        override fun unavailable(app: String, token: String) { got += "$app $token unavailable" }
        override fun installed(app: String) = app !in gone
        override fun joined(app: String) { got += "$app joined" }
        override fun wanted() = want
    }

    private val store = Saved()
    private val alarms = Alarms()
    private val kept = Kept()
    private val phone = Phone()
    private lateinit var s: Session
    private lateinit var d: Distributor

    private fun <T> onMain(block: suspend () -> T): T = runBlocking { withContext(main) { block() } }

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 5000
        while (!ok()) {
            if (System.currentTimeMillis() > end) throw AssertionError("never happened: $what; the apps got ${phone.got}, the server has ${cloud.pushRegs}")
            Thread.sleep(5)
        }
    }

    private fun settled() { repeat(3) { onMain { }; Thread.sleep(30) } }

    /** The app waits for news with "Stay connected" on, and other apps may use it. */
    private fun start(enabled: Boolean = true) {
        store.saved = CredentialStore.Saved(cloud.address.text, Creds(cloud.dev, cloud.key))
        s = Session(store, http, scope, "Test phone", alarms, Pace({ null }, { _, _ -> }), { 0.5 }, Session.Times(ping = 60_000, answer = 300, settle = 10, second = 1)).also { it.restore() }
        d = Distributor(s, kept, phone, scope)
        onMain { s.stayConnected(true) }
        until("connected") { s.status == Status.ONLINE }
        onMain { d.start(enabled) }
        if (enabled) until("the phone asked for its messages") { cloud.pushListed == 1 && cloud.pushMin == "normal" }
    }

    private fun away() {
        cloud.drop()
        until("the connection is gone") { s.status == Status.OFFLINE && alarms.set.containsKey("retry") }
    }

    private fun back() {
        alarms.ring("retry")
        until("connected again") { s.status == Status.ONLINE }
    }

    @After fun stop() {
        scope.cancel()
        thread.shutdownNow()
        cloud.stop()
    }

    @Test fun anAppRegistersGetsItsAddressAndItsMessagesOnce() {
        start()
        onMain { d.register("org.chat", "t1", "", "ada@example.org") }
        assertEquals("the person is told of a new app; the app gets its address", listOf("org.chat joined", "org.chat t1 endpoint reg1"), phone.got)
        assertEquals(cloud.address.text + "/push/reg1", d.url("reg1"))
        assertEquals("ada@example.org", d.all().single().about)

        // the app says again that it is registered, as apps do whenever they start: the same address, nothing new at the server
        onMain { d.register("org.chat", "t1", "", "ada@example.org") }
        onMain { d.register("org.chat", "t2", "", "grace@example.org") }
        assertEquals(listOf("org.chat t1 endpoint reg1", "org.chat t2 endpoint reg2"), phone.got.drop(2))
        assertEquals("told once for an app, not for each of its accounts", 1, phone.got.count { it.endsWith("joined") })
        assertEquals(listOf("reg1", "reg2"), cloud.pushRegs.toList())

        phone.got.clear()
        cloud.appPush(7, "reg2", "ciphertext")
        assertEquals("the server hears that it arrived", listOf(7L), cloud.next("apppushack")["mids"])
        cloud.appPush(7, "reg2", "ciphertext") // the server did not hear it and sends it again
        cloud.next("apppushack")
        cloud.appPush(8, "reg9", "for nobody")
        assertEquals("what is for nobody is not asked for again either", listOf(8L), cloud.next("apppushack")["mids"])
        settled()
        assertEquals("handed to its app as it came, once", listOf("org.chat t2 message ciphertext #7"), phone.got)
        assertTrue(d.all().first { it.token == "t2" }.last > 0)
    }

    @Test fun whatDoesNotFollowTheSpecificationIsIgnoredAndATokenBelongsToOneApp() {
        start()
        onMain {
            d.register("org.chat", "", "", "")
            d.register("org.chat", "x".repeat(101), "", "")
            d.register("org.chat", "t0", "short-key", "")
            d.register("org.chat", "t0", "", "é".repeat(51)) // 102 bytes
            d.register("", "t0", "", "")
        }
        assertEquals(emptyList<String>(), phone.got)
        onMain { d.register("org.chat", "t1", "k".repeat(87), "") }
        onMain { d.register("org.other", "t1", "", "") }
        assertEquals(listOf("org.chat joined", "org.chat t1 endpoint reg1", "org.other t1 failed INTERNAL_ERROR"), phone.got)
        assertEquals("the key of the app's server went to the server", "k".repeat(87), generateSequence { cloud.received.poll() }.first { it["op"] == "add" }["vapid"])

        // the app's server has a new key: a new address, and the old one is gone
        phone.got.clear()
        onMain { d.register("org.chat", "t1", "n".repeat(87), "") }
        assertEquals(listOf("org.chat t1 endpoint reg2"), phone.got)
        assertEquals(listOf("reg2"), cloud.pushRegs.toList())

        // another app cannot give it up, the app itself can; a token nobody has is ignored
        phone.got.clear()
        onMain { d.unregister("org.other", "t1"); d.unregister("org.chat", "t9"); d.unregister("org.chat", "t1") }
        assertEquals(listOf("org.chat t1 unregistered"), phone.got)
        assertEquals("its address is gone from the server", emptyList<String>(), cloud.pushRegs.toList())
        onMain { d.acked("t9", "1") } // an acknowledgement for nothing is nothing
    }

    @Test fun withoutANetworkAnAppIsToldSoAndWithTheServerAwayItGetsItsAddressLater() {
        start()
        onMain { d.register("org.chat", "t1", "", "") }
        away()
        onMain { d.register("org.chat", "t1", "", "") }
        assertEquals("a registration it has is answered also while the server is away", "org.chat t1 endpoint reg1", phone.got.last())
        onMain { d.register("org.mail", "t2", "", "") }
        assertEquals(listOf("org.mail joined", "org.mail t2 unavailable"), phone.got.takeLast(2))
        onMain { s.network(false) }
        onMain { d.register("org.feed", "t3", "", "") }
        assertEquals("org.feed t3 failed NETWORK", phone.got.last())
        assertEquals("nothing is kept of a registration that failed", listOf("t1", "t2"), d.all().map { it.token })

        onMain { s.network(true) }
        back()
        until("the app that waited gets its address") { phone.got.last() == "org.mail t2 endpoint reg2" }
        until("and the messages are asked for again") { cloud.pushListed == 2 }
    }

    @Test fun theServersListAndThePhonesAreMadeTheSame() {
        start()
        onMain { d.register("org.chat", "t1", "", ""); d.register("org.mail", "t2", "", ""); d.register("org.gone", "t3", "", "") }
        away()
        cloud.pushRegs.remove("reg1") // the server lost one
        cloud.pushRegs.add("stray")   // and has one the phone knows nothing of
        phone.gone += "org.gone"      // an app was removed from the phone meanwhile
        phone.got.clear()
        back()
        until("the app whose address was lost gets a new one") { phone.got.contains("org.chat t1 endpoint reg4") }
        until("what nobody uses is gone from the server") { cloud.pushRegs.toList() == listOf("reg2", "reg4") }
        assertEquals("nothing else was touched", listOf("org.chat t1 endpoint reg4"), phone.got)
        assertEquals(listOf("t1", "t2"), d.all().map { it.token })
    }

    @Test fun removedOrSwitchedOffEveryAppIsToldAndNothingIsLeftAtTheServer() {
        start()
        onMain { d.register("org.chat", "t1", "", ""); d.register("org.chat", "t2", "", ""); d.register("org.mail", "t3", "", "") }
        phone.got.clear()
        onMain { d.remove("org.chat") }
        assertEquals(listOf("org.chat t1 unregistered", "org.chat t2 unregistered"), phone.got)
        assertEquals(listOf("reg3"), cloud.pushRegs.toList())
        onMain { d.register("org.chat", "t6", "", "") }
        assertEquals("an app that comes back after it was removed is not let in silently", listOf("org.chat joined", "org.chat t6 endpoint reg4"), phone.got.drop(2))
        onMain { d.unregister("org.chat", "t6") }

        // switched off while the server is away: the apps are told now, the server when it is back
        away()
        phone.got.clear()
        onMain { d.set(false) }
        assertEquals(listOf("org.mail t3 unregistered"), phone.got)
        onMain { d.register("org.mail", "t4", "", "") }
        assertEquals("off: a registration is not even answered", 1, phone.got.size)
        back()
        until("the server forgot the rest") { cloud.pushRegs.isEmpty() }
        cloud.appPush(9, "reg3", "late")
        cloud.next("apppushack")
        settled()
        assertEquals("a message that was on its way is handed to nobody", 1, phone.got.size)
        assertTrue(d.all().isEmpty())

        // disconnected from the server: the apps hear that their addresses are gone
        phone.got.clear()
        onMain { d.set(true); d.register("org.mail", "t5", "", "") }
        assertEquals("switched on again, an app that comes back is told of again", "org.mail joined", phone.got.first())
        phone.got.clear()
        onMain { d.leave() }
        assertEquals(listOf("org.mail t5 unregistered"), phone.got)
        assertEquals("and the server was told before the app left it", emptyList<String>(), cloud.pushRegs.toList())
    }

    @Test fun theServerHoldsBackWhatThePhoneDoesNotWantNow() {
        start()
        phone.want = "high" // the battery is low
        onMain { d.urgency() }
        until("the server knows") { cloud.pushMin == "high" }
        phone.want = "very-low" // on power and Wi-Fi
        away()
        back()
        until("said again on a new connection") { cloud.pushMin == "very-low" }
    }

    @Test fun offNothingIsAskedOfTheServer() {
        start(enabled = false)
        onMain { d.register("org.chat", "t1", "", "") }
        settled()
        assertEquals(0, cloud.pushListed)
        assertTrue(phone.got.isEmpty() && cloud.pushRegs.isEmpty())
    }

    @Test fun anAddressOtherServersCannotReachIsToldApart() {
        fun reach(address: String, vararg ips: String) = Reach.of(ServerAddress.parse(address)) { ips.map { InetAddress.getByName(it) } }
        assertEquals(Reach.OPEN, reach("https://cloud.example.org", "203.0.113.7"))
        assertEquals(Reach.OPEN, reach("https://cloud.example.org", "2001:db8::7"))
        for ((address, ip) in listOf(
            "http://192.168.1.20:8080" to "192.168.1.20", "https://10.0.0.5" to "10.0.0.5", "https://cloud.home.example.org" to "172.16.4.4",
            "https://board.tailnet.ts.net" to "100.101.102.103", "https://board.local" to "169.254.3.3", "https://localhost" to "127.0.0.1",
            "https://cloud.example.org" to "fd12:3456::1", "https://cloud.example.org" to "fe80::1", "http://cloud.lan" to "203.0.113.7",
        )) assertEquals("$address ($ip)", Reach.HOME, reach(address, ip))
        assertEquals("a name that cannot be looked up now says nothing", Reach.OPEN, Reach.of(ServerAddress.parse("https://cloud.example.org")) { throw java.net.UnknownHostException() })
    }
}
