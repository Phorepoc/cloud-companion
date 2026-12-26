// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** A chat connection of the server (Matrix, XMPP, Signal and the like) on which a conversation can be started. */
data class ChatConn(val conn: String, val label: String) {
    /** The kind of network, from the connection's id ("matrix:home" is "matrix"). */
    val kind: String get() = conn.substringBefore(':')
}

/** A conversation on one of the server's chat connections (docs/nodes.md, Chat history). */
data class ChatConv(
    val conn: String, val label: String, val peer: String, val name: String, val last: String, val lastOut: Boolean,
    val ts: Long, val seq: Long, val unread: Int,
) {
    companion object {
        fun of(f: Frame) = ChatConv(f.str("conn"), f.str("label"), f.str("peer"), f.str("name"), f.str("last"), f.str("last_dir") == "out",
            f.long("ts"), f.long("seq"), f.int("unread"))
    }
}

/** One row of Chats: a text conversation of the owner's phones, or a conversation on a chat connection. */
class Talk private constructor(val sms: SmsConversation?, val chat: ChatConv?) {
    constructor(sms: SmsConversation) : this(sms, null)
    constructor(chat: ChatConv) : this(null, chat)

    val title: String get() = sms?.let { it.name.ifEmpty { it.number } } ?: chat!!.name.ifEmpty { chat.peer }
    /** What tells one person from another under the same name: the number, or the address on the network. */
    val address: String get() = sms?.number ?: chat!!.peer
    val last: String get() = sms?.last ?: chat!!.last
    val lastOut: Boolean get() = sms?.lastOut ?: chat!!.lastOut
    val ts: Long get() = sms?.lastTs ?: chat!!.ts
    val unread: Int get() = sms?.unread ?: chat!!.unread
    val failed: Boolean get() = sms?.lastFailed ?: false
    /** The network's name as the server gives it ("Home (Matrix)"); "" for a text conversation. */
    val network: String get() = chat?.label.orEmpty()
    /** What a row is known by while the list changes under it. */
    val id: String get() = sms?.let { "sms:" + it.key } ?: News.chatTag(chat!!.conn, chat.peer)
}

/**
 * What Chats lists: the text conversations of the owner's phones and the conversations of the server's chat connections,
 * as one list, newest first. The two are asked for apart: one can fail (text messages are the owner's alone) while the
 * other shows.
 */
class ChatList(private val session: Session) {
    var texts: List<SmsConversation> = emptyList(); private set
    var devices: List<SmsDevice> = emptyList(); private set
    var chats: List<ChatConv> = emptyList(); private set
    var conns: List<ChatConn> = emptyList(); private set
    /** The text conversations were answered at least once. */
    var loaded = false; private set
    /** Why the text conversations or the chats are not shown; null when they are. */
    var textsError: ApiException? = null; private set
    var chatsError: ApiException? = null; private set
    private var seen = ""
    private val textsLock = Mutex() // each check waits for the one before: on a slow link they would pile up
    private val chatsLock = Mutex()

    /** A chat network is part of the list: one is connected, or its conversations are still in the history. */
    val networks: Boolean get() = conns.isNotEmpty() || chats.isNotEmpty()

    /** Asks for the text conversations; the server answers "the same" when nothing changed since the last time. */
    suspend fun loadTexts() = textsLock.withLock {
        if (!session.access.opens("sms")) { texts = emptyList(); devices = emptyList(); seen = ""; loaded = true; textsError = null; return@withLock }
        try {
            val r = session.api { rest, c -> rest.conversations(c, seen) }
            seen = r.seen
            if (!r.same) { texts = r.list; devices = r.devices }
            loaded = true
            textsError = null
        } catch (e: ApiException) {
            textsError = e
        }
    }

    /** Asks for the chats and for the connections a conversation can be started on. */
    suspend fun loadChats() = chatsLock.withLock {
        if (!session.access.opens("chat")) { chats = emptyList(); conns = emptyList(); chatsError = null; return@withLock }
        try {
            chats = session.chat("list").maps("convs").map(ChatConv::of)
            conns = if (session.features.contains(PAGED)) session.chat("conns").maps("conns").map { ChatConn(it.str("conn"), it.str("label")) } else emptyList()
            chatsError = null
        } catch (e: ApiException) {
            // a server without chat connections has nothing to show, and says so: that is no fault
            chatsError = if (e.message == NOT_SET_UP) null else e
        }
    }

    /** The rows, newest first; with [query], those whose name, address, last message or network holds it. */
    fun rows(query: String = ""): List<Talk> {
        val all = (texts.map { Talk(it) } + chats.map { Talk(it) }).sortedByDescending { it.ts }
        val w = query.trim().lowercase()
        if (w.isEmpty()) return all
        return all.filter { t -> listOf(t.title, t.address, t.last, t.network).any { it.lowercase().contains(w) } }
    }

    companion object {
        /** The server's feature: a chat is read from its end, and the connections are listed. */
        const val PAGED = "chatpage"
        const val NOT_SET_UP = "chat is not set up on this server"
    }
}

