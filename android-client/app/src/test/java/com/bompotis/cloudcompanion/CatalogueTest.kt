// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.CatApp
import com.bompotis.cloudcompanion.api.CatEntry
import com.bompotis.cloudcompanion.api.CatInfo
import com.bompotis.cloudcompanion.api.CatLibrary
import com.bompotis.cloudcompanion.api.CatRules
import com.bompotis.cloudcompanion.api.CatSource
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Catalogue: the server's answers (internal/webui/catalogue.go, library.go) and what the screen says and sends, as the web app's page. */
class CatalogueTest {
    private val library = JSONObject("""{"library":{"path":"/data/library","scan_interval":900,"last_scan":1798000000},"entries":[
        {"id":"e1","path":"apps/Maps.sisx","kind":"library","size":2621440,"status":"ok","error":"","name":"Maps","app_id":"maps","version":"1.2.0","platform":"symbian","package":"sisx",
            "arch":["armv5"],"published":true,"icon_data":"data:image/png;base64,AAAA","meta":{"vendor":"Example Ltd","targets":["S60 5th","Symbian^3"],"read":true},
            "edits":{"name":"Maps","summary":"Find your way"}},
        {"id":"e2","path":"up/tool.apk","kind":"stored","size":300,"status":"ok","error":"","name":"Tool","app_id":"","version":"","platform":"android","package":"apk",
            "problem":"it has no version","published":false,"icon_note":"The icon is a vector drawing","meta":{"read":true},"edits":{}},
        {"id":"e3","path":"apps/Gone.sisx","kind":"library","size":1048576,"status":"missing","error":"the file is no longer there","name":"Gone","app_id":"gone","version":"3","platform":"symbian",
            "package":"sisx","published":false,"meta":{"read":false},"edits":{}},
        {"id":"e4","path":"apps/bad.sisx","kind":"library","size":10,"status":"unreadable","error":"not a SIS file","name":"bad.sisx","app_id":"","version":"","platform":"","package":"sisx",
            "published":true,"meta":{"read":false},"edits":{}}]}""")
    private val entries = CatEntry.list(library)
    private val time = { s: Long -> "t$s" }

    @Test fun theCataloguesAsTheServerSendsThem() {
        val l = CatInfo.list(JSONObject("""{"catalogues":[{"id":"main","name":"Main","public":false,"priority":100,"sync_interval":21600,"index_url":"http://cloud.lan/catalogue/main/index.json?token=abc",
            "hosted_apps":3,"sources":1},{"id":"open","name":"Open","public":true,"priority":0,"sync_interval":0,"index_url":"http://cloud.lan/catalogue/open/index.json","hosted_apps":0,"sources":0}]}"""))
        assertEquals(listOf("Private (token)", "Public"), l.map(CatRules::chip))
        assertEquals(listOf("3 uploaded app(s), 1 source(s)", "0 uploaded app(s), 0 source(s)"), l.map(CatRules::line))
        assertEquals(listOf(6L, 0L), l.map(CatRules::hours))
        assertEquals("Remove the catalogue \"Main\" with its uploads and sources? Phones using it will no longer see it.", CatRules.removeText(l[0]))
        assertEquals(emptyList<CatInfo>(), CatInfo.list(JSONObject("{}")))
    }

    @Test fun whatIsSentForACatalogue() {
        fun s(j: JSONObject, vararg keys: String) = keys.map { j.get(it) }
        assertEquals(listOf<Any>("my-list", "My list", true), s(CatRules.create(" my-list ", " My list ", true), "id", "name", "public"))
        assertEquals(listOf<Any>("main", 80, 43200L), s(CatRules.settings("main", " 80 ", "12"), "id", "priority", "sync_interval"))
        assertEquals(listOf<Any>(0, 5400L), s(CatRules.settings("main", "", "1.5"), "priority", "sync_interval"))
        assertEquals(listOf<Any>(-5, 0L), s(CatRules.settings("main", "-5", "-2"), "priority", "sync_interval")) // an interval is never below "only when asked"
        assertEquals(listOf<Any>(0, 0L), s(CatRules.settings("main", "many", "often"), "priority", "sync_interval"))
        val src = CatRules.source("main", " https://phorepoc.github.io/index/index.json ", " Official ", " tok ", "50", true)
        assertEquals(listOf<Any>("main", "https://phorepoc.github.io/index/index.json", "Official", " tok ", 50, true), s(src, "catalogue", "url", "name", "token", "priority", "mirror")) // a token is sent as typed
    }

    @Test fun theLibrary() {
        assertEquals("Files in /data/library are read automatically. The name, version, vendor and icon come from the file itself. Rescanned every 15 minutes; last scan t1798000000.",
            CatRules.library(CatLibrary.of(library), time))
        assertEquals("Files in /l are read automatically. The name, version, vendor and icon come from the file itself. Only rescanned when you select Rescan.",
            CatRules.library(CatLibrary.of(JSONObject("""{"library":{"path":"/l","scan_interval":0,"last_scan":0}}""")), time))
        assertNull(CatLibrary.of(JSONObject("{}")))
        assertEquals(listOf("Published", "Unpublished", "File missing", "Published, unreadable"), entries.map(CatRules::status))
        assertEquals(listOf("2.5 MB", "1 KB", "1.0 MB", "1 KB"), entries.map { CatRules.size(it.size) })
        assertEquals(listOf("symbian / sisx / armv5 · 2.5 MB · apps/Maps.sisx" to false, "Example Ltd · for S60 5th, Symbian^3" to false), CatRules.lines(entries[0]))
        assertEquals(listOf("android / apk · 1 KB · up/tool.apk" to false, "Can't be published yet: it has no version" to false, "The icon is a vector drawing" to false), CatRules.lines(entries[1]))
        assertEquals("the file is no longer there" to true, CatRules.lines(entries[2]).last())
        assertEquals("Gone: apps/Gone.sisx is missing, so it was unpublished. Put the file back and rescan, or delete the entry.", CatRules.missing(entries[2]))
        assertEquals(listOf("data:image/png;base64,AAAA", ""), entries.take(2).map { it.icon })
    }

