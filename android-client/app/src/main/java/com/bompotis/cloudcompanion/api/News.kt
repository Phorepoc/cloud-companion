// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * What is new on the server while the app is not in view, turned into notices: text messages, chats and mail.
 *
 * The server only says that something changed (an event); what it is, is then asked for, after what this phone was last
 * told about: text messages and chats by their number in the server's history, mail by the unread messages already
 * known. The same question is asked when the connection is back after a gap, so nothing is lost while the phone was
 * away, and what was told once is not told again, also not after the phone was restarted ([Memory] is kept). Only what
 * arrived counts: a message written on any of the owner's devices is news to none of them. What was read on another
 * device meanwhile is taken away again.
 */
class News(private val session: Session, private val memory: Memory, private val out: Notices, private val scope: CoroutineScope) : Session.Listener {
    /** What this phone was last told about; kept between runs. */
    interface Memory {
        fun number(key: String): Long?
        fun setNumber(key: String, value: Long)
        fun names(key: String): Set<String>?
        fun setNames(key: String, value: Set<String>)
        fun forget()
    }

    /** One message of a conversation: its text and when it was sent (seconds). */
    class Line(val text: String, val ts: Long)

    /** Where the notices go: the phone's notifications. A notice is known by its [tag] (`sms:<key>`, `chat:<conn>|<peer>`, `mail:<id>`). */
    interface Notices {
        /** Whether the user wants notices of this [kind] ([SMS], [CHAT], [MAIL]); the kinds can be switched off one by one. */
        fun wants(kind: String): Boolean
        /** New messages of a conversation, oldest first; [via] names the service of a chat ("" for a text message). */
        fun messages(tag: String, title: String, via: String, lines: List<Line>, open: Map<String, String>)
        fun mail(tag: String, from: String, subject: String, ts: Long)
        fun clear(tag: String)
        /** The tags of the notices in view now. */
        fun shown(): Set<String>
    }

    private var on = false
    private var wasOnline = false
    private val one = Mutex()
    /** The conversation on screen: no notice for what the person is reading. */
    @Volatile var viewing = ""

    /** Starts or stops telling. Stopped, nothing is asked for and nothing is remembered: starting again begins from then. */
    fun set(enabled: Boolean) {
        if (on == enabled) return
        on = enabled
        if (enabled) {
            session.addListener(this)
            wasOnline = session.status == Session.Status.ONLINE
            follow()
            if (wasOnline) look(ALL)
        } else {
            session.removeListener(this)
            session.follow(emptySet())
            memory.forget()
            out.shown().forEach { out.clear(it) }
        }
    }

    /** The kinds the user wants may have changed (a channel was switched off in the phone's settings). */
    fun follow() {
        if (!on) return
        session.follow(buildSet { if (out.wants(CHAT)) add("chat"); if (out.wants(MAIL)) add("mail") })
    }

    // the kinds are named as in the access list; one that is off has no news for this device
    private fun kinds() = ALL.filter { out.wants(it) && session.access.may(it) }

    override fun onSession() {
        val online = session.status == Session.Status.ONLINE
        if (online && !wasOnline) look(ALL)
        wasOnline = online
        if (session.access.known) out.shown().filter { !session.access.may(it.substringBefore(':')) }.forEach { out.clear(it) }
        if (session.status == Session.Status.SIGNED_OUT) { memory.forget(); out.shown().forEach { out.clear(it) } }
    }

    override fun onEvent(event: Event) {
        when (event.topic to event.kind) {
            ("sms" to "new") -> look(listOf(SMS))
            ("sms" to "read") -> out.clear("$SMS:" + event.data.str("key"))
            ("chat" to "new") -> look(listOf(CHAT))
            ("chat" to "read") -> out.clear(chatTag(event.data.str("conn"), event.data.str("peer")))
            ("mail" to "changed") -> look(listOf(MAIL))
        }
    }

    private fun look(which: List<String>) {
        scope.launch {
            one.withLock {
                for (kind in which) {
                    if (!on || kind !in kinds()) continue
                    try {
                        when (kind) { SMS -> sms(); CHAT -> chats(); MAIL -> mail() }
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: ApiException) {
                        // not reached, or this server has no such part: asked again at the next event or connection
                    }
                }
            }
        }
    }

