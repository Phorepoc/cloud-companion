// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.BrowserWindow
import com.bompotis.cloudcompanion.api.Hit
import com.bompotis.cloudcompanion.api.Layer
import com.bompotis.cloudcompanion.api.Region
import com.bompotis.cloudcompanion.api.Sections
import com.bompotis.cloudcompanion.api.ServerAddress
import com.bompotis.cloudcompanion.api.ServerHas
import com.bompotis.cloudcompanion.api.maps
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/** The rules that need no server: the address, what Home lists, and where a tap on the cloud browser's page lands. */
class RulesTest {
    @Test fun aServerAtHomeMayUseHttpAndAnyOtherNeedsHttps() {
        assertEquals("http://192.168.1.20:8080", ServerAddress.parse(" 192.168.1.20:8080 ").text)
        assertEquals("http://cloud-companion.local", ServerAddress.parse("cloud-companion.local").text)
        assertEquals("https://cloud-companion.local", ServerAddress.parse("https://cloud-companion.local/").text)
        assertEquals("http://10.0.2.2:18080", ServerAddress.parse("http://10.0.2.2:18080/pair?code=x#y").text)
        assertEquals("https://cloud.example.org", ServerAddress.parse("cloud.example.org").text)
        assertEquals("https://cloud.example.org:8443", ServerAddress.parse("cloud.example.org:8443/settings").text)
        assertEquals("http://[fd00::1]:8080", ServerAddress.parse("http://[fd00::1]:8080").text)
        for (bad in listOf("http://cloud.example.org", "http://8.8.8.8:8080", "http://172.32.0.1", "http://[2001:db8::1]")) {
            assertTrue(bad, assertThrows(ServerAddress.Invalid::class.java) { ServerAddress.parse(bad) }.message!!.contains("https"))
        }
        for (bad in listOf("", "   ", "ftp://cloud.example.org", "http://")) assertThrows(bad, ServerAddress.Invalid::class.java) { ServerAddress.parse(bad) }
        assertEquals("/sms/thread?key=1", ServerAddress.parse("cloud.example.org").url("/sms/thread?key=1").let { it.encodedPath + "?" + it.encodedQuery })
    }

    @Test fun homeListsWhatTheServerHasInTheWebAppsOrder() {
        val every = Access.of(Fixtures.frame("welcome"))
        val all = Sections.available(every, ServerHas())
        assertEquals(listOf("browse", "chats", "mail", "calendar", "contacts", "files", "photos", "feeds", "music", "android"), all.take(10).map { it.id })
        assertEquals(Sections.all.size, all.size)
        val plain = Sections.available(Access.ORDINARY, ServerHas()).map { it.id }
        assertEquals(listOf("browse", "chats", "mail", "calendar", "contacts", "files", "photos", "feeds", "music"), plain)
        val bare = Sections.available(every, ServerHas(board = false, browser = false, android = false, hub = false)).map { it.id }
        assertEquals(listOf("chats", "files", "photos", "feeds", "music", "connections", "devices", "ai", "services", "catalogue"), bare)
        // a kind that is off isn't there; with one of its two kinds Chats is; managing alone opens the server's pages alone
        assertEquals(listOf("chats"), Sections.available(Access(false, mapOf("chat" to "read")), ServerHas()).map { it.id })
        assertEquals("connections", Sections.available(Access(true, emptyMap()), ServerHas()).first().id)
        // until the server has said it, the server's pages wait and nothing else is taken away
        assertEquals(plain + "android", Sections.available(Access.UNKNOWN, ServerHas()).map { it.id })
        assertTrue(Sections.built.all { id -> Sections.all.any { it.id == id } })
        // a page closes when this device has none of what it needs: every need is a kind there is, and the app's own page has none
        val kinds = Access.KINDS.map { it.id } + Access.MANAGE
        assertEquals(emptyList<String>(), (Sections.all + Sections.notifications).flatMap { it.needs }.filter { it !in kinds })
        assertTrue(Sections.notifications.needs.isEmpty())
    }

