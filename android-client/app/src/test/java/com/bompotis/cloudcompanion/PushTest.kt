// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.CredentialStore
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.News
import com.bompotis.cloudcompanion.api.Pace
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.Session.Status
import com.bompotis.cloudcompanion.api.Wake
import com.bompotis.cloudcompanion.api.bool
import com.bompotis.cloudcompanion.api.int
import com.bompotis.cloudcompanion.api.str
import com.bompotis.cloudcompanion.api.strings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors

/** The connection that stays while the app is not in view, and what it tells the person about (FakeCloud is the server). */
class PushTest {
    private val cloud = FakeCloud()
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

    /** The phone's alarms: they go off when the test says so. */
    private class Alarms : Wake {
        val set = ConcurrentHashMap<String, Pair<Long, () -> Unit>>()
        val all = CopyOnWriteArrayList<Pair<String, Long>>()
        override fun set(name: String, afterMs: Long, run: () -> Unit) { set[name] = afterMs to run; all += name to afterMs }
        override fun cancel(name: String) { set.remove(name) }
        fun ring(name: String) { (set.remove(name) ?: error("no alarm $name is set: ${set.keys}")).second() }
    }

    private class Memory : News.Memory {
        val numbers = ConcurrentHashMap<String, Long>()
        val sets = ConcurrentHashMap<String, Set<String>>()
        override fun number(key: String) = numbers[key]
        override fun setNumber(key: String, value: Long) { numbers[key] = value }
        override fun names(key: String) = sets[key]
        override fun setNames(key: String, value: Set<String>) { sets[key] = value }
        override fun forget() { numbers.clear(); sets.clear() }
    }

    /** The phone's notifications: what is in view, and everything that was ever told. */
    private class Shade : News.Notices {
        val off = CopyOnWriteArrayList<String>()
        val told = CopyOnWriteArrayList<String>()
        val inView = ConcurrentHashMap<String, Map<String, String>>()
        override fun wants(kind: String) = kind !in off
        override fun messages(tag: String, title: String, via: String, lines: List<News.Line>, open: Map<String, String>) {
            told += "$tag $title${if (via.isEmpty()) "" else " ($via)"}: " + lines.joinToString(" / ") { it.text }
            inView[tag] = open
        }
        override fun mail(tag: String, from: String, subject: String, ts: Long) { told += "$tag $from: $subject"; inView[tag] = emptyMap() }
        override fun clear(tag: String) { inView.remove(tag) }
        override fun shown(): Set<String> = inView.keys.toSet()
    }

    private val store = Saved().apply { saved = CredentialStore.Saved("", Creds("", ByteArray(0))) }
    private val alarms = Alarms()
    private val kept = ConcurrentHashMap<String, String>()
    private val pace = Pace({ kept[it] }, { k, v -> kept[k] = v }, { 1_000_000L })
    private val memory = Memory()
    private val shade = Shade()

    // answers are waited for 300 ms instead of 10 s, and a second of the pace is a millisecond: the alarms decide the rest
    private fun session(): Session {
        store.saved = CredentialStore.Saved(cloud.address.text, Creds(cloud.dev, cloud.key))
        return Session(store, http, scope, "Test phone", alarms, pace, { 0.5 }, Session.Times(ping = 60_000, answer = 300, settle = 10, second = 1)).also { it.restore() }
    }

