// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.Cbor
import com.bompotis.cloudcompanion.api.Contact
import com.bompotis.cloudcompanion.api.Device
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.Focus
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.Layer
import com.bompotis.cloudcompanion.api.PageDialog
import com.bompotis.cloudcompanion.api.PageInfo
import com.bompotis.cloudcompanion.api.Region
import com.bompotis.cloudcompanion.api.Tile
import com.bompotis.cloudcompanion.api.Welcome
import com.bompotis.cloudcompanion.api.bool
import com.bompotis.cloudcompanion.api.bytes
import com.bompotis.cloudcompanion.api.int
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.cloudcompanion.api.str
import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/** The app's reading and writing of frames against what the server's own definitions encode (Fixtures). */
class ProtocolTest {
    @Test fun aServerFromBeforeTheListsOnlySaysWhoIsAnAdmin() {
        val admin = Welcome.of(Fixtures.frame("welcome-before-admin")).access
        assertTrue(admin.known && admin.manage)
        assertEquals("all it could do before", Welcome.of(Fixtures.frame("welcome")).access.kinds, admin.kinds)
        val plain = Welcome.of(Fixtures.frame("welcome-before")).access
        assertFalse(plain.manage)
        assertEquals(Access.ORDINARY.kinds, plain.kinds)
        // one that keeps lists and sends an empty one means it: nothing is given back
        val none = Welcome.of(Fixtures.frame("welcome-before-admin") + mapOf("admin" to false, "features" to listOf("access"))).access
        assertTrue(none.known && none.kinds.isEmpty() && !none.manage)
        assertEquals(listOf(true, false), listOf(true, false).map { Device.of(mapOf("t" to "x", "id" to "d", "admin" to it), false).access.manage })
        assertTrue(Access.of(JSONObject().put("admin", true)).manage) // its answer to a pairing code
    }

    @Test fun readsTheSignInFrames() {
        assertEquals("0123456789abcdef", String(Fixtures.frame("challenge").bytes("nonce")))
        val paired = Welcome.of(Fixtures.frame("welcome-pair"))
        assertEquals("dev-fake-1", paired.dev)
        assertArrayEquals(ByteArray(32) { 0x42 }, paired.key)
        assertTrue(paired.access.manage)
        assertEquals("change", paired.access.kinds["sms"])
        assertEquals(listOf("zoom", "tabs", "viewport", "access"), paired.features)
        val again = Welcome.of(Fixtures.frame("welcome"))
        assertNull(again.key) // the key comes once, at pairing
        val plain = Welcome.of(Fixtures.frame("welcome-plain")).access
        assertFalse(plain.manage)
        assertEquals("the list of a new device is the server's", Access.ORDINARY.kinds, plain.kinds)
        val less = Access.of(Fixtures.frame("access"))
        assertEquals(listOf(true, false, true, false), listOf(less.may("sms"), less.may("sms", Access.CHANGE), less.may("photos"), less.opens("files")))
        assertTrue(Access.of(Fixtures.frame("access-none")).let { it.known && it.kinds.isEmpty() && !it.manage })
        assertEquals("access", Fixtures.frame("error-access").str("code"))
        assertEquals("unknown or revoked device", Fixtures.frame("error-revoked").str("msg"))
    }

    @Test fun readsContactsWithTheirLabelsAndLettersOutsideAscii() {
        val f = Fixtures.frame("hubres-contacts")
        assertTrue(f.bool("ok"))
        val list = f.maps("contacts").map(Contact::of)
        assertEquals(listOf("Ada Lovelace", "Åsa Öberg", "Charles Babbage"), list.map { it.name })
        assertEquals("Analytical Engines", list[0].org)
        assertEquals(listOf("cell" to "+44 20 7946 0001", "work" to "+44 20 7946 0002"), list[0].phones.map { it.type to it.value })
        assertEquals("", list[1].phones.single().type) // a number without a label
        assertEquals("the hub is not set up on this server", Fixtures.frame("hubres-nohub").str("err"))
        assertFalse(Fixtures.frame("hubres-nohub").bool("ok"))
    }

    @Test fun readsEvents() {
        val e = Event.of(Fixtures.frame("event-sms"))
        assertEquals("sms" to "new", e.topic to e.kind)
        assertEquals(1, e.data.int("count"))
        assertTrue(Event.of(Fixtures.frame("event-contacts")).data.isEmpty())
    }

    @Test fun readsAPageOfTheCloudBrowser() {
        val p = PageInfo.of(Fixtures.frame("page"))
        assertEquals(listOf(3, 360, 1400, 100), listOf(p.pid, p.w, p.h, p.zoom))
        assertTrue(p.back); assertFalse(p.fwd); assertFalse(p.reset)
        val z = PageInfo.of(Fixtures.frame("page-zoom"))
        assertEquals(250, z.zoom); assertTrue(z.reset)

        val layers = Fixtures.frame("layers").maps("list").map(Layer::of)
        assertEquals(listOf("fixed", "sticky", "scroll"), layers.map { it.kind })
        assertEquals(0, layers[1].top); assertNull(layers[1].bottom); assertNull(layers[0].top)
        assertEquals(listOf(200, 400, 10), listOf(layers[2].cw, layers[2].ch, layers[2].sy))

        val t = Tile.of(Fixtures.frame("tile"))
        assertEquals(listOf(0, 0, 256, 4, 2), listOf(t.layer, t.x, t.y, t.w, t.h))
        assertEquals("png", t.fmt)
        assertArrayEquals(byteArrayOf(0x89.toByte(), 'P'.code.toByte(), 'N'.code.toByte(), 'G'.code.toByte()), t.data.copyOf(4))

        val regions = Fixtures.frame("regions").maps("list").map(Region::of)
        assertEquals(listOf("link", "input", "button", "select"), regions.map { it.kind })
        assertEquals("https://example.org/two", regions[0].href)
        assertEquals(listOf("One" to false, "Two" to true), regions[3].options.map { it.label to it.selected })

        val f = Focus.of(Fixtures.frame("focus"))
        assertEquals(listOf("text", "search", "abc", "search"), listOf(f.kind, f.type, f.value, f.enter))
        assertEquals("none", Focus.of(Fixtures.frame("focus-none")).kind)
        assertTrue(Fixtures.frame("done-more").bool("more")); assertFalse(Fixtures.frame("done").bool("more"))
        val d = PageDialog.of(Fixtures.frame("dialog"))
        assertEquals(Triple(7, "confirm", "Leave this page?"), Triple(d.id, d.kind, d.message))
    }

