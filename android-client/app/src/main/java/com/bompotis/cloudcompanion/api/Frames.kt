// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

// The frames and objects of the phecloud protocol as this app reads them: the Kotlin side of internal/proto/proto.go.
// Field names are the CBOR keys. A field the server adds is ignored here until it is read.

typealias Frame = Map<String, Any?>

fun Frame.str(k: String): String = this[k] as? String ?: ""
fun Frame.int(k: String): Int = (this[k] as? Number)?.toInt() ?: 0
fun Frame.long(k: String): Long = (this[k] as? Number)?.toLong() ?: 0L
fun Frame.bool(k: String): Boolean = this[k] as? Boolean ?: false
fun Frame.bytes(k: String): ByteArray = this[k] as? ByteArray ?: ByteArray(0)
fun Frame.intOrNull(k: String): Int? = (this[k] as? Number)?.toInt()

@Suppress("UNCHECKED_CAST")
fun Frame.maps(k: String): List<Frame> = (this[k] as? List<*>)?.mapNotNull { it as? Map<String, Any?> } ?: emptyList()
fun Frame.strings(k: String): List<String> = (this[k] as? List<*>)?.mapNotNull { it as? String } ?: emptyList()

/** The device's credentials: its id and HMAC key, from pairing or a sign-in. */
class Creds(val dev: String, val key: ByteArray)

/** The server's answer to a pairing or a sign-in over the socket. */
class Welcome(val dev: String, val key: ByteArray?, val server: String, val access: Access, val features: List<String>) {
    companion object {
        fun of(f: Frame) = Welcome(f.str("dev"), (f["key"] as? ByteArray)?.takeIf { it.isNotEmpty() }, f.str("server"), Access.of(f, Access.FEATURE in f.strings("features")), f.strings("features"))
    }
}

/** A number or an address with its label. [raw] is the entry as the server sent it, so a field this app does not read is sent back. */
data class Labeled(val type: String, val value: String, val raw: Frame = emptyMap()) {
    companion object {
        fun of(f: Frame) = Labeled(f.str("type"), f.str("value"), f)
    }
}

/** A contact of the personal hub (proto.Contact). [raw] is the contact as the server sent it: what a save starts from. */
data class Contact(
    val href: String, val etag: String, val name: String, val given: String, val family: String, val org: String, val note: String,
    val phones: List<Labeled>, val emails: List<Labeled>, val raw: Frame = emptyMap(),
) {
    companion object {
        fun of(f: Frame) = Contact(
            f.str("href"), f.str("etag"), f.str("name"), f.str("given"), f.str("family"), f.str("org"), f.str("note"),
            f.maps("phones").map(Labeled::of), f.maps("emails").map(Labeled::of), f,
        )
    }
}

/** Something changed in a topic this device follows (proto.Push, docs/nodes.md). */
class Event(val topic: String, val kind: String, val data: Frame) {
    companion object {
        @Suppress("UNCHECKED_CAST")
        fun of(f: Frame) = Event(f.str("topic"), f.str("kind"), f["data"] as? Map<String, Any?> ?: emptyMap())
    }
}

// ---- the cloud browser: the page as tiles, layers and tap regions ----

class PageInfo(
    val view: Int, val pid: Int, val seq: Int, val url: String, val title: String, val w: Int, val h: Int,
    val zoom: Int, val reset: Boolean, val back: Boolean, val fwd: Boolean, val trunc: Boolean,
) {
    companion object {
        fun of(f: Frame) = PageInfo(
            f.int("v"), f.int("pid"), f.int("seq"), f.str("url"), f.str("title"), f.int("w"), f.int("h"),
            f.int("zoom").let { if (it == 0) 100 else it }, f.bool("reset"), f.bool("back"), f.bool("fwd"), f.bool("trunc"),
        )
    }
}

class Tile(val pid: Int, val layer: Int, val x: Int, val y: Int, val w: Int, val h: Int, val fmt: String, val data: ByteArray) {
    companion object {
        fun of(f: Frame) = Tile(f.int("pid"), f.int("layer"), f.int("x"), f.int("y"), f.int("w"), f.int("h"), f.str("fmt"), f.bytes("data"))
    }
}

data class Layer(
    val id: Int, val kind: String, val x: Int, val y: Int, val w: Int, val h: Int, val z: Int,
    val top: Int? = null, val bottom: Int? = null, val cw: Int = 0, val ch: Int = 0, val sx: Int = 0, val sy: Int = 0,
) {
    companion object {
        fun of(f: Frame) = Layer(
            f.int("id"), f.str("kind"), f.int("x"), f.int("y"), f.int("w"), f.int("h"), f.int("z"),
            f.intOrNull("top"), f.intOrNull("bottom"), f.int("cw"), f.int("ch"), f.int("sx"), f.int("sy"),
        )
    }
}

data class SelectOption(val label: String, val selected: Boolean)

data class Region(
    val id: Int, val layer: Int, val x: Int, val y: Int, val w: Int, val h: Int, val kind: String,
    val href: String = "", val type: String = "", val label: String = "", val value: String = "", val options: List<SelectOption> = emptyList(),
) {
    companion object {
        fun of(f: Frame) = Region(
            f.int("id"), f.int("layer"), f.int("x"), f.int("y"), f.int("w"), f.int("h"), f.str("kind"),
            f.str("href"), f.str("type"), f.str("label"), f.str("value"), f.maps("opts").map { SelectOption(it.str("l"), it.bool("s")) },
        )
    }
}

/** What has keyboard focus in the page after an update (proto.Focus): kind is none, text, textarea or select. */
class Focus(val id: Int, val kind: String, val type: String, val value: String, val inputMode: String, val enter: String) {
    companion object {
        val NONE = Focus(0, "none", "", "", "", "")
        fun of(f: Frame) = Focus(f.int("id"), f.str("kind").ifEmpty { "none" }, f.str("type"), f.str("value"), f.str("im"), f.str("enter"))
    }
}

class PageDialog(val id: Int, val kind: String, val message: String, val default: String) {
    companion object {
        fun of(f: Frame) = PageDialog(f.int("id"), f.str("kind"), f.str("msg"), f.str("def"))
    }
}

// ---- text messages (JSON over signed HTTP, internal/webui/sms.go) ----

data class SmsConversation(
    val key: String, val number: String, val name: String, val last: String, val lastTs: Long, val lastOut: Boolean,
    val count: Int, val devices: List<String>, val lastFailed: Boolean, val unread: Int = 0,
)

data class SmsDevice(val device: String, val name: String)

/** One message of a conversation; [from] names who wrote it where a conversation has several people (a group chat). */
data class SmsMessage(val id: Long, val device: String, val number: String, val out: Boolean, val body: String, val ts: Long, val status: String, val error: String,
                      val from: String = "")

/** The server's answer to a device it removed (internal/proto ErrRevoked), at sign-in or while connected. */
const val REVOKED = "unknown or revoked device"
