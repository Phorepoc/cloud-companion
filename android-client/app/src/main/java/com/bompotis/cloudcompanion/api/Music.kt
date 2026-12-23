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

/** The songs by album and by artist, as the web app's Music page groups them. */
object MusicLibrary {
    /** The albums by name; an album's cover is the first its songs have. */
    fun albums(tracks: List<Track>): List<Album> =
        tracks.groupBy { it.artist + "\u0000" + it.album }.map { (k, l) -> Album(k, l[0].album, l[0].artist, l.firstOrNull { it.cover.isNotEmpty() }?.cover.orEmpty(), l) }
            .sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.name })

    fun artists(tracks: List<Track>): List<Artist> =
        tracks.groupBy { it.artist }.map { (name, l) -> Artist(name, l.map { it.album }.distinct().size, l.size) }.sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.name })

    /** A position in a song as minutes and seconds. */
    fun mmss(seconds: Int): String = "%d:%02d".format(seconds / 60, seconds % 60)

    /**
     * What Previous does [positionMs] into song [index]: the same song from its start when more than three seconds in
     * (or when it is the first), else the song before.
     */
    fun previous(index: Int, positionMs: Int): Int = if (positionMs > 3000 || index <= 0) index else index - 1
}