    @Test fun searchingAndChoosing() {
        assertEquals(listOf("e1", "e3", "e4"), CatRules.shown(entries, " SISX ").map { it.id })
        assertEquals(listOf("e2"), CatRules.shown(entries, "android").map { it.id })
        assertEquals(4, CatRules.shown(entries, "").size)
        assertEquals(setOf("e1", "e2", "e4"), CatRules.all(entries)) // "Select all" leaves out a file that is missing
        assertEquals(listOf(true, true, false, true), entries.map(CatRules::selectable))
        val sent = CatRules.publish("main", listOf("e1", "e2"), true)
        assertEquals(listOf<Any>("main", "[\"e1\",\"e2\"]", true), listOf(sent.get("catalogue"), sent.getJSONArray("ids").toString(), sent.get("publish")))
        assertEquals("Tool: it has no version; gone-id: no such entry", CatRules.problems(JSONObject("""{"problems":{"gone-id":"no such entry","e2":"it has no version"}}"""), entries))
        assertEquals("", CatRules.problems(JSONObject("""{"problems":{}}"""), entries))
        assertEquals("", CatRules.problems(JSONObject("{}"), entries))
    }

    @Test fun scanningEditingAndDeleting() {
        assertEquals("Scanned 12 file(s): 2 added, 1 removed and unpublished, 1 moved.",
            CatRules.scanned(JSONObject("""{"total":12,"added":["a","b"],"changed":[],"removed":["c"],"restored":[],"renamed":["d"],"unreadable":[]}""")))
        assertEquals("Scanned 3 file(s): nothing new.", CatRules.scanned(JSONObject("""{"total":3,"added":[],"changed":[]}""")))
        assertEquals("Scanned 0 file(s): nothing new.", CatRules.scanned(JSONObject("{}")))
        // only what is filled in is sent; what the entry already had and the screen does not show (a category) is kept
        assertEquals(mapOf("name" to "Maps", "summary" to "Find your way"), entries[0].edits.filterValues { it.isNotEmpty() })
        val typed = entries[0].edits.toMutableMap().apply { put("name", "  "); put("version", " 1.3 "); put("category", "travel") }
        val sent = CatRules.edits("e1", typed)
        assertEquals("e1", sent.getString("id"))
        val e = sent.getJSONObject("edits")
        assertEquals(setOf("version", "summary", "category"), e.keys().asSequence().toSet())
        assertEquals(listOf("1.3", "Find your way", "travel"), listOf("version", "summary", "category").map(e::getString))
        assertEquals("Delete the entry \"Maps\"?", CatRules.deleteText(entries[0]))
        assertEquals(listOf(true, false, false, true), entries.map(CatRules::hasFile)) // an uploaded file and a missing one have no file in the folder to delete
    }

    @Test fun sourcesAndApps() {
        val s = CatSource.list(JSONObject("""{"sources":[{"id":"s1","name":"Official","url":"https://phorepoc.github.io/index/index.json","priority":50,"enabled":true,"mirror":true,"last_sync":1798000000,
            "last_error":"","items":40,"mirrored_files":38,"mirror_problems":[{"sha256":"0123456789abcdef0123","state":"failed","error":"404"},{"sha256":"ffff","state":"mismatch"}]},
            {"id":"s2","name":"Friend","url":"http://friend.lan/index.json","priority":10,"enabled":false,"mirror":false,"last_sync":0,"last_error":"connection refused","items":0,"mirrored_files":0}]}"""))
        assertEquals(listOf("40 app(s), 38 file(s) kept here · synced t1798000000", "0 app(s), 0 file(s) kept here · not synced yet"), s.map { CatRules.sourceLine(it, time) })
        assertEquals(listOf("File 0123456789ab: failed 404", "File ffff: mismatch"), s[0].mirrorProblems)
        assertEquals(listOf(true, false) to "connection refused", s.map { it.enabled } to s[1].lastError)
        assertEquals("Friend: connection refused; Old: 404", CatRules.syncProblems(JSONObject("""{"results":[{"id":"s1","name":"Official","ok":true},{"id":"s2","name":"Friend","ok":false,"detail":"connection refused"},
            {"id":"s3","name":"Old","ok":false,"detail":"404"}]}""")))
        assertEquals("", CatRules.syncProblems(JSONObject("""{"results":[{"id":"s1","name":"Official","ok":true}]}""")))
        val a = CatApp.list(JSONObject("""{"apps":[{"id":"maps","name":"Maps","winner":{"source":"Your uploads","version":"1.2.0","mirrored":false},
            "others":[{"source_id":"s1","source":"Official","version":"1.1.0","reason":"lower priority"}]},{"id":"tool","name":"Tool","winner":{"source":"Official","version":"2","mirrored":true}}]}"""))
        assertEquals(listOf("From Your uploads, version 1.2.0", "From Official, version 2 (copy kept here)"), a.map { it.from })
        assertEquals(listOf(listOf("Also in Official: 1.1.0 (lower priority)"), emptyList()), a.map { it.others })
    }
}
