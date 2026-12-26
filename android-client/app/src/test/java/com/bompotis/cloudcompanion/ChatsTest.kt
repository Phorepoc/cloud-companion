// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.ChatConn
import com.bompotis.cloudcompanion.api.ChatList
import com.bompotis.cloudcompanion.api.ChatThread
import com.bompotis.cloudcompanion.api.CredentialStore
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.Session.Status
import com.bompotis.cloudcompanion.api.bool
import com.bompotis.cloudcompanion.api.long
import com.bompotis.cloudcompanion.api.str
import com.bompotis.cloudcompanion.api.strings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.Executors

/** Chats: text conversations and the conversations of the server's chat connections as one list, and one chat (FakeCloud is the server). */
class ChatsTest {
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

    private fun session(): Session {
        val store = Saved().apply { saved = CredentialStore.Saved(cloud.address.text, Creds(cloud.dev, cloud.key)) }
        return Session(store, http, scope, "Test phone").also { it.restore() }
    }

    /** A session whose screen is in view: connected, and following chats as a screen of Chats does. */
    private fun watching(): Session {
        val s = session()
        onMain { s.watch("chat", true); s.setActive(true) }
        until("connected") { s.status == Status.ONLINE }
        return s
    }

    private fun <T> onMain(block: suspend () -> T): T = runBlocking { withContext(main) { block() } }

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 5000
        while (!ok()) {
            if (System.currentTimeMillis() > end) throw AssertionError("never happened: $what")
            Thread.sleep(5)
        }
    }

    private fun asked(): List<Frame> = generateSequence { cloud.received.poll() }.filter { it.str("t") == "chat" }.toList()

    @After fun stop() {
        scope.cancel()
        thread.shutdownNow()
        cloud.stop()
    }

    @Test fun textsAndChatsAreOneListNewestFirstWithTheNetworkAndWhatIsUnread() {
        cloud.chatConns = listOf("irc:libera" to "libera (IRC)", "matrix:me" to "Home (Matrix)")
        cloud.sms(5, "+49 171 1234567", "Are you coming?")
        cloud.sms(6, "+49 171 1234567", "Hello?")
        cloud.chat(3, "ada", "Tea?", label = "Home (Matrix)")
        cloud.chat(4, "ada", "At four", dir = "out", label = "Home (Matrix)")
        cloud.chat(8, "#team", "ship it", conn = "irc:libera", name = "bob (#team)", label = "libera (IRC)")
        cloud.chat(9, "#team", "today?", conn = "irc:libera", name = "eve (#team)", label = "libera (IRC)")
        val s = watching()
        val list = ChatList(s)
        onMain { list.loadTexts(); list.loadChats() }
        assertNull(list.textsError); assertNull(list.chatsError)
        assertTrue(list.networks)
        assertEquals(listOf(ChatConn("irc:libera", "libera (IRC)"), ChatConn("matrix:me", "Home (Matrix)")), list.conns)
        assertEquals("irc", list.conns[0].kind)
        val rows = list.rows()
        assertEquals("newest first, whatever the kind", listOf("eve (#team)", "Grace Hopper", "Ada"), rows.map { it.title })
        assertEquals("each names its network; a text message has none", listOf("libera (IRC)", "", "Home (Matrix)"), rows.map { it.network })
        assertEquals(listOf(2, 2, 1), rows.map { it.unread })
        assertEquals(listOf("today?", "Hello?", "At four"), rows.map { it.last })
        assertEquals("the last line of the chat with Ada is the owner's own", listOf(false, false, true), rows.map { it.lastOut })
        assertEquals(listOf("chat:irc:libera|#team", "sms:711234567", "chat:matrix:me|ada"), rows.map { it.id })

        // searching looks at names, addresses, the last message and the network
        assertEquals(listOf("eve (#team)"), list.rows("LIBERA").map { it.title })
        assertEquals(listOf("Grace Hopper"), list.rows(" grace ").map { it.title })
        assertEquals(listOf("Grace Hopper"), list.rows("1234567").map { it.title })
        assertEquals(listOf("Ada"), list.rows("four").map { it.title })
        assertEquals(listOf("eve (#team)"), list.rows("#team").map { it.title })
        assertTrue(list.rows("nothing like it").isEmpty())

        // read on another device, and a new message: the server says so, the list is asked for again
        cloud.readChat("#team")
        cloud.chat(10, "ada", "Or five?", label = "Home (Matrix)")
        onMain { list.loadChats() }
        assertEquals(listOf("Ada", "eve (#team)", "Grace Hopper"), list.rows().map { it.title })
        assertEquals(listOf(2, 0, 2), list.rows().map { it.unread })
    }

    @Test fun withoutAChatNetworkTheListIsTheTextMessages() {
        cloud.sms(5, "+49 171 1234567", "Are you coming?")
        val s = watching()
        val list = ChatList(s)
        onMain { list.loadTexts(); list.loadChats() }
        assertNull(list.chatsError)
        assertFalse("no network is connected and none has a conversation", list.networks)
        assertTrue(list.conns.isEmpty())
        assertEquals(listOf("Grace Hopper"), list.rows().map { it.title })
        assertEquals(listOf("phone-1"), list.devices.map { it.device })
    }

    @Test fun aDeviceWithoutTextMessagesSeesTheChatsAlone() {
        cloud.access = Access.of(Fixtures.frame("welcome")).with("sms", Access.OFF)
        cloud.chatConns = listOf("matrix:me" to "Home (Matrix)")
        cloud.sms(5, "+49 171 1234567", "Are you coming?")
        cloud.chat(3, "ada", "Tea?", label = "Home (Matrix)")
        val s = watching()
        val list = ChatList(s)
        onMain { list.loadTexts(); list.loadChats() }
        assertNull("nothing was asked that would be refused", list.textsError)
        assertFalse(cloud.calls.any { it.startsWith("GET /sms/") })
        assertNull(list.chatsError)
        assertEquals(listOf("Ada"), list.rows().map { it.title })
    }

    @Test fun theServerAnswersOnlyADeviceWhoseScreenFollowsChats() {
        cloud.chat(3, "ada", "Tea?")
        val s = session()
        onMain { s.setActive(true) }
        until("connected") { s.status == Status.ONLINE }
        val list = ChatList(s)
        onMain { list.loadChats() }
        assertEquals("this device does not sync chat", list.chatsError?.message)
        assertTrue(list.rows().isEmpty())

        // two screens in view one after the other (the list, then a conversation): the topic stays until both are left
        onMain { s.watch("chat", true) }
        until("the server is told") { cloud.syncs == listOf("sms", "contacts", "chat") }
        onMain { list.loadChats() }
        assertNull(list.chatsError)
        assertEquals(listOf("Ada"), list.rows().map { it.title })
        onMain { s.watch("chat", true); s.watch("chat", false) }
        onMain { list.loadChats() }
        assertNull("the screen that was left does not take the topic from the one in view", list.chatsError)
        onMain { s.watch("chat", false) }
        until("no screen follows chats: the server stops telling") { cloud.syncs == listOf("sms", "contacts") }
    }

    @Test fun aChatIsReadFromItsEndAndFurtherBackAndIsReadEverywhere() {
        for (i in 1..150L) cloud.chat(i, "ada", "line $i", dir = if (i % 5 == 0L) "out" else "in", unread = i > 148)
        cloud.chat(151, "bob", "another conversation")
        val s = watching()
        val t = ChatThread(s, "matrix:me", "ada")
        cloud.received.clear()
        onMain { t.open() }
        assertEquals("the end of the conversation", (91..150L).toList(), t.lines.map { it.id })
        assertTrue(t.more)
        assertEquals(listOf("line 149", "line 150"), t.lines.takeLast(2).map { it.body })
        assertEquals("what the owner wrote is sent; what arrived has no state", listOf("", ChatThread.SENT), t.lines.takeLast(2).map { it.state })
        assertEquals("one question for the end, then it is read", listOf("thread", "read"), asked().map { it.str("op") })
        assertTrue("read here: read on every device", cloud.chatLog.none { it.str("peer") == "ada" && it.bool("unread") })
        assertTrue("the other conversation is not", cloud.chatLog.any { it.str("peer") == "bob" && it.bool("unread") })

        assertEquals(60, onMain { t.older() })
        assertEquals((31..150L).toList(), t.lines.map { it.id })
        assertTrue(t.more)
        assertEquals(30, onMain { t.older() })
        assertEquals((1..150L).toList(), t.lines.map { it.id })
        assertFalse("the first message is here", t.more)
        assertEquals(0, onMain { t.older() })
        assertEquals("nothing is asked for at the start of the conversation", listOf(91L, 31L), asked().map { it.long("before") })

        // the server says the conversation changed: only what is new is read, and it is read at once
        cloud.chat(152, "ada", "Still there?")
        cloud.chat(153, "ada", "Hello?")
        onMain { t.fresh() }
        assertEquals(listOf(150L, 152L, 153L), t.lines.takeLast(3).map { it.id })
        assertEquals(listOf("thread:150", "read:0"), asked().map { it.str("op") + ":" + it.long("after") })
        assertTrue(cloud.chatLog.none { it.str("peer") == "ada" && it.bool("unread") })
        onMain { t.fresh() }
        assertEquals("nothing new: nothing is marked", listOf("thread"), asked().map { it.str("op") })
    }

    @Test fun aChatThatMayOnlyBeReadIsNotMarkedRead() {
        cloud.access = Access.ORDINARY.with("chat", Access.READ)
        cloud.chat(1, "ada", "Tea?")
        val s = watching()
        val t = ChatThread(s, "matrix:me", "ada")
        cloud.received.clear()
        onMain { t.open() }
        assertEquals(listOf("Tea?"), t.lines.map { it.body })
        cloud.chat(2, "ada", "Hello?")
        onMain { t.fresh() }
        assertEquals(listOf("Tea?", "Hello?"), t.lines.map { it.body })
        assertEquals("only read, nothing marked", listOf("thread", "thread"), asked().map { it.str("op") })
    }

    @Test fun whatIsSentShowsAtOnceAndSaysHowItFared() {
        cloud.chat(1, "ada", "Tea?")
        val s = watching()
        val t = ChatThread(s, "matrix:me", "ada")
        onMain { t.open() }
        onMain {
            val work = scope.launch(start = CoroutineStart.UNDISPATCHED) { t.send("Gladly") }
            assertEquals("in the conversation before the server answered", listOf("Tea?" to "", "Gladly" to ChatThread.SENDING), t.lines.map { it.body to it.state })
            work.join()
        }
        assertEquals("once: the server's own takes the place of the one shown meanwhile", listOf("Tea?" to "", "Gladly" to ChatThread.SENT), t.lines.map { it.body to it.state })
        assertEquals(2L, t.lines.last().id)
        onMain { t.fresh() } // the server's word about it comes as well
        assertEquals(2, t.lines.size)

        // the network takes nothing now: the message stays, says why, and is tried again when asked
        cloud.chatRefuses = "that connection cannot send now"
        onMain { t.send("At four?") }
        val failed = t.lines.last()
        assertEquals(listOf("At four?", ChatThread.FAILED, "that connection cannot send now"), listOf(failed.body, failed.state, failed.error))
        assertEquals("nothing reached the network", 2, cloud.chatLog.size)
        onMain { t.again(failed.id) }
        assertEquals("still refused", ChatThread.FAILED, t.lines.last().state)
        cloud.chat(3, "ada", "Are you there?")
        onMain { t.fresh() }
        assertEquals("what arrives is above what waits", listOf("Tea?", "Gladly", "Are you there?", "At four?"), t.lines.map { it.body })
        cloud.chatRefuses = ""
        onMain { t.again(failed.id) }
        assertEquals(listOf("Tea?" to "", "Gladly" to ChatThread.SENT, "Are you there?" to "", "At four?" to ChatThread.SENT), t.lines.map { it.body to it.state })
        assertEquals(listOf("Tea?", "Gladly", "Are you there?", "At four?"), cloud.chatLog.map { it.str("body") })
        onMain { t.again(failed.id) }
        assertEquals("a message that was sent is not sent twice", 4, cloud.chatLog.size)
    }

    @Test fun aNewChatBeginsWhereTheNetworkFilesIt() {
        cloud.chatConns = listOf("matrix:me" to "Home (Matrix)")
        cloud.chat(1, "bob", "an older conversation", name = "Bob")
        val s = watching()
        val t = ChatThread(s, "matrix:me", "")
        onMain { t.open() }
        assertTrue("nobody yet: nothing to read", t.lines.isEmpty() && asked().isEmpty())

        cloud.chatRefuses = "no connection for that address"
        val why = onMain { try { t.send("Hello", "nobody at all"); "" } catch (e: ApiException) { e.message.orEmpty() } }
        assertEquals("no connection for that address", why)
        assertEquals("no conversation came of it", "", t.peer)
        assertTrue(t.lines.isEmpty())

        // written as people write it; the network knows the person by one name, and the conversation is that one
        cloud.chatRefuses = ""
        onMain { t.send("Hello Bob", " @Bob ") }
        assertEquals("bob", t.peer)
        assertEquals(listOf("an older conversation", "Hello Bob"), t.lines.map { it.body })
        assertEquals("what was unread in it is read now", 0, cloud.chatLog.count { it.bool("unread") })
        onMain { t.send("Are you there?") }
        assertEquals(listOf("an older conversation", "Hello Bob", "Are you there?"), t.lines.map { it.body })
        assertEquals(listOf("bob", "bob", "bob"), cloud.chatLog.map { it.str("peer") })
    }

    @Test fun aServerThatReadsChatsOnlyForwardsStillShowsThem() {
        cloud.features = listOf("zoom", "tabs", "beat", "access")
        cloud.chatConns = listOf("matrix:me" to "Home (Matrix)")
        for (i in 1..70L) cloud.chat(i, "ada", "line $i")
        val s = watching()
        val list = ChatList(s)
        cloud.received.clear()
        onMain { list.loadChats() }
        assertNull(list.chatsError)
        assertEquals(listOf("Ada"), list.rows().map { it.title })
        assertTrue("where a chat can be started is not known: only text messages are offered", list.conns.isEmpty())
        assertEquals("and it is not asked for", listOf("list"), asked().map { it.str("op") })
        val t = ChatThread(s, "matrix:me", "ada")
        onMain { t.open() }
        assertEquals((1..70L).toList(), t.lines.map { it.id })
        assertFalse(t.more)
        assertEquals(0, onMain { t.older() })
    }
}
