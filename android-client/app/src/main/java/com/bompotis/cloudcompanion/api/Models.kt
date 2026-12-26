// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONArray
import org.json.JSONObject

// What the web API's pages hold, as the web app reads it (web/src/files.ts, photos.ts, desktop/feeds.ts, proto.ts).

internal fun JSONArray?.objects(): List<JSONObject> = (0 until (this?.length() ?: 0)).mapNotNull { this!!.optJSONObject(it) }
internal fun JSONArray?.strings(): List<String> = (0 until (this?.length() ?: 0)).map { this!!.optString(it) }
internal fun JSONObject.text(key: String): String = if (isNull(key)) "" else optString(key)

/** A file or folder of Files. [source]: the top folder of another service's account; [readOnly]: cannot be changed from here. */
class FileEntry(val name: String, val path: String, val dir: Boolean, val size: Long, val mod: String, val type: String, val source: String, val readOnly: Boolean) {
    companion object {
        fun of(j: JSONObject) = FileEntry(j.text("name"), j.text("path"), j.optBoolean("dir"), j.optLong("size"), j.text("mod"), j.text("type"), j.text("source"), j.optBoolean("readonly"))
    }
}

/** A file to send: its name, type, length (-1 when not known) and a way to read it, called once. */
class Upload(val name: String, val type: String, val length: Long, val open: () -> java.io.InputStream)

/** A photo or video. [src]: "im:<account>" (Immich) or "f" (a photo folder; [id] is then the file's path, as in Files). */
class Photo(val src: String, val id: String, val name: String, val taken: String, val video: Boolean, val type: String) {
    /** A folder's video has no picture of its own to show in a grid. */
    val hasThumb: Boolean get() = !(src == "f" && video)

    companion object {
        fun of(j: JSONObject) = Photo(j.text("src"), j.text("id"), j.text("name"), j.text("taken"), j.optBoolean("video"), j.text("type"))
    }
}

class PhotoAlbum(val src: String, val id: String, val name: String, val count: Int, val cover: String, val coverSrc: String) {
    companion object {
        fun of(j: JSONObject) = PhotoAlbum(j.text("src"), j.text("id"), j.text("name"), j.optInt("count"), j.text("cover"), j.text("cover_src"))
    }
}

/** A page of the timeline or of an album, newest first; [ticket] opens its pictures for a while. */
class PhotoPage(val items: List<Photo>, val more: Boolean, val ticket: String)

class Feed(val url: String, val title: String)

class Post(val id: String, val feed: String, val feedUrl: String, val title: String, val link: String, val published: String, val summary: String, val html: String) {
    companion object {
        fun of(j: JSONObject) = Post(j.text("id"), j.text("feed"), j.text("feedURL"), j.text("title"), j.text("link"), j.text("published"), j.text("summary"), j.text("html"))
    }
}

/** The owner's feeds and their posts, newest first; [errors]: what went wrong reading a feed, by its address. */
class Feeds(val feeds: List<Feed>, val posts: List<Post>, val errors: Map<String, String>)

/** The post ids marked read and starred: the same marks the web app keeps. */
class FeedMarks(val read: Set<String>, val starred: Set<String>)

/** A single-use code that connects another device; [ttl]: the seconds it is good for. */
class PairCode(val code: String, val ttl: Int, val access: Access, val fingerprint: String)

/** A paired device with what it may do, as the server lists them to a device that can manage it (the `devicelist` frame). */
class Device(val id: String, val name: String, val created: Long, val seen: Long, val revoked: Boolean, val access: Access) {
    companion object {
        /** [lists]: the server keeps access lists (Session.lists). */
        fun of(f: Frame, lists: Boolean) = Device(f.str("id"), f.str("name"), f.long("created"), f.long("seen"), f.bool("revoked"), Access.of(f, lists))
    }
}

/**
 * A calendar event (the hub's `events.*` operations). [start] and [end] are a date ("2026-03-01") for an all-day event,
 * whose end is the day after its last; otherwise a time, in UTC when the event has a zone ([tz]) and local when it has none.
 */
class CalEvent(val href: String, val etag: String, val title: String, val start: String, val end: String, val allDay: Boolean,
               val location: String, val notes: String, val recurs: Boolean, val tz: String) {
    /** The fields of a `events.save` request; [zone] names the zone the local times of a timed event are in. */
    fun toFrame(zone: String): Frame = buildMap {
        if (href.isNotEmpty()) put("href", href)
        if (etag.isNotEmpty()) put("etag", etag)
        put("title", title); put("start", start); put("end", end)
        if (allDay) put("allday", true) else if (zone.isNotEmpty()) put("tz", zone)
        put("location", location); put("notes", notes)
    }

    companion object {
        fun of(f: Frame) = CalEvent(f.str("href"), f.str("etag"), f.str("title"), f.str("start"), f.str("end"), f.bool("allday"),
            f.str("location"), f.str("notes"), f.bool("recurs"), f.str("tz"))
    }
}