    private val layers = Fixtures.frame("layers").maps("list").map(Layer::of)   // fixed 0..48, sticky at 300 (top 0), scroll box at 600
    private val regions = Fixtures.frame("regions").maps("list").map(Region::of) // link at y 100, input at 200, button on the fixed layer
    private val none = emptyMap<Int, Hit.Point>()

    @Test fun aTapLandsOnTheTopmostLayerAndItsSmallestRegion() {
        // the page: document coordinates, the scroll added
        var h = Hit.test(layers, regions, 0f, none, 20f, 110f, 640f)
        assertEquals("link", h.region?.kind)
        assertEquals(listOf(0, 20f, 110f), listOf(h.tapLayer, h.tapX, h.tapY))
        h = Hit.test(layers, regions, 60f, none, 20f, 50f, 640f)
        assertEquals("link", h.region?.kind)
        assertEquals(110f, h.tapY)
        // the fixed bar stays at the top whatever the scroll: layer coordinates
        h = Hit.test(layers, regions, 500f, none, 310f, 20f, 640f)
        assertEquals("button", h.region?.kind)
        assertEquals(listOf(1, 310f, 20f), listOf(h.tapLayer, h.tapX, h.tapY))
        // under the fixed bar the page's own link is not reachable
        h = Hit.test(layers, regions, 90f, none, 20f, 20f, 640f)
        assertNull(h.region)
        // nothing there
        assertNull(Hit.test(layers, regions, 0f, none, 350f, 500f, 640f).region)
    }

    @Test fun stickyAndScrollLayers() {
        val sticky = layers[1]
        assertEquals(300f, Hit.layerScreenY(sticky, 0f, 640f))
        assertEquals(0f, Hit.layerScreenY(sticky, 400f, 640f)) // it stops at its top offset
        val foot = Layer(9, "sticky", 0, 2000, 360, 50, 1, bottom = 0)
        assertEquals(590f, Hit.layerScreenY(foot, 0f, 640f))
        // a tap on a sticky layer is a page tap, in document coordinates
        var h = Hit.test(layers, regions, 100f, none, 100f, 210f, 640f)
        assertEquals(listOf(2, 0, 100f, 310f), listOf(h.layer, h.tapLayer, h.tapX, h.tapY))
        // a scroll box: content coordinates, with its own scroll (the server's, until the user scrolls it here)
        h = Hit.test(layers, regions, 0f, none, 30f, 610f, 640f)
        assertEquals(listOf(3, 10f, 20f), listOf(h.tapLayer, h.tapX, h.tapY))
        h = Hit.test(layers, regions, 0f, mapOf(3 to Hit.Point(0f, 100f)), 30f, 610f, 640f)
        assertEquals(110f, h.tapY)
    }

    @Test fun fixedPartsOfTheLowerHalfKeepTheirDistanceToTheBottomOfATallerScreen() {
        val bar = layers[0] // fixed at the top
        val foot = Layer(9, "fixed", 0, 590, 360, 50, 1) // fixed at the foot of the server's window, 640 high
        assertEquals(590f, Hit.layerScreenY(foot, 0f, 640f))
        assertEquals(790f, Hit.layerScreenY(foot, 300f, 840f, 640f))
        assertEquals(0f, Hit.layerScreenY(bar, 300f, 840f, 640f))
        val cover = Layer(10, "fixed", 0, 0, 360, 640, 1) // one that covers the window starts at the top
        assertEquals(0f, Hit.layerScreenY(cover, 0f, 840f, 640f))
        // a tap there is the layer's: layer coordinates
        val h = Hit.test(layers + foot, regions, 0f, none, 20f, 800f, 840f, 640f)
        assertEquals(listOf(9, 20f, 10f), listOf(h.tapLayer, h.tapX, h.tapY))
        assertTrue(Hit.test(layers + foot, regions, 0f, none, 20f, 600f, 840f, 640f).layer != 9) // and not where the server had it
    }

