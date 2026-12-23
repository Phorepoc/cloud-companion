// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.MusicLibrary
import com.bompotis.cloudcompanion.api.Rest
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test

/** The songs as the server lists them, and how the Music screen groups them. */
class MusicTest {
    private val cloud = FakeCloud()
    private val http = OkHttpClient()

    @After fun stop() {
        http.dispatcher.cancelAll()
        http.connectionPool.evictAll()
        cloud.stop()
        http.dispatcher.executorService.shutdown()
    }

    @Test fun theSongsByAlbumAndByArtist() {
        val tracks = Rest(http, cloud.address).music(Creds(cloud.dev, cloud.key))
        assertEquals(listOf("Morning", "Noon", "Harbour", "Loose song"), tracks.map { it.title })
        assertEquals(listOf("Music/The Tides/Daylight/01 Morning.mp3", "The Tides", "Daylight", 1, "Music/The Tides/Daylight/cover.png", 2048L), tracks[0].let { listOf(it.path, it.artist, it.album, it.n, it.cover, it.size) })
        val albums = MusicLibrary.albums(tracks)
        assertEquals(listOf("Daylight", "Night Boat", "Unknown album"), albums.map { it.name })
        assertEquals(listOf("The Tides", 2, "Music/The Tides/Daylight/cover.png"), albums[0].let { listOf(it.artist, it.tracks.size, it.cover) })
        assertEquals("", albums[1].cover) // an album without a picture gets a made one
        val artists = MusicLibrary.artists(tracks)
        assertEquals(listOf("The Tides", "Unknown artist"), artists.map { it.name })
        assertEquals(listOf(2, 3), artists[0].let { listOf(it.albums, it.songs) })
    }

    @Test fun positionsAndPrevious() {
        assertEquals("0:07", MusicLibrary.mmss(7))
        assertEquals("3:25", MusicLibrary.mmss(205))
        assertEquals("61:01", MusicLibrary.mmss(3661))
        assertEquals(1, MusicLibrary.previous(2, 0))      // at a song's start: the one before
        assertEquals(1, MusicLibrary.previous(2, 3000))
        assertEquals(2, MusicLibrary.previous(2, 3400))   // more than three seconds in: from its start
        assertEquals(0, MusicLibrary.previous(0, 1000))
    }
}
