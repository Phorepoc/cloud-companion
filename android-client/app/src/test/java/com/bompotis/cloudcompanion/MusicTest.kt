// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Album
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.Device
import com.bompotis.cloudcompanion.api.MusicLibrary
import com.bompotis.cloudcompanion.api.Rest
import com.bompotis.cloudcompanion.api.Track
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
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

    @Test fun theLibrarysCollageIsTheFirstSixAlbumsTheFirstOneBig() {
        fun album(name: String) = Album("a\u0000$name", name, "a", "", emptyList())
        val nine = "ABCDEFGHI".map { album(it.toString()) }
        assertEquals(listOf("A", "B", "C", "D", "E", "F"), MusicLibrary.collage(nine).map { it.name })
        assertEquals(listOf("A", "B"), MusicLibrary.collage(nine.take(2)).map { it.name })
        // three tiles wide: the first two by two, two beside it, three under it
        val p = MusicLibrary.places(6)
        assertEquals(MusicLibrary.Place(0, 0, 2), p[0])
        assertEquals(listOf(2 to 0, 2 to 1, 0 to 2, 1 to 2, 2 to 2), p.drop(1).map { it.col to it.row })
        assertTrue(p.drop(1).all { it.span == 1 })
        // no tile lies on another
        val cells = p.flatMap { t -> (0 until t.span).flatMap { dx -> (0 until t.span).map { dy -> (t.col + dx) to (t.row + dy) } } }
        assertEquals(cells.size, cells.toSet().size)
        assertEquals(9, cells.size)
        assertEquals(listOf(0, 2, 2, 2, 3, 3, 3), (0..6).map { MusicLibrary.collageRows(it) })
        assertEquals(1, MusicLibrary.places(1).size)
        assertEquals(0, MusicLibrary.places(0).size)
    }

    @Test fun playOnOffersTheOtherDevicesAndSaysWhichPlayAtOnce() {
        val now = 1_700_000_000L
        fun dev(id: String, name: String, seen: Long, revoked: Boolean = false) = Device(id, name, 0, seen, revoked, false)
        val list = listOf(dev("me", "This phone", now), dev("web", "Firefox", now - 30), dev("old", "Tablet", now - 3600), dev("new", "Never seen", 0), dev("gone", "Removed", now, revoked = true))
        val t = MusicLibrary.targets(list, "me", now)
        assertEquals(listOf("web", "old", "new"), t.map { it.id })
        assertEquals(listOf(true, false, false), t.map { it.online })
        assertEquals("Firefox", t[0].name)
        assertEquals(emptyList<String>(), MusicLibrary.targets(listOf(dev("me", "This phone", now)), "me", now).map { it.id })
    }

    @Test fun whatPlaysIsHandedOverFromTheSongItIsAt() {
        val c = Creds(cloud.dev, cloud.key)
        val rest = Rest(http, cloud.address)
        val tracks = rest.music(c)
        val (paths, index) = MusicLibrary.handover(tracks, 2)
        assertEquals(4 to 2, paths.size to index)
        // the device is connected: it plays at once; another picks it up later
        assertTrue(rest.musicCast(c, "dev-phone-2", paths, index))
        assertFalse(rest.musicCast(c, "dev-web-1", paths, index))
        cloud.casts[0].let {
            assertEquals("dev-phone-2", it.getString("device"))
            assertEquals(2, it.getInt("index"))
            assertEquals("Music/The Tides/Night Boat/01 Harbour.mp3", it.getJSONArray("paths").getString(2))
        }
        // the server's refusals reach the bar in its words; one that is away is said as that
        try { rest.musicCast(c, "dev-removed", paths, index); fail("played") } catch (e: ApiException) { assertEquals("pick another of your devices", e.message); assertEquals(400, e.status) }
        try { rest.musicCast(c, "dev-web-1", listOf("Gone/song.mp3"), 0); fail("played") } catch (e: ApiException) { assertEquals("a song is missing: Gone/song.mp3", e.message) }
        cloud.stop()
        try { rest.musicCast(c, "dev-web-1", paths, index); fail("played") } catch (e: ApiException) { assertEquals(Rest.UNREACHABLE, e.message) }
    }

    @Test fun aListLongerThanTheServerTakesIsHandedOverFromTheSongThatPlays() {
        val many = (1..620).map { Track("Music/$it.mp3", "Song $it", "a", "b", it, "", 1) }
        val (paths, index) = MusicLibrary.handover(many, 300)
        assertEquals(listOf(320, 0, "Music/301.mp3", "Music/620.mp3"), listOf(paths.size, index, paths.first(), paths.last()))
        val (first, at) = MusicLibrary.handover(many, 10)
        assertEquals(listOf(500, 0, "Music/11.mp3"), listOf(first.size, at, first.first()))
        // as long as the server takes: all of it, at the song's own place; a place outside the list is brought into it
        val (all, i) = MusicLibrary.handover(many.take(500), 499)
        assertEquals(500 to 499, all.size to i)
        assertEquals(emptyList<String>() to 0, MusicLibrary.handover(emptyList(), -1))
        assertEquals(0, MusicLibrary.handover(many.take(3), -1).second)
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
