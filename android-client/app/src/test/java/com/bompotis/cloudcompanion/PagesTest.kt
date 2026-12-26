// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Creds
import com.bompotis.cloudcompanion.api.PhotoAlbum
import com.bompotis.cloudcompanion.api.MailFile
import com.bompotis.cloudcompanion.api.Rest
import com.bompotis.cloudcompanion.api.Upload
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

/** The web API of Files, Photos, Feeds and Devices against the fake server: every request signed as the server checks it. */
class PagesTest {
    private val cloud = FakeCloud()
    private val http = OkHttpClient()
    private lateinit var rest: Rest
    private lateinit var me: Creds

    @Before fun start() {
        rest = Rest(http, cloud.address)
        me = Creds(cloud.dev, cloud.key)
    }

    @After fun stop() {
        http.dispatcher.cancelAll()
        http.connectionPool.evictAll()
        cloud.stop()
        http.dispatcher.executorService.shutdown()
    }

    @Test fun filesAreListedOpenedAndKept() {
        val top = rest.files(me, "")
        assertEquals(listOf("Documents", "notes.txt"), top.map { it.name })
        assertTrue(top[0].dir)
        assertEquals(listOf(12L, "text/plain", "notes.txt"), top[1].let { listOf(it.size, it.type, it.path) })
        // a folder with a space: its address is signed as it is sent
        cloud.files["My files"] = listOf("x.txt" to 1L)
        assertEquals("My files/x.txt", rest.files(me, "My files").single().path)
        val inner = rest.files(me, "Documents")
        assertEquals(listOf("Documents/a b's.txt", "Documents/photo.jpg"), inner.map { it.path })
        assertEquals("image/jpeg", inner[1].type)
        // a ticket opens the file without a signature; kept, it is sent as a download
        val ticket = rest.fileTicket(me, inner[0].path)
        assertEquals("the file ticket-Documents_a b's.txt", rest.read(ticket) { stream, _ -> stream.readBytes().decodeToString() })
        assertEquals("the file ticket-notes.txt to keep", rest.read(rest.fileTicket(me, "notes.txt", download = true)) { stream, _ -> stream.readBytes().decodeToString() })
        try { rest.read("/phe/files/raw?t=old") { _, _ -> }; fail("opened") } catch (e: ApiException) { assertEquals(Rest.EXPIRED, e.message) }
        try { rest.files(me, "Nowhere"); fail("listed") } catch (e: ApiException) { assertEquals("no such folder", e.message) }
        assertTrue(cloud.refused.isEmpty())
    }

    @Test fun aMessagesFileIsReadAndFilesAreHeldForAMessage() {
        // by its message and its place in it, with a signature
        assertEquals("%PDF-1.4 the report", rest.mailFile(me, "m3", "2") { stream, _ -> stream.readBytes().decodeToString() })
        try { rest.mailFile(me, "m3", "9") { _, _ -> }; fail("read") } catch (e: ApiException) { assertEquals(listOf("that file is not in this message", 404), listOf(e.message, e.status)) }
        try { rest.mailFile(Creds(cloud.dev, ByteArray(32)), "m3", "2") { _, _ -> }; fail("read") } catch (e: ApiException) { assertEquals(403, e.status) }
        val held = rest.mailUpload(me, listOf(Upload("notes.txt", "text/plain", 9) { "line one\n".byteInputStream() }, Upload("b.bin", "", -1) { "two".byteInputStream() }))
        assertEquals(listOf(MailFile("held-1", "notes.txt", 9), MailFile("held-2", "b.bin", 3)), held)
        assertEquals(Triple("mail", "notes.txt", "line one\n"), cloud.uploads[0])
        try { rest.mailUpload(me, listOf(Upload("empty.txt", "text/plain", 0) { "".byteInputStream() })); fail("held") } catch (e: ApiException) { assertEquals("the file \"empty.txt\" is empty", e.message) }
        assertEquals(listOf("GET /phe/mail/file?id=m3&part=2"), cloud.refused)
    }

    @Test fun filesAreSentIntoAFolder() {
        val saved = rest.upload(me, "Documents", listOf(
            Upload("one.txt", "text/plain", 5) { "first".byteInputStream() },
            Upload("two \"2\".bin", "", -1) { "second".byteInputStream() }))
        assertEquals(2, saved.size)
        assertEquals(Triple("Documents", "one.txt", "first"), cloud.uploads[0])
        assertEquals("second", cloud.uploads[1].third)
        // a folder of another service cannot be changed from here: the server says so
        try { rest.upload(me, "~1/Shared", listOf(Upload("x", "", 1) { "x".byteInputStream() })); fail("sent") } catch (e: ApiException) { assertEquals("This folder cannot be changed from here.", e.message) }
        rest.makeFolder(me, "Photos")
        assertEquals(listOf("Photos"), cloud.made.toList())
        assertTrue(cloud.refused.isEmpty())
    }

