// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import org.json.JSONObject

/** A song in the owner's files. [n]: its number on the album, 0 when it has none; [cover]: the path of the album's picture, or "". */
data class Track(val path: String, val title: String, val artist: String, val album: String, val n: Int, val cover: String, val size: Long) {
    companion object {
        fun of(j: JSONObject) = Track(j.optString("path"), j.optString("title"), j.optString("artist"), j.optString("album"), j.optInt("n"), j.optString("cover"), j.optLong("size"))
    }
}

/** An album: the songs with one artist and one album name. */
class Album(val key: String, val name: String, val artist: String, val cover: String, val tracks: List<Track>)

class Artist(val name: String, val albums: Int, val songs: Int)

/** A device the music can be handed to. [online]: the server saw it in the last two minutes; another picks the music up when it next opens. */
class PlayTarget(val id: String, val name: String, val online: Boolean)

/** The songs by album and by artist, as the web app's Music page groups them. */
object MusicLibrary {
    /** The albums by name; an album's cover is the first its songs have. */
    fun albums(tracks: List<Track>): List<Album> =
        tracks.groupBy { it.artist + "\u0000" + it.album }.map { (k, l) -> Album(k, l[0].album, l[0].artist, l.firstOrNull { it.cover.isNotEmpty() }?.cover.orEmpty(), l) }
            .sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.name })

    fun artists(tracks: List<Track>): List<Artist> =
        tracks.groupBy { it.artist }.map { (name, l) -> Artist(name, l.map { it.album }.distinct().size, l.size) }.sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.name })

    /** The albums of the library's collage: the first six by name, the first of them shown big. */
    fun collage(albums: List<Album>): List<Album> = albums.take(COLLAGE)

    /** Where a tile of the collage is, in a grid three tiles wide: its column and row, and how many tiles it spans each way. */
    data class Place(val col: Int, val row: Int, val span: Int)

    /** The places of a collage of [n] albums: the first two by two, two beside it, three under it. */
    fun places(n: Int): List<Place> = listOf(Place(0, 0, 2), Place(2, 0, 1), Place(2, 1, 1), Place(0, 2, 1), Place(1, 2, 1), Place(2, 2, 1)).take(n.coerceAtLeast(0))

    /** How many rows of tiles a collage of [n] albums is high. */
    fun collageRows(n: Int): Int = when { n <= 0 -> 0; n <= 3 -> 2; else -> 3 }

    /** The devices "Play on" offers: every one of the account that is not removed and is not this one ([self]). */
    fun targets(devices: List<Device>, self: String, nowSeconds: Long): List<PlayTarget> =
        devices.filter { !it.revoked && it.id != self }.map { PlayTarget(it.id, it.name, it.seen > 0 && nowSeconds - it.seen < 120) }

    /**
     * What is handed to another device: the songs' paths and the one to start at. The server takes [MAX_HANDOVER] songs
     * at most: of a longer list, the ones from the song that plays on.
     */
    fun handover(queue: List<Track>, index: Int): Pair<List<String>, Int> {
        val i = index.coerceIn(0, (queue.size - 1).coerceAtLeast(0))
        if (queue.size <= MAX_HANDOVER) return queue.map { it.path } to i
        return queue.drop(i).take(MAX_HANDOVER).map { it.path } to 0
    }

    const val COLLAGE = 6
    const val MAX_HANDOVER = 500

    /** A position in a song as minutes and seconds. */
    fun mmss(seconds: Int): String = "%d:%02d".format(seconds / 60, seconds % 60)

    /**
     * What Previous does [positionMs] into song [index]: the same song from its start when more than three seconds in
     * (or when it is the first), else the song before.
     */
    fun previous(index: Int, positionMs: Int): Int = if (positionMs > 3000 || index <= 0) index else index - 1
}