    private fun <T> onMain(block: suspend () -> T): T = runBlocking { withContext(main) { block() } }

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 5000
        while (!ok()) {
            if (System.currentTimeMillis() > end) throw AssertionError("never happened: $what")
            Thread.sleep(5)
        }
    }

    /** Nothing more happens on the session's thread: what was started there has run. */
    private fun settled() { repeat(3) { onMain { }; Thread.sleep(30) } }

    @After fun stop() {
        scope.cancel()
        thread.shutdownNow()
        cloud.stop()
    }

    @Test fun thePaceIsFoundOutAndRememberedPerNetwork() {
        var now = 0L
        val saved = HashMap<String, String>()
        val p = Pace({ saved[it] }, { k, v -> saved[k] = v }, { now })
        p.on("wifi")
        assertEquals("starts under the five minutes of the impatient", 240, p.seconds)
        assertFalse(p.arrived()); assertFalse(p.arrived())
        assertTrue("three beats that arrived: one step slower", p.arrived())
        assertEquals(420, p.seconds)
        repeat(3) { p.arrived() }
        assertEquals(600, p.seconds)
        p.dropped()
        assertEquals("a dropped connection: one step back", 420, p.seconds)
        repeat(9) { assertFalse("and no slower again on this network", p.arrived()) }
        p.on("mobile")
        assertEquals("another kind of network starts on its own", 240, p.seconds)
        repeat(30) { p.arrived() }
        assertEquals("never slower than 28 minutes", 1680, p.seconds)
        p.on("wifi")
        assertEquals("what Wi-Fi allowed is still known, but a network just joined starts no slower than 4 minutes", 240, p.seconds)
        repeat(9) { p.arrived() }
        assertEquals(420, p.seconds)
        now += Pace.WEEK
        repeat(3) { p.arrived() }
        assertEquals("after a week one step slower is tried again", 600, p.seconds)
        // a network that drops within the minute: down to twice a minute, never faster
        val q = Pace({ null }, { _, _ -> }, { 0 })
        repeat(9) { q.dropped() }
        assertEquals(30, q.seconds)
    }

    @Test fun theWaitingConnectionIsKeptByTheServersBeatsAtAPaceThatAdapts() {
        val s = session()
        onMain { s.stayConnected(true) }
        until("connected") { s.status == Status.ONLINE }
        assertEquals("the server is asked for a beat every 4 minutes", 240, cloud.next("beat").int("every"))
        until("an alarm looks after the beat") { alarms.set.containsKey("beat") }
        assertEquals("a little after the beat is due", 240L + 300, alarms.set["beat"]!!.first)
        assertNull("no ping of the app's own while it waits", alarms.set["ping"])

        repeat(3) { cloud.beat(); assertTrue("each beat is answered", cloud.next("beat").bool("ack")) }
        assertEquals("three beats arrived: the next step is asked for", 420, cloud.next("beat").int("every"))
        until("the alarm follows the pace") { alarms.set["beat"]?.first == 420L + 300 }

        // the connection goes quiet: no beat by the time the alarm rings
        val before = cloud.connections
        alarms.ring("beat")
        until("a new connection") { cloud.connections == before + 1 && s.status == Status.ONLINE }
        assertEquals("it works, so the pace was too slow: one step back", 240, cloud.next("beat").int("every"))
        repeat(4) { cloud.beat(); assertTrue(cloud.next("beat").bool("ack")) }
        settled()
        assertEquals("and it stays there", 240L + 300, alarms.set["beat"]!!.first)

        // a screen comes into view: the app looks after the connection itself, the beats stop
        onMain { s.setActive(true) }
        assertEquals(0, cloud.next("beat").int("every"))
        settled()
        assertTrue("no alarm while in view: ${alarms.set.keys}", alarms.set.isEmpty())
        onMain { s.setActive(false) }
        assertEquals("left again: the beats are back", 240, cloud.next("beat").int("every"))
    }

    @Test fun aServerThatStaysAwayIsTriedEverMoreRarelyAndNotAtAllWithoutANetwork() {
        val s = session()
        onMain { s.stayConnected(true) }
        until("connected") { s.status == Status.ONLINE }
        cloud.stop()
        until("the server is gone") { s.status == Status.OFFLINE }
        val waits = ArrayList<Long>()
        repeat(10) {
            until("the next try is an alarm") { alarms.set.containsKey("retry") }
            waits += alarms.set["retry"]!!.first
            alarms.ring("retry")
            until("it was tried") { onMain { s.status } == Status.OFFLINE && (alarms.set.containsKey("retry")) }
        }
        assertEquals("5 s, then ever less often, to every 10 minutes", listOf(5_000L, 15_000L, 30_000L, 60_000L, 120_000L, 300_000L, 600_000L, 600_000L, 600_000L, 600_000L), waits)
        assertEquals("one try at a time: ${alarms.all}", 10 + 1, alarms.all.count { it.first == "retry" })

        onMain { s.network(false) }
        settled()
        assertTrue("without a network nothing is tried: ${alarms.set.keys}", alarms.set.isEmpty())
        val tries = alarms.all.size
        onMain { s.network(true) }
        until("the network is back: tried soon") { alarms.all.size > tries }
        assertEquals("retry" to 10L, alarms.all.last())
    }

    @Test fun switchedOffNothingIsLeftRunning() {
        val s = session()
        onMain { s.stayConnected(true) }
        until("connected") { s.status == Status.ONLINE }
        cloud.next("beat")
        until("the alarm is set") { alarms.set.containsKey("beat") }
        onMain { s.stayConnected(false) }
        assertEquals(Status.OFFLINE, onMain { s.status })
        assertTrue("no alarm is left: ${alarms.set.keys}", alarms.set.isEmpty())
        val before = cloud.connections
        Thread.sleep(300)
        assertEquals("and the server is not connected to again", before, cloud.connections)
    }

    @Test fun whatArrivesIsToldOnceAlsoAfterAGapAndNotWhatWasWrittenOrReadElsewhere() {
        cloud.sms(1, "+49 171 1234567", "old, from before notifications were switched on")
        cloud.chat(1, "@ada:example.org", "old too")
        cloud.unreadMail = listOf(mapOf("id" to "m1", "from" to "Ada Lovelace", "subject" to "Lunch on Friday?", "date" to "2026-03-01T10:00:00Z"))
        val s = session()
        val news = News(s, memory, shade, scope)
        onMain { s.stayConnected(true); news.set(true) }
        until("connected") { s.status == Status.ONLINE }
        until("this phone follows chats and mail too") { generateSequence { cloud.received.poll() }.any { it.str("t") == "node" && it.strings("sync") == listOf("sms", "contacts", "chat", "mail") } }
        until("where things stand is noted") { memory.numbers["sms"] == 1L && memory.numbers["chat"] == 1L && memory.sets["mail"] == setOf("m1") }
        assertTrue("what was there before is not news: ${shade.told}", shade.told.isEmpty())

        // while connected: the server says that something changed, the app asks what
        cloud.sms(2, "+49 171 1234567", "Are you coming?")
        cloud.sms(3, "+49 171 1234567", "On my way", dir = "out") // written on another of the owner's devices
        cloud.event("sms", "new", mapOf("count" to 2))
        until("the text message is told") { shade.told.size == 1 }
        assertEquals("sms:711234567 Grace Hopper: Are you coming?", shade.told[0])
        assertEquals(mapOf("key" to "711234567", "number" to "+49 171 1234567", "name" to "Grace Hopper"), shade.inView["sms:711234567"])
        cloud.event("sms", "new", mapOf("count" to 0))
        cloud.chat(2, "@ada:example.org", "Tea?")
        cloud.chat(3, "@ada:example.org", "Yes", dir = "out")
        cloud.event("chat", "new", mapOf("conn" to "matrix:me", "peer" to "@ada:example.org"))
        until("the chat is told") { shade.told.size == 2 }
        assertEquals("chat:matrix:me|@ada:example.org Ada (Matrix): Tea?", shade.told[1])
        cloud.unreadMail = listOf(mapOf("id" to "m2", "from" to "City Library", "subject" to "Your books are due", "date" to "2026-03-02T10:00:00Z")) + cloud.unreadMail
        cloud.event("mail", "changed")
        until("the mail is told") { shade.told.size == 3 }
        assertEquals("mail:m2 City Library: Your books are due", shade.told[2])

        // read on another device: the notice goes
        cloud.event("sms", "read", mapOf("key" to "711234567"))
        cloud.event("chat", "read", mapOf("conn" to "matrix:me", "peer" to "@ada:example.org"))
        cloud.unreadMail = cloud.unreadMail.filter { it.str("id") != "m2" }
        cloud.event("mail", "changed")
        until("all three are gone") { shade.inView.isEmpty() }

        // a gap: messages arrive, and one is read elsewhere, while the phone is away
        cloud.sms(4, "+49 30 5550100", "Your parcel is here")
        cloud.event("sms", "new")
        cloud.chat(4, "@ada:example.org", "Still there?")
        cloud.event("chat", "new")
        until("both are in view") { shade.inView.size == 2 }
        onMain { s.network(false) }
        cloud.sms(5, "+49 171 1234567", "Missed you")
        cloud.sms(6, "+49 171 1234567", "Call me")
        cloud.readSms("305550100")
        cloud.readChat("@ada:example.org")
        cloud.chat(5, "@bob:example.org", "Hello from Bob")
        cloud.unreadMail = listOf(mapOf("id" to "m3", "from" to "Grace Hopper", "subject" to "The report", "date" to "2026-03-03T10:00:00Z")) + cloud.unreadMail
        val told = shade.told.size
        onMain { s.network(true) }
        until("the network is back: tried soon") { alarms.set.containsKey("retry") }
        alarms.ring("retry")
        until("what was missed is told: ${shade.told}") { shade.told.size == told + 3 }
        assertEquals(listOf("sms:711234567 Grace Hopper: Missed you / Call me", "chat:matrix:me|@bob:example.org Ada (Matrix): Hello from Bob", "mail:m3 Grace Hopper: The report"), shade.told.drop(told))
        until("what was read meanwhile is gone: ${shade.inView.keys}") { shade.inView.keys == setOf("sms:711234567", "chat:matrix:me|@bob:example.org", "mail:m3") }

        // the connection comes back once more with nothing new: nothing is told twice
        cloud.drop()
        until("away") { s.status != Status.ONLINE }
        until("back") { alarms.set.containsKey("retry") }
        alarms.ring("retry")
        until("connected again") { s.status == Status.ONLINE }
        settled()
        cloud.event("sms", "new"); cloud.event("chat", "new"); cloud.event("mail", "changed")
        settled(); settled()
        assertEquals("nothing twice: ${shade.told}", told + 3, shade.told.size)

        // a kind the person switched off is neither asked for nor told
        shade.off += "mail"
        cloud.received.clear()
        onMain { news.follow() }
        assertEquals(listOf("sms", "contacts", "chat"), cloud.next("node").strings("sync"))
        cloud.unreadMail = listOf(mapOf("id" to "m4", "from" to "A", "subject" to "B", "date" to "2026-03-04T10:00:00Z"))
        cloud.event("mail", "changed")
        settled()
        assertEquals(told + 3, shade.told.size)
    }

    @Test fun whatIsSwitchedOffForThisPhoneIsNotToldAndItsNoticesGo() {
        val s = session()
        val news = News(s, memory, shade, scope)
        onMain { s.stayConnected(true); news.set(true) }
        until("where things stand is noted") { memory.numbers["sms"] == 0L && memory.numbers["chat"] == 0L && memory.sets["mail"] != null }
        cloud.sms(2, "+49 171 1234567", "Are you coming?")
        cloud.event("sms", "new", mapOf("count" to 1))
        until("the text message is told") { shade.inView.keys.toSet() == setOf("sms:711234567") }

        cloud.change(Access.ORDINARY.with("sms", Access.OFF))
        until("its notice goes") { shade.inView.isEmpty() }
        cloud.received.clear()
        cloud.sms(3, "+49 171 1234567", "Hello?")
        cloud.event("sms", "new", mapOf("count" to 1))
        cloud.chat(2, "@ada:example.org", "Tea?")
        cloud.event("chat", "new", mapOf("conn" to "matrix:me", "peer" to "@ada:example.org"))
        until("the chat is told") { shade.told.size == 2 }
        assertTrue("the text message is not: ${shade.told}", shade.told.none { it.contains("Hello?") })
        assertTrue("and it is not asked for", generateSequence { cloud.received.poll() }.none { it.str("t") == "smshistory" })
    }

    @Test fun aNoticeIsAnsweredOrMarkedReadForEveryDevice() {
        cloud.sms(1, "+49 171 1234567", "before")
        val s = session()
        val news = News(s, memory, shade, scope)
        onMain { s.stayConnected(true); news.set(true) }
        until("where things stand is noted") { memory.numbers["sms"] == 1L && memory.numbers["chat"] == 0L }
        cloud.sms(2, "+49 171 1234567", "Are you coming?")
        cloud.event("sms", "new")
        cloud.chat(1, "@ada:example.org", "Tea?")
        cloud.event("chat", "new")
        until("both are told") { shade.inView.size == 2 }

        onMain { news.reply("sms:711234567", shade.inView["sms:711234567"]!!, "Yes, at eight") }
        assertEquals("sent through the phone that has the conversation", "phone-1", cloud.sent.last().optString("device"))
        assertEquals("+49 171 1234567", cloud.sent.last().optString("number"))
        assertEquals("Yes, at eight", cloud.sent.last().optString("body"))
        assertTrue("and the conversation is read everywhere", cloud.smsLog.none { it.bool("unread") })
        assertFalse(shade.inView.containsKey("sms:711234567"))

        val tag = "chat:matrix:me|@ada:example.org"
        onMain { news.reply(tag, shade.inView[tag]!!, "Gladly") }
        assertEquals("Gladly", cloud.chatLog.last().str("body"))
        assertTrue(cloud.chatLog.none { it.bool("unread") })
        assertTrue(shade.inView.isEmpty())

        cloud.chat(3, "@ada:example.org", "At four?")
        cloud.event("chat", "new")
        until("the next one is told") { shade.inView.containsKey(tag) }
        assertEquals("the answer written here is news to nobody", 3, shade.told.size)
        onMain { news.read(tag, shade.inView[tag]!!) }
        assertTrue(cloud.chatLog.none { it.bool("unread") })
        assertTrue(shade.inView.isEmpty())

        // switched off: forgotten, and the notices go
        cloud.chat(4, "@ada:example.org", "Hello?")
        cloud.event("chat", "new")
        until("told") { shade.inView.containsKey(tag) }
        onMain { news.set(false) }
        assertTrue(shade.inView.isEmpty() && memory.numbers.isEmpty())
    }

    @Test fun aMailIsMarkedReadFromItsNoticeForEveryDevice() {
        cloud.unreadMail = listOf(mapOf("id" to "m1", "from" to "Ada Lovelace", "subject" to "Lunch on Friday?", "date" to "2026-03-01T10:00:00Z"))
        val s = session()
        val news = News(s, memory, shade, scope)
        onMain { s.stayConnected(true); news.set(true) }
        until("where things stand is noted") { memory.sets["mail"] == setOf("m1") }
        cloud.unreadMail = listOf(mapOf("id" to "m3", "from" to "Grace Hopper", "subject" to "The report", "date" to "2026-03-03T10:00:00Z"),
            mapOf("id" to "m2", "from" to "City Library", "subject" to "Your books are due", "date" to "2026-03-02T10:00:00Z")) + cloud.unreadMail
        cloud.event("mail", "changed")
        until("both are told") { shade.inView.keys == setOf("mail:m2", "mail:m3") }

        cloud.received.clear()
        onMain { news.read("mail:m2", emptyMap()) }
        val mark = generateSequence { cloud.received.poll() }.first { it.str("t") == "hub" }
        assertEquals("the message of the notice, and nothing else, is marked", listOf("mail.mark", "m2", "read"), listOf(mark.str("op"), mark.str("id2"), mark.str("flag")))
        assertEquals("read on the server: read everywhere", listOf("m3", "m1"), cloud.unreadMail.map { it.str("id") })
        assertEquals("its notice is gone, the other stays", setOf("mail:m3"), shade.inView.keys)

        // the mail server refuses: the notice stays, and the person is told why
        cloud.hubRefuses = "the mailbox cannot be reached"
        val why = onMain { try { news.read("mail:m3", emptyMap()); "" } catch (e: com.bompotis.cloudcompanion.api.ApiException) { e.message.orEmpty() } }
        assertEquals("the mailbox cannot be reached", why)
        assertEquals(setOf("mail:m3"), shade.inView.keys)
        assertEquals(listOf("m3", "m1"), cloud.unreadMail.map { it.str("id") })
    }
}
