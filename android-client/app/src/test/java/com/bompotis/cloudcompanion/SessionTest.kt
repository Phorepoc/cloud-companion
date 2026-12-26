// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Contact
import com.bompotis.cloudcompanion.api.ContactRules
import com.bompotis.cloudcompanion.api.CredentialStore
import com.bompotis.cloudcompanion.api.CalEvent
import com.bompotis.cloudcompanion.api.Device
import com.bompotis.cloudcompanion.api.MailAccount
import com.bompotis.cloudcompanion.api.MailDraft
import com.bompotis.cloudcompanion.api.MailFolder
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.Handover
import com.bompotis.cloudcompanion.api.MusicLibrary
import com.bompotis.cloudcompanion.api.Rest
import com.bompotis.cloudcompanion.api.Sections
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.Session.Status
import com.bompotis.cloudcompanion.api.Signer
import com.bompotis.cloudcompanion.api.int
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.cloudcompanion.api.str
import com.bompotis.cloudcompanion.api.strings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import org.json.JSONArray
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.util.concurrent.Executors

/** The app's connection against a server of its own on this machine (FakeCloud): sign-in, the socket, the web API. */
class SessionTest {
    private val cloud = FakeCloud()
    private val http = OkHttpClient()
    private val thread = Executors.newSingleThreadExecutor()
    private val main = thread.asCoroutineDispatcher()
    private val scope = CoroutineScope(SupervisorJob() + main)

    private class Memory : CredentialStore {
        var saved: CredentialStore.Saved? = null
        override fun load() = saved
        override fun save(address: String, creds: Creds) { saved = CredentialStore.Saved(address, creds) }
        override fun clear() { saved = null }
    }

    private val store = Memory()
    private val statuses = Channel<Status>(Channel.UNLIMITED)
    private val events = Channel<Event>(Channel.UNLIMITED)
    private val frames = Channel<Frame>(Channel.UNLIMITED)
    private val has = Channel<List<String>>(Channel.UNLIMITED)

    private fun session(): Session = Session(store, http, scope, "Test phone").also { s ->
        s.addListener(object : Session.Listener {
            override fun onSession() { statuses.trySend(s.status); has.trySend(Sections.available(s.access, s.has).map { it.id }) }
            override fun onEvent(event: Event) { events.trySend(event) }
            override fun onFrame(frame: Frame) { frames.trySend(frame) }
        })
        s.setActive(true)
    }

    private fun <T> onMain(block: suspend () -> T): T = runBlocking(main) { withTimeout(15_000) { block() } }
    private suspend fun until(want: Status) { while (statuses.receive() != want) { /* the ones before it */ } }

    @After fun stop() {
        scope.cancel()
        http.dispatcher.cancelAll() // the app's side goes first: the fake waits for its connections to end
        http.connectionPool.evictAll()
        cloud.stop()
        thread.shutdownNow()
        http.dispatcher.executorService.shutdown()
    }

    @Test fun pairsWithACodeAndKeepsTheKey() = onMain {
        val s = session()
        s.pair(cloud.address, " abcd-efgh ") // as typed: the server's codes are upper case
        assertEquals(Status.ONLINE, s.status)
        assertTrue(s.access.manage)
        assertEquals("dev-fake-1", store.saved!!.creds.dev)
        assertArrayEquals(cloud.key, store.saved!!.creds.key)
        assertEquals(cloud.address.text, store.saved!!.address)
        // it says what it follows, and that the owner's other devices may play music on it; nothing else is offered
        val node = cloud.next("node")
        assertEquals(listOf("sms", "contacts"), node.strings("sync"))
        assertEquals(listOf("media.play"), node.strings("caps"))
    }

    @Test fun aWrongCodeIsRefusedInTheServersWords() = onMain {
        val s = session()
        try { s.pair(cloud.address, "NOPE-NOPE"); fail("paired") } catch (e: ApiException) { assertEquals("unknown or expired pairing code", e.message) }
        assertEquals(Status.SIGNED_OUT, s.status)
        assertNull(store.saved)
    }