    @Test fun theBrowsersWindowIsTheViewInTheScreensOwnPixels() {
        fun win(w: Int, h: Int, d: Float, scales: Boolean = true, tall: Boolean = true) = BrowserWindow.of(w, h, d, scales, tall).let { listOf(it.width, it.height, it.zoom) }
        assertEquals(listOf(1080, 2100, 250), win(1080, 2100, 2.625f)) // a tall phone: all of its screen
        assertEquals(listOf(1080, 2100, 300), win(1080, 2100, 3f))
        assertEquals(listOf(2335, 900, 250), win(2337, 900, 2.625f))   // turned: a width the scale divides evenly
        assertEquals(listOf(1440, 2900, 300), win(1440, 2900, 3.5f))   // no scale above the ladder's last
        assertEquals(listOf(1644, 3600, 300), win(1644, 3600, 3.5f))   // a 4K phone
        assertEquals(listOf(720, 1280, 200), win(720, 1280, 2f))
        assertEquals(listOf(2560, 1500, 200), win(2560, 1500, 2f))
        assertEquals(listOf(800, 1200, 100), win(800, 1200, 1f))
        // more than the server's largest window: a side is cut, then the height until the pixels fit (as the server does)
        assertEquals(listOf(3840, 2160, 200), win(5000, 5000, 2f))
        assertEquals(listOf(3000, 2764, 200), win(3000, 3840, 2f))
        // a server from before tall windows: its largest height, and the window ends above the screen's bottom
        assertEquals(listOf(1080, 1600, 250), win(1080, 2100, 2.625f, tall = false))
        assertEquals(listOf(1440, 1600, 300), win(1440, 2900, 3.5f, tall = false))
        assertEquals(listOf(2560, 1600, 200), win(5000, 5000, 2f, tall = false))
        // a server without scales: the view as a page sees it
        assertEquals(listOf(411, 800, 100), win(1080, 2100, 2.625f, scales = false))
        // every window is a whole number of the page's pixels wide
        for (z in BrowserWindow.LADDER) for (w in 700..760) BrowserWindow.of(w, 1000, z / 100f, true, true).let { assertEquals(0, it.width * 100 % it.zoom) }
    }

    @Test fun aViewIsOpenedAtItsScaleWhereTheServerTakesIt() {
        val w = BrowserWindow(1080, 2100, 250)
        // a server that takes the scale with the page: one frame, and the page is drawn once
        val one = w.opening("https://example.org/", "mobile", scaleOnOpen = true)
        assertEquals(listOf("open"), one.map { it.first })
        assertEquals(mapOf("url" to "https://example.org/", "width" to 1080, "height" to 2100, "dpr" to 1.0, "site" to "mobile", "zoom" to 250), one[0].second)
        // it is the frame as the server defines it (internal/proto Open)
        val servers = Fixtures.frame("open-scaled")
        assertEquals(servers.keys, one[0].second.keys + setOf("t", "v"))
        for ((k, v) in one[0].second) assertEquals(k, v.toString().removeSuffix(".0"), servers[k].toString().removeSuffix(".0"))
        // an older server: the page is opened as before, then drawn again at the scale
        val two = w.opening("https://example.org/", "mobile", scaleOnOpen = false)
        assertEquals(listOf("open", "zoom"), two.map { it.first })
        assertFalse(two[0].second.containsKey("zoom"))
        assertEquals(mapOf("pct" to 250), two[1].second)
        // the plain scale is said too where it can be: the view may have been at another
        assertEquals(100, BrowserWindow(800, 1200, 100).opening("about:blank", "", true)[0].second["zoom"])
        assertEquals(listOf("open"), BrowserWindow(800, 1200, 100).opening("about:blank", "", false).map { it.first })
    }

    @Test fun whereARegionIsInTheWindow() {
        val link = Hit.regionRect(layers, regions[0], 60f, none, 640f)!!
        assertEquals(listOf(10f, 40f, 120f, 20f), listOf(link.x, link.y, link.w, link.h))
        val button = Hit.regionRect(layers, regions[2], 900f, none, 640f)!!
        assertEquals(listOf(300f, 8f), listOf(button.x, button.y))
        assertNull(Hit.regionRect(emptyList(), regions[2], 0f, none, 640f))
        assertFalse(ServerAddress.isLocal("example.org"))
    }
}