    // what the app writes means the same to the server as the server's own definition of that frame
    private fun same(fixture: String, frame: Frame) = assertEquals(fixture, normal(Fixtures.frame(fixture)), normal(Cbor.decodeMap(Cbor.encode(frame))))

    private fun normal(v: Any?): Any? = when (v) {
        is ByteArray -> v.toList()
        is Map<*, *> -> v.mapValues { normal(it.value) }.toSortedMap(compareBy { it.toString() })
        is List<*> -> v.map(::normal)
        is Double -> if (v == Math.rint(v)) v.toLong() else v
        else -> v
    }

    @Test fun writesFramesAsTheServerDefinesThem() {
        same("c-pair", mapOf("t" to "pair", "code" to "ABCD-EFGH", "name" to "Pixel"))
        same("c-hello", mapOf("t" to "hello", "dev" to "dev-fake-1", "mac" to byteArrayOf(1, 2, 3)))
        same("c-hub", mapOf("t" to "hub", "id" to 4, "op" to "contacts.list"))
        same("c-node", mapOf("t" to "node", "caps" to emptyList<String>(), "sync" to listOf("sms", "contacts"), "info" to mapOf("os" to "Android", "app" to "Cloud Companion")))
        same("c-open", mapOf("t" to "open", "v" to 1, "url" to "https://example.org/", "width" to 411, "height" to 700, "dpr" to 1.0))
        same("c-viewport", mapOf("t" to "viewport", "v" to 1, "width" to 411, "height" to 700))
        same("c-zoom", mapOf("t" to "zoom", "v" to 1, "pct" to 250))
        same("c-navigate", mapOf("t" to "navigate", "v" to 1, "url" to "https://example.org/two"))
        same("c-action", mapOf("t" to "navigate", "v" to 1, "action" to "back"))
        same("c-tap", mapOf("t" to "input", "v" to 1, "kind" to "tap", "layer" to 1, "x" to 310, "y" to 20, "sy" to 120))
        same("c-scroll", mapOf("t" to "input", "v" to 1, "kind" to "scroll", "y" to 640))
        same("c-text", mapOf("t" to "input", "v" to 1, "kind" to "text", "id" to 2, "text" to "hello", "replace" to true))
        same("c-key", mapOf("t" to "input", "v" to 1, "kind" to "key", "text" to "Enter"))
        same("c-select", mapOf("t" to "input", "v" to 1, "kind" to "select", "id" to 4, "index" to 1))
        same("c-dialogreply", mapOf("t" to "dialogreply", "id" to 7, "ok" to true, "text" to "yes"))
    }

    @Test fun everyFixtureDecodesAndSurvivesARoundTrip() {
        for ((name, bytes) in Fixtures.frames) {
            val f = Cbor.decodeMap(bytes)
            assertEquals(name, normal(f), normal(Cbor.decodeMap(Cbor.encode(f))))
        }
    }

    @Test fun numbersOfEverySizeAndSign() {
        for (n in listOf(0L, 23L, 24L, 255L, 256L, 65535L, 65536L, 4294967295L, 4294967296L, Long.MAX_VALUE, -1L, -24L, -25L, -256L, -257L, Long.MIN_VALUE)) {
            assertEquals(n, Cbor.decode(Cbor.encode(n)))
        }
        assertEquals(1.5, Cbor.decode(Cbor.encode(1.5)))
        assertEquals(1.5, Cbor.decode(byteArrayOf(0xf9.toByte(), 0x3e, 0x00))) // half precision, as the server shortens floats
        assertEquals(-2.0, Cbor.decode(byteArrayOf(0xfa.toByte(), 0xc0.toByte(), 0, 0, 0)))
    }

    @Test fun refusesWhatIsNotAFrame() {
        assertThrows(Cbor.Malformed::class.java) { Cbor.decodeMap(byteArrayOf()) }
        assertThrows(Cbor.Malformed::class.java) { Cbor.decodeMap(byteArrayOf(0x01)) } // a number, not a map
        assertThrows(Cbor.Malformed::class.java) { Cbor.decodeMap(Fixtures.bytes("welcome").copyOf(10)) } // cut short
        assertThrows(Cbor.Malformed::class.java) { Cbor.decodeMap(byteArrayOf(0xbb.toByte(), 0x7f, 0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0xff.toByte())) } // a map of 2^63 pairs
        assertThrows(Cbor.Malformed::class.java) { Cbor.decodeMap(Fixtures.bytes("welcome") + 0x00) } // data after the frame
    }
}