    @Test fun staysSignedInAcrossARestartOfTheApp() = onMain {
        store.save(cloud.address.text, Creds(cloud.dev, cloud.key))
        val s = session().also { it.setActive(false) }
        s.restore()
        assertEquals(Status.OFFLINE, s.status)
        s.setActive(true) // a screen comes into view: it connects by itself
        until(Status.ONLINE)
        assertEquals(1, cloud.connections)
    }

    @Test fun signsInWithThePasswordAndTheAuthenticatorCode() = onMain {
        cloud.password = true
        val s = session()
        assertTrue(s.hasPassword(cloud.address))
        try { s.signIn(cloud.address, "owner", "wrong"); fail("signed in") } catch (e: ApiException) { assertEquals("That user name and password did not match.", e.message) }
        assertNull(s.signIn(cloud.address, "owner", "correct horse"))
        assertEquals(Status.ONLINE, s.status)
        s.signOut()
        assertNull(store.saved)
        cloud.totp = true
        val second = s.signIn(cloud.address, "owner", "correct horse")!!
        assertTrue(second.totp)
        assertEquals(Status.SIGNED_OUT, s.status)
        try { s.signInCode(cloud.address, second.ticket, "000000"); fail("signed in") } catch (e: ApiException) { assertTrue(e.message!!.contains("code did not work")) }
        s.signInCode(cloud.address, second.ticket, "123456")
        assertEquals(Status.ONLINE, s.status)
        assertEquals("dev-fake-1", store.saved!!.creds.dev)
    }

    @Test fun aDeviceRemovedOnTheServerIsSignedOutAndForgotten() = onMain {
        store.save(cloud.address.text, Creds(cloud.dev, cloud.key))
        cloud.revoked = true
        val s = session()
        s.restore()
        try { s.connect(); fail("connected") } catch (e: ApiException) { assertTrue(e.message!!.contains("signed out from another device")) }
        assertEquals(Status.SIGNED_OUT, s.status)
        assertNull(store.saved)
        assertEquals(1, cloud.connections) // and it does not keep trying: each try would count as a failed sign-in
    }