    private suspend fun sms() {
        val since = memory.number(SMS)
        if (since == null) return memory.setNumber(SMS, session.smsHistory(-1).long("last"))
        var after: Long = since
        val fresh = LinkedHashMap<String, MutableList<Frame>>()
        while (true) {
            val r = session.smsHistory(after)
            if (r.long("last") < since) return memory.setNumber(SMS, r.long("last")) // another server, or its history was put back: from here on
            val page = r.maps("messages")
            for (m in page) {
                after = maxOf(after, m.long("seq"))
                if (m.str("dir") == "in" && m.bool("unread")) fresh.getOrPut(m.str("key")) { ArrayList() } += m
            }
            if (r.long("next") == 0L || page.isEmpty()) break
        }
        // whose number it is, and what is still unread of the notices in view: one question, asked only when there is a reason
        val shown = out.shown().filter { it.startsWith("$SMS:") }
        val convs = if (fresh.isEmpty() && shown.isEmpty()) emptyList() else try { session.api { rest, c -> rest.conversations(c).list } } catch (e: ApiException) { emptyList() }
        for ((key, ms) in fresh) {
            if (viewing == "$SMS:$key") continue
            val number = ms.last().str("number")
            val name = convs.firstOrNull { it.key == key }?.name.orEmpty()
            out.messages("$SMS:$key", name.ifEmpty { number }, "", ms.map { Line(it.str("body"), it.long("ts")) }, mapOf("key" to key, "number" to number, "name" to name))
        }
        memory.setNumber(SMS, after)
        if (convs.isNotEmpty()) for (tag in shown) {
            val key = tag.removePrefix("$SMS:")
            if (key !in fresh && convs.firstOrNull { it.key == key }?.unread == 0) out.clear(tag)
        }
    }

    private suspend fun chats() {
        val convs = session.chat("list").maps("convs")
        val newest = convs.maxOfOrNull { it.long("seq") } ?: 0L
        val since = memory.number(CHAT)
        if (since == null || newest < since) return memory.setNumber(CHAT, newest)
        val told = HashSet<String>()
        for (c in convs) {
            if (c.long("seq") <= since) continue
            val conn = c.str("conn")
            val peer = c.str("peer")
            val tag = chatTag(conn, peer)
            val lines = session.chat("thread", mapOf("conn" to conn, "peer" to peer, "after" to since, "limit" to 50)).maps("messages")
                .filter { it.str("dir") == "in" && it.bool("unread") }.map { Line(it.str("body"), it.long("ts")) }
            if (lines.isEmpty() || viewing == tag) continue
            told += tag
            val name = c.str("name").ifEmpty { peer }
            out.messages(tag, name, c.str("label"), lines, mapOf("conn" to conn, "peer" to peer, "name" to name, "via" to c.str("label")))
        }
        memory.setNumber(CHAT, newest)
        for (tag in out.shown()) {
            if (!tag.startsWith("$CHAT:") || tag in told) continue
            if (convs.firstOrNull { chatTag(it.str("conn"), it.str("peer")) == tag }?.int("unread") == 0) out.clear(tag)
        }
    }

    private suspend fun mail() {
        val unread = session.hub("mail.unread").maps("mails")
        val ids = unread.map { it.str("id") }.toSet()
        val known = memory.names(MAIL)
        if (known != null) for (m in unread.asReversed()) {
            if (m.str("id") in known) continue
            out.mail("$MAIL:" + m.str("id"), m.str("from").ifEmpty { m.str("fromaddr") }, m.str("subject"), MailRules.seconds(m.str("date")))
        }
        memory.setNames(MAIL, ids)
        for (tag in out.shown()) if (tag.startsWith("$MAIL:") && tag.removePrefix("$MAIL:") !in ids) out.clear(tag)
    }

    // ---- what the person does from a notice ----

    /** Answers the conversation of a notice, marks it read and takes the notice away. Throws [ApiException] when it could not be sent. */
    suspend fun reply(tag: String, open: Map<String, String>, text: String) {
        if (tag.startsWith("$SMS:")) {
            val key = open["key"].orEmpty()
            session.api { rest, c ->
                // through a phone that carries the conversation, as the conversation's own screen chooses
                val all = rest.conversations(c)
                val carriers = all.list.firstOrNull { it.key == key }?.devices.orEmpty()
                val phone = all.devices.firstOrNull { it.device in carriers } ?: all.devices.firstOrNull() ?: throw ApiException("No phone of yours sends text messages.")
                rest.sendSms(c, phone.device, open["number"].orEmpty(), text)
            }
        } else {
            session.chat("send", mapOf("conn" to open["conn"], "peer" to open["peer"], "body" to text))
        }
        read(tag, open)
    }

    /** Marks the conversation or the mail of a notice read, on every device, and takes the notice away. */
    suspend fun read(tag: String, open: Map<String, String>) {
        when {
            tag.startsWith("$SMS:") -> session.api { rest, c -> rest.smsRead(c, open["key"].orEmpty()) }
            tag.startsWith("$MAIL:") -> session.hub("mail.mark", mapOf("id2" to tag.removePrefix("$MAIL:"), "flag" to "read"))
            else -> session.chat("read", mapOf("conn" to open["conn"], "peer" to open["peer"]))
        }
        out.clear(tag)
    }

    companion object {
        const val SMS = "sms"
        const val CHAT = "chat"
        const val MAIL = "mail"
        val ALL = listOf(SMS, CHAT, MAIL)
        fun chatTag(conn: String, peer: String) = "$CHAT:$conn|$peer"
    }
}