/** One message of a chat. [state] is "" for a message that arrived, else [ChatThread.SENDING], [ChatThread.SENT] or [ChatThread.FAILED]. */
data class ChatLine(val id: Long, val out: Boolean, val body: String, val ts: Long, val name: String, val state: String = "", val error: String = "")

/**
 * One conversation on a chat connection: its end first, older messages when asked, what is new when the server says so
 * ([fresh], called on its `chat` events: nothing is polled). A message that is sent shows at once, with its state. A
 * conversation that is read here is read on every device.
 */
class ChatThread(private val session: Session, val conn: String, peer: String) {
    /** The conversation on the connection; "" until the first message of a new one was sent. */
    var peer = peer; private set
    private var stored: List<ChatLine> = emptyList()
    private var waiting: List<ChatLine> = emptyList() // being sent, or not sent
    /** The messages, oldest first; those being sent or not sent come last. */
    val lines: List<ChatLine> get() = stored + waiting
    /** Older messages than the first of [lines] exist. */
    var more = false; private set
    private var opened = false
    private var own = 0L
    private val lock = Mutex()

    private fun where() = mapOf("conn" to conn, "peer" to peer)

    private fun line(f: Frame): ChatLine {
        val out = f.str("dir") == "out"
        return ChatLine(f.long("seq"), out, f.str("body"), f.long("ts"), f.str("name"), if (out) SENT else "")
    }

    /** Reads the end of the conversation, the first time; after that, what is new. */
    suspend fun open() {
        if (opened) return fresh()
        if (peer.isEmpty()) return
        lock.withLock {
            if (session.features.contains(ChatList.PAGED)) {
                val ms = session.chat("thread", where() + mapOf("before" to -1, "limit" to PAGE)).maps("messages")
                stored = ms.map(::line)
                more = ms.size == PAGE
                read(ms)
            } else {
                // a server that only reads forwards: as far as one answer goes
                val ms = session.chat("thread", where() + mapOf("after" to 0, "limit" to 500)).maps("messages")
                stored = ms.map(::line)
                read(ms)
            }
            opened = true
        }
    }

    /** Reads the messages before the first one in [lines]; returns how many were added in front. */
    suspend fun older(): Int = lock.withLock {
        val first = stored.firstOrNull() ?: return@withLock 0
        if (!more) return@withLock 0
        val ms = session.chat("thread", where() + mapOf("before" to first.id, "limit" to PAGE)).maps("messages")
        stored = ms.map(::line) + stored
        more = ms.size == PAGE
        ms.size
    }

    /** Reads what came after the newest message here: the server said the conversation changed, or was away. */
    suspend fun fresh() {
        if (peer.isEmpty()) return
        if (!opened) return open()
        lock.withLock { append() }
    }

    private suspend fun append() {
        while (true) {
            val ms = session.chat("thread", where() + mapOf("after" to (stored.lastOrNull()?.id ?: 0L), "limit" to 500)).maps("messages")
            for (m in ms) {
                val l = line(m)
                // a message of this screen that the server has now: the stored one takes its place
                // (also one whose answer never came: the server took it after all)
                if (l.out) (waiting.firstOrNull { it.state == SENDING && it.body == l.body } ?: waiting.firstOrNull { it.body == l.body })?.let { w -> waiting = waiting - w }
                stored = stored + l
            }
            read(ms)
            if (ms.size < 500) break
        }
    }

    // what is on screen is read, here and on the owner's other devices
    private suspend fun read(ms: List<Frame>) {
        if (session.access.may("chat", Access.CHANGE) && ms.any { it.str("dir") == "in" && it.bool("unread") }) session.chat("read", where())
    }

    /**
     * Sends [body]; in a conversation it shows at once as being sent, then as sent or, with the reason, as not sent. The
     * first message of a new conversation goes [to] an address on the connection: it throws [ApiException] when the
     * network does not take it, and nothing is kept.
     */
    suspend fun send(body: String, to: String = peer) {
        if (peer.isEmpty()) {
            val filed = session.chat("send", mapOf("conn" to conn, "peer" to to, "body" to body)).str("peer")
            peer = filed.ifEmpty { to } // the conversation the server filed it under
            open()
            return
        }
        own -= 1
        val mine = ChatLine(own, true, body, System.currentTimeMillis() / 1000, "", SENDING)
        waiting = waiting + mine
        deliver(mine)
    }

    /** Tries a message that was not sent once more. */
    suspend fun again(id: Long) {
        val failed = waiting.firstOrNull { it.id == id && it.state == FAILED } ?: return
        val mine = failed.copy(state = SENDING, error = "")
        waiting = waiting.map { if (it.id == id) mine else it }
        deliver(mine)
    }

    private suspend fun deliver(mine: ChatLine) {
        try {
            session.chat("send", where() + mapOf("body" to mine.body))
            lock.withLock {
                append()
                waiting = waiting.filter { it.id != mine.id }
            }
        } catch (e: ApiException) {
            waiting = waiting.map { if (it.id == mine.id) it.copy(state = FAILED, error = e.message.orEmpty()) else it }
        }
    }

    companion object {
        const val SENDING = "sending"
        const val SENT = "sent"
        const val FAILED = "failed"
        /** How many messages one answer holds while reading backwards. */
        const val PAGE = 60
    }
}