    @Test fun removedWhileConnected() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        cloud.push("error-revoked")
        until(Status.SIGNED_OUT)
        assertNull(store.saved)
    }

    @Test fun contactsComeFromTheHub() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        val list = s.hub("contacts.list").maps("contacts").map(Contact::of)
        assertEquals(listOf("Ada Lovelace", "Åsa Öberg", "Charles Babbage"), list.map { it.name })
        assertEquals("contacts.list", cloud.next("hub").let { if (it.str("op") == "events.list") cloud.next("hub").str("op") else it.str("op") })
    }

    @Test fun theRecoveryCodeSignsInOnceAndAnswersWithTheNextOne() = onMain {
        val s = session()
        // no owner yet, and a server that does not know the question: no recovery code is offered
        assertFalse(s.owner(cloud.address).exists)
        cloud.ownerStatus = false
        assertFalse(s.owner(cloud.address).exists)
        cloud.ownerStatus = true
        cloud.recovery = "ABCD-EFGH-JKLM-NPQR"
        cloud.passkeys = 2
        s.owner(cloud.address).let { assertTrue(it.exists); assertEquals(2, it.passkeys) }
        try { s.signInRecovery(cloud.address, "AAAA-AAAA-AAAA-AAAA"); fail("signed in") } catch (e: ApiException) { assertEquals(Rest.BAD_RECOVERY, e.message) }
        assertEquals(Status.SIGNED_OUT, s.status)
        assertNull(store.saved)
        // typed in small letters with a space after it, as a hand types it
        assertEquals("WXYZ-2345-6789-ABCD", s.signInRecovery(cloud.address, "abcd-efgh-jklm-npqr "))
        until(Status.ONLINE)
        assertEquals(cloud.dev, store.saved!!.creds.dev)
        assertTrue(s.access.manage)
        // used up: the same code does not work again, and the server stops a row of tries
        val other = session()
        try { other.signInRecovery(cloud.address, "ABCD-EFGH-JKLM-NPQR"); fail("signed in") } catch (e: ApiException) { assertEquals(Rest.BAD_RECOVERY, e.message) }
        cloud.recoverTries = 8
        try { other.signInRecovery(cloud.address, "ABCD-EFGH-JKLM-NPQR"); fail("signed in") } catch (e: ApiException) { assertEquals(Rest.TOO_MANY, e.message) }
        // a server that is away is said as that
        cloud.stop()
        try { other.owner(cloud.address); fail("answered") } catch (e: ApiException) { assertEquals(Rest.UNREACHABLE, e.message) }
        try { other.signInRecovery(cloud.address, "WXYZ-2345-6789-ABCD"); fail("signed in") } catch (e: ApiException) { assertEquals(Rest.UNREACHABLE, e.message) }
    }

    @Test fun aContactIsSavedAndDeletedByItsAddressAndVersionAndARefusalIsSaid() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        fun asked(op: String): Frame { while (true) cloud.next("hub").let { if (it.str("op") == op) return it } }
        val ada = s.hub("contacts.list").maps("contacts").map(Contact::of)[0]
        s.hub("contacts.save", mapOf("contact" to ContactRules.frame(ada, ContactRules.form(ada).copy(org = "Engines Ltd"))))
        val sent = asked("contacts.save")["contact"] as Map<*, *>
        assertEquals(listOf("/dav/card/owner/default/a.vcf", "\"1\"", "Ada Lovelace", "Engines Ltd", "Wrote the first programme."), listOf(sent["href"], sent["etag"], sent["name"], sent["org"], sent["note"]))
        assertEquals(listOf(mapOf("type" to "cell", "value" to "+44 20 7946 0001"), mapOf("type" to "work", "value" to "+44 20 7946 0002")), sent["phones"])
        s.hub("contacts.delete", mapOf("href" to ada.href, "etag" to ada.etag))
        asked("contacts.delete").let { assertEquals(listOf("/dav/card/owner/default/a.vcf", "\"1\""), listOf(it.str("href"), it.str("etag"))) }
        // a refusal: the server's own words reach the form
        cloud.hubRefuses = "a contact needs a name"
        try { s.hub("contacts.save", mapOf("contact" to ContactRules.frame(ada, ContactRules.form(ada)))); fail("saved") } catch (e: ApiException) {
            assertEquals(cloud.hubRefuses, e.message)
            assertEquals("", ContactRules.refusal(e))
        }
        try { s.hub("contacts.delete", mapOf("href" to ada.href, "etag" to ada.etag)); fail("deleted") } catch (e: ApiException) { assertEquals(cloud.hubRefuses, e.message) }
    }

    @Test fun anEditOfAContactChangedOnAnotherDeviceIsNotSavedOverItUntilThePersonSaysSo() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        suspend fun book() = s.hub("contacts.list").maps("contacts").map(Contact::of)
        val ada = book()[0]
        val mine = ContactRules.form(ada).copy(note = "Mine", phones = ContactRules.form(ada).phones.take(1))
        // another device saves the contact meanwhile: a new company, and something this app has no field for
        fun theirs(etag: String) = ada.raw + mapOf("org" to "Babbage & Co", "etag" to etag, "birthday" to "1815-12-10")
        cloud.contacts = listOf(theirs("\"2\""))
        try { s.hub("contacts.save", mapOf("contact" to ContactRules.frame(ada, mine))); fail("saved over the other device's change") } catch (e: ApiException) {
            assertEquals(ContactRules.CONFLICT, ContactRules.refusal(e))
        }
        assertEquals(listOf("Babbage & Co", "Wrote the first programme."), cloud.contacts!![0].let { listOf(it.str("org"), it.str("note")) }) // untouched
        // "Use the newer version": the form is theirs
        val newer = ContactRules.newest(book(), ada.href)!!
        assertEquals(listOf("\"2\"", "Babbage & Co", 2), listOf(newer.etag, ContactRules.form(newer).org, ContactRules.form(newer).phones.size))
        // "Save mine over it": the form's fields on top of the newest, at its version; what it has besides stays
        s.hub("contacts.save", mapOf("contact" to ContactRules.frame(newer, mine)))
        cloud.contacts!![0].let {
            assertEquals(listOf("\"3\"", "Analytical Engines", "Mine", "1815-12-10"), listOf(it.str("etag"), it.str("org"), it.str("note"), it.str("birthday")))
            assertEquals(1, it.maps("phones").size)
        }
        // changed once more between the look and the save: refused again, never written over blindly
        cloud.contacts = listOf(theirs("\"7\""))
        try { s.hub("contacts.save", mapOf("contact" to ContactRules.frame(newer, mine))); fail("saved") } catch (e: ApiException) { assertEquals(ContactRules.CONFLICT, ContactRules.refusal(e)) }
        // deleted on another device: said as that, for a save and for a delete, and there is no newest to go on from
        cloud.contacts = emptyList()
        try { s.hub("contacts.save", mapOf("contact" to ContactRules.frame(newer, mine))); fail("saved") } catch (e: ApiException) {
            assertEquals(ContactRules.GONE, ContactRules.refusal(e))
            assertTrue(e.message!!.contains("deleted on another device"))
        }
        try { s.hub("contacts.delete", mapOf("href" to ada.href, "etag" to ada.etag)); fail("deleted") } catch (e: ApiException) { assertEquals(ContactRules.GONE, ContactRules.refusal(e)) }
        assertEquals(null, ContactRules.newest(book(), ada.href))
        // "Add it again": a new contact from the form
        s.hub("contacts.save", mapOf("contact" to ContactRules.frame(null, mine)))
        assertEquals(listOf("Ada Lovelace", "Mine"), cloud.contacts!!.single().let { listOf(it.str("name"), it.str("note")) })
    }

    @Test fun aServerWithoutTheHubSaysSoAndHomeLeavesItsPartsOut() = onMain {
        cloud.hub = false
        cloud.browser = false
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        try { s.hub("contacts.list"); fail("answered") } catch (e: ApiException) { assertEquals("the hub is not set up on this server", e.message) }
        var ids = has.receive()
        while ("contacts" in ids) ids = has.receive()
        assertEquals(listOf("chats", "files", "photos", "feeds", "music", "connections", "devices", "ai", "services", "catalogue"), ids)
    }

    @Test fun eventsAndBrowserFramesReachTheScreens() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        cloud.push("event-sms")
        assertEquals("sms", events.receive().topic)
        // music another device sends here comes the same way, with who sent it; so does its pause
        cloud.push("event-play")
        events.receive().let { e ->
            assertEquals("media.play" to "play", e.topic to e.kind)
            val h = Handover.of(e.data)!!
            assertEquals(listOf("dev-web-1", "Firefox on laptop", 2, 1, 0L), listOf(h.from, h.name, h.paths.size, h.index, h.ageSeconds))
            assertTrue(MusicLibrary.playsAtOnce(h))
        }
        cloud.push("event-control")
        events.receive().let { e -> assertEquals(MusicLibrary.Do.TOGGLE, MusicLibrary.control(e.data.str("op"), playing = true)) }
        assertTrue(s.send("open", mapOf("url" to "https://example.org/", "width" to 411, "height" to 700, "dpr" to 1.0)))
        val open = cloud.next("open")
        assertEquals(listOf(1, 411), listOf(open.int("v"), open.int("width")))
        for (f in listOf("page", "layers", "tile", "regions", "focus-none", "done")) cloud.push(f)
        assertEquals(listOf("page", "layers", "tile", "regions", "focus", "done"), (1..6).map { frames.receive().str("t") })
        s.view = 2
        s.send("input", mapOf("kind" to "tap", "x" to 5, "y" to 6))
        assertEquals(2, cloud.next("input").int("v"))
    }

    @Test fun connectsAgainByItselfWhenTheServerComesBack() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        while (statuses.tryReceive().isSuccess) { /* what pairing reported */ }
        cloud.drop()
        until(Status.OFFLINE)
        assertEquals(Session.LOST, s.error)
        until(Status.ONLINE) // after a second
        assertEquals(2, cloud.connections)
        assertEquals("", s.error)
    }

    @Test fun noScreenInViewNoConnection() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        s.setActive(false)
        assertEquals(Status.OFFLINE, s.status)
        assertFalse(s.send("ping"))
        s.setActive(true)
        until(Status.ONLINE)
    }

    @Test fun aServerThatIsDownIsAClearStateNotACrash() = onMain {
        store.save("http://127.0.0.1:9", Creds(cloud.dev, cloud.key)) // nothing listens there
        val s = session().also { it.setActive(false) }
        s.restore()
        try { s.connect(); fail("connected") } catch (e: ApiException) { assertEquals(Rest.UNREACHABLE, e.message) }
        assertEquals(Status.OFFLINE, s.status)
        assertEquals(Rest.UNREACHABLE, s.error)
        try { s.api { rest, c -> rest.conversations(c) }; fail("answered") } catch (e: ApiException) { assertEquals(Rest.UNREACHABLE, e.message) }
        assertEquals(cloud.dev, store.saved!!.creds.dev) // still signed in: it is the server that is away
    }

    @Test fun theCalendarsEventsAndASavedOne() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        val events = s.hub("events.list", mapOf("from" to "2026-02-23", "to" to "2026-04-06")).maps("events").map(CalEvent::of)
        // the app asks the hub other things of its own as it connects: the request meant is found by its operation
        fun asked(op: String): Frame { while (true) cloud.next("hub").let { if (it.str("op") == op) return it } }
        asked("events.list").let { assertEquals(listOf("2026-02-23", "2026-04-06"), listOf(it.str("from"), it.str("to"))) }
        assertEquals(listOf("Dentist", "Trip"), events.map { it.title })
        assertEquals(listOf("2026-03-10T13:00:00Z", "Europe/Athens", "Main Street 12", false), events[0].let { listOf(it.start, it.tz, it.location, it.allDay) })
        assertEquals(listOf(true, true, "Pack light", "2026-03-15"), events[1].let { listOf(it.allDay, it.recurs, it.notes, it.end) })
        // a changed event goes back with its address and version, so that a newer one on the server is not lost
        val changed = CalEvent(events[0].href, events[0].etag, "Dentist, moved", "2026-03-11T15:00:00", "2026-03-11T16:00:00", false, "", "", false, "")
        s.hub("events.save", mapOf("event" to changed.toFrame("Europe/Athens")))
        val sent = asked("events.save")["event"] as Map<*, *>
        assertEquals(listOf("/dav/cal/owner/default/1.ics", "\"e1\"", "Dentist, moved", "2026-03-11T15:00:00", "Europe/Athens"), listOf(sent["href"], sent["etag"], sent["title"], sent["start"], sent["tz"]))
    }

    @Test fun mailIsAskedOfTheHubAsTheWebAppAsksIt() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        fun asked(op: String): Frame { while (true) cloud.next("hub").let { if (it.str("op") == op) return it } }
        assertEquals(6, s.hub("mail.folders").maps("folders").map(MailFolder::of).size)
        assertEquals(listOf("Work"), s.hub("mail.accounts").maps("accounts").map(MailAccount::of).map { it.name })
        // a folder's second page of what a search finds
        val r = s.hub("mail.list", mapOf("folder" to "f1", "pos" to 30, "search" to "library"))
        assertEquals(2, r.maps("mails").size)
        asked("mail.list").let { assertEquals(listOf("f1", 30, "library"), listOf(it.str("folder"), it.int("pos"), it.str("search"))) }
        s.hub("mail.read", mapOf("id2" to "m2"))
        assertEquals("m2", asked("mail.read").str("id2"))
        s.hub("mail.mark", mapOf("id2" to "m1", "flag" to "read"))
        asked("mail.mark").let { assertEquals(listOf("m1", "read"), listOf(it.str("id2"), it.str("flag"))) }
        s.hub("mail.move", mapOf("id2" to "m1", "role" to "archive"))
        asked("mail.move").let { assertEquals(listOf("m1", "archive"), listOf(it.str("id2"), it.str("role"))) }
        s.hub("mail.delete", mapOf("id2" to "m1"))
        assertEquals("m1", asked("mail.delete").str("id2"))
        s.hub("mail.send", MailDraft("ada@hub.lan", "Re: Lunch", "Yes.", "m1@hub.lan", "a1").toFrame())
        asked("mail.send").let { assertEquals(listOf("ada@hub.lan", "Re: Lunch", "Yes.", "m1@hub.lan", "a1"), listOf(it.str("rcpt"), it.str("subject"), it.str("body"), it.str("replyto"), it.str("acct"))) }
    }

    @Test fun onAServerFromBeforeTheListsAnAdminKeepsEverything() = onMain {
        cloud.features = cloud.features - "access"
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        assertFalse(s.lists)
        assertTrue(s.access.manage && s.access.may("sms", Access.CHANGE) && s.access.may("android"))
        cloud.access = Access.ORDINARY
        val other = session()
        other.pair(cloud.address, cloud.pairCode)
        assertFalse(other.access.manage)
        assertEquals(Access.ORDINARY.kinds, other.access.kinds)
    }

    @Test fun aManagingDeviceListsTheDevicesAndSignsOneOut() = onMain {
        val s = session()
        s.pair(cloud.address, cloud.pairCode)
        assertTrue(s.request("devices"))
        var list: Frame
        do { list = withTimeout(5000) { frames.receive() } } while (list.str("t") != "devicelist")
        val devices = list.maps("list").map { Device.of(it, s.lists) }
        assertEquals(listOf("Test phone", "Firefox on laptop", ""), devices.map { it.name })
        assertEquals(listOf(true, false, 1700003600L), devices[0].let { listOf(it.access.manage, it.revoked, it.seen) })
        assertEquals(listOf(true, 0L), listOf(devices[2].revoked, devices[1].seen))
        assertEquals(listOf(false, "read", null), devices[1].access.let { listOf(it.manage, it.kinds["sms"], it.kinds["android"]) })
        assertEquals(cloud.dev, s.creds?.dev) // the one that is this app
        cloud.next("devices").let { assertFalse(it.containsKey("v")) } // no view goes with it
        assertTrue(s.request("revoke", mapOf("id" to "dev-2")))
        assertEquals("dev-2", cloud.next("revoke").str("id"))
    }

    // ---- the web API ----

    private fun conv(key: String, number: String, name: String?, last: String, ts: Long, dir: String) = JSONObject().put("key", key).put("number", number)
        .put("name", name ?: JSONObject.NULL).put("last", last).put("last_ts", ts).put("last_dir", dir).put("count", 2).put("devices", JSONArray().put("phone-1")).put("last_failed", false).put("unread", 0)
    private fun msg(id: Long, key: String, dir: String, body: String, status: String) = JSONObject().put("id", id).put("device", "phone-1").put("dev_msg_id", "m$id")
        .put("number", "+44 20 7946 0001").put("key", key).put("dir", dir).put("body", body).put("ts", 1700000000 + id).put("status", status)

    @Test fun textMessagesListThreadAndSendWithEveryRequestSigned() = onMain {
        cloud.conversations = JSONArray().put(conv("079460001", "+44 20 7946 0001", "Ada Lovelace", "See you at 8", 1700000100, "in")).put(conv("555000111", "22395", null, "Your code is 1234", 1700000000, "in"))
        cloud.messages = JSONArray().put(msg(1, "079460001", "out", "Dinner?", "delivered")).put(msg(2, "079460001", "in", "See you at 8", "received")).put(msg(3, "555000111", "in", "Your code is 1234", "received"))
        val s = session()
        s.pair(cloud.address, cloud.pairCode)

        val first = s.api { rest, c -> rest.conversations(c) }
        assertEquals(listOf("Ada Lovelace", ""), first.list.map { it.name })
        assertEquals(listOf("Pixel"), first.devices.map { it.name })
        assertFalse(first.list[0].lastOut)
        // nothing changed: the server says only that, and the app keeps what it has
        val again = s.api { rest, c -> rest.conversations(c, first.seen) }
        assertTrue(again.same)
        assertEquals(first.seen, again.seen)

        val thread = s.api { rest, c -> rest.thread(c, "079460001") }
        assertEquals(listOf("Dinner?" to true, "See you at 8" to false), thread.messages.map { it.body to it.out })
        assertEquals("delivered", thread.messages[0].status)
        assertTrue(s.api { rest, c -> rest.thread(c, "079460001", thread.seen) }.same)

        val key = s.api { rest, c -> rest.sendSms(c, "phone-1", "+44 20 7946 0001", "On my way — 5 min’s") }
        assertEquals("079460001", key)
        assertEquals("On my way — 5 min’s", cloud.sent.single().getString("body"))
        try { s.api { rest, c -> rest.sendSms(c, "phone-9", "1", "x") }; fail("sent") } catch (e: ApiException) { assertEquals("that device does not sync SMS", e.message); assertEquals(404, e.status) }

        assertTrue(cloud.refused.isEmpty())
        assertTrue(cloud.calls.containsAll(listOf("GET /sms/conversations", "GET /sms/conversations?seen=${first.seen}", "GET /sms/thread?key=079460001", "POST /sms/send")))
    }

    @Test fun aSignatureIsGoodForOneRequestAndOneBody() {
        val c = Creds(cloud.dev, cloud.key)
        val h = Signer.header(c, "GET", "/sms/conversations", ByteArray(0), now = 1700000000, nonce = "00112233445566778899aabb")
        val p = h.split(".")
        assertEquals(listOf("v2", "dev-fake-1", "1700000000", "00112233445566778899aabb", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"), p.take(5))
        assertEquals(Signer.hex(Signer.hmac(cloud.key, "v2.dev-fake-1.1700000000.00112233445566778899aabb.${p[4]}.GET /sms/conversations".toByteArray())), p[5])
        // another nonce each time, so a header seen on the network cannot be sent again
        assertFalse(Signer.header(c, "GET", "/x", ByteArray(0)) == Signer.header(c, "GET", "/x", ByteArray(0)))
        // the proof of the socket's sign-in: HMAC-SHA256(key, nonce || "phecloud-v1")
        assertArrayEquals(Signer.hmac(cloud.key, "0123456789abcdefphecloud-v1".toByteArray()), Signer.helloMac(cloud.key, "0123456789abcdef".toByteArray()))
    }

    @Test fun aDeviceKnowsWhatItMayDoAndIsToldWhenThatChanges() = onMain {
        cloud.access = Access.ORDINARY.with("sms", Access.OFF)
        store.save(cloud.address.text, Creds(cloud.dev, cloud.key))
        val s = session()
        s.restore()
        s.connect()
        assertFalse(s.access.manage)
        assertTrue(s.access.may("mail", Access.CHANGE))
        assertFalse(s.access.opens("sms"))
        try { s.api { rest, c -> rest.conversations(c) }; fail("answered") } catch (e: ApiException) { assertEquals(403, e.status); assertTrue(e.message!!.endsWith("You can change that in Settings, Devices.")) }
        suspend fun home(want: (List<String>) -> Boolean) { while (!want(has.receive())) { /* the ones before it */ } }
        // its list is changed on another device while it is connected: Home follows at once
        cloud.change(Access.ORDINARY.with("sms", Access.READ).with("feeds", Access.OFF))
        home { "feeds" !in it && "devices" !in it && "chats" in it }
        assertTrue(s.access.may("sms"))
        assertFalse(s.access.may("sms", Access.CHANGE))
        s.api { rest, c -> rest.conversations(c) }
        cloud.change(Access.ORDINARY.managing(true))
        home { "feeds" in it && "devices" in it }
        // everything off: nothing is left, and it is still signed in
        cloud.change(Access(false, emptyMap()))
        home { it.isEmpty() }
        assertEquals(Status.ONLINE, s.status)
    }
}