    @Test fun photosComeInPagesNewestFirst() {
        val first = rest.photos(me)
        assertEquals(150, first.items.size)
        assertTrue(first.more)
        assertEquals("pt 1", first.ticket)
        val rest2 = rest.photos(me, before = first.items.last().taken)
        assertFalse(rest2.more)
        assertTrue(rest2.items.all { it.taken < first.items.last().taken })
        assertTrue((first.items + rest2.items).zipWithNext().all { (a, b) -> a.taken >= b.taken })
        // a folder's video has no picture of its own; an Immich one has
        val video = (first.items + rest2.items).single { it.video }
        assertTrue(video.hasThumb)
        assertFalse(com.bompotis.cloudcompanion.api.Photo("f", "clips/a.mp4", "a.mp4", "", true, "video/mp4").hasThumb)
        // a picture's address: the ticket and the ids escaped; a folder's file has one size
        assertEquals("/phe/photos/img?t=pt%201&src=im%3A1&id=p1&size=thumb", rest.photoAddress("pt 1", "im:1", "p1"))
        assertEquals("/phe/photos/img?t=pt%201&src=f&id=Holiday%2Fa%20b.jpg", rest.photoAddress("pt 1", "f", "Holiday/a b.jpg", "preview"))
        assertEquals("/phe/photos/img?t=pt%201&src=im%3A1&id=p3&video=1", rest.photoAddress("pt 1", "im:1", "p3", "", video = true))
        val (albums, ticket) = rest.albums(me)
        assertEquals(listOf("Summer", 12, "p1", "pt 1"), albums.single().let { listOf(it.name, it.count, it.cover, ticket) })
        assertEquals(150, rest.photos(me, album = PhotoAlbum("im:1", "a1", "Summer", 12, "p1", "")).items.size)
        assertTrue(cloud.calls.last().startsWith("GET /phe/photos/album?n=150&src=im%3A1&id=a1"))
        assertEquals(emptyList<String>(), rest.photoFolders(me))
        assertEquals(listOf("Photos"), rest.setPhotoFolders(me, listOf("Photos")))
        assertEquals(listOf("Photos"), rest.photoFolders(me))
        assertTrue(cloud.refused.isEmpty())
    }

    @Test fun feedsWithTheirReadAndStarredMarks() {
        val f = rest.feeds(me)
        assertEquals(listOf("A blog", ""), f.feeds.map { it.title })
        assertEquals(listOf("a2", "a1"), f.posts.map { it.id })
        assertEquals(listOf("https://a.example/feed", "<p>Two</p>", ""), f.posts[0].let { listOf(it.feedUrl, it.html, it.summary) })
        assertEquals("One", f.posts[1].summary)
        assertEquals(mapOf("https://b.example/rss" to "not a feed"), f.errors)
        assertEquals(emptySet<String>(), rest.feedMarks(me).read)
        rest.markPosts(me, "read", listOf("a1", "a2"))
        rest.markPosts(me, "star", listOf("a2"))
        rest.markPosts(me, "unread", listOf("a1"))
        rest.feedMarks(me).let { assertEquals(setOf("a2"), it.read); assertEquals(setOf("a2"), it.starred) }
        rest.markPosts(me, "unstar", listOf("a2"))
        assertEquals(emptySet<String>(), rest.feedMarks(me).starred)
        rest.markPosts(me, "read", emptyList()) // nothing to mark: nothing asked
        assertEquals(4, cloud.calls.count { it.startsWith("POST /phe/feeds/mark") })
    }

    @Test fun aPairingCodeCarriesWhatTheNewDeviceMayDo() {
        val c = rest.pairCode(me, Access.ORDINARY.with("mail", Access.READ).with("photos", Access.OFF))
        assertEquals(listOf("WXYZ-2345", 600, false, "ab:cd"), listOf(c.code, c.ttl, c.access.manage, c.fingerprint))
        assertEquals(listOf("read", "read", "change", null, null), listOf("sms", "mail", "files", "photos", "devices").map { c.access.kinds[it] })
        assertTrue(rest.pairCode(me, Access.ORDINARY.managing(true)).access.manage)
        val kept = rest.setAccess(me, "dev-2", Access.ORDINARY.with("feeds", Access.READ))
        assertEquals("read", kept.kinds["feeds"])
        assertTrue(cloud.calls.contains("PUT /phe/devices/dev-2/access"))
        cloud.access = Access.ORDINARY
        try { rest.pairCode(me, Access.ORDINARY); fail("made") } catch (e: ApiException) { assertEquals(403, e.status) }
    }
}
